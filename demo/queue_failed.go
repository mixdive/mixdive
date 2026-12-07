package demo

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// QueueFailed serves the failed-items table: the case's rejected
// items of the last 24 hours grouped by app and reason, newest first —
// production's grouping over the snapshot's list.
func QueueFailed() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		since := s.now.Add(-24 * time.Hour)
		type group struct {
			appId, reason, sample string
			count                 int64
			lastSeen              time.Time
		}
		groups := map[string]*group{}
		var order []string
		for i := len(s.failed) - 1; i >= 0; i-- {
			it := s.failed[i]
			if it.ReceivedAt.Before(since) {
				continue
			}
			reason := it.Reason
			if j := strings.Index(reason, ":"); j > 0 {
				reason = reason[:j]
			}
			k := it.AppId + "|" + reason
			g := groups[k]
			if g == nil {
				sample := it.Sample
				if len(sample) > 60 {
					sample = sample[:60] + "…"
				}
				g = &group{appId: it.AppId, reason: reason, sample: sample}
				groups[k] = g
				order = append(order, k)
			}
			g.count++
			if it.ReceivedAt.After(g.lastSeen) {
				g.lastSeen = it.ReceivedAt
			}
		}
		rows := make([]gin.H, 0, len(order))
		for _, k := range order {
			g := groups[k]
			rows = append(rows, gin.H{
				"app_name": s.appName(g.appId), "reason": g.reason, "sample": g.sample,
				"count_24h": g.count, "last_seen": g.lastSeen,
			})
		}
		c.JSON(http.StatusOK, gin.H{"failed": rows})
	}
}
