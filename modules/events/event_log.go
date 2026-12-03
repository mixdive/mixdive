package events

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// eventLogLimit is how many raw occurrences one event's Log tab shows.
// Deeper than the firehose's 50: this list is pre-filtered to one event, so
// a busy neighbor cannot drown the rows you came for.
const eventLogLimit = 100

// EventLog backs the event report's Log tab: the newest raw
// occurrences of this one event, within the retention window — the
// per-event slice of the events screen's firehose (EventsLog). Same row
// shape minus the event columns, which the URL already answers.
func EventLog(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		key := c.Param("key")
		// Same 404 the report gives — this tab only exists on registered
		// events, and an occurrence always registers its key first.
		if err := handlers.Data(c, s).C(store.ColEvents).FindOne(ctx, bson.M{"_id": sc.Id(key)}).Err(); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}
		cur, err := handlers.Data(c, s).C(store.ColOccurrences).Find(ctx,
			sc.Filter(bson.M{"event_key": key}),
			options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetLimit(eventLogLimit))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var occs []models.Occurrence
		if err := cur.All(ctx, &occs); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		appIds := make(map[string]bool, len(occs))
		userIds := make(map[string]bool, len(occs))
		for _, o := range occs {
			appIds[o.AppId] = true
			if o.UserId != "" {
				userIds[o.UserId] = true
			}
		}
		appNames := handlers.AppDisplayNames(c, s, keysOf(appIds))
		userMeta := handlers.UserDisplayNames(c, s, keysOf(userIds))

		rows := make([]gin.H, 0, len(occs))
		for _, o := range occs {
			props := o.Properties
			if props == nil {
				props = map[string]any{}
			}
			u := userMeta[o.UserId]
			rows = append(rows, gin.H{
				"user_id": o.UserId, "user_name": u.Name,
				"user_username": u.Username, "user_picture": models.PictureURL(u.Picture),
				"app_name": appNames[o.AppId], "platform": o.Platform,
				"properties": props, "timestamp": o.Timestamp,
			})
		}
		c.JSON(http.StatusOK, gin.H{"log": rows})
	}
}
