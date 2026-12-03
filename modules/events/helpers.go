// Read helpers of the event screens. These read occurrences and the
// properties registry — the events module's own data plus the
// cross-module read of user attribution (occurrence user_id), which is why
// they weight and filter exactly as the counters do.
package events

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// occRangeMatch is the occurrences $match for identified (non-anonymous)
// occurrences of one project in [start, end), optionally filtered to event
// keys. Every occurrence read on an event screen goes through here, which
// is what keeps the project filter in one place.
func occRangeMatch(sc store.Scope, start, end time.Time, keys []string) bson.M {
	ts := bson.M{"$gte": start}
	if !end.IsZero() {
		ts["$lt"] = end
	}
	match := sc.Filter(bson.M{"timestamp": ts, "user_id": bson.M{"$exists": true, "$ne": ""}})
	if keys != nil {
		match["event_key"] = bson.M{"$in": keys}
	}
	return match
}

// uniqueUsersByEvent counts distinct users per event over [start, end)
// from raw occurrences. All UI ranges (7/30/90 days) sit inside the raw
// retention window, so raw data covers them; with a shorter configured
// retention the count is best-effort over what is kept.
func uniqueUsersByEvent(c *gin.Context, s *store.Store, start, end time.Time, keys []string) (map[string]int64, error) {
	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(c.Request.Context(), []bson.M{
		{"$match": occRangeMatch(handlers.ProjectScope(c), start, end, keys)},
		{"$group": bson.M{"_id": bson.M{"e": "$event_key", "u": "$user_id"}}},
		{"$group": bson.M{"_id": "$_id.e", "v": bson.M{"$sum": 1}}},
	})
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
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[r.Id] = r.V
	}
	return out, nil
}

// distinctUserCount counts distinct users across the given events (nil =
// all) over [start, end) from raw occurrences.
func distinctUserCount(c *gin.Context, s *store.Store, start, end time.Time, keys []string) (int64, error) {
	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(c.Request.Context(), []bson.M{
		{"$match": occRangeMatch(handlers.ProjectScope(c), start, end, keys)},
		{"$group": bson.M{"_id": "$user_id"}},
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

// maxReportBreakdowns caps how many flagged keys a report aggregates, so a
// flag-happy admin cannot make a screen arbitrarily slow.
const maxReportBreakdowns = 6

// reportProperties returns the keys flagged for a value breakdown on one
// event, alphabetical, capped at maxReportBreakdowns.
func reportProperties(c *gin.Context, s *store.Store, kind, scopeKey string) ([]string, error) {
	cur, err := handlers.Data(c, s).C(store.ColProperties).Find(c.Request.Context(),
		handlers.ProjectScope(c).Filter(bson.M{"kind": kind, "scope_key": scopeKey, "report": true}),
		options.Find().SetSort(bson.D{{Key: "key", Value: 1}}).SetLimit(maxReportBreakdowns))
	if err != nil {
		return nil, err
	}
	var props []Property
	if err := cur.All(c.Request.Context(), &props); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(props))
	for _, pr := range props {
		keys = append(keys, pr.Key)
	}
	return keys, nil
}

// valueBreakdown groups documents by one field's value and counts them,
// top-8 — the shape every "By <property>" card renders. Documents missing
// the field are left out of the buckets. An occurrence weighs its count
// measure, absent means 1, so the card's bars agree with the
// count-weighted totals.
func valueBreakdown(c *gin.Context, s *store.Store, col string, match bson.M, field string) ([]gin.H, error) {
	cur, err := handlers.Data(c, s).C(col).Aggregate(c.Request.Context(), []bson.M{
		{"$match": match},
		{"$match": bson.M{field: bson.M{"$exists": true}}},
		{"$group": bson.M{"_id": "$" + field, "v": bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}}}},
		{"$sort": bson.M{"v": -1}},
		{"$limit": 8},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Id any   `bson:"_id"`
		V  int64 `bson:"v"`
	}
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return nil, err
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{"value": r.Id, "count": r.V})
	}
	return out, nil
}
