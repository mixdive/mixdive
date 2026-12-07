package demo

import (
	"sort"
	"strings"
	"time"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/webstats"
)

// snapshot is a dataset cut at one instant and indexed the way MongoDB's
// collections would be after the worker processed every item: the
// occurrences up to now in timestamp order, plus every derived structure a
// read handler needs — per-event daily buckets (agg_daily), per-version
// buckets (agg_version), the property registry, per-user per-role counters
// (agg_user), per-entity counters (agg_entity), and the visitor accounting
// (devices, sessions, agg_visitors, agg_dims). build applies the worker's
// rules; the handlers apply the read handlers' rules. Nothing is stated
// twice.
type snapshot struct {
	now time.Time
	ds  *Dataset

	// occs is the dataset's occurrence slice up to now, ascending by
	// timestamp — every index list below points into it.
	occs []models.Occurrence

	events    map[string]*eventState
	eventList []*eventState // dataset order, then auto-registered keys

	users map[string]*userState

	entities map[string]*entityState // by models.EntityId
	// linkedFrom indexes record links backwards: entity id →
	// the entities whose records link to it — the refs index production
	// reads a record screen's "linked from" side through.
	linkedFrom map[string][]*entityState
	modelsMap  map[string]*modelState
	modelList  []*modelState // dataset order, then auto-registered keys

	apps map[string]*models.App

	devices     map[string]*deviceState
	sessions    []*sessionState // ascending by start
	sessionByID map[string]*sessionState
	visitorDays map[string]*visitorsDay                // day → counters (agg_visitors)
	dims        map[string]map[string]map[string]int64 // dim → day → value → sessions (agg_dims)

	failed []FailedItem
}

// dayBucket is one agg_daily row's measures (count, sum, duration).
type dayBucket struct {
	count         int64
	sum, duration float64
}

// eventState is one registered event with everything the worker maintains
// on and beside it.
type eventState struct {
	def       EventDef
	firstSeen time.Time
	lastSeen  time.Time
	platforms []string // first-appearance order ($addToSet)
	daily     map[string]*dayBucket
	versions  map[string]map[string]int64 // day → version → count
	props     map[string]*propState
	occ       []int // ascending occurrence indexes
}

// propState is one collected property key (the events module's Property).
type propState struct {
	key       string
	report    bool
	firstSeen time.Time
	lastSeen  time.Time
}

// usageRow is one agg_user row: per user per event per role.
type usageRow struct {
	eventKey string
	role     string
	count    int64
	lastUsed time.Time
}

// userState is one user with the counters and occurrence lists the user
// screens read.
type userState struct {
	profile  models.User
	usage    []*usageRow
	usageIdx map[string]*usageRow
	occ      []int // occurrences relating this user in any role
	actorOcc []int // occurrences whose main actor (user_id) is this user
}

// entityCounter is one agg_entity row.
type entityCounter struct {
	count    int64
	lastSeen time.Time
}

// entityState is one entity with its counters and referencing occurrences.
type entityState struct {
	ent     models.Entity
	byEvent map[string]*entityCounter
	occ     []int
}

// modelState is one registered model with its entities.
type modelState struct {
	def      models.EntityModel
	entities []*entityState
}

// sessionState is one visitor session with its derived counters.
type sessionState struct {
	def    Session
	day    string
	views  int64
	events int64
}

// deviceState is one device: seen bounds and its active days (the
// agg_device_days markers).
type deviceState struct {
	firstSeen time.Time
	lastSeen  time.Time
	days      map[string]bool
}

// visitorsDay is one agg_visitors row.
type visitorsDay struct {
	visitors    int64
	newVisitors int64
	sessions    int64
}

