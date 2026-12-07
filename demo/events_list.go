package demo

import (
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/events"
)

// doc renders the event as the worker would have stored it: the case's
// metadata plus the derived seen bounds and platforms.
func (ev *eventState) doc() *models.Event {
	e := ev.def.Event
	e.FirstSeen, e.LastSeen, e.Platforms = ev.firstSeen, ev.lastSeen, ev.platforms
	return &e
}

// filtered returns the events matching the ?kind= filter: hidden,
// favorite (kept even when hidden — a pin is deliberate), or the visible set.
func (s *snapshot) filtered(kind string) []*eventState {
	var out []*eventState
	for _, ev := range s.eventList {
		switch kind {
		case "hidden":
			if ev.def.Hidden {
				out = append(out, ev)
			}
		case "favorite":
			if ev.def.Favorite {
				out = append(out, ev)
			}
		default:
			if !ev.def.Hidden {
				out = append(out, ev)
			}
		}
	}
	return out
}

// EventsList serves the Events screen from the snapshot:
// per-range totals from the daily buckets, unique users from identified
// occurrences, the overview tiles over the filtered set, sorted by count.
func EventsList() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)
		list := s.filtered(c.Query("kind"))

		totals := make(map[string]int64, len(list))
		var total, prevTotal int64
		var cur, prev []int
		for _, ev := range list {
			t := s.eventTotals(ev, start, time.Time{}).count
			totals[ev.def.Key] = t
			total += t
			prevTotal += s.eventTotals(ev, prevStart, start).count
			cur = append(cur, s.sliceRange(ev.occ, start, time.Time{})...)
			prev = append(prev, s.sliceRange(ev.occ, prevStart, start)...)
		}
		sort.SliceStable(list, func(i, j int) bool {
			return totals[list[i].def.Key] > totals[list[j].def.Key]
		})
		rows := make([]gin.H, 0, len(list))
		for _, ev := range list {
			row := events.EventJSON(ev.doc())
			row["events"] = totals[ev.def.Key]
			row["unique_users"] = s.distinctActors(s.sliceRange(ev.occ, start, time.Time{}))
			rows = append(rows, row)
		}
		c.JSON(http.StatusOK, gin.H{
			"events": rows, "days": days,
			"tiles": gin.H{
				"events": total, "events_prev": prevTotal,
				"active_users": s.distinctActors(cur), "active_users_prev": s.distinctActors(prev),
				"tracked": len(list),
			},
		})
	}
}
