package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type appUpdateRequest struct {
	Name   *string `json:"name,omitempty"`
	Active *bool   `json:"active,omitempty"`
}

// AppsUpdate edits an app. Setting active=false revokes the key —
// ingestion 401s immediately — while historical data remains. The platform
// is immutable: occurrences were stamped with it.
func AppsUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		id := c.Param("id")
		var req appUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		set := bson.M{}
		if req.Name != nil && *req.Name != "" {
			set["name"] = *req.Name
		}
		if req.Active != nil {
			set["active"] = *req.Active
		}
		if len(set) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update"})
			return
		}
		apps := Data(c, s).C(store.ColApps)
		res, err := apps.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": set})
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
		c.JSON(http.StatusOK, gin.H{"app": AppJSON(&a)})
	}
}