// build cuts the dataset at now and derives every index (see snapshot).
func build(ds *Dataset, now time.Time) *snapshot {
	n := sort.Search(len(ds.Occurrences), func(i int) bool {
		return ds.Occurrences[i].Timestamp.After(now)
	})
	s := &snapshot{
		now:         now,
		ds:          ds,
		occs:        ds.Occurrences[:n],
		events:      map[string]*eventState{},
		users:       map[string]*userState{},
		entities:    map[string]*entityState{},
		linkedFrom:  map[string][]*entityState{},
		modelsMap:   map[string]*modelState{},
		apps:        map[string]*models.App{},
		devices:     map[string]*deviceState{},
		sessionByID: map[string]*sessionState{},
		visitorDays: map[string]*visitorsDay{},
		dims:        map[string]map[string]map[string]int64{},
	}
	for i := range ds.Apps {
		s.apps[ds.Apps[i].Id] = &ds.Apps[i]
	}
	for _, def := range ds.Events {
		s.registerEvent(def)
	}
	for _, m := range ds.Models {
		s.registerModel(m)
	}
	// Records and profiles are items too: one first seen later today has
	// not arrived yet, and listing it before its occurrences would show a
	// record with nothing behind it.
	for _, e := range ds.Entities {
		if e.FirstSeen.After(now) {
			continue
		}
		st := s.entity(e.ModelKey, e.EntityId, e.FirstSeen)
		st.ent.Data = e.Data
		st.ent.Users = e.Users
		if e.LastSeen.After(st.ent.LastSeen) {
			st.ent.LastSeen = e.LastSeen
		}
		// The record's links: kept on it, and the targets exist
		// from the record's arrival — a reference on a record
		// materializes what it points at.
		for _, r := range e.Refs {
			if r.Model == e.ModelKey && r.Id == e.EntityId {
				continue
			}
			st.ent.Refs = append(st.ent.Refs, r)
			s.entity(r.Model, r.Id, e.FirstSeen)
			id := models.EntityId(r.Model, r.Id)
			s.linkedFrom[id] = append(s.linkedFrom[id], st)
		}
	}
	for _, u := range ds.Users {
		if u.FirstSeen.After(now) {
			continue
		}
		st := s.user(u.Id)
		st.profile = u
		if st.profile.UserId == "" {
			st.profile.UserId = u.Id
		}
	}
	for _, d := range ds.Devices {
		if !d.FirstSeen.After(now) {
			s.devices[d.Id] = &deviceState{firstSeen: d.FirstSeen, lastSeen: d.FirstSeen, days: map[string]bool{}}
		}
	}
	for _, sess := range ds.Sessions {
		if sess.Started.After(now) {
			continue
		}
		st := &sessionState{def: sess, day: handlers.DayKey(sess.Started)}
		s.sessions = append(s.sessions, st)
		s.sessionByID[webstats.VisitorSessionId(sess.DeviceId, sess.SessionId)] = st
	}
	sort.SliceStable(s.sessions, func(i, j int) bool {
		return s.sessions[i].def.Started.Before(s.sessions[j].def.Started)
	})
	for i := range s.occs {
		s.applyOccurrence(i)
	}
	s.applyVisitors()
	for _, f := range ds.Failed {
		if !f.ReceivedAt.After(now) {
			s.failed = append(s.failed, f)
		}
	}
	return s
}

// registerEvent adds a registered event (dataset definition or auto-
// registration on first receipt, display name defaulting to the key).
func (s *snapshot) registerEvent(def EventDef) *eventState {
	if st, ok := s.events[def.Key]; ok {
		return st
	}
	if def.Id == "" {
		def.Id = def.Key
	}
	if def.DisplayName == "" {
		def.DisplayName = def.Key
	}
	st := &eventState{
		def:      def,
		daily:    map[string]*dayBucket{},
		versions: map[string]map[string]int64{},
		props:    map[string]*propState{},
	}
	for _, k := range def.ReportProperties {
		st.props[k] = &propState{key: k, report: true}
	}
	s.events[def.Key] = st
	s.eventList = append(s.eventList, st)
	return st
}

// registerModel adds a registered model (dataset definition or
// materialization on first mention).
func (s *snapshot) registerModel(m models.EntityModel) *modelState {
	key := m.Key
	if st, ok := s.modelsMap[key]; ok {
		return st
	}
	if m.Id == "" {
		m.Id = key
	}
	if m.Key == "" {
		m.Key = key
	}
	if m.DisplayName == "" {
		m.DisplayName = key
	}
	st := &modelState{def: m}
	s.modelsMap[key] = st
	s.modelList = append(s.modelList, st)
	return st
}

