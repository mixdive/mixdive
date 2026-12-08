package demo_test

import (
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/demo"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/modules/entities"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/feedback"
	"github.com/mixdive/mixdive/modules/users"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/server"
)

// The sample's fixed ids, as case.go states them.
const (
	orgId       = "0199a1de-0000-7000-8000-acme0000000a"
	storeId     = "0199a1de-0000-7000-8000-acme00000001"
	wholesaleId = "0199a1de-0000-7000-8000-acme00000002"
)

func registry() *module.Registry {
	return module.NewRegistry(events.Mod(nil), webstats.Mod(nil), users.Mod(nil), entities.Mod(nil), feedback.Mod(nil))
}

func newServer(t *testing.T) (*httptest.Server, *demo.Source) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	src := demo.NewSource()
	srv := httptest.NewServer(demo.Server(registry(), src))
	t.Cleanup(srv.Close)
	return srv, src
}

// projectHeader sends the project every console request inside a project
// names, as the console does.
type projectHeader struct {
	project string
	next    http.RoundTripper
}

func (p *projectHeader) RoundTrip(r *http.Request) (*http.Response, error) {
	if p.project != "" {
		r = r.Clone(r.Context())
		r.Header.Set("X-Project-Id", p.project)
	}
	return p.next.RoundTrip(r)
}

