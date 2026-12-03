// Package queue implements the MongoDB-backed ingestion queue.
//
// An ingest request stores its raw body here and answers; that is all it
// does, so receiving stays one insert however much processing is behind.
// The minute tick (worker.Worker.Tick) claims the items oldest-first, each
// under a lease, and processes them: a failure released for a retry, or an
// item whose tick died, is claimed again once its lease runs out.
package queue

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// LeaseDuration is how long a claim holds an item before another process
// may reclaim it. Processing one item is normally sub-second; the lease only
// matters when a process dies or stalls mid-item — the expiry is then the
// retry delay, and processing idempotency (the occurrence guard) makes the
// rare overlap of a stuck process and its replacement safe.
const LeaseDuration = 60 * time.Second

// MaxAttempts is how many claims an item gets before a transient failure is
// recorded as permanent. Permanent errors (malformed payloads) never retry.
const MaxAttempts = 5

// Queue stores raw requests and hands out what is left to process, oldest
// first.
type Queue struct {
	store *store.Store
}

// New creates a Queue backed by the given store.
func New(s *store.Store) *Queue {
	return &Queue{store: s}
}

// Meta is the request-scoped context stamped onto every queue item at
// enqueue: the app version, the captured request headers and the
// envelope-level fields. All cheap string copies — storing parses nothing.
type Meta struct {
	AppVersion     string
	UserAgent      string
	AcceptLanguage string
	GeoCountry     string
	GeoCity        string
	DeviceId       string
	SessionId      string
	Context        []byte
}

