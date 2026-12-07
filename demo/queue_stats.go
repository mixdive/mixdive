package demo

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/queue"
)

// QueueStats serves the Storage panel's queue tiles for a demo
// whose worker has already processed everything: nothing waiting, the
// totals derived from what the snapshot holds.
func QueueStats() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		lo, hi := s.rangeBounds(s.now.Add(-24*time.Hour), time.Time{})
		var failed24h int64
		for _, f := range s.failed {
			if f.ReceivedAt.After(s.now.Add(-24 * time.Hour)) {
				failed24h++
			}
		}
		// Every profile and record arrived as its own item beside the
		// occurrences (the received log lists them the same way).
		items := s.itemCount()
		c.JSON(http.StatusOK, queue.Stats{
			Waiting:        0,
			OldestAgeSecs:  -1,
			RatePerMin:     0,
			Processed24h:   int64(hi - lo),
			Failed24h:      failed24h,
			ReceivedTotal:  items + int64(len(s.failed)),
			ProcessedTotal: items,
			FailedTotal:    int64(len(s.failed)),
		})
	}
}