// login returns a client signed in as the member with this email, sending
// the store project's id.
func login(t *testing.T, srv *httptest.Server, email string) (*http.Client, *projectHeader) {
	t.Helper()
	ph := &projectHeader{project: storeId, next: http.DefaultTransport}
	cl := &http.Client{Jar: &cookieJar{}, Transport: ph}
	res, err := cl.Post(srv.URL+"/api/auth/login", "application/json",
		strings.NewReader(`{"email":"`+email+`","password":"`+demo.Password+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("sign-in as %s: %d", email, res.StatusCode)
	}
	return cl, ph
}

func get(t *testing.T, cl *http.Client, url string) (int, map[string]any) {
	t.Helper()
	res, err := cl.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	return res.StatusCode, body
}

func TestDatasetShape(t *testing.T) {
	src := demo.NewSource()
	ds := src.Dataset()
	if len(ds.Projects) < 2 || ds.ServerUrl == "" || len(ds.Accounts) == 0 || len(ds.Apps) == 0 {
		t.Fatal("the sample lacks projects, a server URL, members or apps")
	}
	for _, a := range ds.Apps {
		if a.ProjectId != ds.Projects[0].Id {
			t.Fatalf("app %q belongs to project %q, want the store's", a.Name, a.ProjectId)
		}
	}
	if len(ds.Occurrences) == 0 || len(ds.Users) == 0 || len(ds.Entities) == 0 || len(ds.Sessions) == 0 {
		t.Fatal("the sample lacks events, users, records or sessions")
	}
	apps := map[string]bool{}
	for _, a := range ds.Apps {
		apps[a.Id] = true
	}
	people := map[string]bool{}
	for _, u := range ds.Users {
		people[u.UserId] = true
	}
	platforms, keys := map[string]bool{}, map[string]bool{}
	var withDevice, withMeasure, multiUser, withRefs int
	for _, o := range ds.Occurrences {
		if !apps[o.AppId] {
			t.Fatalf("event %s names unknown app %s", o.Id, o.AppId)
		}
		platforms[string(o.Platform)] = true
		keys[o.EventKey] = true
		for _, u := range o.Users {
			if !people[u.Id] {
				t.Fatalf("event %s relates unknown user %s", o.Id, u.Id)
			}
		}
		if o.DeviceId != "" {
			withDevice++
		}
		if o.Count > 1 || o.Sum != 0 || o.Duration > 0 {
			withMeasure++
		}
		if len(o.Users) > 1 {
			multiUser++
		}
		if len(o.Models) > 0 {
			withRefs++
		}
	}
	for _, p := range []string{"web", "ios", "android", "backend", "other"} {
		if !platforms[p] {
			t.Errorf("no event on platform %s", p)
		}
	}
	for _, k := range []string{"login", "sign_up", "page_view", "session_end"} {
		if !keys[k] {
			t.Errorf("built-in event %s never occurs", k)
		}
	}
	if withDevice == 0 || withMeasure == 0 || multiUser == 0 || withRefs == 0 {
		t.Errorf("feature coverage: device=%d measures=%d multi-user=%d refs=%d", withDevice, withMeasure, multiUser, withRefs)
	}
	var hidden, favorite, flagged int
	for _, e := range ds.Events {
		if e.Hidden {
			hidden++
		}
		if e.Favorite {
			favorite++
		}
		flagged += len(e.ReportProperties)
	}
	if hidden == 0 || favorite == 0 || flagged == 0 {
		t.Errorf("console coverage: hidden=%d favorite=%d flagged properties=%d", hidden, favorite, flagged)
	}
}

// TestGenerationIsDeterministic: one day always generates the same sample,
// so every screen agrees with every other across requests and instances,
// and the people stay the same people as the days go by.
func TestGenerationIsDeterministic(t *testing.T) {
	day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	gen := demo.NewSource().Generate
	a, b := gen(day), gen(day)
	if len(a.Occurrences) == 0 || len(a.Occurrences) != len(b.Occurrences) || len(a.Users) != len(b.Users) {
		t.Fatalf("two generations of one day differ: %d/%d events, %d/%d users",
			len(a.Occurrences), len(b.Occurrences), len(a.Users), len(b.Users))
	}
	for i := range a.Occurrences {
		if a.Occurrences[i].Id != b.Occurrences[i].Id || !a.Occurrences[i].Timestamp.Equal(b.Occurrences[i].Timestamp) {
			t.Fatalf("event %d differs between two generations of one day", i)
		}
	}
	before := map[string]bool{}
	for _, u := range gen(day.AddDate(0, 0, -1)).Users {
		before[u.UserId] = true
	}
	changed := 0
	for _, u := range a.Users {
		if !before[u.UserId] {
			changed++
		}
	}
	if changed > 40 {
		t.Errorf("%d of %d users are new between consecutive days", changed, len(a.Users))
	}
}

// productionRoutes are the real server's routes. Building the router reads
// no database, so it needs none.
func productionRoutes(t *testing.T) gin.RoutesInfo {
	t.Helper()
	gin.SetMode(gin.TestMode)
	return server.New(nil, nil, registry(), server.Options{}).Routes()
}

// fillPath gives a route's parameters values the sample has.
func fillPath(p string) string {
	return strings.NewReplacer(
		":orgId", orgId, ":accountId", "x", ":id", "x", ":key", "login", ":prop", "method", ":slug", "acme",
	).Replace(p)
}

// TestServesEveryReadRoute holds the price of serving without a database:
// every read route the real server has must have its demo twin, so a new
// screen cannot ship with a demo that answers it with a 404.
func TestServesEveryReadRoute(t *testing.T) {
	served := map[string]bool{}
	for _, r := range demo.Server(registry(), demo.NewSource()).Routes() {
		served[r.Method+" "+r.Path] = true
	}
	n := 0
	for _, r := range productionRoutes(t) {
		if r.Method != http.MethodGet {
			continue
		}
		n++
		if !served[r.Method+" "+r.Path] {
			t.Errorf("the demo does not serve %s %s", r.Method, r.Path)
		}
	}
	if n < 25 {
		t.Fatalf("only %d read routes found on the real server", n)
	}
}

// TestWritesAreRefused sends every write route the real server has, with
// the owner's session: each answers 403 with the demo marker, sign-in and
// sign-out excepted.
func TestWritesAreRefused(t *testing.T) {
	srv, src := newServer(t)
	cl, _ := login(t, srv, demo.DemoEmail)
	writes := 0
	for _, r := range productionRoutes(t) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			continue
		}
		if r.Path == "/api/auth/login" || r.Path == "/api/auth/logout" {
			continue
		}
		if r.Path == "/api/ask" {
			// Ask streams prepared answers and refuses everything else
			// with its own message (TestAskAnswersPreparedQuestions).
			continue
		}
		writes++
		req, _ := http.NewRequest(r.Method, srv.URL+fillPath(r.Path), strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Api-Key", src.Dataset().Apps[0].APIKey)
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		_ = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden || body["demo"] != true || body["error"] != demo.ReadOnlyMessage {
			t.Errorf("%s %s: want the demo's 403, got %d %v", r.Method, r.Path, res.StatusCode, body)
		}
	}
	if writes < 20 {
		t.Fatalf("only %d write routes found on the real server", writes)
	}
}

