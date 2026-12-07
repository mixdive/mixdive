package demo

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/modules/events"
)

// collectedProps returns an event's collected property keys, alphabetical
// — the registry rows the worker would have upserted (flagged keys that
// never arrived have no row, exactly like production).
func (ev *eventState) collectedProps() []*propState {
	out := make([]*propState, 0, len(ev.props))
	for _, p := range ev.props {
		if !p.firstSeen.IsZero() {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out
}

// EventProperties lists one event's collected property keys with their
// report flags, model links and link suggestions — the edit-event
// modal's list.
func EventProperties() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		ev := s.events[c.Param("key")]
		if ev == nil {
			c.JSON(http.StatusOK, gin.H{"properties": []gin.H{}})
			return
		}
		modelKeys := make([]string, 0, len(s.modelList))
		for _, m := range s.modelList {
			modelKeys = append(modelKeys, m.def.Key)
		}
		sort.Strings(modelKeys)
		props := ev.collectedProps()
		rows := make([]gin.H, 0, len(props))
		for _, p := range props {
			link, suggested := ev.def.PropertyLinks[p.key], ""
			if link == "" {
				suggested = events.SuggestedModel(p.key, modelKeys)
			}
			rows = append(rows, gin.H{
				"key": p.key, "report": p.report,
				"ref_model": link, "suggested_model": suggested,
				"first_seen": p.firstSeen, "last_seen": p.lastSeen,
			})
		}
		c.JSON(http.StatusOK, gin.H{"properties": rows})
	}
}
