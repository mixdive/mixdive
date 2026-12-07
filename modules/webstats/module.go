// Package webstats is the web-analytics feature module — devices,
// sessions, pages, technology, geography, the identity merge and the
// built-in page_view/session_end events. Its worker hooks plug into the
// occurrence guard, so visitor accounting is exactly-once like every other
// counter.
//
// Visitors, Pages and Technology are the screens the module shows. It
// collects more than they display: session documents, every per-dimension
// session bucket (agg_dims: os/browser/device/resolution/referrer/utm_*/
// country/city/language) and agg_version all accrue, so a new screen
// reads their full history.
package webstats

import (
	"context"
	"log"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// Mod returns the web-analytics module definition, its hooks bound to the
// store.
func Mod(s *store.Store) *module.Module {
	h := &hooks{s: s}
	return &module.Module{
		Key:         module.KeyWeb,
		Title:       "Web analytics",
		Tagline:     "Privacy-first web analytics on your own server.",
		Description: "Visitors, page views and the technology they arrive on — collected by a small web tag with client-generated ids, no cookies required, and no data ever leaving your server.",
		Why:         "The standard web-analytics numbers, self-hosted: how many people visit, what they read and which browsers, devices and app versions they use — without shipping your traffic to a third party.",
		// Page views and session beacons are events, and sessions count
		// events — web analytics cannot run without event analytics.
		Requires: []string{module.KeyEvents},
		Seeds: []models.BuiltinEvent{
			models.BuiltinEventPageView,
			models.BuiltinEventSessionEnd,
		},
		Routes: func(d module.RouteDeps) {
			d.Authed.GET("/reports/visitors", d.Gate, VisitorsReport(d.Store))
			d.Authed.GET("/reports/pages", d.Gate, PagesReport(d.Store))
			d.Authed.GET("/reports/technology", d.Gate, TechnologyReport(d.Store))
		},
		Hooks: &module.WorkerHooks{
			EventPreGuard:  h.EventPreGuard,
			EventPostGuard: h.EventPostGuard,
			Identify:       h.Identify,
			Prune:          h.Prune,
		},
		Indexes:      ensureIndexes,
		OnUserDelete: onUserDelete,
		Tools:        []tools.Tool{webTrafficTool(), webBreakdownTool()},
	}
}

// hooks is the worker-side integration (module.WorkerHooks). It carries a
// one-slot User-Agent parse memo: a track envelope's items share one queue
// item and therefore one parse. Hooks run concurrently — the tick
// processes several items at once — so the memo is locked.
type hooks struct {
	s          *store.Store
	memoMu     sync.Mutex
	techMemoId string
	techMemo   techDims
}

// EventPreGuard runs before the occurrence guard: it resolves the
// visitor identity, links the device to the item's main actor, and applies
// the session_end duration widening — the two writes that must survive
// redelivery despite the guard. The returned stamp puts the device and
// session on the stored occurrence; its State carries the derived
// visitorCtx to EventPostGuard so nothing is derived twice.
func (h *hooks) EventPreGuard(ctx context.Context, ec *module.EventContext) (module.EventStamp, error) {
	vc := h.resolveVisitor(ec)
	if vc.deviceId == "" {
		return module.EventStamp{}, nil
	}
	// Identify runs BEFORE the guard, so a redelivered item resumes a
	// crashed merge sweep instead of being swallowed by the early return.
	// ec.UserId is empty when user analytics is disabled — the worker never
	// resolves users then — so the merge never fires without its target.
	if ec.UserId != "" {
		if err := h.identify(ctx, ec.Scope, vc.deviceId, ec.UserId, ec.Timestamp); err != nil {
			return module.EventStamp{}, err
		}
	}
	// The duration beacon applies BEFORE the guard, like identify: repeated
	// beacons share the deterministic id and never pass the guard
	// again, but $max is idempotent by construction, so a later, wider
	// beacon must still widen the stored duration. The first beacon's
	// application (and the session doc's creation) happen behind the guard
	// in applyVisitor; this pre-guard $max is a no-op until the doc exists.
	if ec.EventKey == models.BuiltinSessionEnd && vc.sessionId != "" {
		if d, ok := durationSeconds(ec.Properties); ok {
			if _, err := h.s.Data(ec.Scope).C(store.ColVisitorSessions).UpdateByID(ctx,
				ec.Scope.Id(VisitorSessionId(vc.deviceId, vc.sessionId)),
				bson.M{"$max": bson.M{"duration_seconds": d}}); err != nil {
				return module.EventStamp{}, err
			}
		}
	}
	return module.EventStamp{DeviceId: vc.deviceId, SessionId: vc.sessionId, State: vc}, nil
}

// EventPostGuard moves the visitor accounting for one admitted
// occurrence — always behind the guard, exactly once.
func (h *hooks) EventPostGuard(ctx context.Context, ec *module.EventContext, stamp module.EventStamp) error {
	vc, ok := stamp.State.(visitorCtx)
	if !ok || vc.deviceId == "" {
		return nil
	}
	return h.applyVisitor(ctx, ec, vc)
}

// Identify handles the event-less identify paths: /ingest/user and
// the user-model record, when they named the device that sent them.
func (h *hooks) Identify(ctx context.Context, sc store.Scope, item *models.QueueItem, itemDeviceId, userId string, ts time.Time) error {
	if deviceId := visitorId(itemDeviceId, item.DeviceId); deviceId != "" {
		return h.identify(ctx, sc, deviceId, userId, ts)
	}
	return nil
}

// Prune removes one project's session documents past its retention
// window — the raw tier of web analytics, pruned like occurrences while
// devices and every agg_* stay forever. Runs whether or not the module is
// enabled: retention applies to stored data, not to screens.
func (h *hooks) Prune(ctx context.Context, sc store.Scope, cutoff time.Time) {
	if res, err := h.s.Data(sc).C(store.ColVisitorSessions).DeleteMany(ctx,
		bson.M{"last_seen": bson.M{"$lt": cutoff}}); err == nil && res.DeletedCount > 0 {
		log.Printf("webstats: pruned %d visitor sessions", res.DeletedCount)
	}
}

// ensureIndexes creates the module's collection indexes plus the
// partial occurrences index its merge sweep scans — partial because
// most deployments are backend-heavy and their occurrences carry no device
// at all. Run at startup for every registered module, enabled or not.
func ensureIndexes(ctx context.Context, db *mongo.Database) error {
	_, err := db.Collection(store.ColOccurrences).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "device_id", Value: 1}, {Key: "timestamp", Value: -1}},
		Options: options.Index().SetPartialFilterExpression(
			bson.M{"device_id": bson.M{"$exists": true}}),
	})
	if err != nil {
		return err
	}
	// Devices are read by linked user and by recency; range "new
	// visitor" counts read by first_seen.
	_, err = db.Collection(store.ColDevices).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "user_id", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "last_seen", Value: -1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "first_seen", Value: 1}}},
	})
	if err != nil {
		return err
	}
	// Session docs are read per day (reports), per device, per user
	// (deletion unlink), and pruned by last_seen.
	_, err = db.Collection(store.ColVisitorSessions).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "day", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "device_id", Value: 1}, {Key: "started", Value: -1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "user_id", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "last_seen", Value: 1}}},
	})
	if err != nil {
		return err
	}
	// Device-day markers are grouped per day range for distinct-visitor
	// counts, and read per device for the is-this-device-new check.
	_, err = db.Collection(store.ColAggDeviceDays).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "day", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "device_id", Value: 1}}},
	})
	if err != nil {
		return err
	}
	// Dimension buckets are read per dimension over a day range.
	_, err = db.Collection(store.ColAggDims).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "dim", Value: 1}, {Key: "day", Value: 1}},
	})
	return err
}

// onUserDelete unlinks the user's devices and un-stamps their sessions.
// Devices and the visitor aggregates survive — device-lens,
// pseudonymous — and a client still sending this user id afterwards can
// re-create and re-link. Runs whether or not the module is enabled: a
// deletion request reaches leftover data too.
func onUserDelete(ctx context.Context, s *store.Store, sc store.Scope, userId string) error {
	if _, err := s.Data(sc).C(store.ColDevices).UpdateMany(ctx,
		sc.Filter(bson.M{"user_id": userId}),
		bson.M{"$unset": bson.M{"user_id": "", "linked_at": ""}}); err != nil {
		return err
	}
	_, err := s.Data(sc).C(store.ColVisitorSessions).UpdateMany(ctx,
		sc.Filter(bson.M{"user_id": userId}),
		bson.M{"$unset": bson.M{"user_id": ""}})
	return err
}