// TestSignIn: the sign-in form opens filled in with the demo account and
// its password, which sign in as the owner; a wrong password is a plain
// 401; a member sees the reports but not the settings.
func TestSignIn(t *testing.T) {
	srv, src := newServer(t)
	code, status := get(t, srv.Client(), srv.URL+"/api/setup/status")
	offer, _ := status["demo"].(map[string]any)
	if code != 200 || status["configured"] != true || offer["email"] != demo.DemoEmail ||
		offer["password"] != demo.Password || offer["company"] != demo.Company {
		t.Fatalf("setup status: %d %v", code, status)
	}
	if code, _ := get(t, srv.Client(), srv.URL+"/ready"); code != 200 {
		t.Fatalf("ready: %d", code)
	}

	cl, _ := login(t, srv, demo.DemoEmail)
	_, me := get(t, cl, srv.URL+"/api/auth/me")
	orgs, _ := me["organizations"].([]any)
	if len(orgs) != 1 || orgs[0].(map[string]any)["role"] != string(models.RoleOwner) || me["last_project_id"] != storeId {
		t.Fatalf("me: %v", me)
	}

	res, _ := srv.Client().Post(srv.URL+"/api/auth/login", "application/json",
		strings.NewReader(`{"email":"`+demo.DemoEmail+`","password":"wrong"}`))
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("a wrong password: %d, want 401", res.StatusCode)
	}
	if code, _ := get(t, srv.Client(), srv.URL+"/api/events"); code != http.StatusUnauthorized {
		t.Errorf("events without a session: %d, want 401", code)
	}

	for _, a := range src.Dataset().Accounts {
		if a.Role != models.RoleMember || !a.Active {
			continue
		}
		member, _ := login(t, srv, a.Email)
		if code, _ := get(t, member, srv.URL+"/api/settings/general"); code != http.StatusForbidden {
			t.Errorf("a member's project settings: %d, want 403", code)
		}
		if code, _ := get(t, member, srv.URL+"/api/server"); code != http.StatusNotFound {
			t.Errorf("a member's Settings → Server: %d, want 404", code)
		}
		if code, _ := get(t, member, srv.URL+"/api/events?days=30"); code != 200 {
			t.Errorf("a member's events: %d, want 200", code)
		}
		return
	}
	t.Fatal("the sample has no active member to sign in as")
}

