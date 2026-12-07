// Package events is the event-analytics feature module:
// event auto-registration, the events list and per-event reports, the
// property registry and breakdown cards, favorites, measures and the log
// tabs. Its worker hooks own every event-side write beyond the occurrence
// itself, which stays core (the exactly-once guard machinery).
package events

import (
	"context"
	"sync"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// Mod returns the event-analytics module definition, its hooks bound to
// the store.
func Mod(s *store.Store) *module.Module {
	h := &hooks{s: s}
	return &module.Module{
		Key:         module.KeyEvents,
		Title:       "Event analytics",
		Tagline:     "Send an event, get its report screen automatically.",
		Description: "Every event your apps send gets its own report the moment it first arrives — totals, trends, averages and property breakdowns, with no schema and no configuration.",
		Why:         "The fastest way to know what actually happens in your product: one line of code per event, a full report screen in return.",
		Seeds: []models.BuiltinEvent{
			models.BuiltinEventLogin,
			models.BuiltinEventSignUp,
		},
		Routes: func(d module.RouteDeps) {
			d.Authed.GET("/events", d.Gate, EventsList(d.Store))
			// The Log tab's firehose. Static route beside the :key
			// params — gin backtracks, so an event literally keyed "log"
			// still reports.
			d.Authed.GET("/events/log", d.Gate, EventsLog(d.Store))
			d.Authed.GET("/events/:key/report", d.Gate, EventReport(d.Store))
			// One event's own tail — the report's Log tab.
			d.Authed.GET("/events/:key/log", d.Gate, EventLog(d.Store))
			d.Authed.GET("/events/:key/properties", d.Gate, EventProperties(d.Store))
			d.Authed.PUT("/events/:key/favorite", d.Gate, EventsFavorite(d.Store))
			d.Admin.PATCH("/events/:key", d.Gate, EventsUpdate(d.Store))
			d.Admin.PATCH("/events/:key/properties/:prop", d.Gate, EventPropertyUpdate(d.Store))
		},
		Hooks: &module.WorkerHooks{
			EventRefs:      h.eventRefs,
			EventPreGuard:  h.eventPreGuard,
			EventPostGuard: h.eventPostGuard,
		},
		Indexes: ensureIndexes,
		Tools:   eventTools(),
	}
}

// hooks carries the module's worker-side integration. One instance serves
// every request processing at once, so its link cache is locked.
type hooks struct {
	s     *store.Store
	links linkCache
	// versions remembers the (project, app, version) triples this process
	// has recorded, so only an item carrying a version for the first time
	// writes app_versions.
	versions sync.Map
}

// ensureIndexes creates the module's read indexes: report series and
// breakdowns per event, the daily buckets and the per-version
// buckets.
func ensureIndexes(ctx context.Context, db *mongo.Database) error {
	// Report reads: per-event series, unique users, top users.
	_, err := db.Collection(store.ColOccurrences).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "event_key", Value: 1}, {Key: "timestamp", Value: -1}},
	})
	if err != nil {
		return err
	}
	// Daily buckets are read per event and per day range.
	_, err = db.Collection(store.ColAggDaily).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "event_key", Value: 1}, {Key: "day", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "day", Value: 1}}},
	})
	if err != nil {
		return err
	}
	// Per-version buckets are read per event over a day range.
	_, err = db.Collection(store.ColAggVersion).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "event_key", Value: 1}, {Key: "day", Value: 1}},
	})
	return err
}
