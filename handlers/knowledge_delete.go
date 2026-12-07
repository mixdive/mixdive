package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/store"
)

// KnowledgeDelete removes an entry, or dismisses a proposal. Any member of
// the project.
func KnowledgeDelete(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := Data(c, s).C(store.ColKnowledge).DeleteOne(c.Request.Context(), bson.M{"_id": c.Param("id")})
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
