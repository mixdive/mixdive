package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/queue"
)

// QueueStats backs the queue tiles and pipeline row on Settings → Storage.
// The page polls it, so it must stay cheap.
func QueueStats(q *queue.Queue) gin.HandlerFunc {
	return func(c *gin.Context) {
		st, err := q.GetStats(c.Request.Context(), ProjectScope(c))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, st)
	}
}
