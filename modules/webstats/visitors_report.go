package webstats

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// VisitorsReport backs the Visitors screen:
// total / new / returning visitors over the range, with a per-day series.
// Everything reads the permanent visitor accounting — range totals
// count distinct devices from the device-day markers, range "new" counts
// device documents by first_seen, and returning is always derived
// (total − new), never stored.
func VisitorsReport(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)

		total, err := distinctDeviceCount(c, s, start, time.Time{})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		totalPrev, err := distinctDeviceCount(c, s, prevStart, start)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		newCur, err := newDeviceCount(c, s, start, time.Time{})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		newPrev, err := newDeviceCount(c, s, prevStart, start)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		byDay, err := aggVisitorsRange(c, s, start, time.Time{})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		firstDay, err := firstVisitorDay(c, s)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		series := make([]gin.H, 0, days)
		for i := 0; i < days; i++ {
			d := handlers.DayKey(start.AddDate(0, 0, i))
			row := byDay[d]
			returning := row.Visitors - row.NewVisitors
			if returning < 0 {
				returning = 0
			}
			series = append(series, gin.H{
				"date": d, "total": row.Visitors,
				"new": row.NewVisitors, "returning": returning,
			})
		}

		returning := max64(total-newCur, 0)
		returningPrev := max64(totalPrev-newPrev, 0)
		c.JSON(http.StatusOK, gin.H{
			"days": days,
			"tiles": gin.H{
				"total": total, "total_prev": totalPrev,
				"new": newCur, "new_prev": newPrev,
				"returning": returning, "returning_prev": returningPrev,
			},
			"series": series,
			// The first day any visitor was counted ("" before the first):
			// the By day table starts there instead of listing zero days
			// from before the installation existed.
			"first_day": firstDay,
		})
	}
}

// max64 clamps derived counts at zero — a device first seen inside the
// range but only marked active in the next one can skew the subtraction.
func max64(v, floor int64) int64 {
	if v < floor {
		return floor
	}
	return v
}
