package events

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type eventUpdateRequest struct {
	DisplayName *string `json:"display_name,omitempty"`
	Description *string `json:"description,omitempty"`
	Hidden      *bool   `json:"hidden,omitempty"`
}

// EventsUpdate lets admins give an auto-registered event meaning:
// display name, description and the hidden flag. The key itself is
// immutable — it is the document id.
func EventsUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		key := c.Param("key")
		docId := handlers.ProjectScope(c).Id(key)
		var req eventUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		set := bson.M{}
		if req.DisplayName != nil {
			name := *req.DisplayName
			if name == "" {
				name = key // clearing the name falls back to the key
			}
			set["display_name"] = name
		}
		if req.Description != nil {
			set["description"] = *req.Description
		}
		if req.Hidden != nil {
			set["hidden"] = *req.Hidden
		}
		if len(set) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update"})
			return
		}
		res, err := handlers.Data(c, s).C(store.ColEvents).UpdateByID(ctx, docId, bson.M{"$set": set})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.MatchedCount == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}
		var e models.Event
		if err := handlers.Data(c, s).C(store.ColEvents).FindOne(ctx, bson.M{"_id": docId}).Decode(&e); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"event": EventJSON(&e)})
	}
}
