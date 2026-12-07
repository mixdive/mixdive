package demo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/webstats"
)

// QueueLog serves Settings → Logs for a demo: the last handlers.QueueLogLimit
// items the case's apps sent, rebuilt from the snapshot's raw facts the way
// they would have arrived on the wire — occurrences as the track envelopes
// the web tag and the Go SDK send (or as flat events from the mobile apps,
// which post to /ingest/event), profiles as /ingest/user bodies, records as
// /ingest/entity bodies, and the rejected items as they were received. All
// processed already, like the rest of a demo's queue.
func QueueLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		c.JSON(http.StatusOK, gin.H{"log": s.receivedLog(), "limit": handlers.QueueLogLimit})
	}
}

// receivedLog renders the newest received items as production's rows.
func (s *snapshot) receivedLog() []gin.H {
	limit := handlers.QueueLogLimit
	// The newest occurrences bound the window; every profile, record and
	// rejected item received inside it joins them, then the merged list is
	// cut to the limit.
	var lo time.Time
	if len(s.occs) > limit {
		lo = s.occs[len(s.occs)-limit].Timestamp
	}
	var items []models.QueueItem
	for i := len(s.occs) - 1; i >= 0 && len(s.occs)-i <= limit; i-- {
		items = append(items, s.occurrenceItem(&s.occs[i]))
	}
	for i := range s.ds.Users {
		u := &s.ds.Users[i]
		if !u.FirstSeen.After(s.now) && !u.FirstSeen.Before(lo) {
			items = append(items, s.profileItem(u))
		}
	}
	for i := range s.ds.Entities {
		e := &s.ds.Entities[i]
		if !e.FirstSeen.After(s.now) && !e.FirstSeen.Before(lo) {
			items = append(items, s.recordItem(e))
		}
	}
	for i, f := range s.failed {
		if !f.ReceivedAt.Before(lo) {
			items = append(items, s.failedItem(i, f))
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].ReceivedAt.After(items[j].ReceivedAt)
	})
	if len(items) > limit {
		items = items[:limit]
	}
	rows := make([]gin.H, 0, len(items))
	for i := range items {
		rows = append(rows, handlers.QueueLogRowJSON(&items[i], s.appName(items[i].AppId)))
	}
	return rows
}

// itemCount is how many items the case's apps have sent so far: every
// occurrence, profile and record that has arrived by now — the demo's
// received total without the rejected items.
func (s *snapshot) itemCount() int64 {
	n := int64(len(s.occs))
	for i := range s.ds.Users {
		if !s.ds.Users[i].FirstSeen.After(s.now) {
			n++
		}
	}
	for i := range s.ds.Entities {
		if !s.ds.Entities[i].FirstSeen.After(s.now) {
			n++
		}
	}
	return n
}

// processedItem is the bookkeeping every demo item shares: received at its
// timestamp, processed a second later on the first attempt.
func processedItem(id, kind, appId string, platform models.Platform, at time.Time, body any) models.QueueItem {
	return models.QueueItem{
		Id: id, Kind: kind, AppId: appId, Platform: platform,
		Body: marshal(body), Status: models.QueueProcessed,
		ReceivedAt: at, ProcessedAt: at.Add(time.Second), Attempts: 1,
	}
}

// occurrenceItem renders an occurrence as the request that carried it.
func (s *snapshot) occurrenceItem(o *models.Occurrence) models.QueueItem {
	ev := map[string]any{"id": o.Id}
	if len(o.Users) == 1 && models.ActorRole(o.Users[0].Role) == models.RoleActor {
		ev["user_id"] = o.Users[0].Id
	} else if len(o.Users) > 0 {
		ev["users"] = userRefs(o.Users)
	}
	if len(o.Models) > 0 {
		refs := make([]map[string]any, 0, len(o.Models))
		for _, m := range o.Models {
			refs = append(refs, map[string]any{"model": m.Model, "id": m.Id})
		}
		ev["models"] = refs
	}
	if len(o.Properties) > 0 {
		ev["properties"] = o.Properties
	}
	if o.Count > 1 {
		ev["count"] = o.Count
	}
	if o.Sum != 0 {
		ev["sum"] = o.Sum
	}
	if o.Duration > 0 {
		ev["duration"] = o.Duration
	}
	switch o.Platform {
	case models.PlatformWeb, models.PlatformBackend:
		// The web tag and the Go SDK send track envelopes; the browser puts
		// the visitor ids and the context on the envelope.
		ev["event"] = o.EventKey
		env := map[string]any{"items": []any{ev}}
		if o.DeviceId != "" {
			env["device_id"], env["session_id"] = o.DeviceId, o.SessionId
			if ctx := s.sessionContext(o); ctx != nil {
				env["context"] = ctx
			}
		}
		item := processedItem(o.Id, "track", o.AppId, o.Platform, o.Timestamp, env)
		item.AppVersion, item.DeviceId, item.SessionId = o.Version, o.DeviceId, o.SessionId
		if len(env) > 1 {
			item.Context = marshal(env["context"])
		}
		return item
	default:
		// No native SDK yet: the mobile apps post flat events.
		ev["event_key"] = o.EventKey
		if o.DeviceId != "" {
			ev["device_id"], ev["session_id"] = o.DeviceId, o.SessionId
		}
		item := processedItem(o.Id, "event", o.AppId, o.Platform, o.Timestamp, ev)
		item.AppVersion = o.Version
		return item
	}
}

