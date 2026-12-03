package events

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// EventReport backs the auto-generated per-event report: totals, unique
// users, used-by share, events-per-user, per-day series, top users and top
// records per data model for the selected range. App versions are shown on
// the Technology screen, not here.
func EventReport(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		key := c.Param("key")
		var e models.Event
		if err := handlers.Data(c, s).C(store.ColEvents).FindOne(ctx, bson.M{"_id": sc.Id(key)}).Decode(&e); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)
		keys := []string{key}

		series, err := handlers.SeriesByDay(c, s, days, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var total int64
		for _, pt := range series {
			total += pt["v"].(int64)
		}
		prevTotals, err := handlers.SumByEvent(c, s, prevStart, start, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		uniq, err := distinctUserCount(c, s, start, time.Time{}, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		uniqPrev, err := distinctUserCount(c, s, prevStart, start, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		// Used-by share denominator: everyone active anywhere in the range,
		// so the tile reads "share of the product's users", not of its own.
		allActive, err := distinctUserCount(c, s, start, time.Time{}, nil)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		// Measure totals over the range: sum and
		// duration accrue in the daily buckets beside the count. Zero means
		// "never carried" and renders no tile.
		var msum, mduration float64
		measCur, err := handlers.Data(c, s).C(store.ColAggDaily).Aggregate(ctx, []bson.M{
			{"$match": sc.Filter(bson.M{"event_key": key, "day": handlers.DayRangeFilter(start, time.Time{})})},
			{"$group": bson.M{"_id": nil,
				"sum": bson.M{"$sum": "$sum"}, "duration": bson.M{"$sum": "$duration"}}},
		})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var measRows []struct {
			Sum      float64 `bson:"sum"`
			Duration float64 `bson:"duration"`
		}
		if err := measCur.All(ctx, &measRows); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if len(measRows) > 0 {
			msum, mduration = measRows[0].Sum, measRows[0].Duration
		}

		// Events-per-user distribution (median / p90 in the tile). Each
		// occurrence weighs its count measure — absent means 1.
		// $median/$percentile need MongoDB 7 — treat failure as "no data",
		// never as a report error (absence must not break the screen).
		var median, p90 float64
		distCur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(ctx, []bson.M{
			{"$match": occRangeMatch(sc, start, time.Time{}, keys)},
			{"$group": bson.M{"_id": "$user_id", "c": bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}}}},
			{"$group": bson.M{"_id": nil,
				"med": bson.M{"$median": bson.M{"input": "$c", "method": "approximate"}},
				"p90": bson.M{"$percentile": bson.M{"input": "$c", "p": bson.A{0.9}, "method": "approximate"}},
			}},
		})
		if err == nil {
			var dist []struct {
				Med float64   `bson:"med"`
				P90 []float64 `bson:"p90"`
			}
			if distCur.All(ctx, &dist) == nil && len(dist) > 0 {
				median = dist[0].Med
				if len(dist[0].P90) > 0 {
					p90 = dist[0].P90[0]
				}
			}
		}

		// Top users in the range, from raw occurrences — count-weighted.
		topCur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(ctx, []bson.M{
			{"$match": occRangeMatch(sc, start, time.Time{}, keys)},
			{"$group": bson.M{"_id": "$user_id", "v": bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}}}},
			{"$sort": bson.M{"v": -1}},
			{"$limit": 5},
		})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var topRows []struct {
			Id string `bson:"_id"`
			V  int64  `bson:"v"`
		}
		if err := topCur.All(ctx, &topRows); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		// Property value breakdowns:
		// one card per property an admin flagged in the edit modal,
		// aggregated from the raw occurrences in range — bounded by the
		// retention window, exactly like Top users.
		propKeys, err := reportProperties(c, s, PropertyKindEvent, key)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		breakdowns := make([]gin.H, 0, len(propKeys))
		for _, pk := range propKeys {
			vals, err := valueBreakdown(c, s, store.ColOccurrences,
				occRangeMatch(sc, start, time.Time{}, keys), "properties."+pk)
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			breakdowns = append(breakdowns, gin.H{"key": pk, "values": vals})
		}

		// Top records per data model, from the same range.
		topRecs, err := topRecords(c, s, key, start)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		userIds := make([]string, 0, len(topRows))
		for _, r := range topRows {
			userIds = append(userIds, r.Id)
		}
		userMeta := handlers.UserDisplayNames(c, s, userIds)
		topUsers := make([]gin.H, 0, len(topRows))
		for _, r := range topRows {
			u := userMeta[r.Id]
			topUsers = append(topUsers, gin.H{
				"user_id": r.Id, "name": u.Name, "username": u.Username,
				"picture": models.PictureURL(u.Picture), "events": r.V,
			})
		}

		c.JSON(http.StatusOK, gin.H{
			"event": EventJSON(&e),
			"days":  days,
			"tiles": gin.H{
				"events": total, "events_prev": prevTotals[key],
				"unique_users": uniq, "unique_users_prev": uniqPrev,
				"all_active_users": allActive,
				"median":           median, "p90": p90,
				// The range's measure totals — zero when the range
				// never carried the measure, and the tile stays unrendered.
				"sum": msum, "duration": mduration,
			},
			"series":     series,
			"breakdowns": breakdowns,
			"top_users":  topUsers,
			// One card per data model the range's occurrences referenced,
			// most referenced model first.
			"top_records": topRecs,
		})
	}
}
