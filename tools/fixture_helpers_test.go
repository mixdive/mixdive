package tools_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/worker"
)

// testStore connects to a throwaway database (MIXDIVE_TEST_MONGODB_URI,
// default localhost:27017, never MONGODB_URI), skipping when nothing
// answers, and drops it when the test ends.
func testStore(t *testing.T, prefix string) *store.Store {
	t.Helper()
	uri := os.Getenv("MIXDIVE_TEST_MONGODB_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := store.ConnectDB(ctx, uri, fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano()))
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

// setupPlatform writes the server configuration and one project per id,
// all in one organization, every module enabled.
func setupPlatform(t *testing.T, s *store.Store, reg *module.Registry, retention int, projects ...models.Project) {
	t.Helper()
	ctx := context.Background()
	if err := reg.EnsureIndexes(ctx, s.Database()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Platform(store.ColConfig).InsertOne(ctx, models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema, ServerUrl: "https://a.example", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		p.OrgId = "test-org"
		p.RetentionDays = retention
		p.CreatedAt = time.Now().UTC()
		if _, err := s.Platform(store.ColProjects).InsertOne(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
}

// drainQueue runs the real worker over everything queued and fails the
// test if any item failed.
func drainQueue(t *testing.T, s *store.Store, q *queue.Queue, reg *module.Registry) {
	t.Helper()
	_, failed, err := worker.New(s, q, reg).Drain(context.Background(), time.Now().Add(2*time.Minute), 1)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if failed != 0 {
		t.Fatalf("drain: %d queue items failed", failed)
	}
}
