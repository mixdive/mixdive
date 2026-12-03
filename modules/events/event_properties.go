package events

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// EventProperties lists the property keys collected for one event — every
// key any occurrence of it ever carried, with the settings an admin manages
// in the edit-event modal: the report flag and the link to a data model.
// An unlinked key that reads like a model's id carries that model as
// suggested_model, for the modal to offer. Events are the registry's only
// kind.
func EventProperties(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		cur, err := handlers.Data(c, s).C(store.ColProperties).Find(c.Request.Context(),
			handlers.ProjectScope(c).Filter(bson.M{"kind": PropertyKindEvent, "scope_key": c.Param("key")}),
			options.Find().SetSort(bson.D{{Key: "key", Value: 1}}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var props []Property
		if err := cur.All(c.Request.Context(), &props); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		names := handlers.ModelDisplayNames(c, s, nil)
		modelKeys := make([]string, 0, len(names))
		for k := range names {
			modelKeys = append(modelKeys, k)
		}
		sort.Strings(modelKeys)
		rows := make([]gin.H, 0, len(props))
		for _, pr := range props {
			suggested := ""
			if pr.RefModel == "" {
				suggested = SuggestedModel(pr.Key, modelKeys)
			}
			rows = append(rows, gin.H{
				"key": pr.Key, "report": pr.Report,
				"ref_model": pr.RefModel, "suggested_model": suggested,
				"first_seen": pr.FirstSeen, "last_seen": pr.LastSeen,
			})
		}
		c.JSON(http.StatusOK, gin.H{"properties": rows})
	}
}
