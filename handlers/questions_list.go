package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// QuestionsList answers the project's newest 20 questions for the Ask
// screen: who asked what, and when.
func QuestionsList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		cur, err := Data(c, s).C(store.ColQuestions).Find(ctx, bson.M{},
			options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(20).
				SetProjection(bson.M{"text": 1, "account_name": 1, "created_at": 1, "status": 1}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var qs []models.Question
		if err := cur.All(ctx, &qs); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"questions": QuestionSummaries(qs)})
	}
}

// QuestionSummaries is the list shape, shared with the demo.
func QuestionSummaries(qs []models.Question) []gin.H {
	out := make([]gin.H, 0, len(qs))
	for _, q := range qs {
		out = append(out, gin.H{"id": q.Id, "question": q.Text, "account_name": q.AccountName,
			"created_at": q.CreatedAt, "status": q.Status})
	}
	return out
}
