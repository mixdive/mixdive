package demo

import (
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/webstats"
)

// TechnologyReport serves the Technology screen: device types,
// browsers, operating systems and resolutions in sessions from the
// per-dimension buckets, and platforms and app versions in events from the
// per-app and per-version buckets — session_end left out of both event
// measures, like production.
func TechnologyReport() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)

		dims := map[string][]gin.H{}
		for _, dim := range webstats.TechDims {
			sums := map[string]int64{}
			for day, vals := range s.dims[dim] {
				if !dayInRange(day, start, time.Time{}) {
					continue
				}
				for v, n := range vals {
					sums[v] += n
				}
			}
			dims[dim] = topRows(sums, "sessions", webstats.TechLimit)
		}

		var sessions int64
		for day, vd := range s.visitorDays {
			if dayInRange(day, start, time.Time{}) {
				sessions += vd.sessions
			}
		}

		// Platforms: agg_daily summed per platform — the occurrences in
		// range, count-weighted, are exactly what those buckets hold.
		platforms := map[string]int64{}
		lo, hi := s.rangeBounds(start, time.Time{})
		for i := lo; i < hi; i++ {
			o := &s.occs[i]
			if o.EventKey == models.BuiltinSessionEnd {
				continue
			}
			platforms[string(o.Platform)] += occCount(o)
		}

		versions := map[string]int64{}
		for _, ev := range s.eventList {
			if ev.def.Key == models.BuiltinSessionEnd {
				continue
			}
			for day, vd := range ev.versions {
				if !dayInRange(day, start, time.Time{}) {
					continue
				}
				for v, n := range vd {
					versions[v] += n
				}
			}
		}

		c.JSON(http.StatusOK, gin.H{
			"days":             days,
			"has_data":         s.technologyHasData(),
			"sessions":         sessions,
			"device_types":     dims[webstats.DimDeviceType],
			"browsers":         dims[webstats.DimBrowser],
			"browser_versions": dims[webstats.DimBrowserVersion],
			"os":               dims[webstats.DimOs],
			"os_versions":      dims[webstats.DimOsVersion],
			"resolutions":      dims[webstats.DimResolution],
			"platforms":        topRows(platforms, "events", 0),
			"app_versions":     topRows(versions, "events", webstats.TechLimit),
		})
	}
}

// technologyHasData mirrors production's rule: any session dimension, any
// versioned event, or any event from a web or mobile app, ever.
func (s *snapshot) technologyHasData() bool {
	if len(s.dims) > 0 {
		return true
	}
	for _, ev := range s.eventList {
		if ev.def.Key != models.BuiltinSessionEnd && len(ev.versions) > 0 {
			return true
		}
	}
	for i := range s.occs {
		switch s.occs[i].Platform {
		case models.PlatformWeb, models.PlatformIOS, models.PlatformAndroid:
			return true
		}
	}
	return false
}

// occCount is an occurrence's count measure, absent meaning 1.
func occCount(o *models.Occurrence) int64 {
	if o.Count < 1 {
		return 1
	}
	return o.Count
}

// topRows orders value sums descending, ties by value, as {value, <unit>}
// rows; limit 0 keeps every value.
func topRows(sums map[string]int64, unit string, limit int) []gin.H {
	type row struct {
		value string
		v     int64
	}
	rows := make([]row, 0, len(sums))
	for v, n := range sums {
		if v != "" && n > 0 {
			rows = append(rows, row{v, n})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].v != rows[j].v {
			return rows[i].v > rows[j].v
		}
		return rows[i].value < rows[j].value
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{"value": r.value, unit: r.v})
	}
	return out
}
