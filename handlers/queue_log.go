package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// QueueLogLimit is how many received items Settings → Logs lists — the last
// hundred requests, newest first.
const QueueLogLimit = 100

// QueueLogBodyCap caps the payload echoed per row. A request body may be
// MaxBodyBytes (32 KB), and a hundred of them on a five-second
// poll would dwarf the page; the cap still shows any realistic item whole,
// and a row says when it was cut.
const QueueLogBodyCap = 4096

// QueueLog backs Settings → Logs: the last QueueLogLimit requests this
// server received, newest first
// — every item, whatever became of it — each with the app and platform its
// key resolved to, the endpoint kind, the outcome so far (waiting, processed,
// failed with the reason) and the raw payload. It answers "what did my app
// actually send?" straight from the queue collection: processed items live
// there for 25 hours and failed ones for 7 days (the tick's pruning), so that
// is how far back the log reaches. The captured request headers are never
// echoed — they exist for processing alone and are scrubbed on resolve.
func QueueLog(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		cur, err := Data(c, s).C(store.ColIncomingEvents).Find(ctx, bson.M{},
			options.Find().
				SetSort(bson.D{{Key: "_id", Value: -1}}).
				SetLimit(QueueLogLimit).
				SetProjection(bson.M{"user_agent": 0, "accept_language": 0}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var items []models.QueueItem
		if err := cur.All(ctx, &items); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		appIds := map[string]bool{}
		for i := range items {
			appIds[items[i].AppId] = true
		}
		ids := make([]string, 0, len(appIds))
		for id := range appIds {
			ids = append(ids, id)
		}
		appNames := AppDisplayNames(c, s, ids)
		rows := make([]gin.H, 0, len(items))
		for i := range items {
			rows = append(rows, QueueLogRowJSON(&items[i], appNames[items[i].AppId]))
		}
		c.JSON(http.StatusOK, gin.H{"log": rows, "limit": QueueLogLimit})
	}
}

// QueueLogRowJSON is one row of the received log: the queue item as the
// server holds it, the body cut at QueueLogBodyCap. processed_at is null
// while the item waits.
func QueueLogRowJSON(it *models.QueueItem, appName string) gin.H {
	body := it.Body
	truncated := false
	if len(body) > QueueLogBodyCap {
		body, truncated = body[:QueueLogBodyCap], true
	}
	var processedAt any
	if !it.ProcessedAt.IsZero() {
		processedAt = it.ProcessedAt
	}
	return gin.H{
		"id": it.Id, "kind": it.Kind,
		"app_name": appName, "platform": it.Platform, "app_version": it.AppVersion,
		"status": it.Status, "fail_reason": it.FailReason, "attempts": it.Attempts, "last_error": it.LastError,
		"device_id": it.DeviceId, "session_id": it.SessionId, "context": string(it.Context),
		"size": len(it.Body), "body": string(body), "truncated": truncated,
		"received_at": it.ReceivedAt, "processed_at": processedAt,
	}
}