// TestEveryScreenHasData walks the read routes as the owner, following the
// ids the lists return, and requires the screens to carry data.
func TestEveryScreenHasData(t *testing.T) {
	srv, src := newServer(t)
	ds := src.Dataset()
	cl, _ := login(t, srv, demo.DemoEmail)

	var eventKey, userId, modelKey, entityId, appId string
	for _, p := range []string{
		"/api/project", "/api/modules", "/api/server", "/api/orgs/" + orgId + "/members",
		"/api/events?days=30&kind=all", "/api/events?days=7&kind=hidden", "/api/events?days=90&kind=favorite",
		"/api/events/log", "/api/users?q=", "/api/models",
		"/api/reports/visitors?days=30", "/api/reports/pages?days=90", "/api/reports/technology?days=30",
		"/api/settings/general", "/api/settings/apps", "/api/settings/storage",
		"/api/queue/stats", "/api/queue/failed", "/api/queue/log",
	} {
		code, body := get(t, cl, srv.URL+p)
		if code != 200 {
			t.Fatalf("%s: %d %v", p, code, body)
		}
		switch p {
		case "/api/modules":
			if body["chosen"] != true {
				t.Errorf("the store has not chosen its modules: %v", body)
			}
		case "/api/server":
			if u, _ := body["update"].(map[string]any); u["enabled"] != false {
				t.Errorf("the demo reports an outbound check on: %v", body["update"])
			}
		case "/api/orgs/" + orgId + "/members":
			if n := len(body["members"].([]any)); n != len(ds.Accounts) {
				t.Errorf("%d members listed, the sample has %d", n, len(ds.Accounts))
			}
		case "/api/events?days=30&kind=all":
			evs := body["events"].([]any)
			if len(evs) == 0 {
				t.Fatal("no events")
			}
			eventKey = evs[0].(map[string]any)["key"].(string)
		case "/api/users?q=":
			us := body["users"].([]any)
			if len(us) == 0 {
				t.Fatal("no users")
			}
			userId = us[0].(map[string]any)["id"].(string)
		case "/api/settings/apps":
			first := body["apps"].([]any)[0].(map[string]any)
			if _, full := first["api_key"]; full {
				t.Fatalf("the apps list carries a full key: %v", first)
			}
			appId = first["id"].(string)
		case "/api/reports/visitors?days=30":
			if fd, _ := body["first_day"].(string); fd == "" {
				t.Fatalf("the visitors report has no first_day: %v", body["first_day"])
			}
		case "/api/models":
			for _, m := range body["models"].([]any) {
				if row := m.(map[string]any); row["builtin"] != true {
					modelKey = row["key"].(string)
					break
				}
			}
		case "/api/queue/log":
			rows := body["log"].([]any)
			if len(rows) == 0 || len(rows) > 100 {
				t.Fatalf("received log: %d rows", len(rows))
			}
			kinds := map[string]bool{}
			for _, r := range rows {
				row := r.(map[string]any)
				if row["body"] == "" || row["app_name"] == "" || row["status"] == "" || row["received_at"] == nil {
					t.Fatalf("an incomplete received log row: %v", row)
				}
				kinds[row["kind"].(string)] = true
			}
			if !kinds["track"] {
				t.Fatalf("the received log has no track envelope: %v", kinds)
			}
		case "/api/reports/pages?days=90":
			if body["has_data"] != true || len(body["pages"].([]any)) == 0 {
				t.Fatal("the pages report is empty")
			}
		}
	}
	for _, p := range []string{
		"/api/events/" + eventKey + "/report?days=30",
		"/api/events/" + eventKey + "/log",
		"/api/events/" + eventKey + "/properties",
		"/api/users/" + userId,
		"/api/users/" + userId + "?event=" + eventKey,
		"/api/models/" + modelKey + "/report?q=&page=1",
	} {
		code, body := get(t, cl, srv.URL+p)
		if code != 200 {
			t.Fatalf("%s: %d %v", p, code, body)
		}
		if strings.HasSuffix(p, "/report?q=&page=1") {
			ents := body["entities"].([]any)
			if len(ents) == 0 {
				t.Fatalf("model %s has no records", modelKey)
			}
			entityId = ents[0].(map[string]any)["id"].(string)
		}
		if strings.HasSuffix(p, "/report?days=30") {
			if tiles := body["tiles"].(map[string]any); tiles["events"].(float64) == 0 {
				t.Fatalf("event %s reports no events over 30 days", eventKey)
			}
		}
	}
	code, body := get(t, cl, srv.URL+"/api/settings/apps/"+appId+"/key")
	want := ""
	for _, a := range ds.Apps {
		if a.Id == appId {
			want = a.APIKey
		}
	}
	if app, _ := body["app"].(map[string]any); code != 200 || want == "" || app["api_key"] != want {
		t.Fatalf("show key: %d %v", code, body)
	}
	code, body = get(t, cl, srv.URL+"/api/models/"+modelKey+"/entities/"+url.PathEscape(entityId))
	if code != 200 || len(body["by_event"].([]any)) == 0 {
		t.Fatalf("record screen: %d %v", code, body)
	}
	// Unknown things answer 404, as on a real server.
	for _, p := range []string{"/api/events/nope/report", "/api/users/nope", "/api/models/nope/report",
		"/api/models/nope/entities/x", "/api/settings/apps/nope/key", "/api/orgs/nope/members"} {
		if code, _ := get(t, cl, srv.URL+p); code != 404 {
			t.Errorf("%s: %d, want 404", p, code)
		}
	}
}

