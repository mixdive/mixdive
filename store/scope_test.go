// Project scoping tests (models.Project): the id and filter algebra, and
// the startup check that refuses a database written by the single-project
// server.
//
// The Mongo-backed tests run against a throwaway database
// (MIXDIVE_TEST_MONGODB_URI, default localhost:27017 — deliberately not
// MONGODB_URI) and skip when it is unreachable.
package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
)

func TestScopeIdPrefixesEveryProject(t *testing.T) {
	a, b, none := Scope{ProjectId: "p1"}, Scope{ProjectId: "p2"}, Scope{}
	for _, raw := range []string{"purchase", "user|event|role", "order|o1"} {
		if a.Id(raw) == raw || a.Id(raw) == b.Id(raw) {
			t.Errorf("Id(%q): projects must never share a document id: %q / %q", raw, a.Id(raw), b.Id(raw))
		}
		if got := a.Raw(a.Id(raw)); got != raw {
			t.Errorf("Raw(Id(%q)) = %q", raw, got)
		}
		if got := none.Id(raw); got != raw {
			t.Errorf("unscoped Id(%q) = %q, want unchanged", raw, got)
		}
	}
	if got := a.Ids([]string{"a", "b"}); got[0] != a.Id("a") || got[1] != a.Id("b") {
		t.Errorf("Ids = %v", got)
	}
}

func TestScopeFilterAndStamp(t *testing.T) {
	sc := Scope{ProjectId: "p1"}
	f := sc.Filter(bson.M{"day": "2026-09-08"})
	if f[ProjectField] != "p1" || f["day"] != "2026-09-08" {
		t.Errorf("Filter = %v, want the project added beside the caller's keys", f)
	}
	if got := sc.Match()[ProjectField]; got != "p1" {
		t.Errorf("Match = %v, want the project", got)
	}
	if got := sc.Stamp(bson.M{"key": "x"}); got[ProjectField] != "p1" || got["key"] != "x" {
		t.Errorf("Stamp = %v", got)
	}
	if got := (Scope{}).Filter(bson.M{"day": "x"}); len(got) != 1 {
		t.Errorf("unscoped Filter = %v, want the caller's filter untouched", got)
	}
}

// testStore connects to a throwaway database, dropped after the test.
func testStore(t *testing.T) *Store {
	t.Helper()
	uri := os.Getenv("MIXDIVE_TEST_MONGODB_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	s, err := ConnectDB(ctx, uri, fmt.Sprintf("mixdive_test_%d", time.Now().UnixNano()))
	if err != nil {
		t.Skipf("MongoDB not reachable at %s (set MIXDIVE_TEST_MONGODB_URI): %v", uri, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.db.Drop(ctx)
		_ = s.Client.Disconnect(ctx)
	})
	return s
}

// TestCheckPlatform: an empty database and one the setup form wrote open;
// a single-project installation's database is refused.
func TestCheckPlatform(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	if err := s.CheckPlatform(ctx); err != nil {
		t.Fatalf("empty database refused: %v", err)
	}
	if _, err := s.Platform(ColConfig).InsertOne(ctx, bson.M{
		"_id": models.ConfigurationId, "project_name": "Acme", "retention_days": 90,
	}); err != nil {
		t.Fatalf("insert config: %v", err)
	}
	if err := s.CheckPlatform(ctx); err != ErrNotPlatform {
		t.Fatalf("single-project database: err = %v, want ErrNotPlatform", err)
	}
	if _, err := s.Platform(ColConfig).UpdateByID(ctx, models.ConfigurationId,
		bson.M{"$set": bson.M{"schema": models.PlatformSchema}}); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckPlatform(ctx); err != nil {
		t.Fatalf("platform database refused: %v", err)
	}
}
