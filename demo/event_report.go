package demo

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/modules/events"
)

// maxReportBreakdowns and breakdownValues mirror the events module's caps:
// six flagged keys per report, top-8 values per card.
const (
	maxReportBreakdowns = 6
	breakdownValues     = 8
	topUsers            = 5
)

// EventReport serves the per-event report from the
// snapshot with the events module's exact rules: totals and measures from
// the daily buckets, unique/active users and the per-user distribution from
// identified occurrences (count-weighted), flagged-property breakdowns and
// top users over the range.
func EventReport() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		key := c.Param("key")
		ev := s.events[key]
		if ev == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)

		series := make([]gin.H, 0, days)
		for _, day := range dayRange(start, days) {
			var v int64
			if b := ev.daily[day]; b != nil {
				v = b.count
			}
			series = append(series, gin.H{"date": day, "v": v})
		}
		cur := s.eventTotals(ev, start, time.Time{})
		prev := s.eventTotals(ev, prevStart, start)
		inRange := s.sliceRange(ev.occ, start, time.Time{})
		inPrev := s.sliceRange(ev.occ, prevStart, start)
		lo, hi := s.rangeBounds(start, time.Time{})
		var allActive int64
		{
			seen := map[string]bool{}
			for i := lo; i < hi; i++ {
				if u := s.occs[i].UserId; u != "" {
					seen[u] = true
				}
			}
			allActive = int64(len(seen))
		}

		// Events-per-user distribution, identified occurrences only.
		perUser := map[string]int64{}
		for _, i := range inRange {
			o := &s.occs[i]
			if o.UserId != "" {
				perUser[o.UserId] += count(o)
			}
		}
		var median, p90 float64
		if len(perUser) > 0 {
			vals := make([]float64, 0, len(perUser))
			for _, v := range perUser {
				vals = append(vals, float64(v))
			}
			sort.Float64s(vals)
			n := len(vals)
			if n%2 == 1 {
				median = vals[n/2]
			} else {
				median = (vals[n/2-1] + vals[n/2]) / 2
			}
			p90 = vals[int(math.Ceil(0.9*float64(n)))-1]
		}
		type userCount struct {
			id string
			v  int64
		}
		top := make([]userCount, 0, len(perUser))
		for id, v := range perUser {
			top = append(top, userCount{id, v})
		}
		sort.Slice(top, func(i, j int) bool {
			if top[i].v != top[j].v {
				return top[i].v > top[j].v
			}
			return top[i].id < top[j].id
		})
		if len(top) > topUsers {
			top = top[:topUsers]
		}
		topRows := make([]gin.H, 0, len(top))
		for _, t := range top {
			u := s.userMeta(t.id)
			topRows = append(topRows, gin.H{
				"user_id": t.id, "name": u.Name, "username": u.Username,
				"picture": pictureURL(c, u.Picture), "events": t.v,
			})
		}

		// Flagged-property breakdowns, alphabetical, capped.
		breakdowns := make([]gin.H, 0)
		for _, p := range ev.collectedProps() {
			if !p.report || len(breakdowns) >= maxReportBreakdowns {
				continue
			}
			breakdowns = append(breakdowns, gin.H{"key": p.key, "values": s.valueBreakdown(inRange, p.key)})
		}

		c.JSON(http.StatusOK, gin.H{
			"event": events.EventJSON(ev.doc()),
			"days":  days,
			"tiles": gin.H{
				"events": cur.count, "events_prev": prev.count,
				"unique_users": s.distinctActors(inRange), "unique_users_prev": s.distinctActors(inPrev),
				"all_active_users": allActive,
				"median":           median, "p90": p90,
				"sum": cur.sum, "duration": cur.duration,
			},
			"series":      series,
			"breakdowns":  breakdowns,
			"top_users":   topRows,
			"top_records": s.topRecords(inRange),
		})
	}
}

// valueBreakdown groups identified occurrences by one property's value,
// count-weighted, top-8 — the "By <property>" card. Occurrences without the
// property are simply not in the buckets.
func (s *snapshot) valueBreakdown(idx []int, prop string) []gin.H {
	type bucket struct {
		value any
		v     int64
	}
	buckets := map[string]*bucket{}
	for _, i := range idx {
		o := &s.occs[i]
		if o.UserId == "" {
			continue
		}
		val, ok := o.Properties[prop]
		if !ok {
			continue
		}
		raw, _ := json.Marshal(val)
		b := buckets[string(raw)]
		if b == nil {
			b = &bucket{value: val}
			buckets[string(raw)] = b
		}
		b.v += count(o)
	}
	rows := make([]*bucket, 0, len(buckets))
	for _, b := range buckets {
		rows = append(rows, b)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].v != rows[j].v {
			return rows[i].v > rows[j].v
		}
		a, _ := json.Marshal(rows[i].value)
		b, _ := json.Marshal(rows[j].value)
		return string(a) < string(b)
	})
	if len(rows) > breakdownValues {
		rows = rows[:breakdownValues]
	}
	out := make([]gin.H, 0, len(rows))
	for _, b := range rows {
		out = append(out, gin.H{"value": b.value, "count": b.v})
	}
	return out
}
