package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/store"
)

type orgUpdateRequest struct {
	Name string `json:"name"`
}

// OrgUpdate renames an organization. Owners and admins.
func OrgUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req orgUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		name, err := platform.CleanName(req.Name)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if _, err := s.Platform(store.ColOrganizations).UpdateByID(c.Request.Context(), CurrentOrgId(c),
			bson.M{"$set": bson.M{"name": name}}); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"organization": gin.H{"id": CurrentOrgId(c), "name": name}})
	}
}
