package demo

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
)

// userActivityLimit mirrors the users module's recent-activity depth.
const userActivityLimit = 50

// UserDetail serves the user detail page: the profile,
// lifetime per-event-per-role usage, the records naming the user or touched
// by their events, and the newest raw occurrences relating the user
// in any role, filterable to one event.
func UserDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		id := c.Param("id")
		u := s.users[id]
		if u == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}

		usage := make([]*usageRow, len(u.usage))
		copy(usage, u.usage)
		sort.SliceStable(usage, func(i, j int) bool { return usage[i].count > usage[j].count })
		usageOut := make([]gin.H, 0, len(usage))
		for _, r := range usage {
			usageOut = append(usageOut, gin.H{
				"event_key": r.eventKey, "name": s.eventName(r.eventKey),
				"role":   r.role,
				"events": r.count, "last_used": r.lastUsed,
			})
		}

		records, recordsTotal := s.userRecords(id, u)

		filter := c.Query("event")
		activity := make([]gin.H, 0, userActivityLimit)
		for i := len(u.occ) - 1; i >= 0 && len(activity) < userActivityLimit; i-- {
			o := &s.occs[u.occ[i]]
			if filter != "" && o.EventKey != filter {
				continue
			}
			props := o.Properties
			if props == nil {
				props = map[string]any{}
			}
			activity = append(activity, gin.H{
				"event_key": o.EventKey, "app_name": s.appName(o.AppId),
				"platform": o.Platform, "properties": props, "timestamp": o.Timestamp,
			})
		}

		p := u.profile
		custom := p.Custom
		if custom == nil {
			custom = map[string]any{}
		}
		c.JSON(http.StatusOK, gin.H{
			"user": gin.H{
				"id": p.UserId, "name": p.Name, "username": p.Username, "email": p.Email,
				"organization": p.Organization, "phone": p.Phone, "picture": pictureURL(c, p.Picture),
				"gender": p.Gender, "birth_year": p.BirthYear,
				"custom": custom, "first_seen": p.FirstSeen, "last_seen": p.LastSeen,
				"deleting": p.Deleting,
			},
			"usage":         usageOut,
			"records":       records,
			"records_total": recordsTotal,
			"activity":      activity,
		})
	}
}
