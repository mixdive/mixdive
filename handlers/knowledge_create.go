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

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// knowledgeFields are what a member writes on an entry; pointers so PATCH
// changes only what it names.
type knowledgeFields struct {
	Kind       *string `json:"kind"`
	Title      *string `json:"title"`
	Body       *string `json:"body"`
	ValidUntil *string `json:"valid_until"`
}

type knowledgeCreate struct {
	knowledgeFields
	// Propose saves it waiting for another member's confirmation — what
	// "Save as finding" on an answer does. Typed on the Knowledge screen,
	// an entry is memory at once.
	Propose bool `json:"propose"`
	// QuestionId is the answer a finding comes from.
	QuestionId string `json:"question_id"`
}

// KnowledgeCreate adds an entry. Any member of the project.
func KnowledgeCreate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req knowledgeCreate
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
			return
		}
		ctx := c.Request.Context()
		now := time.Now().UTC()
		acct := CurrentUser(c)
		e := models.KnowledgeEntry{
			Id: models.NewId(), Kind: models.KnowledgeFact, Status: models.EntryConfirmed, Source: models.SourceManual,
			AuthorId: acct.Id, AuthorName: acct.Name, CreatedAt: now, UpdatedAt: now,
		}
		if msg := applyKnowledgeFields(&e, &req.knowledgeFields); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		if e.Title == "" || e.Body == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "write a title and what it says"})
			return
		}
		if req.QuestionId != "" {
			err := Data(c, s).C(store.ColQuestions).FindOne(ctx, bson.M{"_id": req.QuestionId}).Err()
			if errors.Is(err, mongo.ErrNoDocuments) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "that answer does not exist"})
				return
			}
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			e.QuestionId, e.Source = req.QuestionId, models.SourceAsk
		}
		if req.Propose {
			e.Status = models.EntryProposed
		} else {
			e.ConfirmedById, e.ConfirmedByName, e.ConfirmedAt = acct.Id, acct.Name, &now
		}
		if _, err := Data(c, s).C(store.ColKnowledge).InsertOne(ctx, e); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusCreated, KnowledgeEntryJSON(&e, now))
	}
}

func applyKnowledgeFields(e *models.KnowledgeEntry, f *knowledgeFields) string {
	if f.Kind != nil {
		k := strings.TrimSpace(*f.Kind)
		ok := false
		for _, v := range models.KnowledgeKinds {
			ok = ok || v == k
		}
		if !ok {
			return "kind is one of " + strings.Join(models.KnowledgeKinds, ", ")
		}
		e.Kind = k
	}
	if f.Title != nil {
		e.Title = strings.TrimSpace(*f.Title)
		if e.Title == "" || utf8.RuneCountInString(e.Title) > tools.MaxEntryTitle {
			return "the title is 1 to 140 characters"
		}
	}
	if f.Body != nil {
		e.Body = strings.TrimSpace(*f.Body)
		if e.Body == "" || utf8.RuneCountInString(e.Body) > tools.MaxEntryText {
			return "what it says is 1 to 2,000 characters"
		}
	}
	if f.ValidUntil != nil {
		v := strings.TrimSpace(*f.ValidUntil)
		if v == "" {
			e.ValidUntil = nil
		} else {
			d, err := time.Parse("2006-01-02", v)
			if err != nil {
				return "the end day is YYYY-MM-DD"
			}
			e.ValidUntil = &d
		}
	}
	return ""
}
