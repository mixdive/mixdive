package demo

// The MongoDB-backed tests use MIXDIVE_TEST_MONGODB_URI (default
// mongodb://localhost:27017) with a throwaway database each, and skip when
// nothing answers — like the worker and server suites.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/modules/entities"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/users"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/server"
	"github.com/mixdive/mixdive/store"
)

// ---- the sample itself (no database) ----

func TestGenerationIsDeterministic(t *testing.T) {
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	a, b := generate(day), generate(day)
	if len(a.Occurrences) == 0 || len(a.Occurrences) != len(b.Occurrences) || len(a.Entities) != len(b.Entities) || len(a.Users) != len(b.Users) {
		t.Fatalf("two generations of one day differ: %d/%d events, %d/%d records, %d/%d users",
			len(a.Occurrences), len(b.Occurrences), len(a.Entities), len(b.Entities), len(a.Users), len(b.Users))
	}
	for i := range a.Occurrences {
		if a.Occurrences[i].Id != b.Occurrences[i].Id || !a.Occurrences[i].Timestamp.Equal(b.Occurrences[i].Timestamp) {
			t.Fatalf("event %d differs between two generations of one day", i)
		}
	}
}

// TestIdsNeverNameTwoFacts generates two consecutive days and cuts the
// first day's sample where a send could have stopped: everything the next
// day's sample sends after the cut must carry ids that name nothing the
// first already sent — or the worker would read a new event as a retry of
// an old one, and a new ticket as an old ticket.
func TestIdsNeverNameTwoFacts(t *testing.T) {
	for _, base := range []string{"2026-09-12", "2026-11-20", "2026-12-05"} {
		d1, _ := time.Parse("2006-01-02", base)
		g1, g2 := generate(d1), generate(d1.AddDate(0, 0, 1))
		for _, h := range []int{6, 15, 23} {
			cut := d1.Add(time.Duration(h) * time.Hour)
			sent := map[string]string{}
			for _, o := range g1.Occurrences {
				if !o.Timestamp.After(cut) {
					sent[o.Id] = o.EventKey + o.Timestamp.String()
				}
			}
			records := map[string]bool{}
			for _, e := range g1.Entities {
				if !e.FirstSeen.After(cut) {
					records[e.ModelKey+"|"+e.EntityId] = true
				}
			}
			for _, o := range g2.Occurrences {
				if v, ok := sent[o.Id]; ok && o.Timestamp.After(cut) && v != o.EventKey+o.Timestamp.String() {
					t.Errorf("%s, cut at %02d:00: event %s reuses the id of another event already sent", base, h, o.Id)
				}
			}
			for _, e := range g2.Entities {
				if e.FirstSeen.After(cut) && records[e.ModelKey+"|"+e.EntityId] {
					t.Errorf("%s, cut at %02d:00: new record %s/%s reuses the id of one already sent", base, h, e.ModelKey, e.EntityId)
				}
			}
		}
	}
}

func TestPhotoURL(t *testing.T) {
	base := "http://localhost:8080"
	for _, c := range []struct{ stated, base, want string }{
		{"https://avatars.acme-ecommerce.example/ada.lovelace.png", base, base + "/demo/photos/ada.lovelace.svg"},
		{"https://avatars.acme-ecommerce.example/staff/nadia.png", base + "/", base + "/demo/photos/staff-nadia.svg"},
		{"https://avatars.acme-ecommerce.example/ada.png", "", "https://avatars.acme-ecommerce.example/ada.png"},
		{"https://cdn.example.com/ada.png", base, "https://cdn.example.com/ada.png"},
		{"https://avatars.acme-ecommerce.example/Bad Name.png", base, "https://avatars.acme-ecommerce.example/Bad Name.png"},
	} {
		if got := photoURL(c.stated, c.base); got != c.want {
			t.Errorf("photoURL(%q, %q) = %q, want %q", c.stated, c.base, got, c.want)
		}
	}
}

// ---- demo mode in a database ----

