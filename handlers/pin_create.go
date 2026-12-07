package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

type pinRequest struct {
	QuestionId string `json:"question_id"`
	ResultId   string `json:"result_id"`
	Title      string `json:"title"`
}

// PinCreate pins an evidence card of an answer to the project's dashboard:
// the tool and the input that drew it, so it recalculates on every view.
// Any member of the project.
func PinCreate(s *store.Store, reg *module.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req pinRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.QuestionId == "" || req.ResultId == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "name the answer and the card to pin"})
			return
		}
		ctx := c.Request.Context()
		d := Data(c, s)
		var q models.Question
		err := d.C(store.ColQuestions).FindOne(ctx, bson.M{"_id": req.QuestionId}).Decode(&q)
		if errors.Is(err, mongo.ErrNoDocuments) {
			NotFound(c)
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var res *models.QuestionResult
		for i := range q.Results {
			if q.Results[i].Id == req.ResultId {
				res = &q.Results[i]
			}
		}
		if res == nil || res.Chart == nil || res.Error != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "that answer has no such card"})
			return
		}
		if !Pinnable(reg, res.Tool) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "this card cannot be pinned"})
			return
		}
		n, err := d.C(store.ColPins).CountDocuments(ctx, bson.M{})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if n >= models.MaxPins {
			c.JSON(http.StatusConflict, gin.H{"error": "the dashboard holds 24 cards; remove one first"})
			return
		}
		title := strings.TrimSpace(req.Title)
		if title == "" {
			title = res.Chart.Title
		}
		if utf8.RuneCountInString(title) > 140 {
			title = string([]rune(title)[:140])
		}
		var last models.Pin
		pos := 0
		if err := d.C(store.ColPins).FindOne(ctx, bson.M{}, options.FindOne().
			SetSort(bson.D{{Key: "position", Value: -1}})).Decode(&last); err == nil {
			pos = last.Position + 1
		}
		acct := CurrentUser(c)
		p := models.Pin{
			Id: models.NewId(), Title: title, Tool: res.Tool, Input: res.Input, QuestionId: q.Id,
			AccountId: acct.Id, AccountName: acct.Name, Position: pos, CreatedAt: time.Now().UTC(),
		}
		if _, err := d.C(store.ColPins).InsertOne(ctx, p); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"id": p.Id, "title": p.Title})
	}
}

// Pinnable reports whether a tool's card may go on a dashboard: any read
// tool that exists. propose_entry writes, so it never re-runs on a view.
func Pinnable(reg *module.Registry, tool string) bool {
	if tool == "propose_entry" {
		return false
	}
	for _, t := range append(coreTools(), reg.Tools()...) {
		if t.Name == tool {
			return true
		}
	}
	return false
}
