package entities

import (
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// relatedRecordsLimit is how many related records the record screen lists.
// The tile beside it counts all of them.
const relatedRecordsLimit = 50

// recKey is the (model, id) group key of one related record. A bson.D,
// never a bson.M: $group compares sub-documents field by field in order,
// and a Go map encodes its keys in random order, so the shared-events and
// link branches would only merge by luck.
func recKey(model, id string) bson.D {
	return bson.D{{Key: "m", Value: model}, {Key: "i", Value: id}}
}

// relatedRow is one related record as the aggregation leaves it.
type relatedRow struct {
	Id struct {
		Model string `bson:"m"`
		Id    string `bson:"i"`
	} `bson:"_id"`
	Events int64 `bson:"events"`
	To     int   `bson:"to"`
	From   int   `bson:"from"`
}

// relatedRecords answers the record screen's Related records: every record
// related to e by one of three paths, counted and ranked in one
// aggregation —
//
//   - links to: e's own links, from its model records;
//   - linked from: records whose links name e, through the
//     refs index;
//   - shared events: records referenced by the same occurrences as e,
//     weighted by each occurrence's count and bounded by the raw
//     retention window, exactly like the related users beside it.
//
// It returns the top relatedRecordsLimit rows — links out first (what the
// record belongs to), then by shared events, then links in — the total
// number of related records, and that total per model.
func relatedRecords(c *gin.Context, s *store.Store, e *models.Entity) (rows []gin.H, total int64, byModel []gin.H, err error) {
	ctx := c.Request.Context()
	sc := handlers.ProjectScope(c)
	self := bson.M{"model": e.ModelKey, "id": e.EntityId}

	pipeline := []bson.M{
		{"$match": sc.Filter(bson.M{"models": bson.M{"$elemMatch": self}})},
		{"$project": bson.M{"models": 1, "w": bson.M{"$ifNull": bson.A{"$count", 1}}}},
		{"$unwind": "$models"},
		{"$match": bson.M{"$nor": bson.A{bson.M{"models.model": e.ModelKey, "models.id": e.EntityId}}}},
		{"$group": bson.M{
			"_id":    recKey("$models.model", "$models.id"),
			"events": bson.M{"$sum": "$w"},
		}},
		{"$unionWith": bson.M{"coll": store.ColEntities, "pipeline": bson.A{
			bson.M{"$match": sc.Filter(bson.M{"refs": bson.M{"$elemMatch": self}})},
			bson.M{"$project": bson.M{"_id": recKey("$model_key", "$entity_id"), "from": bson.M{"$literal": 1}}},
		}}},
	}
	if len(e.Refs) > 0 {
		ids := make([]string, 0, len(e.Refs))
		for _, r := range e.Refs {
			ids = append(ids, sc.Id(models.EntityId(r.Model, r.Id)))
		}
		pipeline = append(pipeline, bson.M{"$unionWith": bson.M{"coll": store.ColEntities, "pipeline": bson.A{
			bson.M{"$match": bson.M{"_id": bson.M{"$in": ids}}},
			bson.M{"$project": bson.M{"_id": recKey("$model_key", "$entity_id"), "to": bson.M{"$literal": 1}}},
		}}})
	}
	pipeline = append(pipeline,
		bson.M{"$group": bson.M{
			"_id":    "$_id",
			"events": bson.M{"$sum": "$events"},
			"to":     bson.M{"$max": bson.M{"$ifNull": bson.A{"$to", 0}}},
			"from":   bson.M{"$max": bson.M{"$ifNull": bson.A{"$from", 0}}},
		}},
		bson.M{"$facet": bson.M{
			"total":  bson.A{bson.M{"$count": "n"}},
			"models": bson.A{bson.M{"$group": bson.M{"_id": "$_id.m", "n": bson.M{"$sum": 1}}}, bson.M{"$sort": bson.D{{Key: "n", Value: -1}, {Key: "_id", Value: 1}}}},
			"top": bson.A{
				bson.M{"$sort": bson.D{
					{Key: "to", Value: -1}, {Key: "events", Value: -1}, {Key: "from", Value: -1},
					{Key: "_id.m", Value: 1}, {Key: "_id.i", Value: 1},
				}},
				bson.M{"$limit": relatedRecordsLimit},
			},
		}},
	)
	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(ctx, pipeline)
	if err != nil {
		return nil, 0, nil, err
	}
	var out []struct {
		Total []struct {
			N int64 `bson:"n"`
		} `bson:"total"`
		Models []struct {
			Model string `bson:"_id"`
			N     int64  `bson:"n"`
		} `bson:"models"`
		Top []relatedRow `bson:"top"`
	}
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, nil, err
	}
	if len(out) == 0 {
		return []gin.H{}, 0, []gin.H{}, nil
	}
	res := out[0]
	if len(res.Total) > 0 {
		total = res.Total[0].N
	}

	modelKeys := make([]string, 0, len(res.Models))
	for _, m := range res.Models {
		modelKeys = append(modelKeys, m.Model)
	}
	names := handlers.ModelDisplayNames(c, s, modelKeys)
	byModel = make([]gin.H, 0, len(res.Models))
	for _, m := range res.Models {
		byModel = append(byModel, gin.H{"model": m.Model, "name": names[m.Model], "records": m.N})
	}

	refs := make([]models.ModelRef, 0, len(res.Top))
	for _, r := range res.Top {
		refs = append(refs, models.ModelRef{Model: r.Id.Model, Id: r.Id.Id})
	}
	meta := handlers.EntityMetas(c, s, refs)
	rows = make([]gin.H, 0, len(res.Top))
	for _, r := range res.Top {
		m := meta[models.EntityId(r.Id.Model, r.Id.Id)]
		rows = append(rows, gin.H{
			"model": r.Id.Model, "model_name": names[r.Id.Model], "id": r.Id.Id, "label": m.Label,
			"links_to": r.To > 0, "linked_from": r.From > 0, "events": r.Events,
			"last_seen": m.LastSeen,
		})
	}
	return rows, total, byModel, nil
}
