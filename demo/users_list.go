package demo

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// usersPageLimit mirrors the users module's list cap.
const usersPageLimit = 100

// UsersList serves the Users screen: search across id, name,
// username and email, newest activity first, count-weighted events over the
// last 30 days for the page.
func UsersList() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		q := strings.ToLower(strings.TrimSpace(c.Query("q")))
		matches := func(u *userState) bool {
			if u.profile.Deleting {
				return false
			}
			if q == "" {
				return true
			}
			p := u.profile
			for _, f := range []string{p.UserId, p.Name, p.Username, p.Email} {
				if strings.Contains(strings.ToLower(f), q) {
					return true
				}
			}
			return false
		}
		list := make([]*userState, 0, usersPageLimit)
		for _, u := range s.users {
			if matches(u) {
				list = append(list, u)
			}
		}
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i].profile, list[j].profile
			if !a.LastSeen.Equal(b.LastSeen) {
				return a.LastSeen.After(b.LastSeen)
			}
			return a.UserId < b.UserId
		})
		if len(list) > usersPageLimit {
			list = list[:usersPageLimit]
		}
		since := s.now.AddDate(0, 0, -30)
		out := make([]gin.H, 0, len(list))
		for _, u := range list {
			var n int64
			for _, i := range s.sliceRange(u.actorOcc, since, time.Time{}) {
				n += count(&s.occs[i])
			}
			out = append(out, gin.H{
				"id": u.profile.UserId, "name": u.profile.Name, "username": u.profile.Username,
				"picture":    pictureURL(c, u.profile.Picture),
				"events_30d": n, "last_seen": u.profile.LastSeen,
			})
		}
		c.JSON(http.StatusOK, gin.H{"users": out})
	}
}
