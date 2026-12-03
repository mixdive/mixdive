package users

import (
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// relKey is the (model, id, role) group key of one related-record row. A
// bson.D, never a bson.M: $group compares sub-documents field by field in
// order, and a Go map encodes its keys in random order, so rows from the
// two union branches would only merge by luck.
func relKey(model, id string, role any) bson.D {
	return bson.D{{Key: "m", Value: model}, {Key: "i", Value: id}, {Key: "r", Value: role}}
}

// userRecordsLimit is how many related records the user page lists; the
// tab label carries the full count.
const userRecordsLimit = 100

// userRelatedRecords answers the user page's Related records: per record
// and role, the records that name this user on
// their own data (users on a model record, such as an order's buyer)
// and the records this user's events touched, in whatever role the event
// related them (the posts they liked as actor, the posts whose likes they
// received as owner). Events is the user's own count-weighted events on
// that record in that role, within the raw retention window; named says
// the record itself names them. Ranked by events, then named rows.
func userRelatedRecords(c *gin.Context, s *store.Store, userId string) (rows []gin.H, total int64, err error) {
	ctx := c.Request.Context()
	sc := handlers.ProjectScope(c)
	role := bson.M{"$ifNull": bson.A{"$users.role", models.RoleActor}}
	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": sc.Filter(bson.M{"users.id": userId, "models.0": bson.M{"$exists": true}})},
		{"$project": bson.M{"users": 1, "models": 1, "w": bson.M{"$ifNull": bson.A{"$count", 1}}}},
		{"$unwind": "$users"},
		{"$match": bson.M{"users.id": userId}},
		{"$unwind": "$models"},
		{"$group": bson.M{
			"_id":    relKey("$models.model", "$models.id", role),
			"events": bson.M{"$sum": "$w"},
		}},
		{"$unionWith": bson.M{"coll": store.ColEntities, "pipeline": bson.A{
			bson.M{"$match": sc.Filter(bson.M{"users.id": userId})},
			bson.M{"$unwind": "$users"},
			bson.M{"$match": bson.M{"users.id": userId}},
			bson.M{"$project": bson.M{
				"_id":   relKey("$model_key", "$entity_id", role),
				"named": bson.M{"$literal": 1},
			}},
		}}},
		{"$group": bson.M{
			"_id":    "$_id",
			"events": bson.M{"$sum": "$events"},
			"named":  bson.M{"$max": bson.M{"$ifNull": bson.A{"$named", 0}}},
		}},
		{"$facet": bson.M{
			"total": bson.A{bson.M{"$count": "n"}},
			"top": bson.A{
				bson.M{"$sort": bson.D{
					{Key: "events", Value: -1}, {Key: "named", Value: -1},
					{Key: "_id.m", Value: 1}, {Key: "_id.i", Value: 1}, {Key: "_id.r", Value: 1},
				}},
				bson.M{"$limit": userRecordsLimit},
			},
		}},
	})
	if err != nil {
		return nil, 0, err
	}
	var out []struct {
		Total []struct {
			N int64 `bson:"n"`
		} `bson:"total"`
		Top []struct {
			Id struct {
				Model string `bson:"m"`
				Id    string `bson:"i"`
				Role  string `bson:"r"`
			} `bson:"_id"`
			Events int64 `bson:"events"`
			Named  int   `bson:"named"`
		} `bson:"top"`
	}
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, err
	}
	if len(out) == 0 {
		return []gin.H{}, 0, nil
	}
	if len(out[0].Total) > 0 {
		total = out[0].Total[0].N
	}
	top := out[0].Top
	refs := make([]models.ModelRef, 0, len(top))
	keys := make([]string, 0, len(top))
	seenModel := map[string]bool{}
	for _, r := range top {
		refs = append(refs, models.ModelRef{Model: r.Id.Model, Id: r.Id.Id})
		if !seenModel[r.Id.Model] {
			seenModel[r.Id.Model] = true
			keys = append(keys, r.Id.Model)
		}
	}
	meta := handlers.EntityMetas(c, s, refs)
	names := handlers.ModelDisplayNames(c, s, keys)
	rows = make([]gin.H, 0, len(top))
	for _, r := range top {
		m := meta[models.EntityId(r.Id.Model, r.Id.Id)]
		rows = append(rows, gin.H{
			"model": r.Id.Model, "model_name": names[r.Id.Model], "id": r.Id.Id, "label": m.Label,
			"role": models.ActorRole(r.Id.Role), "events": r.Events, "named": r.Named > 0,
			"last_seen": m.LastSeen,
		})
	}
	return rows, total, nil
}
