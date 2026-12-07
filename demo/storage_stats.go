package demo

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Approximate on-disk bytes per document, so the Storage panel shows
// plausible sizes for an in-memory dataset that has no collStats to ask.
const (
	occurrenceBytes = 420
	aggregateBytes  = 96
	entityBytes     = 380
	sessionBytes    = 330
	deviceBytes     = 260
)

// StorageStats serves a project's Settings → Storage for the demo: counts
// derived from the snapshot with estimated sizes (there is no collStats to
// ask) and an empty queue, in production's shape.
func StorageStats() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		retention := currentProject(c).Retention()
		cutoff := s.now.AddDate(0, 0, -retention)
		lo, hi := s.rangeBounds(cutoff, time.Time{})
		raw := int64(hi - lo)

		var aggregates int64
		for _, ev := range s.eventList {
			aggregates += int64(len(ev.daily))
			for _, vd := range ev.versions {
				aggregates += int64(len(vd))
			}
		}
		for _, u := range s.users {
			aggregates += int64(len(u.usage))
		}
		for _, e := range s.entities {
			aggregates += int64(len(e.byEvent))
		}
		for _, d := range s.devices {
			aggregates += int64(len(d.days))
		}
		aggregates += int64(len(s.visitorDays))
		for _, byDay := range s.dims {
			for _, vals := range byDay {
				aggregates += int64(len(vals))
			}
		}

		var sessions int64
		for _, ss := range s.sessions {
			if !ss.def.Started.Before(cutoff) {
				sessions++
			}
		}

		c.JSON(http.StatusOK, gin.H{
			"retention_days": retention,
			"raw":            gin.H{"count": raw, "bytes": raw * occurrenceBytes},
			"aggregates":     gin.H{"bytes": aggregates * aggregateBytes},
			"entities":       gin.H{"count": len(s.entities), "bytes": int64(len(s.entities)) * entityBytes},
			"sessions":       gin.H{"count": sessions, "bytes": sessions * sessionBytes},
			"devices":        gin.H{"count": len(s.devices), "bytes": int64(len(s.devices)) * deviceBytes},
			"queue":          gin.H{"waiting": 0, "bytes": 0},
		})
	}
}
