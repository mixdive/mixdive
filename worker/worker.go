// Package worker applies queue items to events, models, entities, users,
// occurrences and aggregates.
//
// It runs no loop and starts no goroutine that outlives a request. The ingest
// requests only store what they receive; the minute tick — POST /api/tick,
// called once a minute by whatever scheduler the installation has — does
// the processing and the housekeeping (Tick). Receiving therefore never
// waits on processing, and one binary runs the same way on a VM and on a
// server that only gets CPU while it answers a request.
//
// Processing is at-least-once. Every counter an occurrence moves hangs off
// one guard: the occurrence upsert keyed by its id. A re-delivered queue
// item — or a client retry carrying the same id — updates the stored
// occurrence and moves nothing. Model records carry no counters at all, which
// is what makes them idempotent without an id.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// Worker applies queue items. One per process, shared by every request.
type Worker struct {
	store *store.Store
	queue *queue.Queue
	// reg is the feature-module registry: modules plug their worker hooks
	// in through it, and the inline gates below consult it for each
	// module's enabled state.
	reg *module.Registry

	// run finishes project deletions and data purges.
	run *platform.Runner

	// tickHook runs in every tick between the housekeeping and the queue
	// (SetTickHook); nil except in demo mode.
	tickHook func(ctx context.Context)
}

// SetTickHook installs a function every tick runs after its housekeeping
// and before it processes the queue, bounded like the housekeeping. Demo
// mode sends its sample company's traffic through it, so each tick
// processes the minute that just passed. Set it before the first tick.
func (w *Worker) SetTickHook(f func(ctx context.Context)) { w.tickHook = f }

// New creates a Worker.
func New(s *store.Store, q *queue.Queue, reg *module.Registry) *Worker {
	return &Worker{
		store: s, queue: q, reg: reg,
		run: &platform.Runner{S: s, Reg: reg, Q: q},
	}
}

// enabled reports whether a feature module is enabled in the item's
// project, from the store's 30 s project cache. A project that cannot be
// read reads as all-enabled; process refuses items of a project that no
// longer exists before anything gets here.
func (w *Worker) enabled(ctx context.Context, sc store.Scope, key string) bool {
	return !w.store.ModuleDisabled(ctx, sc, key)
}

// hookModules returns the modules enabled in the project that carry worker
// hooks.
func (w *Worker) hookModules(ctx context.Context, sc store.Scope) []*module.Module {
	var out []*module.Module
	for _, m := range w.reg.All() {
		if m.Hooks != nil && w.enabled(ctx, sc, m.Key) {
			out = append(out, m)
		}
	}
	return out
}

// identifyHooks runs every enabled module's Identify hook — the event-less
// identify paths. With user analytics disabled the callers never get
// here, and with web analytics disabled the loop finds no hooks: an
// identify is only meaningful while both sides of the link exist.
func (w *Worker) identifyHooks(ctx context.Context, sc store.Scope, item *models.QueueItem, itemDeviceId, userId string, ts time.Time) error {
	for _, m := range w.hookModules(ctx, sc) {
		if m.Hooks.Identify == nil {
			continue
		}
		if err := m.Hooks.Identify(ctx, sc, item, itemDeviceId, userId, ts); err != nil {
			return err
		}
	}
	return nil
}

// ---- processing the queue ----

