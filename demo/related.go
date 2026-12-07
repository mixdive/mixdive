package demo

import (
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// The related-records read surfaces over a snapshot, with the
// production handlers' rules and caps: modules/entities/related_records.go,
// modules/users/related_records.go and modules/events/top_records.go.
const (
	relatedRecordsLimit = 50
	userRecordsLimit    = 100
	topRecordModels     = 3
	topRecordRows       = 8
)

// modelName resolves a model key to its display name, the key itself when
// unregistered.
func (s *snapshot) modelName(key string) string {
	if m := s.modelsMap[key]; m != nil && m.def.DisplayName != "" {
		return m.def.DisplayName
	}
	return key
}

// entityMeta is a related row's label and last activity.
func (s *snapshot) entityMeta(model, id string) handlers.EntityMeta {
	if e := s.entities[models.EntityId(model, id)]; e != nil {
		return handlers.EntityMeta{Label: handlers.EntityLabel(e.ent.Data), LastSeen: e.ent.LastSeen}
	}
	return handlers.EntityMeta{}
}

// relatedRecords is the record screen's Related records: links to,
// linked from, and shared events (count-weighted), ranked links out first,
// then shared events, then links in. Returns the top rows, the total and
// the total per model.
func (s *snapshot) relatedRecords(e *entityState) ([]gin.H, int64, []gin.H) {
	type row struct {
		model, id string
		events    int64
		to, from  bool
	}
	rows := map[string]*row{}
	get := func(model, id string) *row {
		k := models.EntityId(model, id)
		r := rows[k]
		if r == nil {
			r = &row{model: model, id: id}
			rows[k] = r
		}
		return r
	}
	self := e.ent.Id
	for _, i := range e.occ {
		o := &s.occs[i]
		seen := map[string]bool{}
		for _, ref := range o.Models {
			k := models.EntityId(ref.Model, ref.Id)
			if k == self || seen[k] {
				continue
			}
			seen[k] = true
			get(ref.Model, ref.Id).events += count(o)
		}
	}
	for _, from := range s.linkedFrom[self] {
		get(from.ent.ModelKey, from.ent.EntityId).from = true
	}
	for _, ref := range e.ent.Refs {
		get(ref.Model, ref.Id).to = true
	}

	list := make([]*row, 0, len(rows))
	perModel := map[string]int64{}
	for _, r := range rows {
		list = append(list, r)
		perModel[r.model]++
	}
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	sort.Slice(list, func(i, j int) bool {
		a, c := list[i], list[j]
		switch {
		case a.to != c.to:
			return b(a.to) > b(c.to)
		case a.events != c.events:
			return a.events > c.events
		case a.from != c.from:
			return b(a.from) > b(c.from)
		case a.model != c.model:
			return a.model < c.model
		}
		return a.id < c.id
	})
	total := int64(len(list))
	if len(list) > relatedRecordsLimit {
		list = list[:relatedRecordsLimit]
	}
	out := make([]gin.H, 0, len(list))
	for _, r := range list {
		m := s.entityMeta(r.model, r.id)
		out = append(out, gin.H{
			"model": r.model, "model_name": s.modelName(r.model), "id": r.id, "label": m.Label,
			"links_to": r.to, "linked_from": r.from, "events": r.events, "last_seen": m.LastSeen,
		})
	}
	keys := make([]string, 0, len(perModel))
	for k := range perModel {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if perModel[keys[i]] != perModel[keys[j]] {
			return perModel[keys[i]] > perModel[keys[j]]
		}
		return keys[i] < keys[j]
	})
	byModel := make([]gin.H, 0, len(keys))
	for _, k := range keys {
		byModel = append(byModel, gin.H{"model": k, "name": s.modelName(k), "records": perModel[k]})
	}
	return out, total, byModel
}

