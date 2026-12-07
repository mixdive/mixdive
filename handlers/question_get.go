package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// QuestionGet answers one stored question with its answer, evidence and
// what it took.
func QuestionGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q models.Question
		err := Data(c, s).C(store.ColQuestions).FindOne(c.Request.Context(), bson.M{"_id": c.Param("id")}).Decode(&q)
		if errors.Is(err, mongo.ErrNoDocuments) {
			NotFound(c)
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, QuestionJSON(&q))
	}
}

// QuestionJSON is the stored-question shape: the done event of an answer,
// the question page and the demo all answer it.
func QuestionJSON(q *models.Question) gin.H {
	results := make([]gin.H, 0, len(q.Results))
	for _, r := range q.Results {
		input := json.RawMessage(r.Input)
		if !json.Valid(input) {
			input = json.RawMessage("{}")
		}
		results = append(results, gin.H{"id": r.Id, "tool": r.Tool, "input": input, "chart": r.Chart, "error": r.Error, "ms": r.Ms})
	}
	return gin.H{
		"id": q.Id, "question": q.Text, "answer": q.Answer, "status": q.Status, "error": q.Error,
		"account_name": q.AccountName, "created_at": q.CreatedAt, "follow_up_of": q.FollowUpOf,
		"results": results, "provider": q.Provider, "model": q.Model,
		"usage":    gin.H{"input_tokens": q.InputTokens, "output_tokens": q.OutputTokens},
		"cost_usd": q.CostUSD, "duration_ms": q.DurationMs, "steps": q.Steps,
	}
}
