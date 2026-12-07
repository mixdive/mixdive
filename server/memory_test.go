package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/sources"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/worker"
)

// TestTimelineFromApiAndVersions: a deploy script writes the timeline with
// a backend key (a web key is refused), an id upserts, a dismissed entry
// stays dismissed; the first version an app is seen with drafts nothing,
// a newer one drafts an entry waiting for a description, an older one
// drafts nothing, and describing it confirms it.
func TestTimelineFromApiAndVersions(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	owner := signIn(t, s, models.RoleOwner)
	ctx := context.Background()
	d := s.Data(store.Scope{ProjectId: testProject})
	if _, err := d.C(store.ColApps).InsertOne(ctx, models.App{Id: "web-1", Name: "Web", Platform: models.PlatformWeb,
		APIKey: "mx_web_key", Active: true}); err != nil {
		t.Fatal(err)
	}
	ua := "curl/8"

	// A web key cannot write the timeline.
	req := httptest.NewRequest(http.MethodPost, "/ingest/timeline", strings.NewReader(`{"title":"x"}`))
	req.Header.Set("X-Api-Key", "mx_web_key")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("a web key writing the timeline: %d, want 403", rec.Code)
	}
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "2.3.0",
		`{"id":"deploy-1","kind":"release","title":"Deploy 2.3.0","description":"New onboarding step 2","timestamp":"2026-11-23T09:00:00Z","link":"https://ci.example/1"}`)
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "", `{"id":"deploy-1","title":"Deploy 2.3.0 (hotfix)"}`)
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "", `{"id":"exp-1","kind":"experiment","title":"Pricing test","timestamp":"2026-11-20T00:00:00Z","until":"2026-11-27T00:00:00Z"}`)
	drain(t, s)
	var e models.TimelineEntry
	if err := d.C(store.ColTimeline).FindOne(ctx, bson.M{"_id": store.Scope{ProjectId: testProject}.Id("api|deploy-1")}).Decode(&e); err != nil {
		t.Fatal(err)
	}
	if e.Title != "Deploy 2.3.0 (hotfix)" || e.Source != models.SourceAPI || e.Status != models.EntryConfirmed ||
		len(e.Apps) != 1 || e.Apps[0] != "app-1" {
		t.Errorf("the API entry: %+v", e)
	}
	if n, _ := d.C(store.ColTimeline).CountDocuments(ctx, bson.M{"source": models.SourceAPI}); n != 2 {
		t.Errorf("API entries = %d, want 2 (an id upserts)", n)
	}
	// A dismissed entry stays dismissed when the script sends it again.
	if rec := call(r, http.MethodDelete, "/api/timeline/"+e.Id, owner, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("dismissing: %d %s", rec.Code, rec.Body)
	}
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "", `{"id":"deploy-1","title":"Deploy 2.3.0 again"}`)
	drain(t, s)
	_ = d.C(store.ColTimeline).FindOne(ctx, bson.M{"_id": e.Id}).Decode(&e)
	if e.Status != models.EntryDismissed {
		t.Errorf("a re-sent dismissed entry came back: %s", e.Status)
	}
	// A malformed entry fails its queue item, visibly.
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "", `{"kind":"party","title":"x"}`)
	if _, failed, _ := workerFor(s).Drain(ctx, time.Now().Add(time.Minute), 1); failed != 1 {
		t.Errorf("an unknown kind failed %d items, want 1", failed)
	}

	// Versions: the first one an app is seen with is not a release.
	event := func(version string) {
		ingestAs(t, r, "/ingest/event", "mx_server_test", ua, version, `{"event":"app_opened"}`)
		drain(t, s)
	}
	detected := func() []models.TimelineEntry {
		cur, _ := d.C(store.ColTimeline).Find(ctx, bson.M{"source": models.SourceDetected})
		var out []models.TimelineEntry
		_ = cur.All(ctx, &out)
		return out
	}
	event("1.0.0")
	if n := len(detected()); n != 0 {
		t.Fatalf("the app's first version drafted %d entries", n)
	}
	event("1.1.0")
	event("1.1.0")
	got := detected()
	if len(got) != 1 || got[0].AppVersion != "1.1.0" || got[0].Status != models.EntryNeedsDescription ||
		!strings.Contains(got[0].Title, "Backend 1.1.0") {
		t.Fatalf("a newer version: %+v", got)
	}
	event("0.9.0")
	if n := len(detected()); n != 1 {
		t.Errorf("an older version drafted an entry too (%d)", n)
	}
	// A deploy script describing that version settles the draft; a version
	// the script described first drafts nothing.
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "1.2.0", `{"id":"deploy-120","title":"Backend 1.2.0"}`)
	drain(t, s)
	event("1.2.0")
	for _, e := range detected() {
		if e.AppVersion == "1.2.0" {
			t.Errorf("a version the deploy script described was drafted too: %+v", e)
		}
	}
	// The home and the timeline screen show it waiting.
	if rec := call(r, http.MethodGet, "/api/home", owner, ""); !strings.Contains(rec.Body.String(), "1.1.0") {
		t.Errorf("home does not show the waiting version: %s", rec.Body)
	}
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "", `{"id":"deploy-130","title":"Backend 1.3.0"}`)
	event("1.3.0")
	var draft models.TimelineEntry
	_ = d.C(store.ColTimeline).FindOne(ctx, bson.M{"source": models.SourceDetected, "app_version": "1.3.0"}).Decode(&draft)
	if draft.Id == "" {
		t.Fatal("1.3.0 drafted nothing")
	}
	ingestAs(t, r, "/ingest/timeline", "mx_server_test", ua, "1.3.0", `{"id":"deploy-130","title":"Backend 1.3.0","description":"Faster sync"}`)
	drain(t, s)
	_ = d.C(store.ColTimeline).FindOne(ctx, bson.M{"_id": draft.Id}).Decode(&draft)
	if draft.Status != models.EntryDismissed {
		t.Errorf("the draft for a version a later entry described is %s, want dismissed", draft.Status)
	}
	if rec := call(r, http.MethodPatch, "/api/timeline/"+got[0].Id, owner, `{"changed":"New settings screen"}`); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"status":"confirmed"`) {
		t.Errorf("describing the version: %d %s", rec.Code, rec.Body)
	}
	rec = call(r, http.MethodGet, "/api/timeline?days=90", owner, "")
	if !strings.Contains(rec.Body.String(), "New settings screen") || !strings.Contains(rec.Body.String(), "Pricing test") {
		t.Errorf("the timeline: %s", rec.Body)
	}
	// Bad input is refused in words.
	for _, body := range []string{`{"title":""}`, `{"title":"x","kind":"party"}`, `{"title":"x","link":"javascript:alert(1)"}`, `{"title":"x","apps":["nope"]}`} {
		if rec := call(r, http.MethodPost, "/api/timeline", owner, body); rec.Code != http.StatusBadRequest {
			t.Errorf("POST /api/timeline %s: %d, want 400", body, rec.Code)
		}
	}
}

// TestGitHubReleasesReachTheTimeline reads releases from a stand-in for
// GitHub: drafts are skipped, the tag becomes the version and the notes
// what changed, a dismissed release stays dismissed, the token is sent
// but never answered, and a failure is recorded in words.
func TestGitHubReleasesReachTheTimeline(t *testing.T) {
	var calls atomic.Int32
	var auth atomic.Value
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		auth.Store(r.Header.Get("Authorization"))
		if r.URL.Path == "/repos/acme/missing/releases" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path != "/repos/acme/app/releases" {
			t.Errorf("unexpected GitHub path %s", r.URL.Path)
		}
		fmt.Fprint(w, `[
			{"id":3,"tag_name":"v2.4.0","name":"","body":"Draft notes","draft":true,"published_at":null},
			{"id":2,"tag_name":"v2.3.0","name":"Onboarding","body":"New step 2","html_url":"https://github.com/acme/app/releases/v2.3.0","published_at":"2026-11-23T09:00:00Z"},
			{"id":1,"tag_name":"v2.2.4","name":"","body":"Fixes","prerelease":true,"published_at":"2026-11-09T09:00:00Z"}
		]`)
	}))
	defer gh.Close()
	old := sources.GitHubAPI
	sources.GitHubAPI = gh.URL
	defer func() { sources.GitHubAPI = old }()

	r, s := testRouter(t)
	configure(t, s)
	owner := signIn(t, s, models.RoleOwner)
	rec := call(r, http.MethodPut, "/api/settings/sources/github", owner,
		`{"token":"ghp_SECRETTOKEN1234","repos":[{"repo":"https://github.com/acme/app","app_id":"app-1"}]}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "SECRETTOKEN") || !strings.Contains(rec.Body.String(), `"repo":"acme/app"`) {
		t.Fatalf("saving: %d %s", rec.Code, rec.Body)
	}
	rec = call(r, http.MethodPost, "/api/settings/sources/github/sync", owner, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"read":2`) {
		t.Fatalf("reading: %d %s", rec.Code, rec.Body)
	}
	if got, _ := auth.Load().(string); got != "Bearer ghp_SECRETTOKEN1234" {
		t.Errorf("GitHub was sent %q", got)
	}
	ctx := context.Background()
	d := s.Data(store.Scope{ProjectId: testProject})
	cur, _ := d.C(store.ColTimeline).Find(ctx, bson.M{"source": models.SourceGitHub})
	var got []models.TimelineEntry
	_ = cur.All(ctx, &got)
	if len(got) != 2 {
		t.Fatalf("GitHub entries = %d, want 2", len(got))
	}
	var onboarding models.TimelineEntry
	for _, e := range got {
		if e.AppVersion == "2.3.0" {
			onboarding = e
		}
	}
	if onboarding.Title != "Onboarding" || onboarding.Changed != "New step 2" || onboarding.Apps[0] != "app-1" {
		t.Errorf("the 2.3.0 release: %+v", onboarding)
	}
	// The id names the repository, slash included: escaped, as the console
	// sends it.
	if rec := call(r, http.MethodDelete, "/api/timeline/"+url.PathEscape(onboarding.Id), owner, ""); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body)
	}
	call(r, http.MethodPost, "/api/settings/sources/github/sync", owner, "")
	_ = d.C(store.ColTimeline).FindOne(ctx, bson.M{"_id": onboarding.Id}).Decode(&onboarding)
	if onboarding.Status != models.EntryDismissed {
		t.Errorf("a dismissed release came back: %s", onboarding.Status)
	}
	// The tick reads only what is due: just read, so nothing now.
	before := calls.Load()
	sources.SyncDue(ctx, s, nil)
	if calls.Load() != before {
		t.Error("the tick read GitHub again within the hour")
	}
	// A repository GitHub does not know is recorded as the source's error.
	call(r, http.MethodPut, "/api/settings/sources/github", owner, `{"repos":[{"repo":"acme/missing"}]}`)
	rec = call(r, http.MethodPost, "/api/settings/sources/github/sync", owner, "")
	if !strings.Contains(rec.Body.String(), "404") {
		t.Errorf("a missing repository: %s", rec.Body)
	}
	for _, bad := range []string{`{"repos":[{"repo":"not a repo"}]}`, `{"repos":[{"repo":"acme/app","app_id":"nope"}]}`} {
		if rec := call(r, http.MethodPut, "/api/settings/sources/github", owner, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, rec.Code)
		}
	}
	member := signIn(t, s, models.RoleMember)
	if rec := call(r, http.MethodGet, "/api/settings/sources", member, ""); rec.Code != http.StatusForbidden {
		t.Errorf("a member reading Settings → Sources: %d, want 403", rec.Code)
	}
}

// mcpCall posts one JSON-RPC message to /mcp with a token.
func mcpCall(r http.Handler, token, origin, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// TestMcpServesTheTools: an assistant with a personal token initializes,
// lists the tools the admin exposes and calls one on the token's project
// only; a wrong token, a foreign origin, MCP switched off, a revoked token
// and too many calls are refused.
func TestMcpServesTheTools(t *testing.T) {
	r, _, a, b, _ := isolationFixture(t)
	rec := callIn(r, a.project, http.MethodPost, "/api/mcp/tokens", a.owner, `{"name":"Claude Code"}`)
	var created struct {
		Id, Token string
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if rec.Code != http.StatusCreated || !strings.HasPrefix(created.Token, models.AccessTokenPrefix) {
		t.Fatalf("making a token: %d %s", rec.Code, rec.Body)
	}
	if rec := callIn(r, a.project, http.MethodGet, "/api/mcp/tokens", a.owner, ""); strings.Contains(rec.Body.String(), created.Token) {
		t.Error("the token list answers the token")
	}

	rec = mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"protocolVersion":"2025-06-18"`) {
		t.Fatalf("initialize: %d %s", rec.Code, rec.Body)
	}
	if rec := mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); rec.Code != http.StatusAccepted {
		t.Errorf("a notification: %d, want 202", rec.Code)
	}
	rec = mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	for _, name := range []string{"get_project", "query_events", "timeline", "propose_entry"} {
		if !strings.Contains(rec.Body.String(), `"name":"`+name+`"`) {
			t.Errorf("tools/list misses %s", name)
		}
	}
	rec = mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query_events","arguments":{"events":["purchase"],"days":30}}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"isError":false`) {
		t.Fatalf("tools/call: %d %s", rec.Code, rec.Body)
	}
	rec = mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"timeline","arguments":{"days":30}}}`)
	if strings.Contains(rec.Body.String(), b.secret) || !strings.Contains(rec.Body.String(), a.secret) {
		t.Errorf("timeline over MCP: %s", rec.Body)
	}
	if rec := mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":5,"method":"nope"}`); !strings.Contains(rec.Body.String(), `"code":-32601`) {
		t.Errorf("an unknown method: %s", rec.Body)
	}

	// Refusals.
	if rec := mcpCall(r, "mxp_wrong", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("a wrong token: %d", rec.Code)
	}
	if rec := mcpCall(r, created.Token, "https://evil.example", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); rec.Code != http.StatusForbidden {
		t.Errorf("a foreign origin: %d, want 403", rec.Code)
	}
	if rec := mcpCall(r, created.Token, "https://a.example", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); rec.Code != http.StatusOK {
		t.Errorf("the server's own origin: %d, want 200", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	grec := httptest.NewRecorder()
	r.ServeHTTP(grec, req)
	if grec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp: %d, want 405", grec.Code)
	}
	// The admin narrows what assistants get, then switches MCP off.
	if rec := callIn(r, "", http.MethodPut, "/api/server/mcp", a.owner, `{"groups":["project","analytics"],"proposals":false}`); rec.Code != http.StatusOK {
		t.Fatalf("narrowing: %d %s", rec.Code, rec.Body)
	}
	rec = mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":6,"method":"tools/list"}`)
	if strings.Contains(rec.Body.String(), `"name":"timeline"`) || strings.Contains(rec.Body.String(), `"name":"propose_entry"`) ||
		strings.Contains(rec.Body.String(), `"name":"top_users"`) || !strings.Contains(rec.Body.String(), `"name":"query_events"`) {
		t.Errorf("tools after narrowing: %s", rec.Body)
	}
	callIn(r, "", http.MethodPut, "/api/server/mcp", a.owner, `{"enabled":false}`)
	if rec := mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); rec.Code != http.StatusForbidden {
		t.Errorf("MCP off: %d, want 403", rec.Code)
	}
	if rec := callIn(r, a.project, http.MethodPost, "/api/mcp/tokens", a.owner, `{}`); rec.Code != http.StatusForbidden {
		t.Errorf("making a token while MCP is off: %d, want 403", rec.Code)
	}
	callIn(r, "", http.MethodPut, "/api/server/mcp", a.owner, `{"enabled":true}`)
	// Too many calls in a minute.
	limited := 0
	for i := 0; i < 35; i++ {
		if rec := mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); rec.Code == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 {
		t.Error("35 calls in a minute were all answered")
	}
	// Revoked.
	if rec := callIn(r, a.project, http.MethodDelete, "/api/mcp/tokens/"+created.Id, a.owner, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("revoking: %d", rec.Code)
	}
	if rec := mcpCall(r, created.Token, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("a revoked token: %d, want 401", rec.Code)
	}
}

// workerFor is a worker over the test store, for drains that expect
// failures.
func workerFor(s *store.Store) *worker.Worker {
	return worker.New(s, queue.New(s), testRegistry(s))
}
