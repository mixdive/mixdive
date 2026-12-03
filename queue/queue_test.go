// Lease-machinery tests: claims are exclusive, expired leases retry,
// releases schedule retries, and resolution finalizes an item for good.
//
// The tests run against a real MongoDB — the lease guarantee IS a MongoDB
// findAndModify guarantee, so mocking the database would test nothing. They
// use a throwaway database (dropped afterwards) on MIXDIVE_TEST_MONGODB_URI,
// defaulting to mongodb://localhost:27017, and skip when it is unreachable.
// Deliberately not MONGODB_URI: a sourced .env must never point tests at a
// shared cluster.
package queue

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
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

func testApp() *models.App {
	return &models.App{Id: "test-app", ProjectId: "test-project", Name: "Test", Platform: models.PlatformBackend, Active: true}
}

func TestClaimLeasesExclusively(t *testing.T) {
	ctx := context.Background()
	q := New(testStore(t))
	for _, body := range []string{`{"n":1}`, `{"n":2}`} {
		if _, err := q.Enqueue(ctx, "event", testApp(), Meta{}, []byte(body)); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	first, err := q.ClaimOldest(ctx)
	if err != nil || first == nil {
		t.Fatalf("first claim: item=%v err=%v", first, err)
	}
	if string(first.Body) != `{"n":1}` {
		t.Errorf("claims must be FIFO: got body %s", first.Body)
	}
	if first.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", first.Attempts)
	}
	if until := time.Until(first.LeaseUntil); until <= 0 || until > LeaseDuration {
		t.Errorf("lease_until %v not within (now, now+%v]", first.LeaseUntil, LeaseDuration)
	}

	second, err := q.ClaimOldest(ctx)
	if err != nil || second == nil {
		t.Fatalf("second claim: item=%v err=%v", second, err)
	}
	if second.Id == first.Id {
		t.Fatalf("second claim returned the already-leased item %s", first.Id)
	}

	// Both items leased: nothing is claimable until a lease expires.
	if extra, err := q.ClaimOldest(ctx); err != nil || extra != nil {
		t.Fatalf("claim with all items leased: item=%v err=%v, want nil, nil", extra, err)
	}
}

func TestExpiredLeaseIsReclaimed(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	q := New(s)
	if _, err := q.Enqueue(ctx, "event", testApp(), Meta{}, []byte(`{}`)); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	item, err := q.ClaimOldest(ctx)
	if err != nil || item == nil {
		t.Fatalf("claim: item=%v err=%v", item, err)
	}

	// Simulate a crashed worker: its lease simply runs out.
	if _, err := s.Database().Collection(store.ColIncomingEvents).UpdateByID(ctx, item.Id,
		bson.M{"$set": bson.M{"lease_until": time.Now().UTC().Add(-time.Second)}}); err != nil {
		t.Fatalf("expire lease: %v", err)
	}

	again, err := q.ClaimOldest(ctx)
	if err != nil || again == nil {
		t.Fatalf("reclaim after expiry: item=%v err=%v", again, err)
	}
	if again.Id != item.Id {
		t.Errorf("reclaimed %s, want the expired item %s", again.Id, item.Id)
	}
	if again.Attempts != 2 {
		t.Errorf("attempts after reclaim = %d, want 2", again.Attempts)
	}
}

func TestReleaseSchedulesRetry(t *testing.T) {
	ctx := context.Background()
	q := New(testStore(t))
	if _, err := q.Enqueue(ctx, "event", testApp(), Meta{}, []byte(`{}`)); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	item, err := q.ClaimOldest(ctx)
	if err != nil || item == nil {
		t.Fatalf("claim: item=%v err=%v", item, err)
	}

	// Release with no delay: immediately claimable again, error recorded.
	if err := q.Release(ctx, item, 0, "db blinked"); err != nil {
		t.Fatalf("release: %v", err)
	}
	again, err := q.ClaimOldest(ctx)
	if err != nil || again == nil || again.Id != item.Id {
		t.Fatalf("claim after zero-delay release: item=%v err=%v, want %s", again, err, item.Id)
	}
	if again.LastError != "db blinked" {
		t.Errorf("last_error = %q, want the release reason", again.LastError)
	}

	// Release with a delay: not claimable until the delay has passed.
	if err := q.Release(ctx, item, time.Hour, "still down"); err != nil {
		t.Fatalf("release with delay: %v", err)
	}
	if early, err := q.ClaimOldest(ctx); err != nil || early != nil {
		t.Fatalf("claim before retry delay: item=%v err=%v, want nil, nil", early, err)
	}
}

