package worker

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/mixdive/mixdive/sources"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/config"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// The minute tick. Something outside the server — a Cloud Scheduler job, the
// clock service in compose.yaml, a cron line — calls POST /api/tick once a
// minute, and that request does all the work the ingest requests only
// store: it gives projects the built-in events of a new version, prunes past
// retention once an hour, finishes deletions, and processes the queue. All
// of it runs inside the request, so the server needs no clock and no CPU
// between requests.
const (
	// tickGap is how soon after the last tick started another may start. A
	// call sooner than that does nothing, so the endpoint can stay public:
	// calling it more often than the scheduler does changes nothing.
	tickGap = 50 * time.Second
	// tickBudget is how long one tick keeps working. Inside a minute, so a
	// tick normally ends before the next call arrives.
	tickBudget = 50 * time.Second
	// tickLease is how long a tick holds the lock. Longer than tickBudget
	// plus the item in flight at its end; a tick whose process died is
	// taken over once it has passed.
	tickLease = 2 * time.Minute
	// maintainBudget bounds the housekeeping, which runs first, so a
	// backlog can never starve it and it can never starve the backlog.
	maintainBudget = 15 * time.Second
	// sourcesBudget bounds reading connected sources (GitHub releases)
	// in one tick; what it does not reach waits for the next.
	sourcesBudget = 12 * time.Second
	// DrainParallel is how many items one tick processes at once. Processing
	// an item mostly waits on the database, so one process can keep many in
	// flight; the limit is what the database takes, not the CPU.
	DrainParallel = 16
	// pruneEvery spaces out retention pruning.
	pruneEvery = time.Hour
)

// TickReport says what one tick did. Ran is false when another tick holds
// the lock or the last one started less than tickGap ago.
type TickReport struct {
	Ran       bool
	Seeded    bool
	Pruned    bool
	Processed int
	Failed    int
}

// Tick runs one tick if none is running and the last started at least
// tickGap ago, and reports what it did. It is detached from the caller's
// cancellation and bounded by its own budget, so a scheduler that gives up
// waiting does not cut a tick short halfway through an item.
func (w *Worker) Tick(ctx context.Context) (TickReport, error) {
	ctx = context.WithoutCancel(ctx)
	now := time.Now().UTC()
	last, ok, err := w.claimTick(ctx, now)
	if err != nil || !ok {
		return TickReport{}, err
	}
	rep := TickReport{Ran: true}
	done := bson.M{}
	defer func() {
		done["lease_until"] = time.Now().UTC()
		if _, err := w.store.Platform(store.ColTicks).UpdateByID(context.Background(), models.TickId,
			bson.M{"$set": done}); err != nil {
			log.Printf("tick: release: %v", err)
		}
	}()

	mctx, cancel := context.WithTimeout(ctx, maintainBudget)
	if last.SeededVersion != config.Version {
		if err := w.seedProjects(mctx); err != nil {
			log.Printf("tick: seed built-in events: %v", err)
		} else {
			done["seeded_version"] = config.Version
			rep.Seeded = true
		}
	}
	if now.Sub(last.PrunedAt) >= pruneEvery {
		w.prune(mctx)
		// Stamped even when the budget cut it short: what is left is
		// pruned an hour later, not retried every minute.
		done["pruned_at"] = now
		rep.Pruned = true
	}
	w.Maintain(mctx)
	cancel()
	// Connected sources: a project's GitHub releases are read at most once
	// an hour, within their own short budget.
	sctx, scancel := context.WithTimeout(ctx, sourcesBudget)
	sources.SyncDue(sctx, w.store, nil)
	scancel()

	rep.Processed, rep.Failed, err = w.Drain(ctx, now.Add(tickBudget), DrainParallel)
	if err != nil {
		log.Printf("tick: drain: %v", err)
	}
	if rep.Processed+rep.Failed > 0 || rep.Seeded || rep.Pruned {
		log.Printf("tick: %d processed, %d failed, seeded %v, pruned %v",
			rep.Processed, rep.Failed, rep.Seeded, rep.Pruned)
	}
	return rep, err
}

// claimTick takes the tick lock when it is free and the last tick started at
// least tickGap ago, and returns the tick document as it was before. ok is
// false when the lock is taken or it is too soon: the filter then matches
// nothing, the upsert collides with the existing document, and MongoDB's
// unique _id makes exactly one of any number of racing callers win.
func (w *Worker) claimTick(ctx context.Context, now time.Time) (models.Tick, bool, error) {
	var last models.Tick
	err := w.store.Platform(store.ColTicks).FindOneAndUpdate(ctx,
		bson.M{"_id": models.TickId, "$and": []bson.M{
			{"$or": []bson.M{{"lease_until": bson.M{"$exists": false}}, {"lease_until": bson.M{"$lte": now}}}},
			{"$or": []bson.M{{"started_at": bson.M{"$exists": false}}, {"started_at": bson.M{"$lte": now.Add(-tickGap)}}}},
		}},
		bson.M{"$set": bson.M{"lease_until": now.Add(tickLease), "started_at": now}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.Before),
	).Decode(&last)
	switch {
	case err == nil:
		return last, true, nil
	case errors.Is(err, mongo.ErrNoDocuments):
		return models.Tick{}, true, nil // the very first tick: inserted
	case mongo.IsDuplicateKeyError(err):
		return models.Tick{}, false, nil
	default:
		return models.Tick{}, false, err
	}
}

