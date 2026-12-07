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

type timelineUpdate struct {
	timelineFields
	// Status confirms a proposal or a detected version ("confirmed") or
	// turns it down ("dismissed").
	Status *string `json:"status"`
}

// TimelineUpdate edits an entry, confirms what the AI proposed or a
// detected version once it says what changed, or dismisses it. Any member
// of the project.
func TimelineUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req timelineUpdate
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
			return
		}
		ctx := c.Request.Context()
		d := Data(c, s)
		var e models.TimelineEntry
		err := d.C(store.ColTimeline).FindOne(ctx, bson.M{"_id": c.Param("id")}).Decode(&e)
		if errors.Is(err, mongo.ErrNoDocuments) {
			NotFound(c)
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if msg := applyTimelineFields(ctx, d, &e, &req.timelineFields); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		if req.Status != nil {
			switch *req.Status {
			case models.EntryConfirmed, models.EntryDismissed:
				e.Status = *req.Status
			default:
				c.JSON(http.StatusBadRequest, gin.H{"error": `status is "confirmed" or "dismissed"`})
				return
			}
		}
		// Describing a detected version is what confirms it.
		if e.Status == models.EntryNeedsDescription && req.Changed != nil && e.Changed != "" {
			e.Status = models.EntryConfirmed
		}
		e.UpdatedAt = time.Now().UTC()
		if _, err := d.C(store.ColTimeline).ReplaceOne(ctx, bson.M{"_id": e.Id}, e); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, TimelineEntryJSON(&e))
	}
}
