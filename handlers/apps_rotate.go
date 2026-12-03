package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// AppsRotate replaces an app's API key. The old key stops working
// the moment the new one is stored; the response carries the new key so the
// console can show it straight away (AppsKey reads it back later).
func AppsRotate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		id := c.Param("id")
		newKey := NewAPIKey()
		apps := Data(c, s).C(store.ColApps)
		res, err := apps.UpdateOne(ctx, bson.M{"_id": id},
			bson.M{"$set": bson.M{"api_key": newKey}})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.MatchedCount == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "app not found"})
			return
		}
		var a models.App
		if err := apps.FindOne(ctx, bson.M{"_id": id}).Decode(&a); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		resp := AppJSON(&a)
		resp["api_key"] = newKey
		c.JSON(http.StatusOK, gin.H{"app": resp})
	}
}
