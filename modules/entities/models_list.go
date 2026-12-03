package entities

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// ModelJSON is the model shape shared by the models list, the model report
// header and the update response.
func ModelJSON(m *models.EntityModel, entities int64) gin.H {
	return gin.H{
		"key": m.Key, "name": m.DisplayName, "description": m.Description,
		"builtin":  m.Key == models.UserModelKey,
		"entities": entities, "first_seen": m.FirstSeen, "last_seen": m.LastSeen,
	}
}

// ModelsList backs the Data models settings panel and the sidebar's Data
// models group. Models auto-register on first receipt, so this list is
// never empty by configuration — only by nothing having been sent yet.
// Every model is always listed — models have no hidden flag.
//
// The built-in user model is prepended from the users collection: it is
// listed alongside custom models (same kind of thing, one of them built
// in), links to the Users screen, and cannot be renamed.
func ModelsList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		cur, err := handlers.Data(c, s).C(store.ColModels).Find(ctx, sc.Filter(bson.M{}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var ms []models.EntityModel
		if err := cur.All(ctx, &ms); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		counts, err := entityCounts(c, s)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		sort.Slice(ms, func(i, j int) bool { return counts[ms[i].Key] > counts[ms[j].Key] })

		rows := make([]gin.H, 0, len(ms)+1)
		// The built-in model leads the list; it has no document in the
		// models collection.
		userCount, err := handlers.Data(c, s).C(store.ColUsers).CountDocuments(ctx,
			sc.Filter(bson.M{"deleting": bson.M{"$ne": true}}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		rows = append(rows, gin.H{
			"key": models.UserModelKey, "name": "Users", "description": "Built-in model.",
			"builtin": true, "entities": userCount,
		})
		for i := range ms {
			rows = append(rows, ModelJSON(&ms[i], counts[ms[i].Key]))
		}
		c.JSON(http.StatusOK, gin.H{"models": rows})
	}
}

// entityCounts returns the number of entities per model key.
func entityCounts(c *gin.Context, s *store.Store) (map[string]int64, error) {
	cur, err := handlers.Data(c, s).C(store.ColEntities).Aggregate(c.Request.Context(), []bson.M{
		{"$match": handlers.ProjectScope(c).Match()},
		{"$group": bson.M{"_id": "$model_key", "v": bson.M{"$sum": 1}}},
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