// testStore opens a throwaway database with the modules' indexes, as
// main.go prepares one.
func testStore(t *testing.T) (*store.Store, *module.Registry) {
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
	// The three seconds above only ask whether MongoDB is there; creating
	// a fresh database's indexes can take longer on a cold server.
	ictx, icancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer icancel()
	reg := module.NewRegistry(events.Mod(s), webstats.Mod(s), users.Mod(s), entities.Mod(s))
	if err := reg.EnsureIndexes(ictx, s.Database()); err != nil {
		t.Fatal(err)
	}
	return s, reg
}

// testClock is a settable time for Options.Now.
type testClock struct{ t time.Time }

func (c *testClock) now() time.Time { return c.t }

// storeCount counts a store-project collection's documents.
func storeCount(t *testing.T, s *store.Store, col string, filter bson.M) int64 {
	t.Helper()
	n, err := s.Data(store.Scope{ProjectId: storeProjectId}).C(col).CountDocuments(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// eventsBetween counts the sample's events after from and up to to, leaving
// out the apps skip names.
func eventsBetween(ds *Dataset, from, to time.Time, skip ...string) int64 {
	var n int64
outer:
	for _, o := range ds.Occurrences {
		if !o.Timestamp.After(from) || o.Timestamp.After(to) {
			continue
		}
		for _, a := range skip {
			if o.AppId == a {
				continue outer
			}
		}
		n++
	}
	return n
}

// TestEveryMomentIsSentOnce follows a demo through a start, ticks, a
// restart, a switched-off app and a new day, and counts the events the
// worker stored against the sample's own: every event of the sample is
// stored exactly once, whichever send carried it.
func TestEveryMomentIsSentOnce(t *testing.T) {
	s, reg := testStore(t)
	ctx := context.Background()
	t0 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	c := &testClock{t: t0}
	opts := Options{Days: 2, Now: c.now, Logf: t.Logf}
	d, err := Start(ctx, s, reg, opts)
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)
	if got, want := storeCount(t, s, store.ColOccurrences, nil), eventsBetween(d.dataset(t0), from, t0); got != want || want == 0 {
		t.Fatalf("after the start: %d events stored, the sample has %d", got, want)
	}
	if n := storeCount(t, s, store.ColIncomingEvents, bson.M{"status": models.QueueWaiting}); n != 0 {
		t.Fatalf("Start returned with %d requests still waiting", n)
	}

	// Ticks send what happened since; a second tick at the same moment
	// sends nothing, and neither does a restart.
	c.t = t0.Add(5 * time.Hour)
	d.Tick(ctx)
	if err := d.process(ctx); err != nil {
		t.Fatal(err)
	}
	queued := storeCount(t, s, store.ColIncomingEvents, nil)
	d.Tick(ctx)
	if _, err := Start(ctx, s, reg, opts); err != nil {
		t.Fatal(err)
	}
	if n := storeCount(t, s, store.ColIncomingEvents, nil); n != queued {
		t.Fatalf("a second send of the same moment queued %d more requests", n-queued)
	}
	if got, want := storeCount(t, s, store.ColOccurrences, nil), eventsBetween(d.dataset(c.t), from, c.t); got != want {
		t.Fatalf("after a tick: %d events stored, the sample has %d", got, want)
	}

	// An app an admin switches off stops sending; the next day's sample
	// takes over at midnight.
	// The legacy storefront the sample itself switched off still sends the
	// history it sent while it was on; an app an admin switches off does
	// not.
	legacy := apps[5].Id
	if sending, err := d.sendingApps(ctx, d.dataset(c.t)); err != nil || sending[legacy] == nil {
		t.Fatalf("the sample's switched-off app is not sending its history (%v)", err)
	}
	before, t1 := storeCount(t, s, store.ColOccurrences, nil), c.t
	iosQueued := storeCount(t, s, store.ColIncomingEvents, bson.M{"app_id": appIOS})
	if _, err := s.Data(store.Scope{ProjectId: storeProjectId}).C(store.ColApps).UpdateOne(ctx,
		bson.M{"_id": appIOS}, bson.M{"$set": bson.M{"active": false}}); err != nil {
		t.Fatal(err)
	}
	c.t = time.Date(2026, 11, 21, 3, 0, 0, 0, time.UTC)
	d.Tick(ctx)
	if err := d.process(ctx); err != nil {
		t.Fatal(err)
	}
	if got, want := storeCount(t, s, store.ColOccurrences, nil)-before, eventsBetween(d.dataset(c.t), t1, c.t, appIOS); got != want || want == 0 {
		t.Fatalf("across midnight: %d events stored, the next day's sample has %d", got, want)
	}
	if n := storeCount(t, s, store.ColIncomingEvents, bson.M{"app_id": appIOS}); n != iosQueued {
		t.Fatalf("%d requests of the switched-off app were queued", n-iosQueued)
	}
	// The only failures are the sample's own malformed requests.
	if n := storeCount(t, s, store.ColIncomingEvents, bson.M{"status": models.QueueFailed}); n == 0 {
		t.Error("none of the sample's malformed requests failed")
	}
	cur, err := s.Data(store.Scope{ProjectId: storeProjectId}).C(store.ColIncomingEvents).Find(ctx, bson.M{"status": models.QueueFailed})
	if err != nil {
		t.Fatal(err)
	}
	var failed []models.QueueItem
	if err := cur.All(ctx, &failed); err != nil {
		t.Fatal(err)
	}
	for _, it := range failed {
		if !strings.HasPrefix(it.FailReason, "malformed") {
			t.Errorf("a request failed for another reason: %s (%s)", it.FailReason, it.Body)
		}
	}
}

func TestRefusesARealInstallation(t *testing.T) {
	s, reg := testStore(t)
	ctx := context.Background()
	if _, err := s.Platform(store.ColConfig).InsertOne(ctx, models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema, ServerUrl: "https://analytics.example.com",
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(ctx, s, reg, Options{Days: 1, Logf: t.Logf}); !errors.Is(err, ErrRealInstallation) {
		t.Fatalf("Start on a real installation: %v, want ErrRealInstallation", err)
	}
	for _, col := range []string{store.ColAccounts, store.ColOrganizations, store.ColProjects} {
		if n, _ := s.Platform(col).CountDocuments(ctx, bson.M{}); n != 0 {
			t.Errorf("Start wrote %d documents into %s of a real installation", n, col)
		}
	}
	if n := storeCount(t, s, store.ColIncomingEvents, nil); n != 0 {
		t.Errorf("Start queued %d requests into a real installation", n)
	}
}

// TestRestartWritesTheMembersAgain starts on a database an older build
// filled, whose owner still has another email and a wrong password and whose
// demo account is locked by failed sign-ins: the sign-in form's account must
// work after the next start.
func TestRestartWritesTheMembersAgain(t *testing.T) {
	s, reg := testStore(t)
	ctx := context.Background()
	opts := Options{Days: 1, Logf: t.Logf}
	first, err := Start(ctx, s, reg, opts)
	if err != nil {
		t.Fatal(err)
	}
	accounts := first.dataset(first.now()).Accounts
	owner := accounts[0].Account.Id
	if _, err := s.Platform(store.ColAccounts).UpdateOne(ctx, bson.M{"_id": owner},
		bson.M{"$set": bson.M{"email": "alex@acme-ecommerce.example", "password_hash": "x"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Platform(store.ColSignInFailures).InsertOne(ctx, bson.M{"_id": DemoEmail, "count": 10,
		"since": time.Now().UTC(), "expires_at": time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	d, err := Start(ctx, s, reg, opts)
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := server.New(s, queue.New(s), reg, server.Options{Demo: d})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login",
		strings.NewReader(`{"email":"`+DemoEmail+`","password":"`+Password+`"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("sign-in with the filled-in account after a restart: %d %s", w.Code, w.Body)
	}
	if n, _ := s.Platform(store.ColAccounts).CountDocuments(ctx, bson.M{}); n != int64(len(accounts)) {
		t.Errorf("%d accounts after the restart, the sample has %d", n, len(accounts))
	}
}

// TestEveryScreenHasData walks every GET route of the real router as the
// sample's owner and requires each to answer, and the analytics screens to
// carry data.
func TestEveryScreenHasData(t *testing.T) {
	s, reg := testStore(t)
	ctx := context.Background()
	d, err := Start(ctx, s, reg, Options{Days: 3, PhotoBase: "http://localhost:8080", Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := server.New(s, queue.New(s), reg, server.Options{Demo: d})

	call := func(method, path, project string, cookie *http.Cookie, body string) (*httptest.ResponseRecorder, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if project != "" {
			req.Header.Set("X-Project-Id", project)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w, out
	}

	// The sign-in form opens filled in with the demo account, and signing
	// in with it works: it is the owner.
	_, status := call(http.MethodGet, "/api/setup/status", "", nil, "")
	offer, _ := status["demo"].(map[string]any)
	if offer["email"] != DemoEmail || offer["password"] != Password || offer["company"] != Company {
		t.Fatalf("the sign-in form is filled in with %v, want %s / %s", status["demo"], DemoEmail, Password)
	}
	w, _ := call(http.MethodPost, "/api/auth/login", "", nil, `{"email":"`+DemoEmail+`","password":"`+Password+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("sign-in as the owner: %d %s", w.Code, w.Body)
	}
	var cookie *http.Cookie
	for _, ck := range w.Result().Cookies() {
		if ck.Name == handlers.SessionCookie {
			cookie = ck
		}
	}

	_, ul := call(http.MethodGet, "/api/users", storeProjectId, cookie, "")
	userList, _ := ul["users"].([]any)
	_, or := call(http.MethodGet, "/api/models/order/report", storeProjectId, cookie, "")
	orders, _ := or["entities"].([]any)
	if len(userList) == 0 || len(orders) == 0 {
		t.Fatalf("%d users and %d orders listed", len(userList), len(orders))
	}
	userId := userList[0].(map[string]any)["id"].(string)
	orderId := orders[0].(map[string]any)["id"].(string)

	fill := func(path string) string {
		var out []string
		for _, seg := range strings.Split(path, "/") {
			switch {
			case seg == ":orgId":
				seg = orgId
			case seg == ":key" && strings.HasPrefix(path, "/api/models/"):
				seg = mdOrder
			case seg == ":key":
				seg = evOrderCompleted
			case seg == ":id" && strings.HasPrefix(path, "/api/users/"):
				seg = userId
			case seg == ":id" && strings.HasPrefix(path, "/api/models/"):
				seg = orderId
			case seg == ":id" && strings.HasPrefix(path, "/api/settings/apps/"):
				seg = appWeb
			case strings.HasPrefix(seg, ":"):
				t.Fatalf("route %s: the walk does not know what to fill %s with", path, seg)
			}
			out = append(out, seg)
		}
		return strings.Join(out, "/")
	}
	answers := map[string]map[string]any{}
	for _, rt := range r.Routes() {
		if rt.Method != http.MethodGet || !strings.HasPrefix(rt.Path, "/api/") || rt.Path == "/api/tls/allow" {
			continue
		}
		w, out := call(http.MethodGet, fill(rt.Path), storeProjectId, cookie, "")
		if w.Code != http.StatusOK {
			t.Errorf("GET %s: %d %s", rt.Path, w.Code, w.Body)
		}
		answers[rt.Path] = out
	}

	list := func(path, field string) []any {
		v, _ := answers[path][field].([]any)
		return v
	}
	for _, c := range []struct{ path, field string }{
		{"/api/events", "events"}, {"/api/events/log", "log"}, {"/api/events/:key/log", "log"},
		{"/api/events/:key/report", "top_users"}, {"/api/events/:key/report", "breakdowns"},
		{"/api/users", "users"}, {"/api/models", "models"}, {"/api/models/:key/report", "entities"},
		{"/api/reports/pages", "pages"}, {"/api/reports/technology", "browsers"},
		{"/api/settings/apps", "apps"}, {"/api/queue/log", "log"}, {"/api/orgs/:orgId/members", "members"},
	} {
		if len(list(c.path, c.field)) == 0 {
			t.Errorf("GET %s: no %s", c.path, c.field)
		}
	}
	visitors := 0.0
	for _, p := range list("/api/reports/visitors", "series") {
		v, _ := p.(map[string]any)["total"].(float64)
		visitors += v
	}
	if visitors == 0 {
		t.Error("GET /api/reports/visitors: no visitors")
	}
	if n := len(list("/api/orgs/:orgId/members", "members")); n != 4 {
		t.Errorf("%d members, want 4", n)
	}

	// The wholesale project waits for its welcome screen.
	_, mods := call(http.MethodGet, "/api/modules", wholesaleProjectId, cookie, "")
	if mods["chosen"] != false {
		t.Errorf("the wholesale project's modules: %v, want not chosen yet", mods)
	}

	// The profile photos are drawn here; anything else is not.
	w, _ = call(http.MethodGet, "/demo/photos/ada.lovelace.svg", "", nil, "")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(w.Body.String(), "<svg") {
		t.Errorf("a photo: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if w, _ = call(http.MethodGet, "/demo/photos/..%2Fetc.svg", "", nil, ""); w.Code != http.StatusNotFound {
		t.Errorf("a bad photo name: %d, want 404", w.Code)
	}

	// Read-only: every change, from the console or through ingest, is
	// refused before any handler runs, and nothing it aimed at moves. The
	// parameters do not matter: the route alone decides.
	open := map[string]bool{"POST /api/auth/login": true, "POST /api/auth/logout": true, "POST /api/tick": true}
	queued := storeCount(t, s, store.ColIncomingEvents, nil)
	writes := 0
	for _, rt := range r.Routes() {
		switch rt.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			continue
		}
		if open[rt.Method+" "+rt.Path] {
			continue
		}
		var segs []string
		for _, seg := range strings.Split(rt.Path, "/") {
			if strings.HasPrefix(seg, ":") || strings.HasPrefix(seg, "*") {
				seg = "x"
			}
			segs = append(segs, seg)
		}
		w, out := call(rt.Method, strings.Join(segs, "/"), storeProjectId, cookie, `{"name":"Renamed","role":"owner"}`)
		writes++
		if w.Code != http.StatusForbidden || out["demo"] != true {
			t.Errorf("%s %s: %d %s, want the demo's 403", rt.Method, rt.Path, w.Code, w.Body)
		}
	}
	if writes < 20 {
		t.Errorf("only %d write routes walked", writes)
	}
	if n := storeCount(t, s, store.ColIncomingEvents, nil); n != queued {
		t.Errorf("the queue went from %d to %d items", queued, n)
	}
	if n, _ := s.Platform(store.ColAccounts).CountDocuments(ctx, bson.M{}); n != 4 {
		t.Errorf("%d accounts after the writes, want 4", n)
	}
	if n, _ := s.Platform(store.ColProjects).CountDocuments(ctx, bson.M{"$or": bson.A{
		bson.M{"deleting_at": bson.M{"$exists": true}}, bson.M{"purging_at": bson.M{"$exists": true}},
		bson.M{"name": "Renamed"},
	}}); n != 0 {
		t.Errorf("%d projects renamed or marked for deletion", n)
	}
	// Signing in and out still work, and the minute tick, through which
	// the demo sends its own traffic.
	for route := range open {
		method, path, _ := strings.Cut(route, " ")
		body := ""
		if path == "/api/auth/login" {
			body = `{"email":"` + DemoEmail + `","password":"` + Password + `"}`
		}
		if w, out := call(method, path, "", nil, body); w.Code >= 400 || out["demo"] == true {
			t.Errorf("%s: %d %s, but a demo must take it", route, w.Code, w.Body)
		}
	}
}

// TestRealServerOffersNoDemo: a server not in demo mode says nothing about
// a demo, even over a database demo mode filled.
func TestRealServerOffersNoDemo(t *testing.T) {
	s, reg := testStore(t)
	if _, err := Start(context.Background(), s, reg, Options{Days: 1, Logf: t.Logf}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := server.New(s, queue.New(s), reg, server.Options{})
	for _, path := range []string{"/api/setup/status", "/demo/photos/ada.svg"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if body := w.Body.String(); strings.Contains(body, `"demo"`) || strings.Contains(body, Password) || strings.Contains(body, "<svg") {
			t.Errorf("GET %s on a server not in demo mode: %s", path, body)
		}
	}
	// Nor is it read-only: a write reaches its handler (which, with no key
	// and no session, turns it away as unauthorized).
	for _, wr := range []struct{ method, path string }{
		{http.MethodPost, "/ingest/event"}, {http.MethodPatch, "/api/account"}, {http.MethodPut, "/api/account/last-project"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(wr.method, wr.path, strings.NewReader("{}")))
		if w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), `"demo"`) {
			t.Errorf("%s %s on a server not in demo mode: %d %s", wr.method, wr.path, w.Code, w.Body)
		}
	}
}