// TestNewProjectIsEmpty: the wholesale project has not chosen its modules,
// holds nothing but the seeded built-in events, and an unknown project is a
// 404, as on a real server.
func TestNewProjectIsEmpty(t *testing.T) {
	srv, _ := newServer(t)
	cl, ph := login(t, srv, demo.DemoEmail)
	ph.project = wholesaleId
	if _, body := get(t, cl, srv.URL+"/api/modules"); body["chosen"] != false {
		t.Errorf("the new project has chosen its modules: %v", body)
	}
	_, body := get(t, cl, srv.URL+"/api/events?days=30&kind=all")
	evs, _ := body["events"].([]any)
	if len(evs) != 3 { // login, sign_up and page_view; session_end is hidden
		t.Errorf("the new project lists %d events, want the three visible built-ins", len(evs))
	}
	for _, e := range evs {
		if row := e.(map[string]any); row["builtin"] != true || row["events"].(float64) != 0 {
			t.Errorf("the new project lists %v", row)
		}
	}
	for _, p := range []string{"/api/users", "/api/settings/apps"} {
		_, body := get(t, cl, srv.URL+p)
		for k, v := range body {
			if list, ok := v.([]any); ok && len(list) > 0 {
				t.Errorf("%s: the new project lists %d %s", p, len(list), k)
			}
		}
	}
	ph.project = "nope"
	if code, _ := get(t, cl, srv.URL+"/api/events"); code != 404 {
		t.Errorf("an unknown project: %d, want 404", code)
	}
	ph.project = ""
	if code, _ := get(t, cl, srv.URL+"/api/events"); code != 400 {
		t.Errorf("no project: %d, want 400", code)
	}
}

// TestTechnologyCoversWebAndMobile: every card of the Technology screen is
// drawn, with the web and mobile apps side by side under Platforms.
func TestTechnologyCoversWebAndMobile(t *testing.T) {
	srv, _ := newServer(t)
	cl, _ := login(t, srv, demo.DemoEmail)
	code, body := get(t, cl, srv.URL+"/api/reports/technology?days=30")
	if code != 200 || body["has_data"] != true {
		t.Fatalf("technology: %d %v", code, body["has_data"])
	}
	for _, key := range []string{"device_types", "browsers", "browser_versions", "os", "os_versions", "resolutions", "app_versions"} {
		if rows, _ := body[key].([]any); len(rows) == 0 {
			t.Errorf("%s is empty", key)
		}
	}
	platforms := map[string]bool{}
	for _, row := range body["platforms"].([]any) {
		platforms[row.(map[string]any)["value"].(string)] = true
	}
	for _, p := range []string{"web", "ios", "android"} {
		if !platforms[p] {
			t.Errorf("platforms %v lack %s", platforms, p)
		}
	}
}

