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

// TechLimit caps each distribution on the Technology screen, like the
// other report cards' top-8.
const TechLimit = 8

// TechDims are the session dimensions the Technology screen draws, one card
// each.
var TechDims = []string{DimDeviceType, DimBrowser, DimBrowserVersion, DimOs, DimOsVersion, DimResolution}

// TechnologyReport backs the Technology screen: what visitors and app users
// run. Two measures, each card naming its own:
//
//   - Device types, browsers, operating systems and screen resolutions are
//     the per-dimension session buckets, measured in sessions — the
//     web tag feeds them, and so does any client sending device and
//     session ids.
//   - Platforms and app versions cover every app, mobile apps that send no
//     device id included, measured in events received: platforms from the
//     per-app daily buckets (agg_daily carries each app's platform), app
//     versions from the per-version buckets (agg_version).
//
// All three sources are permanent, so a range reads complete history
// whatever the retention window. The session_end beacon is telemetry and
// counts in neither event measure, as it counts in no session counter.
func TechnologyReport(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)

		hasData, err := technologyHasData(c, s)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		sessions, err := sessionsSum(c, s, start)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		dims, err := dimDistributions(c, s, start)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		platforms, err := eventsBy(c, s, store.ColAggDaily, "platform", start, 0)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		versions, err := eventsBy(c, s, store.ColAggVersion, "version", start, TechLimit)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"days":             days,
			"has_data":         hasData,
			"sessions":         sessions,
			"device_types":     dims[DimDeviceType],
			"browsers":         dims[DimBrowser],
			"browser_versions": dims[DimBrowserVersion],
			"os":               dims[DimOs],
			"os_versions":      dims[DimOsVersion],
			"resolutions":      dims[DimResolution],
			"platforms":        platforms,
			"app_versions":     versions,
		})
	}
}

// technologyHasData tells "nothing this screen draws has ever arrived" (the
// getting-started hero) from "nothing in this range": any session dimension,
// any event carrying an app version, or any event from a web or mobile app.
// Backend apps alone count only through their versions — the Go SDK sends
// one by itself, and the App versions card must stay reachable for them.
func technologyHasData(c *gin.Context, s *store.Store) (bool, error) {
	sc := handlers.ProjectScope(c)
	clientPlatforms := []string{string(models.PlatformWeb), string(models.PlatformIOS), string(models.PlatformAndroid)}
	for _, q := range []struct {
		col    string
		filter bson.M
	}{
		{store.ColAggDims, bson.M{}},
		{store.ColAggVersion, bson.M{"event_key": bson.M{"$ne": models.BuiltinSessionEnd}}},
		{store.ColAggDaily, bson.M{"platform": bson.M{"$in": clientPlatforms}}},
	} {
		n, err := handlers.Data(c, s).C(q.col).CountDocuments(c.Request.Context(), sc.Filter(q.filter),
			options.Count().SetLimit(1))
		if err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// sessionsSum sums the agg_visitors session counts from start to now.
func sessionsSum(c *gin.Context, s *store.Store, start time.Time) (int64, error) {
	rows, err := aggVisitorsRange(c, s, start, time.Time{})
	if err != nil {
		return 0, err
	}
	var total int64
	for _, r := range rows {
		total += r.Sessions
	}
	return total, nil
}

// dimDistributions reads every TechDims dimension's top values from start
// to now in one aggregation, as {value, sessions} rows, sessions descending
// and ties by value. Every dimension answers a list, empty when no session
// carried it.
func dimDistributions(c *gin.Context, s *store.Store, start time.Time) (map[string][]gin.H, error) {
	cur, err := handlers.Data(c, s).C(store.ColAggDims).Aggregate(c.Request.Context(), []bson.M{
		{"$match": handlers.ProjectScope(c).Filter(bson.M{
			"dim": bson.M{"$in": TechDims},
			"day": handlers.DayRangeFilter(start, time.Time{}),
		})},
		{"$group": bson.M{"_id": bson.M{"dim": "$dim", "value": "$value"}, "v": bson.M{"$sum": "$sessions"}}},
		{"$sort": bson.D{{Key: "v", Value: -1}, {Key: "_id.value", Value: 1}}},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Id struct {
			Dim   string `bson:"dim"`
			Value string `bson:"value"`
		} `bson:"_id"`
		V int64 `bson:"v"`
	}
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return nil, err
	}
	out := make(map[string][]gin.H, len(TechDims))
	for _, d := range TechDims {
		out[d] = []gin.H{}
	}
	for _, r := range rows {
		if r.V > 0 && len(out[r.Id.Dim]) < TechLimit {
			out[r.Id.Dim] = append(out[r.Id.Dim], gin.H{"value": r.Id.Value, "sessions": r.V})
		}
	}
	return out, nil
}

// eventsBy sums an event-bucket collection's count per value of one field
// from start to now, as {value, events} rows, events descending and ties by
// value; limit 0 keeps every value. Rows without the field are left out.
func eventsBy(c *gin.Context, s *store.Store, col, field string, start time.Time, limit int) ([]gin.H, error) {
	pipeline := []bson.M{
		{"$match": handlers.ProjectScope(c).Filter(bson.M{
			"day":       handlers.DayRangeFilter(start, time.Time{}),
			"event_key": bson.M{"$ne": models.BuiltinSessionEnd},
			field:       bson.M{"$exists": true, "$ne": ""},
		})},
		{"$group": bson.M{"_id": "$" + field, "v": bson.M{"$sum": "$count"}}},
		{"$match": bson.M{"v": bson.M{"$gt": 0}}},
		{"$sort": bson.D{{Key: "v", Value: -1}, {Key: "_id", Value: 1}}},
	}
	if limit > 0 {
		pipeline = append(pipeline, bson.M{"$limit": limit})
	}
	cur, err := handlers.Data(c, s).C(col).Aggregate(c.Request.Context(), pipeline)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Id string `bson:"_id"`
		V  int64  `bson:"v"`
	}
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return nil, err
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{"value": r.Id, "events": r.V})
	}
	return out, nil
}
