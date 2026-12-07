package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type knowledgeUpdate struct {
	knowledgeFields
	// Confirm makes a proposal memory, in the name of whoever confirms.
	Confirm bool `json:"confirm"`
}

// KnowledgeUpdate edits an entry or confirms a proposal. Any member of the
// project: the AI only proposes, people confirm.
func KnowledgeUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req knowledgeUpdate
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
			return
		}
		ctx := c.Request.Context()
		col := Data(c, s).C(store.ColKnowledge)
		var e models.KnowledgeEntry
		err := col.FindOne(ctx, bson.M{"_id": c.Param("id")}).Decode(&e)
		if errors.Is(err, mongo.ErrNoDocuments) {
			NotFound(c)
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if msg := applyKnowledgeFields(&e, &req.knowledgeFields); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		now := time.Now().UTC()
		if req.Confirm && e.Status == models.EntryProposed {
			acct := CurrentUser(c)
			e.Status = models.EntryConfirmed
			e.ConfirmedById, e.ConfirmedByName, e.ConfirmedAt = acct.Id, acct.Name, &now
		}
		e.UpdatedAt = now
		if _, err := col.ReplaceOne(ctx, bson.M{"_id": e.Id}, e); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, KnowledgeEntryJSON(&e, now))
	}
}
