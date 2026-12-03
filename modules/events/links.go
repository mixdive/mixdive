// Property links: an admin marks a collected event
// property as naming an entity of a data model, and from then on every new
// occurrence of that event relates to the entity its value names — counted,
// materialized and shown exactly as if the payload had carried a models
// reference. Forward-only: the worker reads the links as it processes, and
// nothing rescans what was already stored.
package events

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// linkCacheTTL is how long the worker trusts its copy of a project's links.
// The links are set in the console and read here by a worker that may run
// in another process, so a fixed refresh is the only signal there is: a
// new link takes effect within this window, which the edit modal says.
const linkCacheTTL = 30 * time.Second

// maxLinkIdLen is the reference id cap (the item-id cap): a longer
// value relates nothing rather than truncating into another record's id.
const maxLinkIdLen = 128

// linkCache holds each project's property links: event key → property key
// → model key. Small by nature — an admin sets a handful — so a project's
// whole set is loaded at once.
type linkCache struct {
	mu        sync.Mutex
	byProject map[string]*projectLinks
}

type projectLinks struct {
	at      time.Time
	byEvent map[string]map[string]string
}

// forEvent returns one event's links in the given project, refreshing the
// project's set when it is older than linkCacheTTL. On a read error the
// last known set is kept and the error returned: the item is retried
// rather than processed without links it should have had.
func (lc *linkCache) forEvent(ctx context.Context, s *store.Store, sc store.Scope, eventKey string) (map[string]string, error) {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	pl := lc.byProject[sc.ProjectId]
	if pl == nil || time.Since(pl.at) > linkCacheTTL {
		fresh, err := loadLinks(ctx, s, sc)
		if err != nil {
			return nil, err
		}
		if lc.byProject == nil {
			lc.byProject = map[string]*projectLinks{}
		}
		pl = fresh
		lc.byProject[sc.ProjectId] = pl
	}
	return pl.byEvent[eventKey], nil
}

// loadLinks reads every linked property of one project.
func loadLinks(ctx context.Context, s *store.Store, sc store.Scope) (*projectLinks, error) {
	cur, err := s.Data(sc).C(store.ColProperties).Find(ctx,
		sc.Filter(bson.M{"kind": PropertyKindEvent, "ref_model": bson.M{"$exists": true, "$ne": ""}}),
		options.Find().SetProjection(bson.M{"scope_key": 1, "key": 1, "ref_model": 1}))
	if err != nil {
		return nil, err
	}
	var props []Property
	if err := cur.All(ctx, &props); err != nil {
		return nil, err
	}
	pl := &projectLinks{at: time.Now(), byEvent: map[string]map[string]string{}}
	for _, p := range props {
		m := pl.byEvent[p.ScopeKey]
		if m == nil {
			m = map[string]string{}
			pl.byEvent[p.ScopeKey] = m
		}
		m[p.Key] = p.RefModel
	}
	return pl, nil
}

// eventRefs is the events module's EventRefs hook: the references this
// occurrence's linked properties make, in property-key order so the stored
// occurrence is the same on every delivery.
func (h *hooks) eventRefs(ctx context.Context, ec *module.EventContext) ([]models.ModelRef, error) {
	if len(ec.Properties) == 0 {
		return nil, nil
	}
	links, err := h.links.forEvent(ctx, h.s, ec.Scope, ec.EventKey)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	props := make([]string, 0, len(links))
	for p := range links {
		props = append(props, p)
	}
	sort.Strings(props)
	var out []models.ModelRef
	for _, p := range props {
		if id := LinkedId(ec.Properties[p]); id != "" {
			out = append(out, models.ModelRef{Model: links[p], Id: id})
		}
	}
	return out, nil
}

// LinkedId reads a property value as an entity id: a string trimmed, a
// number by its decimal value (models.IdFromNumber — the reading an id sent
// as a number gets everywhere else). Anything else, an empty value or
// one over the id cap names no record.
func LinkedId(v any) string {
	var id string
	switch x := v.(type) {
	case string:
		id = strings.TrimSpace(x)
	case float64:
		id = models.IdFromNumber(x)
	case int:
		id = models.IdFromNumber(float64(x))
	case int64:
		id = models.IdFromNumber(float64(x))
	}
	if len(id) > maxLinkIdLen {
		return ""
	}
	return id
}

// SuggestedModel names the model a property key reads like an id of —
// "order_id", "orderId" or "orderID" for model "order", "support_ticket_id"
// for "support_ticket" — or "" when none does. A suggestion only: the edit
// modal offers it, an admin decides. Underscores, dashes and case are
// ignored on both sides; the user model is never suggested (users relate
// through user_id).
func SuggestedModel(propKey string, modelKeys []string) string {
	norm := func(s string) string {
		return strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(s))
	}
	k := norm(propKey)
	if !strings.HasSuffix(k, "id") || len(k) <= 2 {
		return ""
	}
	base := strings.TrimSuffix(k, "id")
	for _, m := range modelKeys {
		if m != models.UserModelKey && norm(m) == base {
			return m
		}
	}
	return ""
}
