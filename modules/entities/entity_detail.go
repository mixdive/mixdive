package entities

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// entityActivityLimit is how many raw occurrences the entity screen lists.
// It bounds the table only — the counters beside it are aggregated over
// every occurrence.
const entityActivityLimit = 50

// EntityDetail backs the per-entity screen: merged data, per-event
// counters including those that arrived through references, related users
// grouped by role, related records and recent occurrences within the
// raw retention window.
//
// Owners come from the entity document (named on its model records); the
// crowd — everyone whose occurrence referenced this entity — is aggregated
// from those occurrences, so it is bounded by the raw retention window
// exactly like the top-users list on an event report.
func EntityDetail(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		modelKey, entityId := c.Param("key"), c.Param("id")
		var e models.Entity
		err := handlers.Data(c, s).C(store.ColEntities).
			FindOne(ctx, bson.M{"_id": sc.Id(models.EntityId(modelKey, entityId))}).Decode(&e)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "entity not found"})
			return
		}
		var m models.EntityModel
		if err := handlers.Data(c, s).C(store.ColModels).FindOne(ctx, bson.M{"_id": sc.Id(modelKey)}).Decode(&m); err != nil {
			// A model document always exists for a stored entity, but the
			// screen must render rather than 404 if one was removed by hand.
			m = models.EntityModel{Id: modelKey, Key: modelKey, DisplayName: modelKey}
		}

		// Per-event counters.
		aggCur, err := handlers.Data(c, s).C(store.ColAggEntity).Find(ctx,
			sc.Filter(bson.M{"model_key": modelKey, "entity_id": entityId}),
			options.Find().SetSort(bson.D{{Key: "count", Value: -1}}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var aggs []models.AggEntity
		if err := aggCur.All(ctx, &aggs); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		evKeys := make([]string, 0, len(aggs))
		for _, a := range aggs {
			evKeys = append(evKeys, a.EventKey)
		}
		evNames := handlers.EventDisplayNames(c, s, evKeys)
		byEvent := make([]gin.H, 0, len(aggs))
		for _, a := range aggs {
			byEvent = append(byEvent, gin.H{
				"event_key": a.EventKey, "name": evNames[a.EventKey],
				"events": a.Count, "last_seen": a.LastSeen,
			})
		}

		// Related users: owners from the entity's own records, plus everyone
		// whose occurrence referenced it, counted per role.
		users, occs, err := entityRelatedUsers(c, s, modelKey, entityId, &e)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		appIds := make([]string, 0, 4)
		seenApps := make(map[string]bool, 4)
		for _, o := range occs {
			if !seenApps[o.AppId] {
				seenApps[o.AppId] = true
				appIds = append(appIds, o.AppId)
			}
		}
		appNames := handlers.AppDisplayNames(c, s, appIds)

		// Related records: links both ways and shared events.
		related, relatedTotal, relatedModels, err := relatedRecords(c, s, &e)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		activity := make([]gin.H, 0, len(occs))
		for _, o := range occs {
			props := o.Properties
			if props == nil {
				props = map[string]any{}
			}
			users := make([]gin.H, 0, len(o.Users))
			for _, u := range o.Users {
				users = append(users, gin.H{"id": u.Id, "role": models.ActorRole(u.Role)})
			}
			activity = append(activity, gin.H{
				"event_key": o.EventKey, "name": evNames[o.EventKey],
				"app_name": appNames[o.AppId], "platform": o.Platform,
				"users": users, "properties": props, "timestamp": o.Timestamp,
			})
		}

		c.JSON(http.StatusOK, gin.H{
			"entity":   handlers.EntityRowJSON(&e),
			"model":    gin.H{"key": m.Key, "name": m.DisplayName},
			"by_event": byEvent,
			"users":    users,
			"activity": activity,
			// Every record related to this one: the top rows, the
			// total, and the total per model for the tile.
			"related":        related,
			"related_total":  relatedTotal,
			"related_models": relatedModels,
		})
	}
}

// entityRelatedUsers returns the users related to one entity, grouped by
// (user, role) and counted, along with the newest occurrences for the
// activity table.
//
// The counts come from an aggregation over every occurrence referencing the
// entity, not from the 50 rows the activity table shows: a post with 312
// likes must say 312 next to its likers, the same number "What happened"
// reports. The row limit applies only to the raw list.
func entityRelatedUsers(c *gin.Context, s *store.Store, modelKey, entityId string, e *models.Entity) ([]gin.H, []models.Occurrence, error) {
	ctx := c.Request.Context()
	match := handlers.ProjectScope(c).Filter(
		bson.M{"models": bson.M{"$elemMatch": bson.M{"model": modelKey, "id": entityId}}})

	cur, err := handlers.Data(c, s).C(store.ColOccurrences).Find(ctx, match,
		options.Find().SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetLimit(entityActivityLimit))
	if err != nil {
		return nil, nil, err
	}
	var occs []models.Occurrence
	if err := cur.All(ctx, &occs); err != nil {
		return nil, nil, err
	}

	aggCur, err := handlers.Data(c, s).C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$unwind": "$users"},
		{"$group": bson.M{
			"_id": bson.M{"id": "$users.id", "role": bson.M{"$ifNull": bson.A{"$users.role", models.RoleActor}}},
			// Count-weighted, so the per-user rows sum up to the
			// entity's count-weighted event counters.
			"v": bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}},
		}},
		{"$sort": bson.M{"v": -1}},
	})
	if err != nil {
		return nil, nil, err
	}
	var rows []struct {
		Id struct {
			Id   string `bson:"id"`
			Role string `bson:"role"`
		} `bson:"_id"`
		V int64 `bson:"v"`
	}
	if err := aggCur.All(ctx, &rows); err != nil {
		return nil, nil, err
	}

	type roleUser struct{ role, id string }
	counts := make(map[roleUser]int64, len(rows)+len(e.Users))
	order := make([]roleUser, 0, len(rows)+len(e.Users))
	seen := func(ru roleUser) {
		if _, ok := counts[ru]; !ok {
			order = append(order, ru)
			counts[ru] = 0
		}
	}
	// Owners named on the entity's own records are listed even when no
	// occurrence mentions them — but a record moves no counter, so they
	// are seeded at zero rather than counted.
	for _, u := range e.Users {
		seen(roleUser{role: models.ActorRole(u.Role), id: u.Id})
	}
	for _, r := range rows {
		ru := roleUser{role: models.ActorRole(r.Id.Role), id: r.Id.Id}
		seen(ru)
		counts[ru] = r.V
	}

	ids := make([]string, 0, len(order))
	for _, ru := range order {
		ids = append(ids, ru.id)
	}
	meta := handlers.UserDisplayNames(c, s, ids)
	out := make([]gin.H, 0, len(order))
	for _, ru := range order {
		out = append(out, gin.H{
			"user_id": ru.id, "role": ru.role, "events": counts[ru],
			"name": meta[ru.id].Name, "username": meta[ru.id].Username,
			"picture": models.PictureURL(meta[ru.id].Picture),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i]["events"].(int64) > out[j]["events"].(int64)
	})
	return out, occs, nil
}
