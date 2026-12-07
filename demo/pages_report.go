package demo

import (
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// topPagesLimit mirrors the webstats module's page table cap.
const topPagesLimit = 50

// PagesReport serves the Pages screen: the built-in page_view event's
// totals and series from its daily buckets, viewers as distinct devices,
// and the per-url table — anonymous views count, like production.
func PagesReport() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		days := handlers.ClampDays(c)
		start := handlers.RangeStart(days)
		prevStart := start.AddDate(0, 0, -days)
		ev := s.events[models.BuiltinPageView]

		series := make([]gin.H, 0, days)
		var views, viewsPrev int64
		var inRange, inPrev []int
		hasData := false
		if ev != nil {
			hasData = len(ev.daily) > 0
			views = s.eventTotals(ev, start, time.Time{}).count
			viewsPrev = s.eventTotals(ev, prevStart, start).count
			inRange = s.sliceRange(ev.occ, start, time.Time{})
			inPrev = s.sliceRange(ev.occ, prevStart, start)
		}
		for _, day := range dayRange(start, days) {
			var v int64
			if ev != nil {
				if b := ev.daily[day]; b != nil {
					v = b.count
				}
			}
			series = append(series, gin.H{"date": day, "v": v})
		}

		viewers := func(idx []int) int64 {
			seen := map[string]bool{}
			for _, i := range idx {
				if d := s.occs[i].DeviceId; d != "" {
					seen[d] = true
				}
			}
			return int64(len(seen))
		}

		type page struct {
			url, title string
			views      int64
			devices    map[string]bool
		}
		byURL := map[string]*page{}
		for _, i := range inRange {
			o := &s.occs[i]
			url, _ := o.Properties["url"].(string)
			if url == "" {
				continue
			}
			p := byURL[url]
			if p == nil {
				p = &page{url: url, devices: map[string]bool{}}
				byURL[url] = p
			}
			p.views += count(o)
			if t, ok := o.Properties["title"].(string); ok {
				p.title = t // ascending order: the last write is the most recent title
			}
			if o.DeviceId != "" {
				p.devices[o.DeviceId] = true
			}
		}
		pages := make([]*page, 0, len(byURL))
		for _, p := range byURL {
			pages = append(pages, p)
		}
		sort.Slice(pages, func(i, j int) bool {
			if pages[i].views != pages[j].views {
				return pages[i].views > pages[j].views
			}
			return pages[i].url < pages[j].url
		})
		unique := int64(len(pages))
		if len(pages) > topPagesLimit {
			pages = pages[:topPagesLimit]
		}
		rows := make([]gin.H, 0, len(pages))
		for _, p := range pages {
			rows = append(rows, gin.H{
				"url": p.url, "title": p.title,
				"views": p.views, "viewers": int64(len(p.devices)),
			})
		}

		c.JSON(http.StatusOK, gin.H{
			"days":     days,
			"has_data": hasData,
			"tiles": gin.H{
				"views": views, "views_prev": viewsPrev,
				"viewers": viewers(inRange), "viewers_prev": viewers(inPrev),
				"unique_pages": unique,
			},
			"series": series,
			"pages":  rows,
		})
	}
}
