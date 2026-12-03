package webstats

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// PagesReport backs the Pages screen: the
// specialized view over the built-in page_view event. Totals and the
// series read the permanent agg_daily buckets; the per-page table and the
// viewer counts read raw occurrences within retention, with viewers counted
// as distinct devices — page views are visitor-lens, and an anonymous
// browser still views pages.
func PagesReport(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)
		keys := []string{models.BuiltinPageView}

		// has_data distinguishes "never sent a page view" (getting-started
		// state) from "none in this range" — the agg_daily buckets are
		// permanent, so one existing row means the tag has worked.
		ever, err := handlers.Data(c, s).C(store.ColAggDaily).CountDocuments(c.Request.Context(),
			handlers.ProjectScope(c).Filter(bson.M{"event_key": models.BuiltinPageView}),
			options.Count().SetLimit(1))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		series, err := handlers.SeriesByDay(c, s, days, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		sums, err := handlers.SumByEvent(c, s, start, time.Time{}, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		sumsPrev, err := handlers.SumByEvent(c, s, prevStart, start, keys)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		viewers, err := pageViewerCount(c, s, start, time.Time{})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		viewersPrev, err := pageViewerCount(c, s, prevStart, start)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		pages, uniquePages, err := topPages(c, s, start)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"days":     days,
			"has_data": ever > 0,
			"tiles": gin.H{
				"views": sums[models.BuiltinPageView], "views_prev": sumsPrev[models.BuiltinPageView],
				"viewers": viewers, "viewers_prev": viewersPrev,
				"unique_pages": uniquePages,
			},
			"series": series,
			"pages":  pages,
		})
	}
}

// pageViewMatch is the occurrences $match for page views in [start, end) —
// unlike occRangeMatch it does NOT require a user: anonymous views count.
func pageViewMatch(c *gin.Context, start, end time.Time) bson.M {
	ts := bson.M{"$gte": start}
	if !end.IsZero() {
		ts["$lt"] = end
	}
	return handlers.ProjectScope(c).Filter(
		bson.M{"event_key": models.BuiltinPageView, "timestamp": ts})
}

// pageViewerCount counts distinct devices that viewed any page in the range.
func pageViewerCount(c *gin.Context, s *store.Store, start, end time.Time) (int64, error) {
	match := pageViewMatch(c, start, end)
	match["device_id"] = bson.M{"$exists": true, "$ne": ""}
	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(c.Request.Context(), []bson.M{
		{"$match": match},
		{"$group": bson.M{"_id": "$device_id"}},
		{"$count": "v"},
	})
	if err != nil {
		return 0, err
	}
	var rows []struct {
		V int64 `bson:"v"`
	}
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0].V, nil
}

// topPages groups the range's page views per url — top 50 by views, with
// the most recent title and distinct-device viewer counts — plus the
// range's total distinct page count.
func topPages(c *gin.Context, s *store.Store, start time.Time) ([]gin.H, int64, error) {
	match := pageViewMatch(c, start, time.Time{})
	match["properties.url"] = bson.M{"$exists": true, "$ne": ""}
	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(c.Request.Context(), []bson.M{
		{"$match": match},
		{"$sort": bson.M{"timestamp": 1}}, // $last below = most recent title
		{"$group": bson.M{
			"_id": "$properties.url",
			// Count-weighted like the session view counters — the web
			// tag never sends a count, but a backend replaying views may.
			"views":   bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}},
			"title":   bson.M{"$last": "$properties.title"},
			"devices": bson.M{"$addToSet": "$device_id"},
		}},
		{"$project": bson.M{
			"views": 1, "title": 1,
			"viewers": bson.M{"$size": bson.M{"$setDifference": bson.A{"$devices", bson.A{nil}}}},
		}},
		{"$sort": bson.M{"views": -1}},
		{"$limit": 50},
	})
	if err != nil {
		return nil, 0, err
	}
	var rows []struct {
		Id      string `bson:"_id"`
		Views   int64  `bson:"views"`
		Title   any    `bson:"title"`
		Viewers int64  `bson:"viewers"`
	}
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return nil, 0, err
	}
	pages := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		title, _ := r.Title.(string)
		pages = append(pages, gin.H{
			"url": r.Id, "title": title,
			"views": r.Views, "viewers": r.Viewers,
		})
	}

	countCur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(c.Request.Context(), []bson.M{
		{"$match": match},
		{"$group": bson.M{"_id": "$properties.url"}},
		{"$count": "v"},
	})
	if err != nil {
		return nil, 0, err
	}
	var counts []struct {
		V int64 `bson:"v"`
	}
	if err := countCur.All(c.Request.Context(), &counts); err != nil {
		return nil, 0, err
	}
	var unique int64
	if len(counts) > 0 {
		unique = counts[0].V
	}
	return pages, unique, nil
}