// sessionContext is the context object the web tag resends on every item
// of a session, from the session the occurrence belongs to.
func (s *snapshot) sessionContext(o *models.Occurrence) map[string]any {
	st := s.sessionByID[webstats.VisitorSessionId(o.DeviceId, o.SessionId)]
	if st == nil {
		return nil
	}
	ctx := map[string]any{}
	set := func(k, v string) {
		if v != "" {
			ctx[k] = v
		}
	}
	set("resolution", st.def.Resolution)
	set("language", st.def.Language)
	if st.def.ReferrerDomain != "" {
		ctx["referrer"] = "https://" + st.def.ReferrerDomain + "/"
	}
	set("utm_source", st.def.UtmSource)
	set("utm_medium", st.def.UtmMedium)
	set("utm_campaign", st.def.UtmCampaign)
	if len(ctx) == 0 {
		return nil
	}
	return ctx
}

// profileItem renders a profile as the flat /ingest/user body a backend
// sends when an account is created or changes.
func (s *snapshot) profileItem(u *models.User) models.QueueItem {
	body := map[string]any{"user_id": u.Id}
	set := func(k, v string) {
		if v != "" {
			body[k] = v
		}
	}
	set("name", u.Name)
	set("username", u.Username)
	set("email", u.Email)
	set("organization", u.Organization)
	set("phone", u.Phone)
	set("picture", u.Picture)
	set("gender", u.Gender)
	if u.BirthYear > 0 {
		body["birth_year"] = u.BirthYear
	}
	if len(u.Custom) > 0 {
		body["custom"] = u.Custom
	}
	app := s.serverApp()
	return processedItem("profile:"+u.Id, "user", app.Id, app.Platform, u.FirstSeen, body)
}

// recordItem renders a record as the /ingest/entity body that created it.
func (s *snapshot) recordItem(e *models.Entity) models.QueueItem {
	body := map[string]any{"model": e.ModelKey, "id": e.EntityId}
	if len(e.Data) > 0 {
		body["data"] = e.Data
	}
	if len(e.Users) > 0 {
		body["users"] = userRefs(e.Users)
	}
	app := s.serverApp()
	return processedItem("record:"+e.Id, "entity", app.Id, app.Platform, e.FirstSeen, body)
}

// failedItem renders a rejected item as it was received; its sample says
// which endpoint it came through.
func (s *snapshot) failedItem(i int, f FailedItem) models.QueueItem {
	kind := "event"
	if strings.HasPrefix(f.Sample, `{"items"`) {
		kind = "track"
	}
	var platform models.Platform
	if app := s.apps[f.AppId]; app != nil {
		platform = app.Platform
	}
	return models.QueueItem{
		Id: fmt.Sprintf("failed:%d", i), Kind: kind, AppId: f.AppId, Platform: platform,
		Body: []byte(f.Sample), Status: models.QueueFailed, FailReason: f.Reason,
		ReceivedAt: f.ReceivedAt, ProcessedAt: f.ReceivedAt.Add(time.Second), Attempts: 1,
	}
}

// serverApp is the app profiles and records are attributed to: the case's
// first backend app, else its first app — a demo's profile enrichment and
// record syncs come from its server, like a real installation's.
func (s *snapshot) serverApp() *models.App {
	for i := range s.ds.Apps {
		if s.ds.Apps[i].Platform == models.PlatformBackend {
			return &s.ds.Apps[i]
		}
	}
	if len(s.ds.Apps) > 0 {
		return &s.ds.Apps[0]
	}
	return &models.App{}
}

// userRefs renders related users as the wire's users array.
func userRefs(users []models.OccurrenceUser) []map[string]any {
	out := make([]map[string]any, 0, len(users))
	for _, u := range users {
		ref := map[string]any{"id": u.Id}
		if u.Role != "" {
			ref["role"] = u.Role
		}
		out = append(out, ref)
	}
	return out
}

// marshal encodes a wire body the way an SDK would — without HTML escaping,
// so an ampersand in a product name reads as one; a value that cannot
// encode renders as an empty object rather than failing a read-only screen.
func marshal(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte("{}")
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}
