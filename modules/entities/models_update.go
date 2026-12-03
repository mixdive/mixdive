package entities

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type modelUpdateRequest struct {
	DisplayName *string `json:"display_name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// ModelsUpdate lets admins give an auto-registered model meaning:
// display name and description. The key itself is immutable — it is the
// document id — and the built-in user model cannot be edited at all.
func ModelsUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		key := c.Param("key")
		docId := handlers.ProjectScope(c).Id(key)
		if key == models.UserModelKey {
			c.JSON(http.StatusForbidden, gin.H{"error": "the built-in user model cannot be edited"})
			return
		}
		var req modelUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		set := bson.M{}
		if req.DisplayName != nil {
			name := *req.DisplayName
			if name == "" {
				name = key // clearing the name falls back to the key
			}
			set["display_name"] = name
		}
		if req.Description != nil {
			set["description"] = *req.Description
		}
		if len(set) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update"})
			return
		}
		res, err := handlers.Data(c, s).C(store.ColModels).UpdateByID(ctx, docId, bson.M{"$set": set})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.MatchedCount == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "model not found"})
			return
		}
		var m models.EntityModel
		if err := handlers.Data(c, s).C(store.ColModels).FindOne(ctx, bson.M{"_id": docId}).Decode(&m); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		count, err := handlers.Data(c, s).C(store.ColEntities).CountDocuments(ctx,
			handlers.ProjectScope(c).Filter(bson.M{"model_key": key}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"model": ModelJSON(&m, count)})
	}
}