func TestResolveFinalizesItem(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	q := New(s)
	if _, err := q.Enqueue(ctx, "event", testApp(), Meta{UserAgent: "UA", AcceptLanguage: "tr"}, []byte(`{}`)); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	item, err := q.ClaimOldest(ctx)
	if err != nil || item == nil {
		t.Fatalf("claim: item=%v err=%v", item, err)
	}
	if err := q.Resolve(ctx, item, models.QueueProcessed, ""); err != nil {
		t.Fatalf("resolve: %v", err)
	}

	// Resolved items never come back, even after their lease would expire.
	if _, err := s.Database().Collection(store.ColIncomingEvents).UpdateByID(ctx, item.Id,
		bson.M{"$set": bson.M{"lease_until": time.Now().UTC().Add(-time.Second)}}); err != nil {
		t.Fatalf("backdate lease: %v", err)
	}
	if ghost, err := q.ClaimOldest(ctx); err != nil || ghost != nil {
		t.Fatalf("claim after resolve: item=%v err=%v, want nil, nil", ghost, err)
	}

	var raw bson.M
	if err := s.Database().Collection(store.ColIncomingEvents).FindOne(ctx, bson.M{"_id": item.Id}).Decode(&raw); err != nil {
		t.Fatalf("read resolved doc: %v", err)
	}
	if raw["status"] != string(models.QueueProcessed) {
		t.Errorf("status = %v, want processed", raw["status"])
	}
	for _, field := range []string{"user_agent", "accept_language", "last_error"} {
		if _, there := raw[field]; there {
			t.Errorf("%s not scrubbed at resolve", field)
		}
	}
}

func TestConcurrentClaimsNeverShareAnItem(t *testing.T) {
	ctx := context.Background()
	q := New(testStore(t))
	const total = 30
	bodies := make([][]byte, total)
	for i := range bodies {
		bodies[i] = []byte(fmt.Sprintf(`{"n":%d}`, i))
	}
	if _, err := q.EnqueueBatch(ctx, "event", testApp(), Meta{}, bodies); err != nil {
		t.Fatalf("enqueue batch: %v", err)
	}

	// Four "instances" race for claims until the queue is empty. Every item
	// must be handed out exactly once — the MongoDB-backed lease is the only
	// thing preventing double processing here.
	var mu sync.Mutex
	claimed := map[string]int{}
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				item, err := q.ClaimOldest(ctx)
				if err != nil {
					t.Errorf("claim: %v", err)
					return
				}
				if item == nil {
					return
				}
				mu.Lock()
				claimed[item.Id]++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(claimed) != total {
		t.Fatalf("claimed %d distinct items, want %d", len(claimed), total)
	}
	for id, n := range claimed {
		if n != 1 {
			t.Errorf("item %s claimed %d times", id, n)
		}
	}
}

// TestStatsArePerProject: two projects share the queue, and each one's
// figures count only its own items — the pipeline card of one project
// never shows another's traffic.
func TestStatsArePerProject(t *testing.T) {
	ctx := context.Background()
	q := New(testStore(t))
	a := testApp()
	b := &models.App{Id: "other-app", ProjectId: "other-project", Platform: models.PlatformWeb, Active: true}
	for i := 0; i < 3; i++ {
		if _, err := q.Enqueue(ctx, "event", a, Meta{}, []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := q.Enqueue(ctx, "event", b, Meta{}, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	// Settle the oldest item twice, as a stalled worker and its replacement
	// would: the totals move once.
	item, err := q.ClaimOldest(ctx)
	if err != nil || item == nil {
		t.Fatalf("claim: %v %v", item, err)
	}
	_ = q.Resolve(ctx, item, models.QueueProcessed, "")
	_ = q.Resolve(ctx, item, models.QueueProcessed, "")
	sa, err := q.GetStats(ctx, store.Scope{ProjectId: a.ProjectId})
	if err != nil {
		t.Fatal(err)
	}
	sb, err := q.GetStats(ctx, store.Scope{ProjectId: b.ProjectId})
	if err != nil {
		t.Fatal(err)
	}
	if sa.Waiting != 2 || sa.ProcessedTotal != 1 || sa.ReceivedTotal != 3 {
		t.Errorf("project a: %+v", sa)
	}
	if sb.Waiting != 1 || sb.ProcessedTotal != 0 || sb.ReceivedTotal != 1 {
		t.Errorf("project b: %+v", sb)
	}
	if _, err := q.Enqueue(ctx, "event", &models.App{Id: "x", Active: true}, Meta{}, []byte(`{}`)); err == nil {
		t.Error("an app without a project was enqueued")
	}
}