// Maintain finishes the deletions and purges that have been asked for: the
// projects, organizations and collected data (platform.Runner), then every
// registered module's Maintain hook — enabled or not, like the Prune hooks:
// a user deletion finishes whatever the screens show. Each run is
// idempotent step by step, so one the budget cuts short is picked up where
// it stopped by the next tick.
func (w *Worker) Maintain(ctx context.Context) {
	w.run.Continue(ctx)
	for _, m := range w.reg.All() {
		if m.Hooks != nil && m.Hooks.Maintain != nil {
			m.Hooks.Maintain(ctx, w.reg)
		}
	}
}

// seedProjects upserts the enabled modules' built-in events into every
// project (idempotent) — how projects created before a built-in event
// existed pick it up. New projects are seeded when they are created.
func (w *Worker) seedProjects(ctx context.Context) error {
	cur, err := w.store.Platform(store.ColProjects).Find(ctx, bson.M{"deleting_at": bson.M{"$exists": false}},
		options.Find().SetProjection(bson.M{"_id": 1, "disabled_modules": 1}))
	if err != nil {
		return err
	}
	var projects []models.Project
	if err := cur.All(ctx, &projects); err != nil {
		return err
	}
	for i := range projects {
		p := &projects[i]
		if err := w.store.SeedBuiltinEvents(ctx, store.Scope{ProjectId: p.Id}, w.reg.SeedEvents(p.DisabledModules)); err != nil {
			return err
		}
	}
	return nil
}

// prune enforces each project's raw-data retention window (raw events and
// visitor sessions past the project's retention) and ages out the queue
// items and increment markers kept for the processing screens: processed
// items are kept 25 h, failed items 7 days. Entities, models and every
// aggregate are permanent.
func (w *Worker) prune(ctx context.Context) {
	if _, err := w.store.GetConfiguration(ctx); err != nil {
		return // not configured yet — nothing to prune
	}
	now := time.Now().UTC()
	cur, err := w.store.Platform(store.ColProjects).Find(ctx,
		bson.M{"deleting_at": bson.M{"$exists": false}},
		options.Find().SetProjection(bson.M{"_id": 1, "retention_days": 1}))
	if err != nil {
		log.Printf("tick: prune: %v", err)
		return
	}
	var projects []models.Project
	if err := cur.All(ctx, &projects); err != nil {
		log.Printf("tick: prune: %v", err)
		return
	}
	for i := range projects {
		p := &projects[i]
		sc := store.Scope{ProjectId: p.Id}
		cutoff := now.AddDate(0, 0, -p.Retention())
		if res, err := w.store.Data(sc).C(store.ColOccurrences).DeleteMany(ctx,
			bson.M{"timestamp": bson.M{"$lt": cutoff}}); err == nil && res.DeletedCount > 0 {
			log.Printf("tick: project %s: pruned %d raw occurrences older than %d days", p.Id, res.DeletedCount, p.Retention())
		}
		// Module prune hooks run for every registered module, enabled or
		// not: retention applies to stored data, not to screens — a
		// disabled module's leftover raw tier must still age out.
		for _, m := range w.reg.All() {
			if m.Hooks != nil && m.Hooks.Prune != nil {
				m.Hooks.Prune(ctx, sc, cutoff)
			}
		}
	}
	// Across every project: queue items and increment markers age out on
	// the same clock everywhere.
	_, _ = w.store.AllProjects(store.ColIncomingEvents).DeleteMany(ctx, bson.M{
		"status": models.QueueProcessed, "processed_at": bson.M{"$lt": now.Add(-25 * time.Hour)},
	})
	_, _ = w.store.AllProjects(store.ColIncomingEvents).DeleteMany(ctx, bson.M{
		"status": models.QueueFailed, "processed_at": bson.M{"$lt": now.Add(-7 * 24 * time.Hour)},
	})
	// Increment markers only need to outlive the queue items that could
	// redeliver them, so they share the failed items' 7-day horizon.
	_, _ = w.store.AllProjects(store.ColIncMarkers).DeleteMany(ctx, bson.M{
		"applied_at": bson.M{"$lt": now.Add(-7 * 24 * time.Hour)},
	})
}