// Drain claims the oldest claimable items and applies them, parallel at a
// time, until nothing is claimable or until has passed — how the tick
// processes the queue. Items released for a delayed retry, and items another process
// holds a live lease on, are left for a later drain. The items in flight at
// the deadline finish, bounded by their lease. A claim error stops the
// drain and is returned.
func (w *Worker) Drain(ctx context.Context, until time.Time, parallel int) (processed, failed int, err error) {
	if parallel < 1 {
		parallel = 1
	}
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		stopped bool
	)
	for i := 0; i < parallel; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(until) && ctx.Err() == nil {
				mu.Lock()
				done := stopped
				mu.Unlock()
				if done {
					return
				}
				item, cerr := w.queue.ClaimOldest(ctx)
				if cerr != nil || item == nil {
					mu.Lock()
					if cerr != nil && err == nil {
						err = cerr
					}
					stopped = true
					mu.Unlock()
					return
				}
				out := w.handle(ctx, item)
				mu.Lock()
				switch out {
				case outcomeProcessed:
					processed++
				case outcomeFailed:
					failed++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return processed, failed, err
}

// outcome of processing one claimed item.
type outcome int

const (
	outcomeProcessed outcome = iota + 1 // resolved processed
	outcomeFailed                       // resolved failed (permanent, or attempts exhausted)
	outcomeReleased                     // transient failure, released for a later retry
)

// handle processes one item its caller holds the lease on and settles it.
// The item's writes run on a context detached from the caller's
// cancellation and bounded by the lease duration: a shutdown mid-item lets
// the item finish cleanly instead of poisoning it with context-cancelled
// errors, while a genuinely stuck item cannot hold anything hostage longer
// than its lease anyway.
func (w *Worker) handle(ctx context.Context, item *models.QueueItem) outcome {
	procCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queue.LeaseDuration)
	defer cancel()
	if err := w.process(procCtx, item); err != nil {
		return w.settle(procCtx, item, err)
	}
	_ = w.queue.Resolve(procCtx, item, models.QueueProcessed, "")
	return outcomeProcessed
}

// settle decides what a processing error means for the claimed item.
// Permanent errors — procErr: malformed payloads, unknown kinds — fail the
// item immediately; retrying them could never succeed. Anything else is
// treated as transient (typically the database blinking) and the item is
// released for a delayed retry until MaxAttempts is exhausted. Processing is
// idempotent (the occurrence guard), so a retried item that half-applied
// moves nothing twice.
func (w *Worker) settle(ctx context.Context, item *models.QueueItem, procError error) outcome {
	var pe procErr
	permanent := errors.As(procError, &pe)
	if permanent || item.Attempts >= queue.MaxAttempts {
		reason := procError.Error()
		if !permanent {
			reason = fmt.Sprintf("gave up after %d attempts: %v", item.Attempts, procError)
		}
		_ = w.queue.Resolve(ctx, item, models.QueueFailed, reason)
		return outcomeFailed
	}
	_ = w.queue.Release(ctx, item, retryDelay(item.Attempts), procError.Error())
	return outcomeReleased
}

// retryDelay backs off linearly with the attempt count, capped at two
// minutes: a blinking database gains nothing from being hammered.
func retryDelay(attempts int) time.Duration {
	d := time.Duration(attempts) * 15 * time.Second
	if d > 2*time.Minute {
		return 2 * time.Minute
	}
	return d
}

// process applies one raw request. Malformed JSON marks the item failed —
// visible in Settings → Logs — and never touches a report.
func (w *Worker) process(ctx context.Context, item *models.QueueItem) error {
	// The project this item was ingested into (models.Project), read from
	// the queue item's own stamp — never from a live lookup, so a key
	// moved between projects never re-attributes what it already sent. A
	// project deleted since is gone with its data: its items fail.
	if item.ProjectId == "" {
		return procErr("the item belongs to no project")
	}
	if _, err := w.store.Project(ctx, item.ProjectId); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return procErr("the project was deleted")
		}
		return err
	}
	sc := store.Scope{ProjectId: item.ProjectId}
	switch item.Kind {
	case "track":
		return w.processTrack(ctx, sc, item)
	case "user":
		// The flat profile endpoint belongs to the user-analytics module
		// (its wire shape is the module's own): the first enabled provider
		// applies it, then every module's Identify runs — the event-less
		// identify path. No provider (user analytics off) means the
		// payload is accepted and ignored.
		for _, m := range w.hookModules(ctx, sc) {
			if m.Hooks.ProcessUserItem == nil {
				continue
			}
			userId, itemDeviceId, err := m.Hooks.ProcessUserItem(ctx, sc, item)
			if err != nil {
				return err
			}
			return w.identifyHooks(ctx, sc, item, itemDeviceId, userId, item.ReceivedAt)
		}
		return nil
	// "event" and "entity" are the single-item endpoints and "item" is a
	// member of a batch envelope; all three are one item, discriminated by
	// its own fields.
	case "event", "entity", "item":
		var p itemPayload
		if err := json.Unmarshal(item.Body, &p); err != nil {
			return errMalformed(err)
		}
		p.fallbackId = derivedId(item, 0)
		return w.processItem(ctx, sc, item, &p, nil)
	default:
		return errBadKind(item.Kind)
	}
}

