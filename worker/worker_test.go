// Worker pipeline tests: duplicate execution moves no counter twice,
// permanent failures never retry, transient failures retry then give up, a
// drain empties the queue and returns, and the tick finishes deletions.
//
// Like the queue tests, these run against a real MongoDB on a throwaway
// database (MIXDIVE_TEST_MONGODB_URI, default localhost:27017 — deliberately
// not MONGODB_URI, so a sourced .env can never point tests at a shared
// cluster) and skip when it is unreachable.
package worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/modules/entities"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/users"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

func testWorker(t *testing.T) (*Worker, *store.Store, *queue.Queue) {
	t.Helper()
	uri := os.Getenv("MIXDIVE_TEST_MONGODB_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := store.ConnectDB(ctx, uri, fmt.Sprintf("mixdive_test_%d", time.Now().UnixNano()))
	if err != nil {
		t.Skipf("MongoDB not reachable at %s (set MIXDIVE_TEST_MONGODB_URI): %v", uri, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Database().Drop(ctx)
		_ = s.Client.Disconnect(ctx)
	})
	q := queue.New(s)
	// The full module registry, like main.go builds it, and the platform
	// configuration plus the test project every item below belongs to —
	// every module enabled.
	reg := module.NewRegistry(events.Mod(s), webstats.Mod(s), users.Mod(s), entities.Mod(s))
	if _, err := s.Platform(store.ColConfig).InsertOne(ctx, models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	createProject(t, s, testProjectId, 90)
	return New(s, q, reg), s, q
}

// testProjectId is the project every test item is ingested into, and tsc
// its scope — what scoped document ids are built with.
const testProjectId = "test-project"

var tsc = store.Scope{ProjectId: testProjectId}

// createProject inserts a project document, as sign-up or "New project"
// would have.
func createProject(t *testing.T, s *store.Store, id string, retentionDays int) {
	t.Helper()
	if _, err := s.Platform(store.ColProjects).InsertOne(context.Background(), models.Project{
		Id: id, OrgId: "test-org", Name: "Project " + id, RetentionDays: retentionDays, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

func testApp() *models.App {
	return &models.App{Id: "test-app", ProjectId: testProjectId, Name: "Test", Platform: models.PlatformBackend, Active: true}
}

// drainAll processes everything claimable, one item at a time, with no
// deadline worth the name — what a tick does with its budget.
func drainAll(ctx context.Context, w *Worker) (processed, failed int, err error) {
	return w.Drain(ctx, time.Now().Add(time.Minute), 1)
}

func count(t *testing.T, s *store.Store, col string, filter bson.M) int64 {
	t.Helper()
	n, err := s.Database().Collection(col).CountDocuments(context.Background(), filter)
	if err != nil {
		t.Fatalf("count %s: %v", col, err)
	}
	return n
}

// TestDuplicateProcessingIsIdempotent replays the same occurrence through the
// full processing path twice — the at-least-once redelivery case, and equally
// a client retry carrying the same id — and expects every aggregate to move
// exactly once (the occurrence guard).
func TestDuplicateProcessingIsIdempotent(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	body := []byte(`{"event_key":"purchase","id":"occ-1","user_id":"u1"}`)
	for i := 0; i < 2; i++ {
		item := &models.QueueItem{
			Id: models.NewId(), Kind: "event", AppId: "test-app", ProjectId: testProjectId,
			Platform: models.PlatformBackend, Body: body,
			Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
		}
		if err := w.process(ctx, item); err != nil {
			t.Fatalf("process (round %d): %v", i+1, err)
		}
	}

	if n := count(t, s, store.ColOccurrences, bson.M{"_id": tsc.Id("occ-1")}); n != 1 {
		t.Errorf("occurrences with id occ-1 = %d, want 1", n)
	}
	var daily struct {
		Count int64 `bson:"count"`
	}
	if err := s.Database().Collection(store.ColAggDaily).FindOne(ctx, bson.M{"event_key": "purchase"}).Decode(&daily); err != nil {
		t.Fatalf("read agg_daily: %v", err)
	}
	if daily.Count != 1 {
		t.Errorf("agg_daily count = %d, want 1 — duplicate execution moved a counter", daily.Count)
	}
	var perUser struct {
		Count int64 `bson:"count"`
	}
	if err := s.Database().Collection(store.ColAggUser).FindOne(ctx, bson.M{"user_id": "u1"}).Decode(&perUser); err != nil {
		t.Fatalf("read agg_user: %v", err)
	}
	if perUser.Count != 1 {
		t.Errorf("agg_user count = %d, want 1 — duplicate execution moved a counter", perUser.Count)
	}
}

// TestMeasuresMultiplyCountersOnce: an event carrying the item measures
// moves every counter by its count and accrues
// sum and duration into the daily bucket — exactly once, however often the
// item is redelivered — while an invalid count reads as 1.
func TestMeasuresMultiplyCountersOnce(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	body := []byte(`{"event":"item_purchase","id":"occ-m1","user_id":"u1",
		"count":3,"sum":129.9,"duration":90.5,
		"models":[{"model":"order","id":"o1"}]}`)
	for i := 0; i < 2; i++ {
		item := &models.QueueItem{
			Id: models.NewId(), Kind: "event", AppId: "test-app", ProjectId: testProjectId,
			Platform: models.PlatformBackend, Body: body,
			Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
		}
		if err := w.process(ctx, item); err != nil {
			t.Fatalf("process (round %d): %v", i+1, err)
		}
	}
	var daily struct {
		Count    int64   `bson:"count"`
		Sum      float64 `bson:"sum"`
		Duration float64 `bson:"duration"`
	}
	if err := s.Database().Collection(store.ColAggDaily).FindOne(ctx, bson.M{"event_key": "item_purchase"}).Decode(&daily); err != nil {
		t.Fatalf("read agg_daily: %v", err)
	}
	if daily.Count != 3 || daily.Sum != 129.9 || daily.Duration != 90.5 {
		t.Errorf("agg_daily = count %d sum %v duration %v, want 3 / 129.9 / 90.5", daily.Count, daily.Sum, daily.Duration)
	}
	var perUser struct {
		Count int64 `bson:"count"`
	}
	if err := s.Database().Collection(store.ColAggUser).FindOne(ctx, bson.M{"user_id": "u1"}).Decode(&perUser); err != nil {
		t.Fatalf("read agg_user: %v", err)
	}
	if perUser.Count != 3 {
		t.Errorf("agg_user count = %d, want 3", perUser.Count)
	}
	var entity struct {
		Occurrences int64 `bson:"occurrences"`
	}
	if err := s.Database().Collection(store.ColEntities).FindOne(ctx, bson.M{"entity_id": "o1"}).Decode(&entity); err != nil {
		t.Fatalf("read entity: %v", err)
	}
	if entity.Occurrences != 3 {
		t.Errorf("entity occurrences = %d, want 3", entity.Occurrences)
	}
	// A fractional count degrades to the default 1 without failing the item.
	item := &models.QueueItem{
		Id: models.NewId(), Kind: "event", AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend,
		Body:     []byte(`{"event":"odd_count","id":"occ-m2","count":2.5}`),
		Status:   models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	}
	if err := w.process(ctx, item); err != nil {
		t.Fatalf("process fractional count: %v", err)
	}
	// A fresh struct: Decode leaves fields the document does not carry
	// untouched, and this bucket must carry no measure fields at all.
	var odd struct {
		Count    int64   `bson:"count"`
		Sum      float64 `bson:"sum"`
		Duration float64 `bson:"duration"`
	}
	if err := s.Database().Collection(store.ColAggDaily).FindOne(ctx, bson.M{"event_key": "odd_count"}).Decode(&odd); err != nil {
		t.Fatalf("read agg_daily: %v", err)
	}
	if odd.Count != 1 || odd.Sum != 0 || odd.Duration != 0 {
		t.Errorf("fractional count must read as 1 with no measures, got count %d sum %v duration %v", odd.Count, odd.Sum, odd.Duration)
	}
}

// TestPredefinedProfileFieldsMerge: the flat user payload and the track
// user record both land the predefined profile fields on the
// profile, and an invalid birth year is ignored — never failed, never
// leaked into custom data.
func TestPredefinedProfileFieldsMerge(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	flat := &models.QueueItem{
		Id: models.NewId(), Kind: "user", AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend,
		Body: []byte(`{"user_id":"u1","name":"Ada","organization":"Analytical Engines Ltd",
			"phone":"+44 20 7946 0958","picture":"https://example.com/ada.jpg",
			"gender":"F","birth_year":1815}`),
		Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	}
	if err := w.process(ctx, flat); err != nil {
		t.Fatalf("process user: %v", err)
	}
	record := &models.QueueItem{
		Id: models.NewId(), Kind: "entity", AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend,
		Body:     []byte(`{"model":"user","id":"u1","data":{"gender":"nb","birth_year":1990.5,"plan":"team"}}`),
		Status:   models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	}
	if err := w.process(ctx, record); err != nil {
		t.Fatalf("process user record: %v", err)
	}
	var u models.User
	if err := s.Database().Collection(store.ColUsers).FindOne(ctx, bson.M{"_id": tsc.Id("u1")}).Decode(&u); err != nil {
		t.Fatalf("read user: %v", err)
	}
	if u.Name != "Ada" || u.Organization != "Analytical Engines Ltd" ||
		u.Phone != "+44 20 7946 0958" || u.Picture != "https://example.com/ada.jpg" {
		t.Errorf("predefined fields lost: %+v", u)
	}
	if u.Gender != "nb" {
		t.Errorf("gender = %q, want the record's merge to win: nb", u.Gender)
	}
	if u.BirthYear != 1815 {
		t.Errorf("birth_year = %d, want 1815 — the fractional update must be ignored", u.BirthYear)
	}
	if u.Custom["plan"] != "team" {
		t.Errorf("custom data lost: %v", u.Custom)
	}
	if _, present := u.Custom["birth_year"]; present {
		t.Errorf("an invalid birth_year must never land in custom data: %v", u.Custom)
	}
}

// TestDisabledModulesProcessNothing: disabled means
// accepted and ignored — items still resolve processed, but a disabled
// module's collections move nothing, and with user analytics off the
// stored occurrence carries no user relation at all.
func TestDisabledModulesProcessNothing(t *testing.T) {
	ctx := context.Background()
	w, s, q := testWorker(t)
	// The project with users, entities and web analytics disabled, saved
	// the way the modules screen saves it (the cache entry dropped at once).
	setDisabled := func(keys ...string) {
		t.Helper()
		if _, err := s.Platform(store.ColProjects).UpdateByID(ctx, testProjectId,
			bson.M{"$set": bson.M{"disabled_modules": keys}}); err != nil {
			t.Fatalf("update project: %v", err)
		}
		s.InvalidateProject(testProjectId)
	}
	setDisabled("users", "entities", "web")

	event := &models.QueueItem{
		Id: models.NewId(), Kind: "event", AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend, DeviceId: "dev-1", SessionId: "ses-1",
		Body: []byte(`{"event":"purchase","id":"occ-gate","user_id":"u1",
			"models":[{"model":"order","id":"o1"}]}`),
		Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	}
	if err := w.process(ctx, event); err != nil {
		t.Fatalf("process event: %v", err)
	}
	profile := &models.QueueItem{
		Id: models.NewId(), Kind: "user", AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend,
		Body:     []byte(`{"user_id":"u1","name":"Ada"}`),
		Status:   models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	}
	if err := w.process(ctx, profile); err != nil {
		t.Fatalf("process user: %v", err)
	}
	record := &models.QueueItem{
		Id: models.NewId(), Kind: "entity", AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend,
		Body:     []byte(`{"model":"order","id":"o1","data":{"total":9}}`),
		Status:   models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	}
	if err := w.process(ctx, record); err != nil {
		t.Fatalf("process record: %v", err)
	}

	// Event analytics is on: the occurrence and its daily bucket exist —
	// but anonymous, unrelated and unstamped, because the other modules
	// were off when it was processed.
	var occ models.Occurrence
	if err := s.Database().Collection(store.ColOccurrences).FindOne(ctx, bson.M{"_id": tsc.Id("occ-gate")}).Decode(&occ); err != nil {
		t.Fatalf("read occurrence: %v", err)
	}
	if occ.UserId != "" || len(occ.Users) != 0 || len(occ.Models) != 0 || occ.DeviceId != "" {
		t.Errorf("disabled modules leaked onto the occurrence: %+v", occ)
	}
	if n := count(t, s, store.ColAggDaily, bson.M{"event_key": "purchase"}); n != 1 {
		t.Errorf("agg_daily rows = %d, want 1 — events stays enabled", n)
	}
	for _, col := range []string{store.ColAggUser, store.ColUsers, store.ColEntities,
		store.ColModels, store.ColAggEntity, store.ColDevices, store.ColVisitorSessions,
		store.ColAggVisitors, store.ColAggDeviceDays, store.ColAggDims} {
		if n := count(t, s, col, bson.M{}); n != 0 {
			t.Errorf("%s has %d documents — a disabled module moved data", col, n)
		}
	}

	// Prune must run cleanly against a configured database with modules
	// that carry no Prune hook (only web analytics does) — a nil-func
	// call would crash here.
	w.prune(ctx)

	// Disable event analytics too: the event item is accepted and ignored
	// entirely.
	setDisabled("events", "users", "entities", "web")
	w2 := New(s, q, w.reg)
	event2 := &models.QueueItem{
		Id: models.NewId(), Kind: "event", AppId: "test-app", ProjectId: testProjectId,
		Platform: models.PlatformBackend,
		Body:     []byte(`{"event":"ignored","id":"occ-off"}`),
		Status:   models.QueueWaiting, ReceivedAt: time.Now().UTC(),
	}
	if err := w2.process(ctx, event2); err != nil {
		t.Fatalf("process with events off: %v", err)
	}
	if n := count(t, s, store.ColOccurrences, bson.M{"_id": tsc.Id("occ-off")}); n != 0 {
		t.Errorf("events disabled but the occurrence was stored")
	}
	if n := count(t, s, store.ColEvents, bson.M{"_id": tsc.Id("ignored")}); n != 0 {
		t.Errorf("events disabled but the key auto-registered")
	}
}

// TestPermanentFailureResolvesImmediately: malformed payloads can never
// succeed, so they fail on the first attempt with no retries.
func TestPermanentFailureResolvesImmediately(t *testing.T) {
	ctx := context.Background()
	w, s, q := testWorker(t)
	if _, err := q.Enqueue(ctx, "event", testApp(), queue.Meta{}, []byte(`{not json`)); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	processed, failed, err := drainAll(ctx, w)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if processed != 0 || failed != 1 {
		t.Errorf("drain = %d processed, %d failed; want 0, 1", processed, failed)
	}
	var item models.QueueItem
	if err := s.Database().Collection(store.ColIncomingEvents).FindOne(ctx, bson.M{}).Decode(&item); err != nil {
		t.Fatalf("read item: %v", err)
	}
	if item.Status != models.QueueFailed {
		t.Errorf("status = %s, want failed", item.Status)
	}
	if item.Attempts != 1 {
		t.Errorf("attempts = %d, want 1 — permanent failures must not retry", item.Attempts)
	}
}

// TestTransientFailureRetriesThenGivesUp exercises settle, the retry policy:
// a non-permanent error releases the item with a future lease, and once
// MaxAttempts is exhausted it resolves failed.
func TestTransientFailureRetriesThenGivesUp(t *testing.T) {
	ctx := context.Background()
	w, s, q := testWorker(t)
	if _, err := q.Enqueue(ctx, "event", testApp(), queue.Meta{}, []byte(`{}`)); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	item, err := q.ClaimOldest(ctx)
	if err != nil || item == nil {
		t.Fatalf("claim: item=%v err=%v", item, err)
	}

	blink := errors.New("connection reset by peer")
	if out := w.settle(ctx, item, blink); out != outcomeReleased {
		t.Fatalf("settle(transient, attempt 1) = %v, want released", out)
	}
	var doc models.QueueItem
	if err := s.Database().Collection(store.ColIncomingEvents).FindOne(ctx, bson.M{"_id": item.Id}).Decode(&doc); err != nil {
		t.Fatalf("read released item: %v", err)
	}
	if doc.Status != models.QueueWaiting {
		t.Errorf("status after release = %s, want waiting", doc.Status)
	}
	if doc.LastError != blink.Error() {
		t.Errorf("last_error = %q, want the transient error", doc.LastError)
	}
	if !doc.LeaseUntil.After(time.Now().UTC()) {
		t.Errorf("released item claimable immediately; lease_until = %v, want a future retry delay", doc.LeaseUntil)
	}

	// Exhausted attempts: the same transient error now resolves failed.
	item.Attempts = queue.MaxAttempts
	if out := w.settle(ctx, item, blink); out != outcomeFailed {
		t.Fatalf("settle(transient, attempts exhausted) = %v, want failed", out)
	}
	if err := s.Database().Collection(store.ColIncomingEvents).FindOne(ctx, bson.M{"_id": item.Id}).Decode(&doc); err != nil {
		t.Fatalf("read failed item: %v", err)
	}
	if doc.Status != models.QueueFailed {
		t.Errorf("status after exhausting attempts = %s, want failed", doc.Status)
	}
}

// TestDrainProcessesEverythingThenReturns is the tick's share of the work:
// process everything left in the queue, leave nothing waiting, return.
func TestDrainProcessesEverythingThenReturns(t *testing.T) {
	ctx := context.Background()
	w, s, q := testWorker(t)
	const total = 5
	for i := 0; i < total; i++ {
		body := []byte(fmt.Sprintf(`{"event_key":"e%d","id":"occ-%d"}`, i, i))
		if _, err := q.Enqueue(ctx, "event", testApp(), queue.Meta{}, body); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}
	processed, failed, err := drainAll(ctx, w)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if processed != total || failed != 0 {
		t.Errorf("drain = %d processed, %d failed; want %d, 0", processed, failed, total)
	}
	if n := count(t, s, store.ColIncomingEvents, bson.M{"status": models.QueueWaiting}); n != 0 {
		t.Errorf("%d items still waiting after drain", n)
	}
	if n := count(t, s, store.ColOccurrences, bson.M{}); n != total {
		t.Errorf("occurrences = %d, want %d", n, total)
	}

	// An empty queue drains to nothing, immediately.
	if p, f, err := drainAll(ctx, w); err != nil || p != 0 || f != 0 {
		t.Errorf("second drain = %d, %d, %v; want 0, 0, nil", p, f, err)
	}
}

// TestDeleteCollectedDataKeepsTheProject: after the full pipeline has
// written every kind of collected data into two projects, one project's
// "Delete all collected data" (platform.Runner.PurgeData, the handler's
// call) leaves that project with nothing but its settings, its apps and
// its re-seeded built-in events — and the other project exactly as it was.
// Walking every collection of the database is the guard against a module
// adding a collection without listing it in store.CollectedDataCollections.
func TestDeleteCollectedDataKeepsTheProject(t *testing.T) {
	ctx := context.Background()
	w, s, q := testWorker(t)
	const other = "other-project"
	createProject(t, s, other, 90)
	if _, err := s.Data(tsc).C(store.ColApps).InsertOne(ctx, models.App{
		Id: "app-1", Name: "Web", Platform: models.PlatformWeb, APIKey: "mx_test", Active: true,
	}); err != nil {
		t.Fatalf("insert app: %v", err)
	}

	// Everything the pipeline can write, into both projects: a queued item,
	// an event with a user, a device and a session, a profile, a record
	// with an increment.
	fill := func(projectId string) {
		t.Helper()
		app := &models.App{Id: "app-" + projectId, ProjectId: projectId, Platform: models.PlatformWeb, Active: true}
		if _, err := q.Enqueue(ctx, "event", app, queue.Meta{}, []byte(`{"event":"x"}`)); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
		for _, item := range []*models.QueueItem{
			{Kind: "event", AppVersion: "1.2.0", Platform: models.PlatformWeb, DeviceId: "dev-1", SessionId: "ses-1",
				UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1",
				Body: []byte(`{"event":"purchase","id":"occ-del","user_id":"u1","properties":{"kind":"gift"},
				"models":[{"model":"order","id":"o1"}]}`)},
			{Kind: "user", Platform: models.PlatformBackend, Body: []byte(`{"user_id":"u1","name":"Ada"}`)},
			{Kind: "entity", Platform: models.PlatformBackend,
				Body: []byte(`{"model":"order","id":"o1","data":{"total":9},"data_inc":{"items":2},"inc_id":"inc-del"}`)},
		} {
			item.Id, item.AppId, item.ProjectId = models.NewId(), app.Id, projectId
			item.Status, item.ReceivedAt = models.QueueWaiting, time.Now().UTC()
			if err := w.process(ctx, item); err != nil {
				t.Fatalf("process %s: %v", item.Kind, err)
			}
		}
		// Settle one item so the project's lifetime totals exist too.
		if it, err := q.ClaimOldest(ctx); err == nil && it != nil {
			_ = q.Resolve(ctx, it, models.QueueProcessed, "")
		}
		// A question asked of the data (collected data, deleted) and the
		// team's memory and dashboard (kept).
		d := s.Data(store.Scope{ProjectId: projectId})
		now := time.Now().UTC()
		for col, doc := range map[string]any{
			store.ColQuestions: models.Question{Id: models.NewId(), Text: "Why?", Status: models.QuestionDone, CreatedAt: now},
			store.ColTimeline:  models.TimelineEntry{Id: models.NewId(), Kind: "release", Title: "v2", At: now, Source: "manual", Status: "confirmed"},
			store.ColKnowledge: models.KnowledgeEntry{Id: models.NewId(), Kind: "fact", Title: "ICP", Body: "Agencies", Status: "confirmed"},
			store.ColPins:      models.Pin{Id: models.NewId(), Title: "Sign-ups", Tool: "query_events", Input: "{}"},
			store.ColSources:   models.GitHubSource{Id: store.Scope{ProjectId: projectId}.Id("github"), Repos: []models.GitHubRepo{{Repo: "acme/app"}}},
		} {
			if _, err := d.C(col).InsertOne(ctx, doc); err != nil {
				t.Fatalf("insert %s: %v", col, err)
			}
		}
	}
	fill(testProjectId)
	fill(other)
	// Every collected-data collection must hold something of the project
	// now — otherwise the assertions below would pass vacuously.
	for _, col := range store.CollectedDataCollections {
		if n := count(t, s, col, bson.M{"project_id": testProjectId}); n == 0 {
			t.Fatalf("%s is empty before the deletion — the fixture does not exercise it", col)
		}
	}
	before := map[string]int64{}
	for _, col := range store.ProjectCollections {
		before[col] = count(t, s, col, bson.M{"project_id": other})
	}

	run := &platform.Runner{S: s, Reg: w.reg, Q: q}
	if err := run.PurgeData(ctx, testProjectId); err != nil {
		t.Fatalf("PurgeData: %v", err)
	}
	// The request only marks the project; the next tick deletes.
	if p, err := s.FindProject(ctx, testProjectId); err != nil || p.PurgingAt == nil {
		t.Fatalf("the project is not marked for the purge: %+v %v", p, err)
	}
	if n := count(t, s, store.ColOccurrences, bson.M{"project_id": testProjectId}); n == 0 {
		t.Fatal("the request deleted data itself; only the tick may")
	}
	w.Maintain(ctx)
	if p, err := s.FindProject(ctx, testProjectId); err != nil || p.PurgingAt != nil {
		t.Fatalf("the purge did not finish in one maintenance pass: %+v %v", p, err)
	}

	// Every collection of the database: the purged project keeps nothing
	// but its apps and its re-seeded built-ins.
	names, err := s.Database().ListCollectionNames(ctx, bson.M{})
	if err != nil {
		t.Fatalf("list collections: %v", err)
	}
	for _, name := range names {
		n := count(t, s, name, bson.M{"project_id": testProjectId})
		switch name {
		case store.ColApps:
			if n != 1 {
				t.Errorf("apps of the purged project = %d, want its one app kept", n)
			}
		case store.ColTimeline, store.ColKnowledge, store.ColPins, store.ColSources:
			// The team's memory, dashboard and connected sources are not
			// collected data.
			if n != 1 {
				t.Errorf("%s of the purged project = %d, want its one document kept", name, n)
			}
		case store.ColEvents:
			if want := int64(len(w.reg.SeedEvents(nil))); n != want {
				t.Errorf("events after deletion = %d docs, want %d re-seeded built-ins", n, want)
			}
			if k := count(t, s, name, bson.M{"project_id": testProjectId, "occurrences": bson.M{"$gt": 0}}); k != 0 {
				t.Errorf("%d built-ins kept an occurrence count", k)
			}
		default:
			if n != 0 {
				t.Errorf("collection %s kept %d documents of the purged project", name, n)
			}
		}
	}
	// The other project is untouched, document for document.
	for _, col := range store.ProjectCollections {
		if n := count(t, s, col, bson.M{"project_id": other}); n != before[col] {
			t.Errorf("%s: the other project has %d documents, had %d", col, n, before[col])
		}
	}
	// The purged project's settings and totals: settings kept, totals reset.
	if p, err := s.FindProject(ctx, testProjectId); err != nil || p.Retention() != 90 {
		t.Errorf("project settings changed: %+v %v", p, err)
	}
	if st, err := q.GetStats(ctx, tsc); err != nil || st.ProcessedTotal != 0 {
		t.Errorf("pipeline totals after deletion: %+v %v", st, err)
	}

	// The pipeline is ready for the next item: the same occurrence id counts
	// again (its guard went with the data).
	item := &models.QueueItem{
		Id: models.NewId(), Kind: "event", AppId: "app-1", ProjectId: testProjectId,
		Platform: models.PlatformBackend, Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
		Body: []byte(`{"event":"purchase","id":"occ-del"}`),
	}
	if err := w.process(ctx, item); err != nil {
		t.Fatalf("process after deletion: %v", err)
	}
	if n := count(t, s, store.ColOccurrences, bson.M{"_id": tsc.Id("occ-del")}); n != 1 {
		t.Errorf("occurrence after deletion = %d, want 1", n)
	}
}

// TestProjectsIsolateCollectedData is the test project scoping depends on.
// Two projects send byte-identical payloads — same event key, same user
// id, same entity id, same device and session, same client-supplied
// occurrence id — and every collection must end up with two independent
// documents, each carrying its own project, each keyed with its project.
func TestProjectsIsolateCollectedData(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	first := testProjectId
	second := models.NewId()
	createProject(t, s, second, 90)

	body := []byte(`{"event":"purchase","id":"occ-shared","user_id":"u1","properties":{"kind":"gift"},
		"models":[{"model":"order","id":"o1"}]}`)
	item := func(projectId string) *models.QueueItem {
		return &models.QueueItem{
			Id: models.NewId(), Kind: "event", AppId: "app-" + projectId, ProjectId: projectId,
			Platform: models.PlatformWeb, AppVersion: "1.0.0",
			DeviceId: "dev-shared", SessionId: "ses-shared",
			UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1",
			Body:      body, Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
		}
	}
	if err := w.process(ctx, item(first)); err != nil {
		t.Fatalf("process into the first project: %v", err)
	}
	if err := w.process(ctx, item(second)); err != nil {
		t.Fatalf("process into the second project: %v", err)
	}

	// Every collection the item touches holds one document per project.
	touched := []string{
		store.ColOccurrences, store.ColEvents, store.ColProperties,
		store.ColAggDaily, store.ColAggVersion, store.ColUsers, store.ColAggUser,
		store.ColModels, store.ColEntities, store.ColAggEntity,
		store.ColDevices, store.ColVisitorSessions, store.ColAggDeviceDays, store.ColAggVisitors, store.ColAggDims,
	}
	for _, col := range touched {
		if n := count(t, s, col, bson.M{"project_id": first}); n < 1 {
			t.Errorf("%s: the first project wrote nothing", col)
		}
		if n := count(t, s, col, bson.M{"project_id": second}); n < 1 {
			t.Errorf("%s: the second project wrote nothing — a scoped id collided", col)
		}
		if n := count(t, s, col, bson.M{"project_id": bson.M{"$exists": false}}); n != 0 {
			t.Errorf("%s: %d document(s) written without a project", col, n)
		}
		// No document id is the raw client string: every one carries its
		// project in front.
		if n := count(t, s, col, bson.M{"_id": bson.M{"$in": bson.A{"occ-shared", "purchase", "u1", "order|o1", "dev-shared"}}}); n != 0 {
			t.Errorf("%s: %d document(s) keyed by a raw client id", col, n)
		}
	}
	if n := count(t, s, store.ColOccurrences, bson.M{}); n != 2 {
		t.Errorf("occurrences = %d, want one per project", n)
	}
	for _, sc := range []store.Scope{{ProjectId: first}, {ProjectId: second}} {
		if n := count(t, s, store.ColOccurrences, bson.M{"_id": sc.Id("occ-shared")}); n != 1 {
			t.Errorf("project %s: occurrence not under its scoped id", sc.ProjectId)
		}
	}

	// Counters must not have been shared: each project counted once.
	var rows []struct {
		ProjectId string `bson:"project_id"`
		Count     int64  `bson:"count"`
	}
	cur, err := s.Database().Collection(store.ColAggDaily).Find(ctx, bson.M{"event_key": "purchase"})
	if err != nil {
		t.Fatalf("read agg_daily: %v", err)
	}
	if err := cur.All(ctx, &rows); err != nil {
		t.Fatalf("decode agg_daily: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("agg_daily buckets = %d, want one per project", len(rows))
	}
	for _, r := range rows {
		if r.Count != 1 {
			t.Errorf("project %s counted %d, want 1 — the projects shared a bucket", r.ProjectId, r.Count)
		}
	}

	// A verbatim redelivery of the second project's item moves nothing:
	// the occurrence guard is per project, exactly like every counter.
	if err := w.process(ctx, item(second)); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if n := count(t, s, store.ColOccurrences, bson.M{}); n != 2 {
		t.Errorf("occurrences after replay = %d, want 2", n)
	}
	var replayed struct {
		Count int64 `bson:"count"`
	}
	if err := s.Database().Collection(store.ColAggDaily).FindOne(ctx,
		bson.M{"event_key": "purchase", "project_id": second}).Decode(&replayed); err != nil {
		t.Fatalf("read replayed bucket: %v", err)
	}
	if replayed.Count != 1 {
		t.Errorf("replayed bucket count = %d, want 1", replayed.Count)
	}

	// An item of a deleted project fails for good, writing nothing.
	if _, err := s.Platform(store.ColProjects).DeleteOne(ctx, bson.M{"_id": second}); err != nil {
		t.Fatal(err)
	}
	s.InvalidateProject(second)
	ghost := item(second)
	ghost.Body = []byte(`{"event":"late","id":"occ-late"}`)
	var pe procErr
	if err := w.process(ctx, ghost); !errors.As(err, &pe) {
		t.Fatalf("an item of a deleted project: err = %v, want a permanent failure", err)
	}
	if n := count(t, s, store.ColEvents, bson.M{"key": "late"}); n != 0 {
		t.Error("an item of a deleted project registered its event")
	}
}

// TestMaintenanceFinishesUserDeletions: the delete request only flags the
// profile, and the tick's maintenance deletes every flagged user — whatever
// its deleting_at says, a stamp or none — in the project the profile belongs
// to, leaving the same user id in another project untouched.
func TestMaintenanceFinishesUserDeletions(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	first := testProjectId
	second := models.NewId()
	createProject(t, s, second, 90)
	sc2 := store.Scope{ProjectId: second}

	process := func(projectId, user string) {
		t.Helper()
		item := &models.QueueItem{
			Id: models.NewId(), Kind: "event", AppId: "test-app", ProjectId: projectId,
			Platform: models.PlatformBackend, Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
			Body: []byte(fmt.Sprintf(`{"event":"purchase","id":"occ-%s","user_id":"%s"}`, user, user)),
		}
		if err := w.process(ctx, item); err != nil {
			t.Fatalf("process %s: %v", user, err)
		}
	}
	for _, u := range []string{"u-stamped", "u-absent", "u1"} {
		process(first, u)
	}
	process(second, "u1") // the same user id, another project

	mark := func(docId string, at *time.Time) {
		t.Helper()
		set := bson.M{"deleting": true}
		if at != nil {
			set["deleting_at"] = *at
		}
		if res, err := s.Database().Collection(store.ColUsers).UpdateByID(ctx, docId, bson.M{"$set": set}); err != nil || res.MatchedCount != 1 {
			t.Fatalf("mark %s deleting: %v (matched %d)", docId, err, res.MatchedCount)
		}
	}
	now := time.Now()
	mark(tsc.Id("u-stamped"), &now)
	mark(tsc.Id("u-absent"), nil)
	mark(sc2.Id("u1"), &now)

	w.Maintain(ctx)

	for _, u := range []string{"u-stamped", "u-absent"} {
		if n := count(t, s, store.ColUsers, bson.M{"_id": tsc.Id(u)}); n != 0 {
			t.Errorf("%s: profile survived the deletion", u)
		}
		if n := count(t, s, store.ColOccurrences, bson.M{"user_id": u}); n != 0 {
			t.Errorf("%s: %d occurrence(s) survived the deletion", u, n)
		}
		if n := count(t, s, store.ColAggUser, bson.M{"user_id": u}); n != 0 {
			t.Errorf("%s: per-user counters survived the deletion", u)
		}
	}
	// The second project's u1 is gone, the first project's u1 untouched.
	if n := count(t, s, store.ColUsers, bson.M{"_id": sc2.Id("u1")}); n != 0 {
		t.Error("the second project's u1 survived its deletion")
	}
	if n := count(t, s, store.ColOccurrences, bson.M{"user_id": "u1", "project_id": second}); n != 0 {
		t.Error("the second project's u1 kept an occurrence")
	}
	if n := count(t, s, store.ColUsers, bson.M{"_id": tsc.Id("u1"), "project_id": first, "deleting": bson.M{"$ne": true}}); n != 1 {
		t.Error("the first project's u1 was touched by the other project's deletion")
	}
	for _, col := range []string{store.ColOccurrences, store.ColAggUser} {
		if n := count(t, s, col, bson.M{"user_id": "u1", "project_id": first}); n != 1 {
			t.Errorf("%s: the first project's u1 lost data to the other project's deletion", col)
		}
	}
}

// TestFailedIncrementLeavesNoMarker is the data_inc guard's failure path: an
// increment on a field that holds text is a write error, and the inc_id
// marker written just before it must not survive it. With the marker left
// behind, the retry would skip the $inc and settle the item as processed —
// the increment lost without a trace.
func TestFailedIncrementLeavesNoMarker(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	record := func(body string) *models.QueueItem {
		return &models.QueueItem{
			Id: models.NewId(), Kind: "entity", AppId: "test-app", ProjectId: testProjectId, Platform: models.PlatformBackend,
			Body: []byte(body), Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
		}
	}
	if err := w.process(ctx, record(`{"model":"order","id":"o1","data":{"items":"two","n":1}}`)); err != nil {
		t.Fatalf("process record: %v", err)
	}

	bad := record(`{"model":"order","id":"o1","data_inc":{"items":1},"inc_id":"inc-text"}`)
	if err := w.process(ctx, bad); err == nil {
		t.Fatal("incrementing a text field succeeded, want a write error")
	}
	if n := count(t, s, store.ColIncMarkers, bson.M{}); n != 0 {
		t.Fatalf("%d inc markers after a failed increment, want 0", n)
	}
	if err := w.process(ctx, bad); err == nil {
		t.Fatal("the retry settled the failed increment as processed")
	}

	// A good increment on the same record still applies exactly once.
	good := record(`{"model":"order","id":"o1","data_inc":{"n":2},"inc_id":"inc-ok"}`)
	for i := 0; i < 2; i++ {
		if err := w.process(ctx, good); err != nil {
			t.Fatalf("process increment (pass %d): %v", i+1, err)
		}
	}
	var e models.Entity
	if err := s.Database().Collection(store.ColEntities).FindOne(ctx, bson.M{}).Decode(&e); err != nil {
		t.Fatalf("read entity: %v", err)
	}
	if got, ok := e.Data["n"].(float64); !ok || got != 3 {
		t.Errorf("n = %v, want 3 (1 set, 2 incremented once)", e.Data["n"])
	}
	if n := count(t, s, store.ColIncMarkers, bson.M{}); n != 1 {
		t.Errorf("%d inc markers, want 1", n)
	}
}

// TestMergeClaimsCountedEvents: when a device is identified, its earlier
// anonymous occurrences move the user's counters by their count, exactly
// as they would have had they arrived identified.
func TestMergeClaimsCountedEvents(t *testing.T) {
	ctx := context.Background()
	w, s, _ := testWorker(t)
	web := func(body string) *models.QueueItem {
		return &models.QueueItem{
			Id: models.NewId(), Kind: "event", AppId: "test-app", ProjectId: testProjectId, Platform: models.PlatformWeb,
			DeviceId: "dev-m", SessionId: "ses-m", Body: []byte(body),
			Status: models.QueueWaiting, ReceivedAt: time.Now().UTC(),
		}
	}
	for _, body := range []string{
		`{"event":"add_to_cart","id":"a1","count":3}`,
		`{"event":"add_to_cart","id":"a2"}`,
		`{"event":"login","id":"l1","user_id":"u-m"}`,
	} {
		if err := w.process(ctx, web(body)); err != nil {
			t.Fatalf("process %s: %v", body, err)
		}
	}
	var agg models.AggUser
	if err := s.Database().Collection(store.ColAggUser).FindOne(ctx,
		bson.M{"_id": tsc.Id(models.AggUserId("u-m", "add_to_cart", models.RoleActor))}).Decode(&agg); err != nil {
		t.Fatalf("claimed counter missing: %v", err)
	}
	if agg.Count != 4 {
		t.Errorf("claimed add_to_cart count = %d, want 4 (3 + 1)", agg.Count)
	}
}
