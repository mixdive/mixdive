package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/store"
)

// PinsOrder rearranges the dashboard: ids in the order the cards go. Cards
// it leaves out keep their place after the named ones. Any member of the
// project.
func PinsOrder(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Ids []string `json:"ids"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || len(req.Ids) == 0 || len(req.Ids) > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "send the card ids in their new order"})
			return
		}
		models := make([]mongo.WriteModel, 0, len(req.Ids))
		for i, id := range req.Ids {
			models = append(models, mongo.NewUpdateOneModel().
				SetFilter(bson.M{"_id": id}).SetUpdate(bson.M{"$set": bson.M{"position": i - len(req.Ids)}}))
		}
		if _, err := Data(c, s).C(store.ColPins).BulkWrite(c.Request.Context(), models); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.Status(http.StatusNoContent)
	}
}