// userRecords is the user page's Related records: per record and
// role, the records naming the user and the records the user's events
// touched, ranked by the user's own events, then named rows.
func (s *snapshot) userRecords(userId string, u *userState) ([]gin.H, int64) {
	type row struct {
		model, id, role string
		events          int64
		named           bool
	}
	rows := map[string]*row{}
	get := func(model, id, role string) *row {
		k := model + "|" + id + "|" + role
		r := rows[k]
		if r == nil {
			r = &row{model: model, id: id, role: role}
			rows[k] = r
		}
		return r
	}
	for _, i := range u.occ {
		o := &s.occs[i]
		if len(o.Models) == 0 {
			continue
		}
		for _, ou := range o.Users {
			if ou.Id != userId {
				continue
			}
			seen := map[string]bool{}
			for _, ref := range o.Models {
				if k := models.EntityId(ref.Model, ref.Id); !seen[k] {
					seen[k] = true
					get(ref.Model, ref.Id, models.ActorRole(ou.Role)).events += count(o)
				}
			}
		}
	}
	for _, e := range s.entities {
		for _, ou := range e.ent.Users {
			if ou.Id == userId {
				get(e.ent.ModelKey, e.ent.EntityId, models.ActorRole(ou.Role)).named = true
			}
		}
	}
	list := make([]*row, 0, len(rows))
	for _, r := range rows {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool {
		a, c := list[i], list[j]
		switch {
		case a.events != c.events:
			return a.events > c.events
		case a.named != c.named:
			return a.named
		case a.model != c.model:
			return a.model < c.model
		case a.id != c.id:
			return a.id < c.id
		}
		return a.role < c.role
	})
	total := int64(len(list))
	if len(list) > userRecordsLimit {
		list = list[:userRecordsLimit]
	}
	out := make([]gin.H, 0, len(list))
	for _, r := range list {
		m := s.entityMeta(r.model, r.id)
		out = append(out, gin.H{
			"model": r.model, "model_name": s.modelName(r.model), "id": r.id, "label": m.Label,
			"role": r.role, "events": r.events, "named": r.named, "last_seen": m.LastSeen,
		})
	}
	return out, total
}

// topRecords is the event report's Top <model> cards over the range's
// occurrences of one event, anonymous ones included: per model the most
// referenced records, count-weighted, skipping a model none of whose
// records two occurrences name.
func (s *snapshot) topRecords(idx []int) []gin.H {
	type rec struct {
		id   string
		v, n int64
	}
	type group struct {
		model                       string
		events, occurrences, numRec int64
		recs                        map[string]*rec
	}
	groups := map[string]*group{}
	for _, i := range idx {
		o := &s.occs[i]
		seen := map[string]bool{}
		for _, ref := range o.Models {
			k := models.EntityId(ref.Model, ref.Id)
			if seen[k] {
				continue
			}
			seen[k] = true
			g := groups[ref.Model]
			if g == nil {
				g = &group{model: ref.Model, recs: map[string]*rec{}}
				groups[ref.Model] = g
			}
			r := g.recs[ref.Id]
			if r == nil {
				r = &rec{id: ref.Id}
				g.recs[ref.Id] = r
			}
			r.v += count(o)
			r.n++
			g.events += count(o)
			g.occurrences++
		}
	}
	list := make([]*group, 0, len(groups))
	for _, g := range groups {
		g.numRec = int64(len(g.recs))
		list = append(list, g)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].events != list[j].events {
			return list[i].events > list[j].events
		}
		return list[i].model < list[j].model
	})
	out := make([]gin.H, 0, topRecordModels)
	for _, g := range list {
		if g.numRec >= g.occurrences || len(out) == topRecordModels {
			continue
		}
		recs := make([]*rec, 0, len(g.recs))
		for _, r := range g.recs {
			recs = append(recs, r)
		}
		sort.Slice(recs, func(i, j int) bool {
			if recs[i].v != recs[j].v {
				return recs[i].v > recs[j].v
			}
			return recs[i].id < recs[j].id
		})
		if len(recs) > topRecordRows {
			recs = recs[:topRecordRows]
		}
		top := make([]gin.H, 0, len(recs))
		for _, r := range recs {
			top = append(top, gin.H{"id": r.id, "label": s.entityMeta(g.model, r.id).Label, "events": r.v})
		}
		out = append(out, gin.H{
			"model": g.model, "name": s.modelName(g.model),
			"records": g.numRec, "events": g.events, "top": top,
		})
	}
	return out
}
