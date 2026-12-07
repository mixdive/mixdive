package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/store"
)

// QuestionDelete removes a saved question and its answer: the person who
// asked it, or an owner or admin. Cards pinned from it stay on the
// dashboard (they keep their own tool and input).
func QuestionDelete(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		filter := bson.M{"_id": c.Param("id")}
		if !CurrentRole(c).Manage() {
			filter["account_id"] = CurrentUser(c).Id
		}
		res, err := Data(c, s).C(store.ColQuestions).DeleteOne(c.Request.Context(), filter)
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
