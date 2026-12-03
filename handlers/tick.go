package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
)

// TickFunc runs one minute tick and reports whether it ran. It is
// worker.Worker's Tick, passed in by server.New: handlers cannot import the
// worker, whose tests import the modules, which import handlers.
type TickFunc func(ctx context.Context) (ran bool, err error)

// Tick is POST /api/tick, which the installation's scheduler calls once a
// minute: a Cloud Scheduler job, the clock service in compose.yaml, a cron
// line. The work runs inside this request — housekeeping, deletions, then
// everything the ingest requests stored — so the server needs no clock of
// its own and no CPU between requests.
//
// It is public on purpose and needs no secret: one tick runs at a time and
// a call less than a minute after the last does nothing, so calling it more
// often than the scheduler changes nothing. The answer says only whether
// this call ran a tick — what it did belongs to the server's log, not to
// whoever called.
func Tick(tick TickFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		ran, err := tick(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ran": ran})
	}
}
