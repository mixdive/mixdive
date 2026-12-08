package feedback

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// EntryDelete removes a request and its votes — the project's admins, for
// spam and for what should never have been posted. A request the team
// will not do is marked cancelled instead, and stays on the board.
func EntryDelete(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		d := handlers.Data(c, s)
		id := c.Param("id")
		res, err := d.C(colEntries).DeleteOne(ctx, bson.M{"_id": id})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.DeletedCount == 0 {
			handlers.NotFound(c)
			return
		}
		_, _ = d.C(colVotes).DeleteMany(ctx, bson.M{"entry_id": id})
		c.Status(http.StatusNoContent)
	}
}