// entity returns the entity's state, materializing it on first mention
// with the given timestamp as its first/last seen.
func (s *snapshot) entity(modelKey, entityId string, ts time.Time) *entityState {
	id := models.EntityId(modelKey, entityId)
	if st, ok := s.entities[id]; ok {
		if !ts.IsZero() && (st.ent.FirstSeen.IsZero() || ts.Before(st.ent.FirstSeen)) {
			st.ent.FirstSeen = ts
		}
		return st
	}
	m := s.registerModel(models.EntityModel{Id: modelKey, Key: modelKey, FirstSeen: ts, LastSeen: ts})
	st := &entityState{
		ent:     models.Entity{Id: id, ModelKey: modelKey, EntityId: entityId, FirstSeen: ts, LastSeen: ts, Apps: map[string]int64{}},
		byEvent: map[string]*entityCounter{},
	}
	s.entities[id] = st
	m.entities = append(m.entities, st)
	return st
}

// user returns the user's state, creating a profileless one on first
// mention — the worker's $setOnInsert.
func (s *snapshot) user(id string) *userState {
	if st, ok := s.users[id]; ok {
		return st
	}
	st := &userState{profile: models.User{Id: id, UserId: id}, usageIdx: map[string]*usageRow{}}
	s.users[id] = st
	return st
}

// applyOccurrence applies one admitted occurrence the way the worker's
// hooks do, in registry order: event registration + properties + daily and
// version buckets (events), session counters (webstats), per-user counters
// and seen bounds (users), per-entity counters (entities).
func (s *snapshot) applyOccurrence(i int) {
	o := &s.occs[i]
	cnt := o.Count
	if cnt < 1 {
		cnt = 1
	}
	day := handlers.DayKey(o.Timestamp)

	// events module
	ev := s.registerEvent(EventDef{Event: models.Event{Id: o.EventKey, Key: o.EventKey}})
	if ev.firstSeen.IsZero() || o.Timestamp.Before(ev.firstSeen) {
		ev.firstSeen = o.Timestamp
	}
	if o.Timestamp.After(ev.lastSeen) {
		ev.lastSeen = o.Timestamp
	}
	if !containsString(ev.platforms, string(o.Platform)) {
		ev.platforms = append(ev.platforms, string(o.Platform))
	}
	b := ev.daily[day]
	if b == nil {
		b = &dayBucket{}
		ev.daily[day] = b
	}
	b.count += cnt
	b.sum += o.Sum
	if o.Duration > 0 {
		b.duration += o.Duration
	}
	if o.Version != "" {
		vd := ev.versions[day]
		if vd == nil {
			vd = map[string]int64{}
			ev.versions[day] = vd
		}
		vd[o.Version] += cnt
	}
	for k := range o.Properties {
		if k == "" || len(k) > 128 || strings.ContainsAny(k, ".$") {
			continue
		}
		p := ev.props[k]
		if p == nil {
			p = &propState{key: k}
			ev.props[k] = p
		}
		if p.firstSeen.IsZero() || o.Timestamp.Before(p.firstSeen) {
			p.firstSeen = o.Timestamp
		}
		if o.Timestamp.After(p.lastSeen) {
			p.lastSeen = o.Timestamp
		}
	}
	ev.occ = append(ev.occ, i)

	// webstats module: device markers and session counters
	if o.DeviceId != "" {
		d := s.devices[o.DeviceId]
		if d == nil {
			d = &deviceState{firstSeen: o.Timestamp, lastSeen: o.Timestamp, days: map[string]bool{}}
			s.devices[o.DeviceId] = d
		}
		if o.Timestamp.Before(d.firstSeen) {
			d.firstSeen = o.Timestamp
		}
		if o.Timestamp.After(d.lastSeen) {
			d.lastSeen = o.Timestamp
		}
		d.days[day] = true
		if o.SessionId != "" {
			if ss := s.sessionByID[webstats.VisitorSessionId(o.DeviceId, o.SessionId)]; ss != nil {
				switch o.EventKey {
				case models.BuiltinPageView:
					ss.views += cnt
				case models.BuiltinSessionEnd:
				default:
					ss.events += cnt
				}
			}
		}
	}

	// users module
	seenUser := map[string]bool{}
	for _, u := range o.Users {
		role := models.ActorRole(u.Role)
		st := s.user(u.Id)
		k := o.EventKey + "|" + role
		row := st.usageIdx[k]
		if row == nil {
			row = &usageRow{eventKey: o.EventKey, role: role}
			st.usageIdx[k] = row
			st.usage = append(st.usage, row)
		}
		row.count += cnt
		if o.Timestamp.After(row.lastUsed) {
			row.lastUsed = o.Timestamp
		}
		if seenUser[u.Id] {
			continue
		}
		seenUser[u.Id] = true
		if st.profile.FirstSeen.IsZero() || o.Timestamp.Before(st.profile.FirstSeen) {
			st.profile.FirstSeen = o.Timestamp
		}
		if o.Timestamp.After(st.profile.LastSeen) {
			st.profile.LastSeen = o.Timestamp
		}
		st.occ = append(st.occ, i)
	}
	if o.UserId != "" {
		actor := s.user(o.UserId)
		actor.actorOcc = append(actor.actorOcc, i)
	}

	// entities module
	seenRef := map[string]bool{}
	for _, r := range o.Models {
		id := models.EntityId(r.Model, r.Id)
		if seenRef[id] {
			continue
		}
		seenRef[id] = true
		st := s.entity(r.Model, r.Id, o.Timestamp)
		st.ent.Occurrences += cnt
		st.ent.Apps[o.AppId] += cnt
		if o.Timestamp.After(st.ent.LastSeen) {
			st.ent.LastSeen = o.Timestamp
		}
		c := st.byEvent[o.EventKey]
		if c == nil {
			c = &entityCounter{}
			st.byEvent[o.EventKey] = c
		}
		c.count += cnt
		if o.Timestamp.After(c.lastSeen) {
			c.lastSeen = o.Timestamp
		}
		st.occ = append(st.occ, i)
		if m := s.modelsMap[r.Model]; m != nil && o.Timestamp.After(m.def.LastSeen) {
			m.def.LastSeen = o.Timestamp
		}
	}
}