// TestRelationsCoverEveryPath: a linked property relates its events, a
// record link shows on both records, records sharing an event list each
// other, a user lists the records their events named, and some event
// report ranks its records.
func TestRelationsCoverEveryPath(t *testing.T) {
	srv, src := newServer(t)
	ds := src.Dataset()
	cl, _ := login(t, srv, demo.DemoEmail)
	rows := func(path, key string) []map[string]any {
		t.Helper()
		code, body := get(t, cl, srv.URL+path)
		if code != 200 {
			t.Fatalf("%s: %d %v", path, code, body)
		}
		list, _ := body[key].([]any)
		out := make([]map[string]any, 0, len(list))
		for _, it := range list {
			out = append(out, it.(map[string]any))
		}
		return out
	}
	entityPath := func(model, id string) string {
		return "/api/models/" + url.PathEscape(model) + "/entities/" + url.PathEscape(id)
	}

	var linkedEvent, linkedProp, linkedModel string
	for _, e := range ds.Events {
		for p, m := range e.PropertyLinks {
			linkedEvent, linkedProp, linkedModel = e.Key, p, m
		}
	}
	if linkedEvent == "" {
		t.Fatal("no event links a property to a model")
	}
	props := map[string]map[string]any{}
	for _, p := range rows("/api/events/"+url.PathEscape(linkedEvent)+"/properties", "properties") {
		props[p["key"].(string)] = p
	}
	if props[linkedProp]["ref_model"] != linkedModel {
		t.Errorf("%s.%s settings = %v, want a link to %s", linkedEvent, linkedProp, props[linkedProp], linkedModel)
	}

	var from *models.Entity
	for i := range ds.Entities {
		if len(ds.Entities[i].Refs) > 0 && !ds.Entities[i].FirstSeen.After(time.Now()) {
			from = &ds.Entities[i]
			break
		}
	}
	if from == nil {
		t.Fatal("no record links another")
	}
	to := from.Refs[0]
	found := false
	for _, r := range rows(entityPath(from.ModelKey, from.EntityId), "related") {
		found = found || (r["model"] == to.Model && r["id"] == to.Id && r["links_to"] == true)
	}
	if !found {
		t.Errorf("%s/%s does not list %s/%s under links to", from.ModelKey, from.EntityId, to.Model, to.Id)
	}

	var shared models.Occurrence
	for _, o := range ds.Occurrences {
		if len(o.Models) > 1 && o.UserId != "" && !o.Timestamp.After(time.Now()) {
			shared = o
			break
		}
	}
	if shared.Id == "" {
		t.Fatal("no identified event names two records")
	}
	code, body := get(t, cl, srv.URL+"/api/users/"+url.PathEscape(shared.UserId))
	if code != 200 {
		t.Fatalf("user: %d", code)
	}
	if n, _ := body["records_total"].(float64); n < 2 {
		t.Errorf("user %s records_total = %v, want the records their events named", shared.UserId, body["records_total"])
	}

	cards := 0
	for _, e := range ds.Events {
		if code, body := get(t, cl, srv.URL+"/api/events/"+url.PathEscape(e.Key)+"/report?days=30"); code == 200 {
			list, _ := body["top_records"].([]any)
			cards += len(list)
		}
	}
	if cards == 0 {
		t.Error("no event report carries a Top <model> card")
	}
}

