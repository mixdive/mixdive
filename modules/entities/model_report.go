package entities

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// entityPageSize is how many entities one page of a model screen holds.
const entityPageSize = 50

// ModelReport backs the per-model screen: entity count, occurrences
// touching the model, the events that touch it, and a paginated, searchable
// entity table.
//
// Entity counters are permanent, so this screen is lifetime-scoped and
// carries no range selector — unlike an event report, whose numbers only make
// sense against a window.
func ModelReport(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		key := c.Param("key")
		var m models.EntityModel
		if err := handlers.Data(c, s).C(store.ColModels).FindOne(ctx, bson.M{"_id": sc.Id(key)}).Decode(&m); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "model not found"})
			return
		}

		filter := sc.Filter(bson.M{"model_key": key})
		if q := c.Query("q"); q != "" {
			filter["entity_id"] = bson.M{"$regex": handlers.EscapeRegex(q), "$options": "i"}
		}
		total, err := handlers.Data(c, s).C(store.ColEntities).CountDocuments(ctx, filter)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		page, _ := strconv.Atoi(c.Query("page"))
		if page < 1 {
			page = 1
		}
		cur, err := handlers.Data(c, s).C(store.ColEntities).Find(ctx, filter,
			options.Find().
				SetSort(bson.D{{Key: "last_seen", Value: -1}}).
				SetSkip(int64((page-1)*entityPageSize)).
				SetLimit(entityPageSize))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var ents []models.Entity
		if err := cur.All(ctx, &ents); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		rows := make([]gin.H, 0, len(ents))
		for i := range ents {
			rows = append(rows, handlers.EntityRowJSON(&ents[i]))
		}

		// The events that touch this model, most-used first — the same
		// per-entity counters the entity screen breaks down, rolled up.
		evCur, err := handlers.Data(c, s).C(store.ColAggEntity).Aggregate(ctx, []bson.M{
			{"$match": sc.Filter(bson.M{"model_key": key})},
			{"$group": bson.M{"_id": "$event_key", "v": bson.M{"$sum": "$count"},
				"entities": bson.M{"$sum": 1}}},
			{"$sort": bson.M{"v": -1}},
		})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var evRows []struct {
			Id       string `bson:"_id"`
			V        int64  `bson:"v"`
			Entities int64  `bson:"entities"`
		}
		if err := evCur.All(ctx, &evRows); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		evKeys := make([]string, 0, len(evRows))
		for _, r := range evRows {
			evKeys = append(evKeys, r.Id)
		}
		names := handlers.EventDisplayNames(c, s, evKeys)
		var occurrences int64
		byEvent := make([]gin.H, 0, len(evRows))
		for _, r := range evRows {
			occurrences += r.V
			byEvent = append(byEvent, gin.H{
				"event_key": r.Id, "name": names[r.Id], "events": r.V, "entities": r.Entities,
			})
		}

		c.JSON(http.StatusOK, gin.H{
			"model": ModelJSON(&m, total),
			"tiles": gin.H{
				"entities": total, "occurrences": occurrences, "events": len(evRows),
			},
			"by_event": byEvent,
			"entities": rows,
			"page":     page, "page_size": entityPageSize,
		})
	}
}
