package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/store"
)

// McpTokenDelete revokes one of the signed-in account's own tokens in this
// project: the next call with it is refused.
func McpTokenDelete(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := s.Platform(store.ColAccessTokens).DeleteOne(c.Request.Context(),
			bson.M{"_id": c.Param("id"), "account_id": CurrentUser(c).Id, "project_id": CurrentProject(c).Id})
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