// TestUserPhotosAreDrawn: the sample states its photos on an .example host
// nobody serves, so the demo hands the console its own drawing, on the host
// the request arrived on, and serves it.
func TestUserPhotosAreDrawn(t *testing.T) {
	srv, _ := newServer(t)
	cl, _ := login(t, srv, demo.DemoEmail)
	_, body := get(t, cl, srv.URL+"/api/users")
	var id, photo string
	for _, row := range body["users"].([]any) {
		u := row.(map[string]any)
		p, _ := u["picture"].(string)
		if p == "" {
			continue
		}
		if !strings.HasPrefix(p, srv.URL+"/avatars/") || !strings.HasSuffix(p, ".svg") {
			t.Fatalf("user %v photo %q, want the demo's own drawing", u["id"], p)
		}
		if id == "" {
			id, photo = u["id"].(string), p
		}
	}
	if id == "" {
		t.Fatal("no user in the list has a photo")
	}
	svg, ct := fetch(t, photo)
	if ct != "image/svg+xml; charset=utf-8" || !strings.HasPrefix(svg, "<svg ") {
		t.Fatalf("drawn photo: %q %.40q", ct, svg)
	}
	if again, _ := fetch(t, photo); again != svg {
		t.Error("the same name must draw the same person")
	}
	for _, bad := range []string{"/avatars/ada.png", "/avatars/Ada%20L.svg", "/avatars/.svg"} {
		res, err := http.Get(srv.URL + bad)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", bad, res.StatusCode)
		}
	}
	// Reached through a proxy on a public host, the photo names that host.
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/users/"+url.PathEscape(id), nil)
	req.Host = "demo.mixdive.com"
	req.Header.Set("X-Forwarded-Proto", "https")
	res, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var proxied map[string]any
	if err := json.NewDecoder(res.Body).Decode(&proxied); err != nil {
		t.Fatal(err)
	}
	if p, _ := proxied["user"].(map[string]any)["picture"].(string); !strings.HasPrefix(p, "https://demo.mixdive.com/avatars/") {
		t.Errorf("photo through the proxy = %q", p)
	}
}

// TestSocialPreview: a link to the demo unfurls with a title, a
// description and an image named on the host the request arrived on.
func TestSocialPreview(t *testing.T) {
	srv, _ := newServer(t)
	body, ctype := fetch(t, srv.URL+"/")
	if !strings.Contains(body, `<div id="root">`) {
		t.Skip("the console is not built (cd web && npm run build)")
	}
	for _, p := range []string{"/", "/events", "/users/u1"} {
		body, ctype = fetch(t, srv.URL+p)
		if !strings.HasPrefix(ctype, "text/html") {
			t.Fatalf("%s: content type %q", p, ctype)
		}
		for _, want := range []string{
			`<title>Mixdive live demo: not a mock-up</title>`,
			`<meta name="description" content="A full Mixdive, filled with a sample online store`,
			`<meta property="og:image" content="` + srv.URL + `/preview.png" />`,
			`<meta name="twitter:card" content="summary_large_image" />`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %s", p, want)
			}
		}
		if n := strings.Count(body, "<title>"); n != 1 {
			t.Errorf("%s: %d titles, want one", p, n)
		}
	}
	res, err := http.Get(srv.URL + demo.PreviewPath)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	img, err := png.DecodeConfig(res.Body)
	if err != nil || img.Width != 1200 || img.Height != 630 {
		t.Fatalf("preview image: %v %dx%d", err, img.Width, img.Height)
	}
	if body, _ := fetch(t, srv.URL+"/api/nope"); !strings.Contains(body, `"error"`) {
		t.Fatalf("an unknown api path served %q", body)
	}
}

// TestConsoleItselfHasNoPreviewTags: the tags are demo-only, so a
// company's own console advertises nobody.
func TestConsoleItselfHasNoPreviewTags(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.NoRoute(server.SPAFallback())
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	body, _ := fetch(t, srv.URL+"/")
	for _, unwanted := range []string{"og:", "twitter:", "live demo", "preview.png"} {
		if strings.Contains(strings.ToLower(body), unwanted) {
			t.Errorf("the console shell carries %q", unwanted)
		}
	}
}

func fetch(t *testing.T, url string) (body, contentType string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), res.Header.Get("Content-Type")
}

// cookieJar is the minimal jar the tests need: one host, every cookie.
type cookieJar struct{ cookies []*http.Cookie }

func (j *cookieJar) SetCookies(_ *url.URL, cs []*http.Cookie) { j.cookies = append(j.cookies, cs...) }
func (j *cookieJar) Cookies(_ *url.URL) []*http.Cookie        { return j.cookies }