// Enqueue persists a raw ingested request. kind names the payload shape:
// "event", "user", "entity", "track" or "item" (one batch member).
// The app and platform come from the resolved API key, never the payload.
func (q *Queue) Enqueue(ctx context.Context, kind string, app *models.App, meta Meta, body []byte) (*models.QueueItem, error) {
	items, err := q.EnqueueBatch(ctx, kind, app, meta, [][]byte{body})
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

// errNoProject refuses an app that belongs to no project: nothing may be
// enqueued unscoped.
var errNoProject = errors.New("queue: the app belongs to no project")

// applyMeta stamps the request context onto a queue item.
func applyMeta(item *models.QueueItem, meta Meta) {
	item.AppVersion = meta.AppVersion
	item.UserAgent = meta.UserAgent
	item.AcceptLanguage = meta.AcceptLanguage
	item.GeoCountry = meta.GeoCountry
	item.GeoCity = meta.GeoCity
	item.DeviceId = meta.DeviceId
	item.SessionId = meta.SessionId
	item.Context = meta.Context
}

// EnqueueBatch persists a batch of raw items in array order with one
// insert. Their ids are sorted UUIDs, generated in order, which is what the
// oldest-first claim sorts on — there is no shared sequence counter, so no
// one document that every request on the platform has to update.
func (q *Queue) EnqueueBatch(ctx context.Context, kind string, app *models.App, meta Meta, bodies [][]byte) ([]*models.QueueItem, error) {
	if len(bodies) == 0 {
		return nil, nil
	}
	if app.ProjectId == "" {
		return nil, errNoProject
	}
	now := time.Now().UTC()
	out := make([]*models.QueueItem, len(bodies))
	docs := make([]any, len(bodies))
	for i, body := range bodies {
		item := &models.QueueItem{
			Id:   models.NewId(),
			Kind: kind,
			// The project comes off the app the API key resolved to —
			// server-side, like the app and platform, and never from the
			// payload.
			AppId:      app.Id,
			ProjectId:  app.ProjectId,
			Platform:   app.Platform,
			Body:       body,
			Status:     models.QueueWaiting,
			ReceivedAt: now,
		}
		applyMeta(item, meta)
		out[i], docs[i] = item, item
	}
	if _, err := q.store.Data(store.Scope{ProjectId: app.ProjectId}).C(store.ColIncomingEvents).InsertMany(ctx, docs,
		options.InsertMany().SetOrdered(true)); err != nil {
		return nil, err
	}
	return out, nil
}

// ClaimOldest atomically claims the oldest claimable item under a
// LeaseDuration lease — oldest by id, a sorted UUID: to the millisecond
// across processes, exact within one. Returns nil when nothing is
// claimable.
//
// The claim is one findAndModify: MongoDB's document-level atomicity is the
// mutual exclusion, so two claimers — two goroutines, two containers — can
// never lease the same item at once. An item whose lease has expired (its
// process died, stalled, or released it for retry) is claimable again;
// nothing else ever hands an item out twice.
//
// TODO: claiming one-by-one is correct but chatty; batch claims would lease
// several items per round trip.
func (q *Queue) ClaimOldest(ctx context.Context) (*models.QueueItem, error) {
	now := time.Now().UTC()
	// Across every project: the queue is one line for the platform.
	res := q.store.AllProjects(store.ColIncomingEvents).FindOneAndUpdate(ctx,
		bson.M{
			"status": models.QueueWaiting,
			"$or": []bson.M{
				{"lease_until": bson.M{"$exists": false}},
				{"lease_until": bson.M{"$lte": now}},
			},
		},
		bson.M{
			"$set": bson.M{"lease_until": now.Add(LeaseDuration)},
			"$inc": bson.M{"attempts": 1},
		},
		options.FindOneAndUpdate().
			SetSort(bson.D{{Key: "_id", Value: 1}}).
			SetReturnDocument(options.After),
	)
	var item models.QueueItem
	if err := res.Decode(&item); err != nil {
		if err == mongo.ErrNoDocuments {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// Release returns a claimed item to the queue for a later retry after a
// transient failure: the lease is re-dated `delay` into the future, so the
// item becomes claimable again then — by any instance. Status stays waiting;
// only Resolve ever moves an item out of the queue.
func (q *Queue) Release(ctx context.Context, item *models.QueueItem, delay time.Duration, lastErr string) error {
	update := bson.M{"lease_until": time.Now().UTC().Add(delay)}
	if lastErr != "" {
		update["last_error"] = lastErr
	}
	_, err := q.items(item).UpdateByID(ctx, item.Id, bson.M{"$set": update})
	return err
}

// items is the queue collection seen through the item's own project — every
// write after the claim stays inside it.
func (q *Queue) items(item *models.QueueItem) *store.Coll {
	return q.store.Data(store.Scope{ProjectId: item.ProjectId}).C(store.ColIncomingEvents)
}

// counterId is the id of a project's lifetime processed/failed totals in the
// counters collection.
func counterId(projectId string) string { return "queue|" + projectId }

// Resolve marks a claimed item processed or failed, stamping processed_at
// (drives the processing-rate stat on Settings → Storage).
// This is the only way an item leaves the waiting pool: incoming events are
// deleted only after processing resolved them — successes are pruned 25 h
// later and failures after 7 days (the tick's pruning), kept that long solely
// for the observability screens (Settings → Storage and Logs), never
// re-claimed.
// The captured request headers are scrubbed here: once an item is
// resolved — either way — the raw User-Agent/Accept-Language strings have
// served their purpose, so the only window they exist in is the in-flight
// queue latency, not the 25h/7d the resolved document is kept. The lease
// bookkeeping is scrubbed with them; attempts stay for observability.
func (q *Queue) Resolve(ctx context.Context, item *models.QueueItem, status models.QueueStatus, failReason string) error {
	update := bson.M{"status": status, "processed_at": time.Now().UTC()}
	if failReason != "" {
		update["fail_reason"] = failReason
	}
	// Only a waiting item resolves, so the project's totals below move once
	// per item even if a stalled process and its replacement both finish it.
	res, err := q.items(item).UpdateOne(ctx, bson.M{"_id": item.Id, "status": models.QueueWaiting}, bson.M{
		"$set":   update,
		"$unset": bson.M{"user_agent": "", "accept_language": "", "lease_until": "", "last_error": ""},
	})
	if err != nil || res.ModifiedCount == 0 || item.ProjectId == "" {
		return err
	}
	field := "processed"
	if status == models.QueueFailed {
		field = "failed"
	}
	inc := func() error {
		_, err := q.store.Platform(store.ColCounters).UpdateByID(ctx, counterId(item.ProjectId),
			bson.M{"$inc": bson.M{field: int64(1)}}, options.Update().SetUpsert(true))
		return err
	}
	// Two items of a new project resolving at once both insert the totals
	// document; the refused one applied nothing and runs again.
	if err = inc(); err != nil && mongo.IsDuplicateKeyError(err) {
		err = inc()
	}
	return err
}

// ResetTotals forgets a project's lifetime totals — part of deleting its
// collected data, so the pipeline starts from zero like every report.
func (q *Queue) ResetTotals(ctx context.Context, projectId string) error {
	_, err := q.store.Platform(store.ColCounters).DeleteOne(ctx, bson.M{"_id": counterId(projectId)})
	return err
}

// Stats are the counters shown on Settings → Storage.
type Stats struct {
	Waiting        int64 `json:"waiting"`
	OldestAgeSecs  int64 `json:"oldest_age_seconds"` // -1 when the queue is empty
	RatePerMin     int64 `json:"rate_per_min"`       // items resolved per minute (5-min window)
	Processed24h   int64 `json:"processed_24h"`
	Failed24h      int64 `json:"failed_24h"`
	ReceivedTotal  int64 `json:"received_total"` // processed + failed + waiting — survives queue pruning
	ProcessedTotal int64 `json:"processed_total"`
	FailedTotal    int64 `json:"failed_total"`
}

// Waiting counts one project's items not yet resolved — leased ones
// included, since a lease keeps an item waiting until Resolve.
func (q *Queue) Waiting(ctx context.Context, sc store.Scope) (int64, error) {
	return q.store.Data(sc).C(store.ColIncomingEvents).CountDocuments(ctx,
		bson.M{"status": models.QueueWaiting})
}

// GetStats gathers one project's Settings → Storage queue counters.
func (q *Queue) GetStats(ctx context.Context, sc store.Scope) (*Stats, error) {
	col := q.store.Data(sc).C(store.ColIncomingEvents)
	now := time.Now().UTC()
	var st Stats
	var err error
	if st.Waiting, err = q.Waiting(ctx, sc); err != nil {
		return nil, err
	}
	st.OldestAgeSecs = -1
	if st.Waiting > 0 {
		var oldest models.QueueItem
		err = col.FindOne(ctx, bson.M{"status": models.QueueWaiting},
			options.FindOne().SetSort(bson.D{{Key: "_id", Value: 1}})).Decode(&oldest)
		if err == nil {
			st.OldestAgeSecs = int64(now.Sub(oldest.ReceivedAt).Seconds())
		}
	}
	day := now.Add(-24 * time.Hour)
	if st.Processed24h, err = col.CountDocuments(ctx, bson.M{"status": models.QueueProcessed, "received_at": bson.M{"$gte": day}}); err != nil {
		return nil, err
	}
	if st.Failed24h, err = col.CountDocuments(ctx, bson.M{"status": models.QueueFailed, "received_at": bson.M{"$gte": day}}); err != nil {
		return nil, err
	}
	window := 5 * time.Minute
	resolved, err := col.CountDocuments(ctx, bson.M{
		"status":       bson.M{"$in": []models.QueueStatus{models.QueueProcessed, models.QueueFailed}},
		"processed_at": bson.M{"$gte": now.Add(-window)},
	})
	if err != nil {
		return nil, err
	}
	st.RatePerMin = resolved / int64(window.Minutes())
	// Lifetime totals from the project's counter, which Resolve moves once
	// per item and queue pruning never touches; received is derived so the
	// pipeline chips always add up.
	var totals struct {
		Processed int64 `bson:"processed"`
		Failed    int64 `bson:"failed"`
	}
	err = q.store.Platform(store.ColCounters).FindOne(ctx, bson.M{"_id": counterId(sc.ProjectId)}).Decode(&totals)
	if err != nil && err != mongo.ErrNoDocuments {
		return nil, err
	}
	st.ProcessedTotal, st.FailedTotal = totals.Processed, totals.Failed
	st.ReceivedTotal = st.ProcessedTotal + st.FailedTotal + st.Waiting
	return &st, nil
}
