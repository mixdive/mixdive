package demo

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/modules/entities"
)

// entityPageSize mirrors the entities module's page size.
const entityPageSize = 50

// ModelReport serves the per-model screen: lifetime tiles, the events
// touching the model rolled up from the per-entity counters, and the
// searchable, paginated records table newest-activity first.
func ModelReport() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		key := c.Param("key")
		m := s.modelsMap[key]
		if m == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "model not found"})
			return
		}
		q := strings.ToLower(c.Query("q"))
		list := make([]*entityState, 0, len(m.entities))
		for _, e := range m.entities {
			if q == "" || strings.Contains(strings.ToLower(e.ent.EntityId), q) {
				list = append(list, e)
			}
		}
		sort.Slice(list, func(i, j int) bool {
			if !list[i].ent.LastSeen.Equal(list[j].ent.LastSeen) {
				return list[i].ent.LastSeen.After(list[j].ent.LastSeen)
			}
			return list[i].ent.EntityId < list[j].ent.EntityId
		})
		total := int64(len(list))
		page, _ := strconv.Atoi(c.Query("page"))
		if page < 1 {
			page = 1
		}
		from := (page - 1) * entityPageSize
		if from > len(list) {
			from = len(list)
		}
		to := from + entityPageSize
		if to > len(list) {
			to = len(list)
		}
		rows := make([]gin.H, 0, to-from)
		for _, e := range list[from:to] {
			rows = append(rows, handlers.EntityRowJSON(&e.ent))
		}

		type evRow struct {
			key      string
			v        int64
			entities int64
		}
		agg := map[string]*evRow{}
		for _, e := range m.entities {
			for k, cnt := range e.byEvent {
				r := agg[k]
				if r == nil {
					r = &evRow{key: k}
					agg[k] = r
				}
				r.v += cnt.count
				r.entities++
			}
		}
		evRows := make([]*evRow, 0, len(agg))
		for _, r := range agg {
			evRows = append(evRows, r)
		}
		sort.Slice(evRows, func(i, j int) bool {
			if evRows[i].v != evRows[j].v {
				return evRows[i].v > evRows[j].v
			}
			return evRows[i].key < evRows[j].key
		})
		var occurrences int64
		byEvent := make([]gin.H, 0, len(evRows))
		for _, r := range evRows {
			occurrences += r.v
			byEvent = append(byEvent, gin.H{
				"event_key": r.key, "name": s.eventName(r.key), "events": r.v, "entities": r.entities,
			})
		}

		def := m.def
		c.JSON(http.StatusOK, gin.H{
			"model": entities.ModelJSON(&def, total),
			"tiles": gin.H{
				"entities": total, "occurrences": occurrences, "events": len(evRows),
			},
			"by_event": byEvent,
			"entities": rows,
			"page":     page, "page_size": entityPageSize,
		})
	}
}