// applyVisitors derives the permanent visitor accounting from the
// device markers and sessions: visitors per day (devices with a marker that
// day), new visitors (devices whose first marker is that day), sessions per
// day, and the per-dimension session buckets attributed at creation.
func (s *snapshot) applyVisitors() {
	for _, d := range s.devices {
		// New on the day of its very first marker — a device declared
		// before the window has that day outside it and is never new here.
		first := handlers.DayKey(d.firstSeen)
		for day := range d.days {
			vd := s.visitorDay(day)
			vd.visitors++
			if day == first {
				vd.newVisitors++
			}
		}
	}
	for _, ss := range s.sessions {
		s.visitorDay(ss.day).sessions++
		def := ss.def
		for _, dv := range []struct{ dim, value string }{
			{webstats.DimOs, def.Os}, {webstats.DimOsVersion, def.OsVersion},
			{webstats.DimBrowser, def.Browser}, {webstats.DimBrowserVersion, def.BrowserVersion},
			{webstats.DimDeviceType, def.DeviceType}, {webstats.DimResolution, def.Resolution},
			{webstats.DimLanguage, def.Language}, {webstats.DimCountry, def.Country},
			{webstats.DimCity, def.City}, {webstats.DimReferrer, def.ReferrerDomain},
			{webstats.DimUtmSource, def.UtmSource}, {webstats.DimUtmMedium, def.UtmMedium},
			{webstats.DimUtmCampaign, def.UtmCampaign},
		} {
			if dv.value == "" {
				continue
			}
			byDay := s.dims[dv.dim]
			if byDay == nil {
				byDay = map[string]map[string]int64{}
				s.dims[dv.dim] = byDay
			}
			vals := byDay[ss.day]
			if vals == nil {
				vals = map[string]int64{}
				byDay[ss.day] = vals
			}
			vals[dv.value]++
		}
	}
	// Model bounds: a model's first/last seen follow its entities and
	// occurrences (registerModelOp's $setOnInsert first_seen + $max
	// last_seen).
	for _, m := range s.modelList {
		for _, e := range m.entities {
			if !e.ent.FirstSeen.IsZero() && (m.def.FirstSeen.IsZero() || e.ent.FirstSeen.Before(m.def.FirstSeen)) {
				m.def.FirstSeen = e.ent.FirstSeen
			}
			if e.ent.LastSeen.After(m.def.LastSeen) {
				m.def.LastSeen = e.ent.LastSeen
			}
		}
	}
}

