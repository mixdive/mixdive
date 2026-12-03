package events

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type eventFavoriteRequest struct {
	Favorite *bool `json:"favorite"`
}

// EventsFavorite stars/unstars an event: favorited events get their own
// sidebar entry pointing at the
// report screen. The flag is global and any signed-in account may toggle
// it — it is a navigation pin, not event metadata, so it is deliberately
// not part of the admin-only edit modal endpoint.
func EventsFavorite(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		docId := handlers.ProjectScope(c).Id(c.Param("key"))
		var req eventFavoriteRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.Favorite == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "favorite (bool) is required"})
			return
		}
		res, err := handlers.Data(c, s).C(store.ColEvents).UpdateByID(ctx, docId,
			bson.M{"$set": bson.M{"favorite": *req.Favorite}})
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
