package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// TimelineDelete removes an entry. An imported or detected one is kept as
// dismissed instead, so the next GitHub read or the next event of that
// version does not bring it back. Any member of the project.
func TimelineDelete(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		col := Data(c, s).C(store.ColTimeline)
		res, err := col.UpdateOne(ctx,
			bson.M{"_id": c.Param("id"), "source": bson.M{"$in": bson.A{models.SourceGitHub, models.SourceDetected, models.SourceAPI}}},
			bson.M{"$set": bson.M{"status": models.EntryDismissed}})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.MatchedCount == 0 {
			del, err := col.DeleteOne(ctx, bson.M{"_id": c.Param("id")})
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			if del.DeletedCount == 0 {
				NotFound(c)
				return
			}
		}
		c.Status(http.StatusNoContent)
	}
}
