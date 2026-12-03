package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// QueueFailed backs the browsable failed-items table on Settings →
// Storage: last-24h failures grouped by app and reason, with a
// truncated payload sample. Grouping happens in Go over a capped fetch —
// failures are rare by design, and reasons are free-form error strings.
func QueueFailed(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		since := time.Now().UTC().Add(-24 * time.Hour)
		cur, err := Data(c, s).C(store.ColIncomingEvents).Find(ctx,
			bson.M{"status": models.QueueFailed, "received_at": bson.M{"$gte": since}},
			options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(500))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var items []models.QueueItem
		if err := cur.All(ctx, &items); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		type group struct {
			AppId    string
			Reason   string
			Sample   string
			Count    int64
			LastSeen time.Time
		}
		groups := map[string]*group{}
		order := []string{}
		for _, it := range items {
			// "malformed JSON: unexpected end of input" → "malformed JSON"
			reason := it.FailReason
			if i := strings.Index(reason, ":"); i > 0 {
				reason = reason[:i]
			}
			k := it.AppId + "|" + reason
			g, ok := groups[k]
			if !ok {
				sample := string(it.Body)
				if len(sample) > 60 {
					sample = sample[:60] + "…"
				}
				g = &group{AppId: it.AppId, Reason: reason, Sample: sample}
				groups[k] = g
				order = append(order, k)
			}
			g.Count++
			if it.ReceivedAt.After(g.LastSeen) {
				g.LastSeen = it.ReceivedAt
			}
		}

		appNames := map[string]string{}
		if len(groups) > 0 {
			ids := make([]string, 0, len(groups))
			for _, g := range groups {
				ids = append(ids, g.AppId)
			}
			appCur, err := Data(c, s).C(store.ColApps).Find(ctx, bson.M{"_id": bson.M{"$in": ids}},
				options.Find().SetProjection(bson.M{"name": 1}))
			if err == nil {
				var apps []models.App
				if appCur.All(ctx, &apps) == nil {
					for _, a := range apps {
						appNames[a.Id] = a.Name
					}
				}
			}
		}

		rows := make([]gin.H, 0, len(order))
		for _, k := range order {
			g := groups[k]
			name := appNames[g.AppId]
			if name == "" {
				name = "deleted app"
			}
			rows = append(rows, gin.H{
				"app_name": name, "reason": g.Reason, "sample": g.Sample,
				"count_24h": g.Count, "last_seen": g.LastSeen,
			})
		}
		c.JSON(http.StatusOK, gin.H{"failed": rows})
	}
}