func (s *snapshot) visitorDay(day string) *visitorsDay {
	vd := s.visitorDays[day]
	if vd == nil {
		vd = &visitorsDay{}
		s.visitorDays[day] = vd
	}
	return vd
}

// ---- range reads ----

// rangeBounds returns the [lo, hi) index bounds of occurrences with a
// timestamp in [start, end); a zero end means up to now.
func (s *snapshot) rangeBounds(start, end time.Time) (int, int) {
	lo := sort.Search(len(s.occs), func(i int) bool { return !s.occs[i].Timestamp.Before(start) })
	hi := len(s.occs)
	if !end.IsZero() {
		hi = sort.Search(len(s.occs), func(i int) bool { return !s.occs[i].Timestamp.Before(end) })
	}
	if hi < lo {
		hi = lo
	}
	return lo, hi
}

// sliceRange narrows an ascending index list to the occurrences in
// [start, end) — the per-event / per-user / per-entity counterpart of
// rangeBounds.
func (s *snapshot) sliceRange(idx []int, start, end time.Time) []int {
	lo := sort.Search(len(idx), func(i int) bool { return !s.occs[idx[i]].Timestamp.Before(start) })
	hi := len(idx)
	if !end.IsZero() {
		hi = sort.Search(len(idx), func(i int) bool { return !s.occs[idx[i]].Timestamp.Before(end) })
	}
	if hi < lo {
		hi = lo
	}
	return idx[lo:hi]
}

// count returns an occurrence's count measure, absent meaning 1.
func count(o *models.Occurrence) int64 {
	if o.Count > 1 {
		return o.Count
	}
	return 1
}

// dayRange enumerates the day keys of [start, start+days).
func dayRange(start time.Time, days int) []string {
	out := make([]string, 0, days)
	for i := 0; i < days; i++ {
		out = append(out, handlers.DayKey(start.AddDate(0, 0, i)))
	}
	return out
}

// dayInRange says whether a day key falls in [start, end) (zero end = open).
func dayInRange(day string, start, end time.Time) bool {
	if day < handlers.DayKey(start) {
		return false
	}
	if !end.IsZero() && day >= handlers.DayKey(end) {
		return false
	}
	return true
}

// eventTotals sums the daily buckets of one event over [start, end).
func (s *snapshot) eventTotals(ev *eventState, start, end time.Time) dayBucket {
	var out dayBucket
	for day, b := range ev.daily {
		if dayInRange(day, start, end) {
			out.count += b.count
			out.sum += b.sum
			out.duration += b.duration
		}
	}
	return out
}

// distinctActors counts distinct main actors across the given occurrence
// indexes (identified occurrences only — occRangeMatch's rule).
func (s *snapshot) distinctActors(idx []int) int64 {
	seen := map[string]bool{}
	for _, i := range idx {
		if u := s.occs[i].UserId; u != "" {
			seen[u] = true
		}
	}
	return int64(len(seen))
}

// appName resolves an app id for display, naming removed apps like the
// production helper does.
func (s *snapshot) appName(id string) string {
	if a := s.apps[id]; a != nil {
		return a.Name
	}
	return "deleted app"
}

// eventName resolves an event key to its display name, the key itself when
// unregistered.
func (s *snapshot) eventName(key string) string {
	if ev := s.events[key]; ev != nil && ev.def.DisplayName != "" {
		return ev.def.DisplayName
	}
	return key
}

// userMeta resolves a user id to its profile (zero when unknown).
func (s *snapshot) userMeta(id string) models.User {
	if st := s.users[id]; st != nil {
		return st.profile
	}
	return models.User{}
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
