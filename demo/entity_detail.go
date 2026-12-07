package demo

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// entityActivityLimit mirrors the entities module's activity depth.
const entityActivityLimit = 50

// EntityDetail serves the per-entity screen: merged data, per-event
// counters, related users per role (owners from the record seeded at zero,
// the crowd counted from every referencing occurrence), related records
// and the newest occurrences.
func EntityDetail() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		modelKey, entityId := c.Param("key"), c.Param("id")
		e := s.entities[models.EntityId(modelKey, entityId)]
		if e == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "entity not found"})
			return
		}
		modelName := modelKey
		if m := s.modelsMap[modelKey]; m != nil {
			modelName = m.def.DisplayName
		}

		type evRow struct {
			key      string
			count    int64
			lastSeen models.Occurrence
		}
		byEvent := make([]gin.H, 0, len(e.byEvent))
		keys := make([]string, 0, len(e.byEvent))
		for k := range e.byEvent {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			a, b := e.byEvent[keys[i]], e.byEvent[keys[j]]
			if a.count != b.count {
				return a.count > b.count
			}
			return keys[i] < keys[j]
		})
		for _, k := range keys {
			byEvent = append(byEvent, gin.H{
				"event_key": k, "name": s.eventName(k),
				"events": e.byEvent[k].count, "last_seen": e.byEvent[k].lastSeen,
			})
		}

		type roleUser struct{ role, id string }
		counts := map[roleUser]int64{}
		var order []roleUser
		seen := func(ru roleUser) {
			if _, ok := counts[ru]; !ok {
				order = append(order, ru)
				counts[ru] = 0
			}
		}
		for _, u := range e.ent.Users {
			seen(roleUser{role: models.ActorRole(u.Role), id: u.Id})
		}
		for _, i := range e.occ {
			o := &s.occs[i]
			for _, u := range o.Users {
				ru := roleUser{role: models.ActorRole(u.Role), id: u.Id}
				seen(ru)
				counts[ru] += count(o)
			}
		}
		users := make([]gin.H, 0, len(order))
		for _, ru := range order {
			meta := s.userMeta(ru.id)
			users = append(users, gin.H{
				"user_id": ru.id, "role": ru.role, "events": counts[ru],
				"name": meta.Name, "username": meta.Username,
				"picture": pictureURL(c, meta.Picture),
			})
		}
		sort.SliceStable(users, func(i, j int) bool {
			return users[i]["events"].(int64) > users[j]["events"].(int64)
		})

		activity := make([]gin.H, 0, entityActivityLimit)
		for i := len(e.occ) - 1; i >= 0 && len(activity) < entityActivityLimit; i-- {
			o := &s.occs[e.occ[i]]
			props := o.Properties
			if props == nil {
				props = map[string]any{}
			}
			ous := make([]gin.H, 0, len(o.Users))
			for _, u := range o.Users {
				ous = append(ous, gin.H{"id": u.Id, "role": models.ActorRole(u.Role)})
			}
			activity = append(activity, gin.H{
				"event_key": o.EventKey, "name": s.eventName(o.EventKey),
				"app_name": s.appName(o.AppId), "platform": o.Platform,
				"users": ous, "properties": props, "timestamp": o.Timestamp,
			})
		}

		related, relatedTotal, relatedModels := s.relatedRecords(e)
		c.JSON(http.StatusOK, gin.H{
			"entity":         handlers.EntityRowJSON(&e.ent),
			"model":          gin.H{"key": modelKey, "name": modelName},
			"by_event":       byEvent,
			"users":          users,
			"activity":       activity,
			"related":        related,
			"related_total":  relatedTotal,
			"related_models": relatedModels,
		})
	}
}
