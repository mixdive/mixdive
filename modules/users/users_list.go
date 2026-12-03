package users

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// UsersList backs the Users screen: name with the profile photo,
// username, events (30d), last seen — no id or email columns, but search matches user_id, name,
// username, and email. Users mid-deletion are excluded.
func UsersList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		filter := sc.Filter(bson.M{"deleting": bson.M{"$ne": true}})
		if q := strings.TrimSpace(c.Query("q")); q != "" {
			re := bson.M{"$regex": handlers.EscapeRegex(q), "$options": "i"}
			filter["$or"] = []bson.M{
				{"_id": re}, {"name": re}, {"username": re}, {"email": re},
			}
		}
		cur, err := handlers.Data(c, s).C(store.ColUsers).Find(ctx, filter,
			options.Find().SetSort(bson.D{{Key: "last_seen", Value: -1}}).SetLimit(100))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var users []models.User
		if err := cur.All(ctx, &users); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		// Per-user event counts over the last 30 days, for just this page.
		counts := map[string]int64{}
		if len(users) > 0 {
			ids := make([]string, 0, len(users))
			for i := range users {
				ids = append(ids, users[i].UserId)
			}
			aggCur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(ctx, []bson.M{
				{"$match": sc.Filter(bson.M{
					"user_id":   bson.M{"$in": ids},
					"timestamp": bson.M{"$gte": time.Now().UTC().AddDate(0, 0, -30)},
				})},
				// Each occurrence weighs its count measure, absent means 1 —
				// so the column agrees with the count-weighted usage numbers.
				{"$group": bson.M{"_id": "$user_id", "v": bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}}}},
			})
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			var rows []struct {
				Id string `bson:"_id"`
				V  int64  `bson:"v"`
			}
			if err := aggCur.All(ctx, &rows); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			for _, r := range rows {
				counts[r.Id] = r.V
			}
		}

		out := make([]gin.H, 0, len(users))
		for i := range users {
			u := &users[i]
			out = append(out, gin.H{
				"id": u.UserId, "name": u.Name, "username": u.Username,
				"picture":    models.PictureURL(u.Picture),
				"events_30d": counts[u.UserId], "last_seen": u.LastSeen,
			})
		}
		c.JSON(http.StatusOK, gin.H{"users": out})
	}
}
