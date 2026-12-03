// Received-log tests (Settings → Logs): the handler lists the
// queue newest-first with the outcome and payload of every item, and caps
// both the row count and the echoed body.
//
// Like the queue and worker suites, these run against a real MongoDB on
// MIXDIVE_TEST_MONGODB_URI (default mongodb://localhost:27017, throwaway
// database, skipped when unreachable) — deliberately never MONGODB_URI.
package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

func testStore(t *testing.T) *store.Store {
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
	return s
}

// testApp stores an app so the log can resolve its name.
func testApp(t *testing.T, s *store.Store) *models.App {
	t.Helper()
	app := &models.App{Id: "app-1", ProjectId: testProject, Name: "Storefront", Platform: models.PlatformWeb, Active: true, CreatedAt: time.Now().UTC()}
	if _, err := s.Data(store.Scope{ProjectId: testProject}).C(store.ColApps).InsertOne(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	return app
}

// testProject is the project the log tests read, the one RequireProject
// would have resolved.
const testProject = "project-1"

// getLog calls the handler the way the router does — inside the project —
// and decodes its rows.
func getLog(t *testing.T, s *store.Store) ([]map[string]any, int) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	inProject := func(c *gin.Context) { c.Set(ctxScope, store.Scope{ProjectId: testProject}) }
	r.GET("/api/queue/log", inProject, QueueLog(s))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/queue/log", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("queue log: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Log   []map[string]any `json:"log"`
		Limit int              `json:"limit"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Log, body.Limit
}

func TestQueueLogListsNewestFirstWithOutcomes(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	q := queue.New(s)
	app := testApp(t, s)

	// Three items in receipt order; the first two get resolved, the third
	// stays waiting.
	enqueue := func(kind string, meta queue.Meta, body string) {
		if _, err := q.Enqueue(ctx, kind, app, meta, []byte(body)); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}
	enqueue("event", queue.Meta{AppVersion: "1.2.0", UserAgent: "curl/8"}, `{"event_key":"first"}`)
	enqueue("user", queue.Meta{}, `{"user_id":"u1"`)
	enqueue("track", queue.Meta{DeviceId: "d1", SessionId: "s1", Context: []byte(`{"language":"tr"}`)}, `{"items":[{"event":"third"}]}`)
	first, err := q.ClaimOldest(ctx)
	if err != nil || first == nil {
		t.Fatalf("claim first: %v %v", first, err)
	}
	if err := q.Resolve(ctx, first, models.QueueProcessed, ""); err != nil {
		t.Fatal(err)
	}
	second, err := q.ClaimOldest(ctx)
	if err != nil || second == nil {
		t.Fatalf("claim second: %v %v", second, err)
	}
	if err := q.Resolve(ctx, second, models.QueueFailed, "malformed JSON: unexpected end of JSON input"); err != nil {
		t.Fatal(err)
	}

	rows, limit := getLog(t, s)
	if limit != QueueLogLimit {
		t.Errorf("limit = %d, want %d", limit, QueueLogLimit)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	want := []struct {
		kind, status, body string
	}{
		{"track", "waiting", `{"items":[{"event":"third"}]}`},
		{"user", "failed", `{"user_id":"u1"`},
		{"event", "processed", `{"event_key":"first"}`},
	}
	for i, w := range want {
		r := rows[i]
		if r["kind"] != w.kind || r["status"] != w.status || r["body"] != w.body {
			t.Errorf("row %d = %v/%v/%v, want %v/%v/%v", i, r["kind"], r["status"], r["body"], w.kind, w.status, w.body)
		}
		if r["app_name"] != "Storefront" || r["platform"] != "web" {
			t.Errorf("row %d app = %v/%v, want Storefront/web", i, r["app_name"], r["platform"])
		}
		if r["size"] != float64(len(w.body)) || r["truncated"] != false {
			t.Errorf("row %d size/truncated = %v/%v", i, r["size"], r["truncated"])
		}
		if _, ok := r["user_agent"]; ok {
			t.Errorf("row %d echoes the captured user agent", i)
		}
	}
	// The newest item is still waiting: never processed, its envelope
	// stamps intact.
	if rows[0]["processed_at"] != nil || rows[0]["attempts"] != float64(0) {
		t.Errorf("waiting row = processed_at %v attempts %v", rows[0]["processed_at"], rows[0]["attempts"])
	}
	if rows[0]["device_id"] != "d1" || rows[0]["session_id"] != "s1" || rows[0]["context"] != `{"language":"tr"}` {
		t.Errorf("waiting row stamps = %v/%v/%v", rows[0]["device_id"], rows[0]["session_id"], rows[0]["context"])
	}
	if rows[1]["fail_reason"] != "malformed JSON: unexpected end of JSON input" || rows[1]["processed_at"] == nil {
		t.Errorf("failed row = reason %v processed_at %v", rows[1]["fail_reason"], rows[1]["processed_at"])
	}
	if rows[2]["app_version"] != "1.2.0" || rows[2]["attempts"] != float64(1) || rows[2]["processed_at"] == nil {
		t.Errorf("processed row = version %v attempts %v processed_at %v", rows[2]["app_version"], rows[2]["attempts"], rows[2]["processed_at"])
	}
	// Ids — sorted UUIDs, the queue's order — descend with the rows.
	if !(rows[0]["id"].(string) > rows[1]["id"].(string) && rows[1]["id"].(string) > rows[2]["id"].(string)) {
		t.Errorf("ids not descending: %v %v %v", rows[0]["id"], rows[1]["id"], rows[2]["id"])
	}
}

func TestQueueLogCapsRowsAndBodies(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	q := queue.New(s)
	app := testApp(t, s)

	// One batch of more items than the log shows; the newest carries a
	// body over the echo cap.
	n := QueueLogLimit + 5
	bodies := make([][]byte, n)
	for i := range bodies {
		bodies[i] = []byte(fmt.Sprintf(`{"n":%d}`, i))
	}
	big := `{"pad":"` + strings.Repeat("x", QueueLogBodyCap) + `"}`
	bodies[n-1] = []byte(big)
	if _, err := q.EnqueueBatch(ctx, "item", app, queue.Meta{}, bodies); err != nil {
		t.Fatalf("enqueue batch: %v", err)
	}

	rows, _ := getLog(t, s)
	if len(rows) != QueueLogLimit {
		t.Fatalf("rows = %d, want %d", len(rows), QueueLogLimit)
	}
	top := rows[0]
	if top["truncated"] != true || len(top["body"].(string)) != QueueLogBodyCap || top["size"] != float64(len(big)) {
		t.Errorf("oversized body: truncated %v len %d size %v", top["truncated"], len(top["body"].(string)), top["size"])
	}
	if rows[1]["body"] != fmt.Sprintf(`{"n":%d}`, n-2) {
		t.Errorf("second row = %v, want the item before the newest", rows[1]["body"])
	}
	if last := rows[QueueLogLimit-1]["body"]; last != fmt.Sprintf(`{"n":%d}`, n-QueueLogLimit) {
		t.Errorf("last row = %v, want the %dth newest", last, QueueLogLimit)
	}
}
