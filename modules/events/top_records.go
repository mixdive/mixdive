package events

import (
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// Top-records caps: up to three models per report,
// eight records per card — the breakdown cards' top-8.
const (
	topRecordModels = 3
	topRecordRows   = 8
)

// topRecords answers the event report's "Top <model>" cards: for each
// data model this event's occurrences referenced in [start, now), the most
// referenced records, count-weighted. Every occurrence counts —
// anonymous ones too, unlike the user-derived widgets: a record's relation
// does not depend on knowing who acted. A model none of whose records is
// named by two occurrences is left out: when every occurrence names its own
// record (each order on order_completed) the list would be an arbitrary
// sample, not a ranking — and a count of 3 on one order is still one order.
func topRecords(c *gin.Context, s *store.Store, key string, start time.Time) ([]gin.H, error) {
	ctx := c.Request.Context()
	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": handlers.ProjectScope(c).Filter(bson.M{
			"event_key": key, "timestamp": bson.M{"$gte": start}, "models.0": bson.M{"$exists": true},
		})},
		{"$project": bson.M{"models": 1, "w": bson.M{"$ifNull": bson.A{"$count", 1}}}},
		{"$unwind": "$models"},
		{"$group": bson.M{
			// Ordered (bson.D): a sub-document key compares field by field.
			"_id": bson.D{{Key: "m", Value: "$models.model"}, {Key: "i", Value: "$models.id"}},
			"v":   bson.M{"$sum": "$w"}, "n": bson.M{"$sum": 1},
		}},
		{"$sort": bson.D{{Key: "v", Value: -1}, {Key: "_id.i", Value: 1}}},
		{"$group": bson.M{
			"_id":         "$_id.m",
			"events":      bson.M{"$sum": "$v"},
			"occurrences": bson.M{"$sum": "$n"},
			"records":     bson.M{"$sum": 1},
			"top":         bson.M{"$push": bson.M{"id": "$_id.i", "v": "$v"}},
		}},
		{"$project": bson.M{"events": 1, "occurrences": 1, "records": 1, "top": bson.M{"$slice": bson.A{"$top", topRecordRows}}}},
		{"$sort": bson.D{{Key: "events", Value: -1}, {Key: "_id", Value: 1}}},
	})
	if err != nil {
		return nil, err
	}
	var groups []struct {
		Model       string `bson:"_id"`
		Events      int64  `bson:"events"`
		Occurrences int64  `bson:"occurrences"`
		Records     int64  `bson:"records"`
		Top         []struct {
			Id string `bson:"id"`
			V  int64  `bson:"v"`
		} `bson:"top"`
	}
	if err := cur.All(ctx, &groups); err != nil {
		return nil, err
	}
	kept := groups[:0]
	for _, g := range groups {
		if g.Records < g.Occurrences && len(kept) < topRecordModels {
			kept = append(kept, g)
		}
	}
	keys := make([]string, 0, len(kept))
	var refs []models.ModelRef
	for _, g := range kept {
		keys = append(keys, g.Model)
		for _, r := range g.Top {
			refs = append(refs, models.ModelRef{Model: g.Model, Id: r.Id})
		}
	}
	names := handlers.ModelDisplayNames(c, s, keys)
	meta := handlers.EntityMetas(c, s, refs)
	out := make([]gin.H, 0, len(kept))
	for _, g := range kept {
		rows := make([]gin.H, 0, len(g.Top))
		for _, r := range g.Top {
			rows = append(rows, gin.H{
				"id": r.Id, "label": meta[models.EntityId(g.Model, r.Id)].Label, "events": r.V,
			})
		}
		out = append(out, gin.H{
			"model": g.Model, "name": names[g.Model],
			"records": g.Records, "events": g.Events, "top": rows,
		})
	}
	return out, nil
}
