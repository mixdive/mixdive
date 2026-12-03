package events

import (
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// EventJSON is the event shape shared by the events list and the report
// header.
func EventJSON(e *models.Event) gin.H {
	platforms := e.Platforms
	if platforms == nil {
		platforms = []string{}
	}
	return gin.H{
		"key": e.Key, "name": e.DisplayName, "description": e.Description,
		"hidden":   e.Hidden,
		"favorite": e.Favorite, "builtin": e.Builtin,
		"platforms": platforms, "first_seen": e.FirstSeen, "last_seen": e.LastSeen,
	}
}

// eventKindFilter maps the ?kind= query to the events filter.
func eventKindFilter(kind string) bson.M {
	switch kind {
	case "hidden":
		return bson.M{"hidden": true}
	case "favorite":
		// Favorites keep their sidebar entry even when hidden — hiding
		// is for junk keys, favoriting is a deliberate pin.
		return bson.M{"favorite": true}
	default:
		return bson.M{"hidden": false}
	}
}

// EventsList backs the Events screen: all / hidden filters, with
// per-range totals and unique users, and an overview tile row
// over the filtered set (totals with previous-period deltas, active users,
// events per user).
func EventsList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)
		filter := handlers.ProjectScope(c).Filter(eventKindFilter(c.Query("kind")))
		cur, err := handlers.Data(c, s).C(store.ColEvents).Find(c.Request.Context(), filter)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var events []models.Event
		if err := cur.All(c.Request.Context(), &events); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		keys := make([]string, 0, len(events))
		for i := range events {
			keys = append(keys, events[i].Key)
		}
		totals, err := handlers.SumByEvent(c, s, start, time.Time{}, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		prevTotals, err := handlers.SumByEvent(c, s, prevStart, start, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		uniq, err := uniqueUsersByEvent(c, s, start, time.Time{}, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		// Distinct across the whole set, not the per-event sum — one person
		// using three events is still one active user.
		activeUsers, err := distinctUserCount(c, s, start, time.Time{}, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		activeUsersPrev, err := distinctUserCount(c, s, prevStart, start, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var total, prevTotal int64
		for _, v := range totals {
			total += v
		}
		for _, v := range prevTotals {
			prevTotal += v
		}
		sort.Slice(events, func(i, j int) bool {
			return totals[events[i].Key] > totals[events[j].Key]
		})
		rows := make([]gin.H, 0, len(events))
		for i := range events {
			row := EventJSON(&events[i])
			row["events"] = totals[events[i].Key]
			row["unique_users"] = uniq[events[i].Key]
			rows = append(rows, row)
		}
		c.JSON(http.StatusOK, gin.H{
			"events": rows, "days": days,
			"tiles": gin.H{
				"events": total, "events_prev": prevTotal,
				"active_users": activeUsers, "active_users_prev": activeUsersPrev,
				"tracked": len(events),
			},
		})
	}
}