// ---- wire payloads (docs/ingest-api.md) ----

// userRef is one related user and the role that says why.
type userRef struct {
	Id   models.WireId `json:"id"`
	Role string        `json:"role,omitempty"`
}

// modelRef points at an entity an item touches but does not describe.
type modelRef struct {
	Model string        `json:"model"`
	Id    models.WireId `json:"id"`
}

// itemPayload is one wire item. It is an event when it carries event/
// event_key, a model record when it carries model — carrying both or
// neither is malformed.
type itemPayload struct {
	Event    string `json:"event,omitempty"`
	EventKey string `json:"event_key,omitempty"` // original name, still required on /ingest/event
	Model    string `json:"model,omitempty"`

	// Id is the item's own identity: the occurrence id for an event,
	// the entity id for a model record. Absent means the server generates
	// one. OccurrenceId is the older alias Id supersedes. Every id
	// field decodes through models.WireId: a string or a number,
	// trimmed once, here, for every path that reads it.
	Id           models.WireId `json:"id,omitempty"`
	OccurrenceId models.WireId `json:"occurrence_id,omitempty"`

	UserId models.WireId `json:"user_id,omitempty"`
	Users  []userRef     `json:"users,omitempty"`
	Models []modelRef    `json:"models,omitempty"`

	Timestamp  *time.Time     `json:"timestamp,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
	Data       map[string]any `json:"data,omitempty"`

	// The measures. Count is decoded as a float so a
	// fractional value degrades to the default of 1 instead of failing the
	// item; measures() normalizes all three. On a model record they are
	// accepted and ignored — a record moves no counter.
	Count    float64 `json:"count,omitempty"`
	Sum      float64 `json:"sum,omitempty"`
	Duration float64 `json:"duration,omitempty"`

	// DataInc adds to numeric data fields server-side; IncId is the
	// increment's idempotency id (docs/ingest-api.md). Only model records
	// carry them — on an event both are ignored.
	DataInc map[string]float64 `json:"data_inc,omitempty"`
	IncId   models.WireId      `json:"inc_id,omitempty"`

	// Item-level collection fields (device, session, context): they
	// override the envelope-level values stamped on the queue item. On a
	// model record they are accepted and ignored, except that a user
	// record's device_id identifies.
	DeviceId  models.WireId   `json:"device_id,omitempty"`
	SessionId models.WireId   `json:"session_id,omitempty"`
	Context   json.RawMessage `json:"context,omitempty"`

	// fallbackId is the id the item gets when it carries none of its own:
	// derived from the queue item and the item's position in it
	// (derivedId), never from the payload.
	fallbackId string
}

// maxIdLen caps an item's own client-supplied id — occurrence ids, entity
// ids (a UUID is 36 chars). An oversized id is ignored and the server
// generates one rather than failing the item. Related user ids are NOT
// capped: the contract sets no length rule for them, and dropping one would
// silently turn an identified occurrence anonymous.
const maxIdLen = 128

// maxEntityUsers bounds the user list kept on an entity document. Model
// records name owners, not crowds — a client sending more is misusing the
// field, and event-borne relations are counted, not listed.
// TODO: the cap is per payload; the stored array can still grow across
// many records, and there is no cumulative cap yet.
const maxEntityUsers = 16

// processTrack expands one /ingest/track envelope. Every event in the call is
// related to every model record in the call — that grouping exists only
// here, which is why the envelope is enqueued whole rather than split.
//
// Items succeed or fail individually: one malformed item does not stop its
// siblings, and the queue item is reported failed listing only what failed.
func (w *Worker) processTrack(ctx context.Context, sc store.Scope, item *models.QueueItem) error {
	// Items are decoded one at a time, not as one []itemPayload: a JSON type
	// error anywhere in the array — a string where properties belongs — makes
	// a single Unmarshal fail for the whole envelope, which would take the
	// valid siblings down with it and break the per-item isolation above.
	var env struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(item.Body, &env); err != nil {
		return errMalformed(err)
	}
	if len(env.Items) == 0 {
		return errMalformed(nil)
	}
	parsed := make([]*itemPayload, len(env.Items))
	failures := make([]string, 0, len(env.Items))
	fail := func(i int, err error) {
		failures = append(failures, fmt.Sprintf("item %d: %v", i, err))
	}
	for i, raw := range env.Items {
		var p itemPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			fail(i, errMalformed(err))
			continue
		}
		p.fallbackId = derivedId(item, i)
		parsed[i] = &p
	}

	// The model records of this call, as references every event in it picks
	// up. Ids are resolved here, before anything is written, so a record
	// that omitted its id is referenced by the very id it will be stored
	// under — the generated id must not differ between the two passes.
	var sameCall []modelRef
	for _, p := range parsed {
		if p == nil {
			continue
		}
		m := strings.TrimSpace(p.Model)
		// The built-in user model is a profile, not an entity: it is related
		// through user_id/users and never becomes a reference. An item
		// that also carries an event is malformed and rejected below — it
		// must not leak a reference into its siblings first.
		if m == "" || m == models.UserModelKey || p.Event != "" || p.EventKey != "" {
			continue
		}
		p.Id = models.WireId(itemId(p))
		sameCall = append(sameCall, modelRef{Model: m, Id: p.Id})
	}
	for i, p := range parsed {
		if p == nil {
			continue // already reported as a decode failure
		}
		if err := w.processItem(ctx, sc, item, p, sameCall); err != nil {
			fail(i, err)
		}
	}
	if len(failures) > 0 {
		return procErr(fmt.Sprintf("%d of %d items failed — %s",
			len(failures), len(env.Items), strings.Join(failures, "; ")))
	}
	return nil
}

// processItem applies one event occurrence or one model record. sameCall
// carries the model records that arrived alongside it; it is nil for
// every endpoint that carries a single independent item.
func (w *Worker) processItem(ctx context.Context, sc store.Scope, item *models.QueueItem, p *itemPayload, sameCall []modelRef) error {
	eventKey := strings.TrimSpace(p.Event)
	if eventKey == "" {
		eventKey = strings.TrimSpace(p.EventKey)
	}
	modelKey := strings.TrimSpace(p.Model)
	switch {
	case eventKey != "" && modelKey != "":
		return procErr("malformed payload: item carries both event and model")
	case eventKey != "":
		return w.processEvent(ctx, sc, item, p, eventKey, sameCall)
	case modelKey != "":
		return w.processRecord(ctx, sc, item, p, modelKey)
	default:
		return errMalformed(nil)
	}
}

// processRecord normalizes one model record and dispatches it to its
// owning module: the built-in user model routes to the user-analytics
// module's profile write path, everything else to the data-models
// module. No enabled provider means the record is accepted and ignored.
// Ids and relations are wire concerns, so the core resolves them
// once here — like processEvent does for occurrences.
func (w *Worker) processRecord(ctx context.Context, sc store.Scope, item *models.QueueItem, p *itemPayload, modelKey string) error {
	ts := item.ReceivedAt
	if p.Timestamp != nil {
		ts = p.Timestamp.UTC()
	}
	if modelKey == models.UserModelKey {
		// Unlike every other item id, a user id is never generated:
		// Mixdive does not invent user ids. The module
		// rejects an empty one.
		userId := string(p.Id)
		if userId == "" {
			userId = string(p.UserId)
		}
		rc := &module.RecordContext{
			Item: item, Scope: sc, ModelKey: modelKey, EntityId: userId,
			Data: p.Data, DataInc: p.DataInc, IncId: string(p.IncId),
			DeviceId: string(p.DeviceId), Timestamp: ts,
		}
		for _, m := range w.hookModules(ctx, sc) {
			if m.Hooks.ProcessUserRecord == nil {
				continue
			}
			if err := m.Hooks.ProcessUserRecord(ctx, rc); err != nil {
				return err
			}
			// A user record carrying a device id identifies, exactly like
			// the flat endpoint — one write path, one identify rule.
			return w.identifyHooks(ctx, sc, item, string(p.DeviceId), userId, ts)
		}
		return nil
	}
	// Data models off: the record — its parse errors included — is
	// accepted and ignored before anything is normalized.
	if !w.enabled(ctx, sc, module.KeyEntities) {
		return nil
	}
	refs, err := resolveRefs(p.Models, nil)
	if err != nil {
		return err
	}
	rc := &module.RecordContext{
		Item: item, Scope: sc, ModelKey: modelKey, EntityId: itemId(p),
		Data: p.Data, DataInc: p.DataInc, IncId: string(p.IncId),
		Refs: refs, DeviceId: string(p.DeviceId), Timestamp: ts,
	}
	// Users named on a record are its owners — stored only while user
	// analytics is on, the same rule as occurrences.
	if w.enabled(ctx, sc, module.KeyUsers) {
		rc.Users = resolveUsers(p)
	}
	for _, m := range w.hookModules(ctx, sc) {
		if m.Hooks.ProcessRecord == nil {
			continue
		}
		return m.Hooks.ProcessRecord(ctx, rc)
	}
	return nil
}

// ---- events ----

func (w *Worker) processEvent(ctx context.Context, sc store.Scope, item *models.QueueItem, p *itemPayload, eventKey string, sameCall []modelRef) error {
	// Event analytics off: the item is accepted and ignored — no
	// registration, no occurrence, no counter. Dependent modules (web
	// analytics requires events) are forced off with it, so no hook below
	// loses its input.
	if !w.enabled(ctx, sc, module.KeyEvents) {
		return nil
	}
	ts := item.ReceivedAt
	if p.Timestamp != nil {
		// TODO: clamp client timestamps outside a trust window.
		ts = p.Timestamp.UTC()
	}

	// User analytics off: the occurrence stores no user relation at
	// all — Mixdive tracks no individuals — so every user-derived read is
	// empty by construction and the identity merge never finds an actor.
	var users []models.OccurrenceUser
	if w.enabled(ctx, sc, module.KeyUsers) {
		users = resolveUsers(p)
	}
	// Data models off: references are accepted and ignored — nothing
	// stored, nothing materialized, no counter moved.
	var refs []models.ModelRef
	if w.enabled(ctx, sc, module.KeyEntities) {
		var err error
		refs, err = resolveRefs(p.Models, sameCall)
		if err != nil {
			return err
		}
	}

	// Store the raw occurrence (the retention window applies). Its id
	// prefers the client-supplied id, then the deprecated occurrence_id
	// alias, then a generated sorted UUID.
	eventCount, sum, duration := measures(p)
	occ := models.Occurrence{
		// The occurrence id is project-scoped: it may be client-supplied,
		// and two projects retrying the same id must not share a document —
		// which would let one project's replay silently suppress another's
		// counters through the guard below.
		Id:         sc.Id(itemId(p)),
		ProjectId:  sc.ProjectId,
		EventKey:   eventKey,
		Users:      users,
		Models:     refs,
		AppId:      item.AppId,
		Platform:   item.Platform,
		Version:    item.AppVersion,
		Sum:        sum,
		Duration:   duration,
		Properties: p.Properties,
		Timestamp:  ts,
	}
	if eventCount > 1 {
		occ.Count = eventCount // absent means 1
	}
	// The first actor is mirrored into the scalar user_id so every index,
	// query and screen that reads one user keeps working. An
	// occurrence relating only non-actors falls back to its first user
	// rather than reading as anonymous.
	for _, u := range users {
		if occ.UserId == "" || models.ActorRole(u.Role) == models.RoleActor {
			occ.UserId = u.Id
		}
		if models.ActorRole(u.Role) == models.RoleActor {
			break
		}
	}
	// Module pre-guard hooks, in registry order: each enabled module
	// with worker hooks sees the item before the occurrence guard — event
	// auto-registration and property collection (idempotent upserts a
	// replayed occurrence must still refresh), then the web-analytics
	// module's visitor identity, device→actor link and session_end
	// $max widening — the writes that must survive redelivery despite
	// the guard. A returned stamp puts the device and session on the stored
	// occurrence; its opaque State rides along to the post-guard call so
	// nothing is derived twice.
	ec := &module.EventContext{
		Item:       item,
		Scope:      sc,
		EventKey:   eventKey,
		UserId:     occ.UserId,
		Users:      users,
		Refs:       refs,
		Count:      eventCount,
		Sum:        sum,
		Duration:   duration,
		Properties: p.Properties,
		DeviceId:   string(p.DeviceId),
		SessionId:  string(p.SessionId),
		Context:    p.Context,
		Timestamp:  ts,
	}
	hookMods := w.hookModules(ctx, sc)
	// Property links: references the item's own properties make — a
	// property an admin linked to a model names one of its entities. Merged
	// before any hook runs or the occurrence is stored, so the stored
	// occurrence, the entity counters and every screen read one list, and
	// a linked property relates exactly like a models reference would.
	if w.enabled(ctx, sc, module.KeyEntities) {
		for _, m := range hookMods {
			if m.Hooks.EventRefs == nil {
				continue
			}
			extra, err := m.Hooks.EventRefs(ctx, ec)
			if err != nil {
				return err
			}
			ec.Refs = mergeRefs(ec.Refs, extra)
		}
		occ.Models = ec.Refs
	}
	stamps := make([]module.EventStamp, len(hookMods))
	for i, m := range hookMods {
		if m.Hooks.EventPreGuard == nil {
			continue
		}
		stamp, err := m.Hooks.EventPreGuard(ctx, ec)
		if err != nil {
			return err
		}
		stamps[i] = stamp
		if occ.DeviceId == "" && stamp.DeviceId != "" {
			occ.DeviceId, occ.SessionId = stamp.DeviceId, stamp.SessionId
		}
	}
	res, err := w.store.Data(sc).C(store.ColOccurrences).ReplaceOne(ctx,
		bson.M{"_id": occ.Id}, occ, options.Replace().SetUpsert(true))
	if err != nil {
		return err
	}
	// At-least-once idempotency guard: the replace only inserts
	// the first time this id is processed. A queue re-delivery — or a client
	// retry carrying the same id — matches the existing document, so the
	// stored occurrence is corrected while every counter below is skipped.
	// Aggregates are applied exactly once per acknowledged occurrence.
	//
	// TODO: the guard fires before the counters, so a crash between them
	// permanently skips this occurrence's counters. Each collection's writes
	// are grouped into one bulk call below to shrink that window; a durable
	// fix needs a two-phase applied marker.
	if res.UpsertedCount == 0 {
		return nil
	}
	// Module post-guard hooks, in registry order: the events module's
	// daily and per-version buckets, the web-analytics visitor accounting,
	// the user-analytics per-user counters and profile bounds, the
	// data-models entity counters. Always behind the guard above — exactly
	// once per acknowledged occurrence.
	for i, m := range hookMods {
		if m.Hooks.EventPostGuard == nil {
			continue
		}
		if err := m.Hooks.EventPostGuard(ctx, ec, stamps[i]); err != nil {
			return err
		}
	}
	return nil
}

// ---- shared item helpers ----

// maxCount caps an event item's count measure: a value above it —
// almost certainly a unit mistake, milliseconds sent as a count — reads as
// the default 1 rather than poisoning every counter it touches.
const maxCount = 1_000_000

// measures normalizes an event item's measures: count is
// how many times the event happened — a positive whole number, anything else
// reads as 1 — sum is any number, and duration is non-negative seconds.
func measures(p *itemPayload) (count int64, sum, duration float64) {
	count = 1
	if p.Count > 1 && p.Count <= maxCount && p.Count == math.Trunc(p.Count) {
		count = int64(p.Count)
	}
	if p.Duration > 0 {
		duration = p.Duration
	}
	return count, p.Sum, duration
}

// itemId resolves an item's identity: the client id, then the deprecated
// occurrence_id alias, then the id derived from its queue item. An id past
// the cap is ignored rather than failing the item.
func itemId(p *itemPayload) string {
	// Both candidates arrive trimmed (models.WireId) — the same
	// normalization resolveRefs' ids got, so an id stored one way is never
	// referenced another, which would split one entity into a data-only and
	// a counter-only document.
	for _, candidate := range []models.WireId{p.Id, p.OccurrenceId} {
		if candidate != "" && len(candidate) <= maxIdLen {
			return string(candidate)
		}
	}
	if p.fallbackId != "" {
		return p.fallbackId
	}
	return models.NewId()
}

// derivedId is the id of the item at position pos of a queue item when the
// client sent none: "<queue item id>:<pos>". The same queue item always
// yields the same ids, so processing it again — a retry after a failure
// halfway, or the tick taking over from a request that died — lands on the
// occurrences it already wrote, and the guard keeps every counter from
// moving twice. A generated id would count those events again.
func derivedId(item *models.QueueItem, pos int) string {
	if item.Id == "" {
		return "" // not a stored queue item: itemId generates one
	}
	return item.Id + ":" + strconv.Itoa(pos)
}

// resolveUsers merges the user_id shorthand with the users list, normalizes
// roles and drops duplicates, preserving arrival order.
func resolveUsers(p *itemPayload) []models.OccurrenceUser {
	out := make([]models.OccurrenceUser, 0, len(p.Users)+1)
	seen := make(map[string]bool, len(p.Users)+1)
	add := func(id, role string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		role = models.ActorRole(strings.TrimSpace(role))
		if seen[role+"|"+id] {
			return
		}
		seen[role+"|"+id] = true
		out = append(out, models.OccurrenceUser{Id: id, Role: role})
	}
	add(string(p.UserId), "")
	for _, u := range p.Users {
		add(string(u.Id), u.Role)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// resolveRefs merges an item's explicit model references with the model
// records that arrived in the same track call, dropping duplicates. A
// reference naming the built-in user model is rejected — users relate through
// user_id/users, never as entities.
func resolveRefs(explicit, sameCall []modelRef) ([]models.ModelRef, error) {
	out := make([]models.ModelRef, 0, len(explicit)+len(sameCall))
	seen := make(map[string]bool, len(explicit)+len(sameCall))
	for _, r := range append(append([]modelRef{}, explicit...), sameCall...) {
		model := strings.TrimSpace(r.Model)
		id := string(r.Id) // trimmed at decode
		if model == "" || id == "" || len(id) > maxIdLen {
			continue
		}
		if model == models.UserModelKey {
			return nil, procErr("model \"user\" is reserved — relate users with user_id or users")
		}
		if seen[model+"|"+id] {
			continue
		}
		seen[model+"|"+id] = true
		out = append(out, models.ModelRef{Model: model, Id: id})
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// mergeRefs appends references a module derived (property links) to the
// item's own, with resolveRefs' rules: no empty or oversized id, never the
// user model, no duplicate. The item's own references keep their order and
// come first.
func mergeRefs(refs, extra []models.ModelRef) []models.ModelRef {
	if len(extra) == 0 {
		return refs
	}
	seen := make(map[string]bool, len(refs)+len(extra))
	for _, r := range refs {
		seen[r.Model+"|"+r.Id] = true
	}
	for _, r := range extra {
		if r.Model == "" || r.Model == models.UserModelKey || r.Id == "" || len(r.Id) > maxIdLen {
			continue
		}
		if seen[r.Model+"|"+r.Id] {
			continue
		}
		seen[r.Model+"|"+r.Id] = true
		refs = append(refs, r)
	}
	return refs
}

// procErr is module.ProcErr — the permanent-failure signal settle checks.
// An alias, so module worker code and core return the same type.
type procErr = module.ProcErr

func errMalformed(err error) error {
	if err != nil {
		return procErr("malformed JSON: " + err.Error())
	}
	return procErr("malformed payload: missing required field")
}

func errBadKind(kind string) error { return procErr("unknown queue item kind: " + kind) }
