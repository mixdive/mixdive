package users

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// UserDetail backs the user detail page: all fields + custom data,
// lifetime per-event-per-role usage (agg_user), the records this user is
// related to — named on them or touched by their events — and recent raw
// occurrences within the retention window, filterable to one event via
// ?event=.
//
// The role column is what separates "likes I gave" from "likes I received":
// one event key can appear twice, once per role.
func UserDetail(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		id := c.Param("id")
		var u models.User
		if err := handlers.Data(c, s).C(store.ColUsers).FindOne(ctx, bson.M{"_id": sc.Id(id)}).Decode(&u); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}

		// Lifetime per-event usage from the permanent counters.
		usageCur, err := handlers.Data(c, s).C(store.ColAggUser).Find(ctx, sc.Filter(bson.M{"user_id": id}),
			options.Find().SetSort(bson.D{{Key: "count", Value: -1}}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var usage []models.AggUser
		if err := usageCur.All(ctx, &usage); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		eventKeys := make([]string, 0, len(usage))
		for _, r := range usage {
			eventKeys = append(eventKeys, r.EventKey)
		}
		names := handlers.EventDisplayNames(c, s, eventKeys)
		usageOut := make([]gin.H, 0, len(usage))
		for _, r := range usage {
			usageOut = append(usageOut, gin.H{
				"event_key": r.EventKey, "name": names[r.EventKey],
				"role":   models.ActorRole(r.Role),
				"events": r.Count, "last_used": r.LastUsed,
			})
		}

		// Records this user is related to: named on the
		// record, or touched by the user's own events, per role.
		records, recordsTotal, err := userRelatedRecords(c, s, id)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		// Recent raw activity (the retention window applies). Matches
		// the user in any role: the scalar mirror only carries the main actor.
		occFilter := sc.Filter(bson.M{"$or": []bson.M{{"user_id": id}, {"users.id": id}}})
		if ev := c.Query("event"); ev != "" {
			occFilter["event_key"] = ev
		}
		occCur, err := handlers.Data(c, s).C(store.ColOccurrences).Find(ctx, occFilter,
			options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetLimit(50))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var occs []models.Occurrence
		if err := occCur.All(ctx, &occs); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		appIds := map[string]bool{}
		for _, o := range occs {
			appIds[o.AppId] = true
		}
		ids := make([]string, 0, len(appIds))
		for appId := range appIds {
			ids = append(ids, appId)
		}
		appNames := handlers.AppDisplayNames(c, s, ids)
		activity := make([]gin.H, 0, len(occs))
		for _, o := range occs {
			props := o.Properties
			if props == nil {
				props = map[string]any{}
			}
			activity = append(activity, gin.H{
				"event_key": o.EventKey, "app_name": appNames[o.AppId],
				"platform": o.Platform, "properties": props, "timestamp": o.Timestamp,
			})
		}

		custom := u.Custom
		if custom == nil {
			custom = map[string]any{}
		}
		c.JSON(http.StatusOK, gin.H{
			"user": gin.H{
				"id": u.UserId, "name": u.Name, "username": u.Username, "email": u.Email,
				"organization": u.Organization, "phone": u.Phone, "picture": models.PictureURL(u.Picture),
				"gender": u.Gender, "birth_year": u.BirthYear,
				"custom": custom, "first_seen": u.FirstSeen, "last_seen": u.LastSeen,
				"deleting": u.Deleting,
			},
			"usage":         usageOut,
			"records":       records,
			"records_total": recordsTotal,
			"activity":      activity,
		})
	}
}
