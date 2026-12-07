package demo

import (
	"sync"
	"time"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// snapshotTTL is how long a snapshot serves before the source cuts it again
// at the current time: the pace at which "now" moves on for the demo's
// screens, so today's activity appears to arrive over the day.
const snapshotTTL = 60 * time.Second

// Source serves the sample: it keeps the dataset generated for the current
// UTC day and cuts a fresh snapshot of it (everything timestamped up to
// now, fully indexed) at most once per snapshotTTL, inside the request that
// finds the last one stale. Safe for concurrent use: every request reads
// through it.
type Source struct {
	// Generate builds the sample for a UTC day (midnight); generate unless
	// a test replaces it.
	Generate func(today time.Time) *Dataset
	// Now is the clock; time.Now unless a test replaces it.
	Now func() time.Time

	mu     sync.Mutex
	genDay string
	gen    *Dataset
	snapAt time.Time
	snap   *snapshot
	empty  map[string]*snapshot // the projects nothing was sent to, by id
}

// NewSource returns the source of the sample company.
func NewSource() *Source {
	return &Source{Generate: generate, Now: time.Now}
}

// Snapshot returns the store project's current snapshot, generating the
// day's sample or cutting a new snapshot when needed.
func (s *Source) Snapshot() *snapshot {
	now := s.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	day := handlers.DayKey(now)
	if s.gen == nil || s.genDay != day {
		today := now.Truncate(24 * time.Hour)
		ds := s.Generate(today)
		sortOccurrences(ds.Occurrences)
		mergeIdentities(ds, today)
		applyPropertyLinks(ds)
		s.gen, s.genDay, s.snap, s.empty = ds, day, nil, nil
	}
	if s.snap == nil || now.Sub(s.snapAt) >= snapshotTTL {
		s.snap, s.snapAt = build(s.gen, now), now
	}
	return s.snap
}

// Dataset returns today's sample, for the routes that read its setup
// (members, projects, apps) rather than its traffic.
func (s *Source) Dataset() *Dataset {
	s.Snapshot()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// ProjectSnapshot returns the snapshot of one project of the sample, and
// false for an id the sample has no project with. Every request the sample
// sends goes to the first project; the others are empty, exactly as a
// project nothing was sent to reads.
func (s *Source) ProjectSnapshot(id string) (*snapshot, *models.Project, bool) {
	snap := s.Snapshot()
	ds := snap.ds
	for i := range ds.Projects {
		p := &ds.Projects[i]
		if p.Id != id {
			continue
		}
		if i == 0 {
			return snap, p, true
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.empty == nil {
			s.empty = map[string]*snapshot{}
		}
		if e, ok := s.empty[id]; ok {
			return e, p, true
		}
		// A new project holds the built-in events, seeded at its creation.
		var seeded []EventDef
		for _, b := range []models.BuiltinEvent{models.BuiltinEventLogin, models.BuiltinEventSignUp,
			models.BuiltinEventPageView, models.BuiltinEventSessionEnd} {
			seeded = append(seeded, EventDef{Event: models.Event{Key: b.Key, DisplayName: b.DisplayName,
				Description: b.Description, Hidden: b.Hidden, Builtin: true}})
		}
		e := build(&Dataset{Organization: ds.Organization, Projects: ds.Projects, ServerUrl: ds.ServerUrl,
			Accounts: ds.Accounts, Events: seeded}, snap.now)
		s.empty[id] = e
		return e, p, true
	}
	return nil, nil, false
}
