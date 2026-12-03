// Shared read helpers of the visitor report screens. Generic range/day
// helpers live in the handlers package (exported there);
// everything visitor-specific lives here.
package webstats

import (
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// aggVisitorsRange loads the agg_visitors rows of [start, end) keyed by day.
// The range is matched on the day field rather than the _id it mirrors,
// because the _id is project-scoped and a scoped id does not sort inside a
// day range.
func aggVisitorsRange(c *gin.Context, s *store.Store, start, end time.Time) (map[string]AggVisitors, error) {
	cur, err := handlers.Data(c, s).C(store.ColAggVisitors).Find(c.Request.Context(),
		handlers.ProjectScope(c).Filter(bson.M{"day": handlers.DayRangeFilter(start, end)}))
	if err != nil {
		return nil, err
	}
	var rows []AggVisitors
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return nil, err
	}
	out := make(map[string]AggVisitors, len(rows))
	for _, r := range rows {
		out[r.Day] = r
	}
	return out, nil
}

// firstVisitorDay is the day of the project's first counted visitor, ""
// when there is none yet. agg_visitors is permanent and holds one row
// per day, so the earliest row is the first day of visitor data.
func firstVisitorDay(c *gin.Context, s *store.Store) (string, error) {
	var row AggVisitors
	err := handlers.Data(c, s).C(store.ColAggVisitors).FindOne(c.Request.Context(),
		handlers.ProjectScope(c).Filter(bson.M{"visitors": bson.M{"$gt": 0}}),
		options.FindOne().SetSort(bson.D{{Key: "day", Value: 1}}).SetProjection(bson.M{"day": 1})).Decode(&row)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	return row.Day, err
}

// distinctDeviceCount counts distinct devices seen in [start, end) from the
// permanent device-day markers — exact, unlike summing daily rows,
// which would double-count a device active on two days.
func distinctDeviceCount(c *gin.Context, s *store.Store, start, end time.Time) (int64, error) {
	cur, err := handlers.Data(c, s).C(store.ColAggDeviceDays).Aggregate(c.Request.Context(), []bson.M{
		{"$match": handlers.ProjectScope(c).Filter(bson.M{"day": handlers.DayRangeFilter(start, end)})},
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

// newDeviceCount counts devices whose very first item fell in [start, end).
func newDeviceCount(c *gin.Context, s *store.Store, start, end time.Time) (int64, error) {
	f := bson.M{"$gte": start}
	if !end.IsZero() {
		f["$lt"] = end
	}
	return handlers.Data(c, s).C(store.ColDevices).CountDocuments(c.Request.Context(),
		handlers.ProjectScope(c).Filter(bson.M{"first_seen": f}))
}
