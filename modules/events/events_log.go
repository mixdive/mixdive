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

// eventsLogLimit is how many raw occurrences the Log tab shows — the same 50
// every other recent-activity list uses.
const eventsLogLimit = 50

// EventsLog backs the events screen's Log tab: the most recent raw
// occurrences, newest first, within the retention window — the firehose
// view that answers "what is arriving right now" without picking an event
// first. Names are resolved for display; anonymous occurrences simply
// carry no user.
func EventsLog(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		cur, err := handlers.Data(c, s).C(store.ColOccurrences).Find(ctx, handlers.ProjectScope(c).Filter(bson.M{}),
			options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetLimit(eventsLogLimit))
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
		eventKeys := make(map[string]bool, len(occs))
		for _, o := range occs {
			appIds[o.AppId] = true
			eventKeys[o.EventKey] = true
			if o.UserId != "" {
				userIds[o.UserId] = true
			}
		}
		appNames := handlers.AppDisplayNames(c, s, keysOf(appIds))
		userMeta := handlers.UserDisplayNames(c, s, keysOf(userIds))
		eventNames := handlers.EventDisplayNames(c, s, keysOf(eventKeys))

		rows := make([]gin.H, 0, len(occs))
		for _, o := range occs {
			props := o.Properties
			if props == nil {
				props = map[string]any{}
			}
			u := userMeta[o.UserId]
			rows = append(rows, gin.H{
				"event_key": o.EventKey, "name": eventNames[o.EventKey],
				"user_id": o.UserId, "user_name": u.Name,
				"user_username": u.Username, "user_picture": models.PictureURL(u.Picture),
				"app_name": appNames[o.AppId], "platform": o.Platform,
				"properties": props, "timestamp": o.Timestamp,
			})
		}
		c.JSON(http.StatusOK, gin.H{"log": rows})
	}
}

// keysOf flattens a string set into a slice.
func keysOf(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out
}
