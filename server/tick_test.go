package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// ingest sends one ingest request with the test project's key.
func ingest(r http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", "mx_server_test")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// tickOnce calls the tick endpoint and returns whether it ran a tick.
func tickOnce(t *testing.T, r http.Handler) bool {
	t.Helper()
	rec := call(r, http.MethodPost, "/api/tick", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("tick: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Ran bool `json:"ran"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("tick answer: %v", err)
	}
	return out.Ran
}

func countDocs(t *testing.T, s *store.Store, col string, filter bson.M) int64 {
	t.Helper()
	n, err := s.Database().Collection(col).CountDocuments(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestIngestOnlyStores: an ingest request stores what it received and
// answers; nothing is processed until the tick runs, which then processes
// every request's items — an event without an id getting the id derived
// from its queue item.
func TestIngestOnlyStores(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)

	if rec := ingest(r, "/ingest/event", `{"event":"purchase","count":2}`); rec.Code != http.StatusAccepted {
		t.Fatalf("ingest: %d %s", rec.Code, rec.Body)
	}
	if rec := ingest(r, "/ingest/track", `{"items":[{"event":"view"},{"model":"order","id":"o1","data":{"total":9}}]}`); rec.Code != http.StatusAccepted {
		t.Fatalf("track: %d %s", rec.Code, rec.Body)
	}
	if rec := ingest(r, "/ingest/batch", `{"events":[{"event":"a"},{"event":"b"}]}`); rec.Code != http.StatusAccepted {
		t.Fatalf("batch: %d %s", rec.Code, rec.Body)
	}
	if n := countDocs(t, s, store.ColIncomingEvents, bson.M{"status": models.QueueWaiting, "attempts": bson.M{"$not": bson.M{"$gt": 0}}}); n != 4 {
		t.Errorf("unclaimed queue items after the answers = %d, want 4", n)
	}
	for _, col := range []string{store.ColOccurrences, store.ColAggDaily, store.ColEntities} {
		if n := countDocs(t, s, col, bson.M{}); n != 0 {
			t.Errorf("%s holds %d documents before any tick; the requests processed", col, n)
		}
	}

	if !tickOnce(t, r) {
		t.Fatal("the tick did not run")
	}
	if n := countDocs(t, s, store.ColIncomingEvents, bson.M{"status": bson.M{"$ne": models.QueueProcessed}}); n != 0 {
		t.Errorf("%d queue items left unprocessed after the tick", n)
	}
	var item models.QueueItem
	if err := s.Database().Collection(store.ColIncomingEvents).FindOne(context.Background(), bson.M{"kind": "event"}).Decode(&item); err != nil {
		t.Fatal(err)
	}
	if n := countDocs(t, s, store.ColOccurrences, bson.M{"_id": tsc.Id(item.Id + ":0")}); n != 1 {
		t.Errorf("occurrence with the derived id = %d, want 1", n)
	}
	var day struct {
		Count int64 `bson:"count"`
	}
	if err := s.Database().Collection(store.ColAggDaily).FindOne(context.Background(),
		bson.M{"event_key": "purchase"}).Decode(&day); err != nil || day.Count != 2 {
		t.Errorf("agg_daily count = %d (%v), want 2", day.Count, err)
	}
	if n := countDocs(t, s, store.ColEntities, bson.M{"entity_id": "o1"}); n != 1 {
		t.Errorf("record o1 = %d, want 1", n)
	}
}

// TestTickKeepsTime: the first tick processes the queue, gives projects
// their built-in events and prunes past retention; a second call within the
// minute does nothing.
func TestTickKeepsTime(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	ctx := context.Background()

	app := &models.App{Id: "app-1", ProjectId: testProject, Platform: models.PlatformBackend, Active: true}
	left, err := queue.New(s).Enqueue(ctx, "event", app, queue.Meta{}, []byte(`{"event":"late"}`))
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().AddDate(0, 0, -200)
	if _, err := s.Data(tsc).C(store.ColOccurrences).InsertOne(ctx, models.Occurrence{
		Id: tsc.Id("ancient"), EventKey: "late", Timestamp: old,
	}); err != nil {
		t.Fatal(err)
	}

	if !tickOnce(t, r) {
		t.Fatal("the first tick did not run")
	}
	var got models.QueueItem
	if err := s.Database().Collection(store.ColIncomingEvents).FindOne(ctx, bson.M{"_id": left.Id}).Decode(&got); err != nil || got.Status != models.QueueProcessed {
		t.Errorf("the queued item: %s %v, want processed by the tick", got.Status, err)
	}
	if n := countDocs(t, s, store.ColEvents, bson.M{"project_id": testProject, "key": models.BuiltinLogin}); n != 1 {
		t.Errorf("built-in login event = %d, want seeded by the first tick", n)
	}
	if n := countDocs(t, s, store.ColOccurrences, bson.M{"_id": tsc.Id("ancient")}); n != 0 {
		t.Error("an occurrence past the project's retention survived the first tick")
	}

	// Within the minute: nothing runs, and an item stored now waits for the
	// next tick.
	next, err := queue.New(s).Enqueue(ctx, "event", app, queue.Meta{}, []byte(`{"event":"later"}`))
	if err != nil {
		t.Fatal(err)
	}
	if tickOnce(t, r) {
		t.Error("a second tick ran within the minute")
	}
	if n := countDocs(t, s, store.ColIncomingEvents, bson.M{"_id": next.Id, "status": models.QueueWaiting}); n != 1 {
		t.Error("a call within the minute processed the queue")
	}
}

// TestDeletionsRunInTheTick: deleting a project only marks it — gone from
// every screen and key at once — and the tick removes it and its data.
func TestDeletionsRunInTheTick(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	owner := signIn(t, s, models.RoleOwner)
	if rec := ingest(r, "/ingest/event", `{"event":"purchase"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("ingest: %d", rec.Code)
	}
	drain(t, s)

	if rec := call(r, http.MethodDelete, "/api/project", owner, `{"confirm":"Project `+testProject+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := ingest(r, "/ingest/event", `{"event":"purchase"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("ingest into a deleted project: %d, want 401", rec.Code)
	}
	if n := countDocs(t, s, store.ColOccurrences, bson.M{"project_id": testProject}); n == 0 {
		t.Fatal("the delete request removed data itself; only the tick may")
	}

	if !tickOnce(t, r) {
		t.Fatal("the tick did not run")
	}
	if n := countDocs(t, s, store.ColProjects, bson.M{"_id": testProject}); n != 0 {
		t.Error("the project survived the tick")
	}
	for _, col := range store.ProjectCollections {
		if n := countDocs(t, s, col, bson.M{"project_id": testProject}); n != 0 {
			t.Errorf("%s kept %d documents of the deleted project", col, n)
		}
	}
}
