package demo

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
)

// VisitorsReport serves the Visitors screen: total / new / returning
// over the range with a per-day series — returning always derived.
func VisitorsReport() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)

		total := s.distinctDeviceCount(start, time.Time{})
		totalPrev := s.distinctDeviceCount(prevStart, start)
		newCur := s.newDeviceCount(start, time.Time{})
		newPrev := s.newDeviceCount(prevStart, start)

		series := make([]gin.H, 0, days)
		for _, day := range dayRange(start, days) {
			var row visitorsDay
			if vd := s.visitorDays[day]; vd != nil {
				row = *vd
			}
			returning := row.visitors - row.newVisitors
			if returning < 0 {
				returning = 0
			}
			series = append(series, gin.H{
				"date": day, "total": row.visitors,
				"new": row.newVisitors, "returning": returning,
			})
		}
		c.JSON(http.StatusOK, gin.H{
			"days": days,
			"tiles": gin.H{
				"total": total, "total_prev": totalPrev,
				"new": newCur, "new_prev": newPrev,
				"returning": max64(total-newCur, 0), "returning_prev": max64(totalPrev-newPrev, 0),
			},
			"series":    series,
			"first_day": s.firstVisitorDay(),
		})
	}
}

func max64(v, floor int64) int64 {
	if v < floor {
		return floor
	}
	return v
}
