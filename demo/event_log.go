package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// eventLogLimit mirrors the events module's per-event log depth.
const eventLogLimit = 100

// EventLog serves one event's Log tab: its newest occurrences, 404
// on unregistered keys like the report.
func EventLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		ev := s.events[c.Param("key")]
		if ev == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}
		rows := make([]gin.H, 0, eventLogLimit)
		for i := len(ev.occ) - 1; i >= 0 && len(rows) < eventLogLimit; i-- {
			rows = append(rows, s.logRow(c, &s.occs[ev.occ[i]], false))
		}
		c.JSON(http.StatusOK, gin.H{"log": rows})
	}
}
