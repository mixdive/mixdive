// Update-check tests: the answer is cached on the configuration document
// and the fetch must happen at most once per window, so these run against a
// real MongoDB like the queue and worker suites — throwaway database on
// MIXDIVE_TEST_MONGODB_URI (default mongodb://localhost:27017), skipped when
// nothing answers. The feed itself is an httptest server: no test ever
// reaches docs.mixdive.com.
package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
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

// configure writes the one configuration document the checker caches onto.
func configure(t *testing.T, s *store.Store, disabled bool) {
	t.Helper()
	_, err := s.Database().Collection(store.ColConfig).InsertOne(context.Background(), models.Configuration{
		Id:                  models.ConfigurationId,
		Schema:              models.PlatformSchema,
		UpdateCheckDisabled: disabled,
		CreatedAt:           time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert configuration: %v", err)
	}
}

func cfgOf(t *testing.T, s *store.Store) *models.Configuration {
	t.Helper()
	c, err := s.GetConfiguration(context.Background())
	if err != nil {
		t.Fatalf("read configuration: %v", err)
	}
	return c
}

// feedServer serves body with a request counter, so a test can prove how
// many times the feed was actually read.
func feedServer(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		// Nothing about the installation may be sent. The User-Agent is the
		// bare product name and there is no query string at all.
		if r.URL.RawQuery != "" {
			t.Errorf("feed was called with a query string: %q", r.URL.RawQuery)
		}
		if ua := r.Header.Get("User-Agent"); ua != "Mixdive" {
			t.Errorf("User-Agent = %q, want %q", ua, "Mixdive")
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func checkerFor(s *store.Store, url string) *Checker {
	return NewWith(s, url, &http.Client{Timeout: 2 * time.Second})
}

// The happy path: read the feed once, cache it on the configuration, and
// answer from the cache until the window expires.
func TestCheckStoresAndCaches(t *testing.T) {
	s := testStore(t)
	configure(t, s, false)
	srv, hits := feedServer(t, 200, `{"version":"0.2","released":"2026-09-21","notes":"https://docs.mixdive.com/reference/version-history/"}`)
	chk := checkerFor(s, srv.URL)
	ctx := context.Background()

	st := chk.State(ctx, cfgOf(t, s))
	if st.Latest != "0.2" || st.Released != "2026-09-21" {
		t.Fatalf("first check = %+v, want 0.2 / 2026-09-21", st)
	}
	if st.Error != "" {
		t.Fatalf("unexpected error: %q", st.Error)
	}
	if !st.Available("0.1.1") {
		t.Error("0.2 should be available over 0.1.1")
	}
	if st.CheckedAt.IsZero() {
		t.Error("checked_at not stamped")
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("feed read %d times on the first check, want 1", n)
	}

	// Cached: however many admins open the panel, the feed is read once per
	// window.
	for i := 0; i < 3; i++ {
		if got := chk.State(ctx, cfgOf(t, s)).Latest; got != "0.2" {
			t.Fatalf("cached check = %q, want 0.2", got)
		}
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("feed read %d times, want 1 — the cache is not holding", n)
	}

	// Stale again once the window has passed.
	backdate(t, s, time.Now().UTC().Add(-freshFor-time.Minute))
	chk.State(ctx, cfgOf(t, s))
	if n := hits.Load(); n != 2 {
		t.Fatalf("feed read %d times after the window expired, want 2", n)
	}
}

// Switched off means no outbound request at all — the promise the setting
// exists to keep.
func TestCheckDisabledNeverCalls(t *testing.T) {
	s := testStore(t)
	configure(t, s, true)
	srv, hits := feedServer(t, 200, `{"version":"0.2"}`)
	chk := checkerFor(s, srv.URL)

	st := chk.State(context.Background(), cfgOf(t, s))
	if st != (models.UpdateState{}) {
		t.Fatalf("disabled check answered %+v, want the zero state", st)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("feed read %d times with the check off, want 0", n)
	}
}

// A server with no egress: the failure is recorded, the last known good
// version survives it, and the retry is spaced by the shorter window.
func TestCheckFailureKeepsLastKnownGood(t *testing.T) {
	s := testStore(t)
	configure(t, s, false)
	ok, _ := feedServer(t, 200, `{"version":"0.2","released":"2026-09-21"}`)
	chk := checkerFor(s, ok.URL)
	ctx := context.Background()
	if got := chk.State(ctx, cfgOf(t, s)).Latest; got != "0.2" {
		t.Fatalf("setup check = %q, want 0.2", got)
	}

	bad, hits := feedServer(t, 500, "nope")
	chk = checkerFor(s, bad.URL)
	backdate(t, s, time.Now().UTC().Add(-freshFor-time.Minute))

	st := chk.State(ctx, cfgOf(t, s))
	if st.Error == "" {
		t.Fatal("a 500 should be recorded as an error")
	}
	if st.Latest != "0.2" {
		t.Errorf("latest = %q, want the last known good 0.2", st.Latest)
	}
	if !st.Available("0.1.1") {
		t.Error("a failed check must not hide a known update")
	}

	// A failure is cached too: the retry window, not every page load.
	chk.State(ctx, cfgOf(t, s))
	if n := hits.Load(); n != 1 {
		t.Fatalf("feed read %d times after a failure, want 1", n)
	}
	// ...but it is retried sooner than a success would be.
	backdate(t, s, time.Now().UTC().Add(-retryAfter-time.Minute))
	chk.State(ctx, cfgOf(t, s))
	if n := hits.Load(); n != 2 {
		t.Fatalf("feed read %d times after the retry window, want 2", n)
	}
}

// What the feed says is validated before it is believed.
func TestFeedValidation(t *testing.T) {
	cases := []struct {
		name, body  string
		wantErr     bool
		wantVersion string
		wantNotes   string
	}{
		{name: "garbage", body: "not json", wantErr: true},
		{name: "no version", body: `{"released":"2026-09-21"}`, wantErr: true},
		// A pre-release is deliberately unreadable, so publishing one never
		// prompts an installation to move to it.
		{name: "pre-release", body: `{"version":"0.3.0-rc1"}`, wantErr: true},
		{name: "plain version", body: `{"version":"0.2"}`, wantVersion: "0.2"},
		// The notes URL is rendered as a link, so only https survives.
		{name: "http notes dropped", body: `{"version":"0.2","notes":"http://example.com/x"}`, wantVersion: "0.2"},
		{name: "javascript notes dropped", body: `{"version":"0.2","notes":"javascript:alert(1)"}`, wantVersion: "0.2"},
		{
			name:        "https notes kept",
			body:        `{"version":"0.2","notes":"https://docs.mixdive.com/x/"}`,
			wantVersion: "0.2",
			wantNotes:   "https://docs.mixdive.com/x/",
		},
		// A later release may add fields; an older installation ignores them.
		{name: "unknown fields ignored", body: `{"version":"0.2","min_supported":"0.1","whatever":[1,2]}`, wantVersion: "0.2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := testStore(t)
			configure(t, s, false)
			srv, _ := feedServer(t, 200, c.body)
			st := checkerFor(s, srv.URL).State(context.Background(), cfgOf(t, s))
			if c.wantErr {
				if st.Error == "" {
					t.Fatalf("state = %+v, want an error", st)
				}
				return
			}
			if st.Error != "" {
				t.Fatalf("unexpected error: %q", st.Error)
			}
			if st.Latest != c.wantVersion {
				t.Errorf("latest = %q, want %q", st.Latest, c.wantVersion)
			}
			if st.Notes != c.wantNotes {
				t.Errorf("notes = %q, want %q", st.Notes, c.wantNotes)
			}
		})
	}
}

// backdate moves the cached check's timestamp into the past, so the next
// call sees a stale answer without the test sleeping.
func backdate(t *testing.T, s *store.Store, at time.Time) {
	t.Helper()
	_, err := s.Database().Collection(store.ColConfig).UpdateByID(context.Background(), models.ConfigurationId,
		bson.M{"$set": bson.M{"update.checked_at": at}})
	if err != nil {
		t.Fatalf("backdate: %v", err)
	}
}
