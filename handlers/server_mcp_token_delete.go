package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/store"
)

// ServerMcpTokenDelete revokes anyone's token in the organization. Its
// owners and admins.
func ServerMcpTokenDelete(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		projects, err := managedProjectIds(c.Request.Context(), s, CurrentUser(c).Id)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		res, err := s.Platform(store.ColAccessTokens).DeleteOne(c.Request.Context(),
			bson.M{"_id": c.Param("id"), "project_id": bson.M{"$in": projects}})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.DeletedCount == 0 {
			NotFound(c)
			return
		}
		c.Status(http.StatusNoContent)
	}
}
