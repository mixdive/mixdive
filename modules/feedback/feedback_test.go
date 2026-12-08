package feedback

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/server"
	"github.com/mixdive/mixdive/store"
)

// The module's tests run the real server over a throwaway database
// (MIXDIVE_TEST_MONGODB_URI, default localhost:27017; skipped when nothing
// answers), with one organization and a project that has the module on.

const (
	tOrg     = "org-fb"
	tProject = "project-fb"
	tSecret  = "portal-secret-for-tests"
)

type harness struct {
	t      *testing.T
	r      *gin.Engine
	s      *store.Store
	reg    *module.Registry
	owner  *http.Cookie
	member *http.Cookie
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	uri := os.Getenv("MIXDIVE_TEST_MONGODB_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := store.ConnectDB(ctx, uri, fmt.Sprintf("mixdive_test_fb_%d", time.Now().UnixNano()))
	if err != nil {
		t.Skipf("MongoDB not reachable at %s (set MIXDIVE_TEST_MONGODB_URI): %v", uri, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Database().Drop(ctx)
		_ = s.Client.Disconnect(ctx)
	})
	reg := module.NewRegistry(events.Mod(s), webstats.Mod(s), users.Mod(s), entities.Mod(s), Mod(s))
	if err := reg.EnsureIndexes(ctx, s.Database()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.Platform(store.ColConfig).InsertOne(ctx, models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema, ServerUrl: "https://analytics.example", CreatedAt: now,
	})
	must(err)
	_, err = s.Platform(store.ColOrganizations).InsertOne(ctx, models.Organization{Id: tOrg, Name: "Org", CreatedAt: now})
	must(err)
	_, err = s.Platform(store.ColProjects).InsertOne(ctx, models.Project{Id: tProject, OrgId: tOrg, Name: "Acme Store", RetentionDays: 90, CreatedAt: now})
	must(err)
	gin.SetMode(gin.TestMode)
	h := &harness{t: t, r: server.New(s, queue.New(s), reg, server.Options{}), s: s, reg: reg}
	h.owner = h.account("owner@fb.example", models.RoleOwner)
	h.member = h.account("member@fb.example", models.RoleMember)
	return h
}

// account stores a member of the organization with a live session.
func (h *harness) account(email string, role models.Role) *http.Cookie {
	ctx := context.Background()
	now := time.Now().UTC()
	a := models.Account{Id: models.NewId(), Name: email, Email: email, Active: true, CreatedAt: now}
	if _, err := h.s.Platform(store.ColAccounts).InsertOne(ctx, a); err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.s.Platform(store.ColMemberships).InsertOne(ctx, models.Membership{Id: models.NewId(), AccountId: a.Id, OrgId: tOrg, Role: role, CreatedAt: now}); err != nil {
		h.t.Fatal(err)
	}
	token := handlers.NewToken(32)
	if _, err := h.s.Platform(store.ColSessions).InsertOne(ctx, models.Session{Id: token, AccountId: a.Id, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		h.t.Fatal(err)
	}
	return &http.Cookie{Name: handlers.SessionCookie, Value: token}
}

// api calls the console API inside the project.
func (h *harness) api(method, path string, who *http.Cookie, body string) (int, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(handlers.ProjectHeader, tProject)
	req.AddCookie(who)
	rec := httptest.NewRecorder()
	h.r.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// page requests a portal page; form, when set, is posted.
func (h *harness) page(method, path string, cookie *http.Cookie, form url.Values, header ...string) *httptest.ResponseRecorder {
	var req *http.Request
	if form != nil {
		req = httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "Host" {
			req.Host = header[i+1]
			continue
		}
		req.Header.Set(header[i], header[i+1])
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.r.ServeHTTP(rec, req)
	return rec
}

// openPortal turns the module on and opens a portal at /feedback/acme.
func (h *harness) openPortal(public bool) {
	h.t.Helper()
	ctx := context.Background()
	if _, err := h.s.Platform(store.ColProjects).UpdateByID(ctx, tProject, bson.M{"$set": bson.M{"disabled_modules": []string{}}}); err != nil {
		h.t.Fatal(err)
	}
	h.s.InvalidateProject(tProject)
	code, out := h.api(http.MethodPut, "/api/settings/feedback", h.owner, fmt.Sprintf(
		`{"on":true,"public":%v,"slug":"acme","sign_in_url":"https://app.example/sign-in?from=portal","secret":%q}`, public, tSecret))
	if code != http.StatusOK {
		h.t.Fatalf("opening the portal: %d %v", code, out)
	}
}

// signIn signs a person in to the portal as the company's app would.
func (h *harness) signIn(userId, name string) *http.Cookie {
	h.t.Helper()
	token := sign([]byte(tSecret), hs256, fmt.Sprintf(`{"userId":%q,"username":%q,"photoUrl":"https://img.example/%s.png","exp":%d}`,
		userId, name, userId, time.Now().Add(time.Hour).Unix()))
	rec := h.page(http.MethodGet, "/feedback/acme/requests/x?tab=done&auth.custom="+token, nil, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/feedback/acme/requests/x?tab=done" {
		h.t.Fatalf("sign-in: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			if c.Path != "/feedback/acme" || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
				h.t.Errorf("session cookie %+v", c)
			}
			return c
		}
	}
	h.t.Fatal("sign-in set no cookie")
	return nil
}

// post submits a request and returns its id.
func (h *harness) post(who *http.Cookie, title string) string {
	h.t.Helper()
	rec := h.page(http.MethodPost, "/feedback/acme/new", who, url.Values{"title": {title}, "body": {"Details of " + title}, "type": {"bug"}})
	loc := rec.Header().Get("Location")
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(loc, "/feedback/acme/requests/") {
		h.t.Fatalf("posting %q: %d %s", title, rec.Code, rec.Body)
	}
	return strings.SplitN(strings.TrimPrefix(loc, "/feedback/acme/requests/"), "?", 2)[0]
}

func (h *harness) votes(id string) int {
	var e Entry
	if err := h.s.Data(store.Scope{ProjectId: tProject}).C(colEntries).FindOne(context.Background(), bson.M{"_id": id}).Decode(&e); err != nil {
		h.t.Fatal(err)
	}
	return e.Votes
}

// TestPortalIsClosedUntilOpened: a project with the module off, or with
// no open portal, has no portal — every address answers the same 404.
func TestPortalIsClosedUntilOpened(t *testing.T) {
	h := newHarness(t)
	if code, _ := h.api(http.MethodPut, "/api/settings/feedback", h.owner, `{"on":true,"slug":"acme"}`); code != http.StatusBadRequest {
		t.Errorf("opening a portal without sign-in: %d, want 400", code)
	}
	h.openPortal(true)
	if rec := h.page(http.MethodGet, "/feedback/acme", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("open portal: %d", rec.Code)
	}
	for _, path := range []string{"/feedback/nothing-here", "/feedback/ACME", "/feedback/acme/requests/missing"} {
		if rec := h.page(http.MethodGet, path, nil, nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", path, rec.Code)
		}
	}
	// The module switched off closes the portal and the console API.
	if code, _ := h.api(http.MethodPut, "/api/settings/modules", h.owner, `{"disabled":["feedback"]}`); code != http.StatusOK {
		t.Fatal("disabling the module")
	}
	if rec := h.page(http.MethodGet, "/feedback/acme", nil, nil); rec.Code != http.StatusNotFound {
		t.Errorf("portal with the module off: %d, want 404", rec.Code)
	}
	if code, out := h.api(http.MethodGet, "/api/feedback", h.owner, ""); code != http.StatusNotFound || out["error"] != "module disabled" {
		t.Errorf("console API with the module off: %d %v", code, out)
	}
}

// TestPortalSignInPostAndVote walks a person through the portal: the
// board asks them to sign in, the company's app signs them in, they post a
// request (with their own vote), others vote, and a vote is taken back.
// A vote can never count twice, and a form posted from another site is
// refused.
func TestPortalSignInPostAndVote(t *testing.T) {
	h := newHarness(t)
	h.openPortal(false)

	// Private: the board asks for a sign-in, and the sign-in link goes to
	// the app with the server's own address to come back to.
	rec := h.page(http.MethodGet, "/feedback/acme", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Sign in to see the requests") {
		t.Fatalf("private board signed out: %d %s", rec.Code, rec.Body)
	}
	rec = h.page(http.MethodGet, "/feedback/acme/signin?return=%2Ffeedback%2Facme%2Fnew", nil, nil, "Host", "evil.example")
	want := "https://app.example/sign-in?from=portal&callback_url=" + url.QueryEscape("https://analytics.example/feedback/acme/new")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
		t.Errorf("sign-in redirect: %d %q, want %q", rec.Code, rec.Header().Get("Location"), want)
	}
	rec = h.page(http.MethodGet, "/feedback/acme/signin?return=https%3A%2F%2Fevil.example", nil, nil)
	if !strings.HasSuffix(rec.Header().Get("Location"), url.QueryEscape("https://analytics.example/feedback/acme")) {
		t.Errorf("a return address outside the portal: %q", rec.Header().Get("Location"))
	}
	// A bad token signs nobody in.
	rec = h.page(http.MethodGet, "/feedback/acme?auth.custom=not.a.token", nil, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/feedback/acme?signin=failed" || len(rec.Result().Cookies()) != 0 {
		t.Errorf("bad token: %d %q %v", rec.Code, rec.Header().Get("Location"), rec.Result().Cookies())
	}

	ada := h.signIn("u-ada", "Ada")
	grace := h.signIn("u-grace", "Grace")
	if rec := h.page(http.MethodGet, "/feedback/acme", ada, nil); !strings.Contains(rec.Body.String(), "New request") || !strings.Contains(rec.Body.String(), "Ada") {
		t.Errorf("signed-in board: %s", rec.Body)
	}
	id := h.post(ada, "Dark mode")
	if got := h.votes(id); got != 1 {
		t.Errorf("a new request has %d votes, want its author's 1", got)
	}
	vote := func(who *http.Cookie, header ...string) int {
		return h.page(http.MethodPost, "/feedback/acme/requests/"+id+"/vote", who, url.Values{"return": {"/feedback/acme"}}, header...).Code
	}
	if code := vote(grace); code != http.StatusSeeOther {
		t.Fatalf("vote: %d", code)
	}
	if got := h.votes(id); got != 2 {
		t.Errorf("after Grace's vote: %d, want 2", got)
	}
	// A second vote document for the same person cannot exist.
	if _, err := h.s.Data(store.Scope{ProjectId: tProject}).C(colVotes).InsertOne(context.Background(), Vote{
		Id: store.Scope{ProjectId: tProject}.Id(voteKey(id, "u-grace")), ProjectId: tProject, EntryId: id, UserId: "u-grace",
	}); err == nil {
		t.Error("a second vote by the same person was stored")
	}
	vote(grace) // takes it back
	if got := h.votes(id); got != 1 {
		t.Errorf("after Grace took her vote back: %d, want 1", got)
	}
	if code := vote(grace, "Origin", "https://evil.example"); code != http.StatusForbidden {
		t.Errorf("a vote posted from another site: %d, want 403", code)
	}
	if got := h.votes(id); got != 1 {
		t.Errorf("the refused vote counted: %d", got)
	}
	// Signed out, a vote sends the person to sign in.
	if rec := h.page(http.MethodPost, "/feedback/acme/requests/"+id+"/vote", nil, url.Values{}); rec.Code != http.StatusSeeOther ||
		!strings.HasPrefix(rec.Header().Get("Location"), "/feedback/acme/signin?return=") {
		t.Errorf("signed-out vote: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// Posting without a title is a form error, not a request.
	if rec := h.page(http.MethodPost, "/feedback/acme/new", ada, url.Values{"title": {"  "}}); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "Give your request a title") {
		t.Errorf("empty title: %d", rec.Code)
	}
	// The request's page shows it, escaped.
	h.post(ada, "<script>alert(1)</script>")
	if rec := h.page(http.MethodGet, "/feedback/acme", ada, nil); strings.Contains(rec.Body.String(), "<script>alert(1)") {
		t.Error("a title reached the page unescaped")
	}
	// Signing out ends the session.
	h.page(http.MethodPost, "/feedback/acme/signout", ada, url.Values{})
	if rec := h.page(http.MethodGet, "/feedback/acme", ada, nil); !strings.Contains(rec.Body.String(), "Sign in to see the requests") {
		t.Error("the session survived signing out")
	}
}

// TestConsoleTriage: the console lists the requests with their authors
// and votes, members mark where a request stands, admins delete one with
// its votes, and the author's analytics profile completes the person.
func TestConsoleTriage(t *testing.T) {
	h := newHarness(t)
	h.openPortal(true)
	ctx := context.Background()
	sc := store.Scope{ProjectId: tProject}
	// Ada is also a user of the product, seen yesterday.
	if _, err := h.s.Data(sc).C(store.ColUsers).InsertOne(ctx, models.User{
		Id: sc.Id("u-ada"), UserId: "u-ada", Name: "Ada Lovelace", FirstSeen: time.Now().AddDate(0, -3, 0), LastSeen: time.Now().AddDate(0, 0, -1),
	}); err != nil {
		t.Fatal(err)
	}
	ada, grace := h.signIn("u-ada", "Ada"), h.signIn("u-grace", "Grace")
	first := h.post(ada, "Export to CSV")
	second := h.post(grace, "Keyboard shortcuts")
	h.page(http.MethodPost, "/feedback/acme/requests/"+first+"/vote", grace, url.Values{})

	code, out := h.api(http.MethodGet, "/api/feedback", h.member, "")
	if code != http.StatusOK {
		t.Fatalf("list: %d %v", code, out)
	}
	entries := out["entries"].([]any)
	top := entries[0].(map[string]any)
	if len(entries) != 2 || top["id"] != first || top["votes"].(float64) != 2 {
		t.Fatalf("list order: %v", entries)
	}
	author := top["author"].(map[string]any)
	if author["name"] != "Ada" || author["profile"] != true || author["last_seen"] == nil {
		t.Errorf("the author with an analytics profile: %v", author)
	}
	sum := out["summary"].(map[string]any)
	if sum["open"].(float64) != 2 || sum["votes"].(float64) != 3 || sum["people"].(float64) != 2 || sum["active_people"].(float64) != 1 {
		t.Errorf("summary: %v", sum)
	}
	if p := out["portal"].(map[string]any); p["url"] != "https://analytics.example/feedback/acme" || p["on"] != true {
		t.Errorf("portal: %v", p)
	}

	if code, out := h.api(http.MethodGet, "/api/feedback/"+first, h.member, ""); code != http.StatusOK ||
		len(out["voters"].([]any)) != 2 || out["active_voters"].(float64) != 1 || out["body"] != "Details of Export to CSV" {
		t.Errorf("detail: %d %v", code, out)
	}
	// A member marks it; the title is not theirs to change.
	if code, out := h.api(http.MethodPatch, "/api/feedback/"+first, h.member, `{"status":"done","title":"changed"}`); code != http.StatusOK || out["status"] != "done" || out["title"] != "Export to CSV" {
		t.Errorf("member marking done: %d %v", code, out)
	}
	if code, _ := h.api(http.MethodPatch, "/api/feedback/"+first, h.member, `{"status":"shipped"}`); code != http.StatusBadRequest {
		t.Errorf("unknown status: %d", code)
	}
	if code, out := h.api(http.MethodGet, "/api/feedback?status=closed", h.member, ""); code != http.StatusOK || out["matches"].(float64) != 1 {
		t.Errorf("closed list: %v", out)
	}
	// Deleting is for admins, and takes the votes with it.
	if code, _ := h.api(http.MethodDelete, "/api/feedback/"+second, h.member, ""); code != http.StatusForbidden {
		t.Errorf("member deleting: %d, want 403", code)
	}
	if code, _ := h.api(http.MethodDelete, "/api/feedback/"+second, h.owner, ""); code != http.StatusNoContent {
		t.Errorf("owner deleting: %d", code)
	}
	if n, _ := h.s.Data(sc).C(colVotes).CountDocuments(ctx, bson.M{"entry_id": second}); n != 0 {
		t.Errorf("%d votes left on a deleted request", n)
	}
	// The settings are the admins'.
	if code, _ := h.api(http.MethodGet, "/api/settings/feedback", h.member, ""); code != http.StatusForbidden {
		t.Errorf("member reading the portal settings: %d", code)
	}
}

// TestPortalAddressesAreUnique: two projects cannot share a portal
// address, and a fresh secret replaces the old one.
func TestPortalAddressesAreUnique(t *testing.T) {
	h := newHarness(t)
	h.openPortal(true)
	ctx := context.Background()
	if _, err := h.s.Platform(store.ColProjects).InsertOne(ctx, models.Project{Id: "project-2", OrgId: tOrg, Name: "Second", RetentionDays: 90, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/settings/feedback", strings.NewReader(`{"slug":"acme"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(handlers.ProjectHeader, "project-2")
	req.AddCookie(h.owner)
	rec := httptest.NewRecorder()
	h.r.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Errorf("a second project taking the address: %d %s", rec.Code, rec.Body)
	}
	code, out := h.api(http.MethodPut, "/api/settings/feedback", h.owner, `{"new_secret":true}`)
	if code != http.StatusOK || out["secret"] == tSecret || len(out["secret"].(string)) < 40 {
		t.Errorf("new secret: %d %v", code, out["secret"])
	}
	for body, want := range map[string]int{
		`{"slug":"Not Valid"}`: http.StatusBadRequest, `{"sign_in_url":"javascript:alert(1)"}`: http.StatusBadRequest,
		`{"secret":"short"}`: http.StatusBadRequest, `{"logo":"ftp://x"}`: http.StatusBadRequest,
	} {
		if code, _ := h.api(http.MethodPut, "/api/settings/feedback", h.owner, body); code != want {
			t.Errorf("%s: %d, want %d", body, code, want)
		}
	}
}

// TestUserDeletionReachesFeedback: deleting a user removes their votes
// (and what they counted), their portal profile and sign-ins, and leaves
// their requests on the board without an author.
func TestUserDeletionReachesFeedback(t *testing.T) {
	h := newHarness(t)
	h.openPortal(true)
	ada, grace := h.signIn("u-ada", "Ada"), h.signIn("u-grace", "Grace")
	mine := h.post(ada, "Mine")
	theirs := h.post(grace, "Theirs")
	h.page(http.MethodPost, "/feedback/acme/requests/"+theirs+"/vote", ada, url.Values{})
	ctx := context.Background()
	sc := store.Scope{ProjectId: tProject}
	if err := onUserDelete(ctx, h.s, sc, "u-ada"); err != nil {
		t.Fatal(err)
	}
	if got := h.votes(theirs); got != 1 {
		t.Errorf("Grace's request after Ada's deletion: %d votes, want 1", got)
	}
	var e Entry
	_ = h.s.Data(sc).C(colEntries).FindOne(ctx, bson.M{"_id": mine}).Decode(&e)
	if e.AuthorId != "" || e.Votes != 0 || e.Title != "Mine" {
		t.Errorf("Ada's request after her deletion: %+v", e)
	}
	for _, col := range []string{colVotes, colPeople, colSessions} {
		if n, _ := h.s.Data(sc).C(col).CountDocuments(ctx, bson.M{"user_id": "u-ada"}); n != 0 {
			t.Errorf("%d documents of Ada left in %s", n, col)
		}
	}
	if rec := h.page(http.MethodGet, "/feedback/acme", ada, nil); strings.Contains(rec.Body.String(), "Sign out") {
		t.Error("Ada is still signed in to the portal")
	}
}

// TestModuleIsOptIn: a new project starts with the module off; a project
// from before the module gets it switched off once, and an admin who turns
// it on is never overruled by a later start.
func TestModuleIsOptIn(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	p, err := platform.CreateProject(ctx, h.s, h.reg, tOrg, "New one")
	if err != nil {
		t.Fatal(err)
	}
	if p.ModuleEnabled(Key) || !p.ModuleEnabled(module.KeyEvents) {
		t.Errorf("a new project: %v", p.DisabledModules)
	}
	// The harness project predates the module.
	enabled := func(id string) bool {
		got, err := h.s.FindProject(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return got.ModuleEnabled(Key)
	}
	if !enabled(tProject) {
		t.Fatal("the old project should start with every module on")
	}
	if err := platform.IntroduceModules(ctx, h.s, h.reg); err != nil {
		t.Fatal(err)
	}
	if enabled(tProject) || enabled(p.Id) {
		t.Errorf("after the introduction: old %v, new %v", enabled(tProject), enabled(p.Id))
	}
	if _, err := h.s.Platform(store.ColProjects).UpdateByID(ctx, tProject, bson.M{"$set": bson.M{"disabled_modules": []string{}}}); err != nil {
		t.Fatal(err)
	}
	if err := platform.IntroduceModules(ctx, h.s, h.reg); err != nil {
		t.Fatal(err)
	}
	if !enabled(tProject) {
		t.Error("a later start switched the module off again")
	}
}

// TestPortalOnItsOwnDomain: a portal with a domain answers at the root of
// that name and nothing of the console or the API does there. Its
// /feedback/<slug> address keeps serving until the domain has answered
// over HTTPS, then forwards to it. Sign-in comes back to the domain, the
// cookie, links and forms work at its root, the reverse proxy may get a
// certificate for it, and no two portals share one.
func TestPortalOnItsOwnDomain(t *testing.T) {
	h := newHarness(t)
	h.openPortal(true)
	const domain = "feedback.customer.test"
	at := func(method, path string, cookie *http.Cookie, form url.Values, header ...string) *httptest.ResponseRecorder {
		return h.page(method, path, cookie, form, append([]string{"Host", domain}, header...)...)
	}
	isPortal404 := func(rec *httptest.ResponseRecorder) bool {
		return rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "There is no feedback board at this address.")
	}

	// Names a certificate cannot be issued for, the server's own address
	// and the name the console is used on are refused.
	for _, bad := range []string{"localhost", "10.0.0.1", "feedback.customer.test:8443", "feedback.customer.test/board", "analytics.example", "example.com", "-x.customer.test"} {
		if code, out := h.api(http.MethodPut, "/api/settings/feedback", h.owner, fmt.Sprintf(`{"domain":%q}`, bad)); code != http.StatusBadRequest {
			t.Errorf("domain %q: %d %v, want 400", bad, code, out)
		}
	}
	code, out := h.api(http.MethodPut, "/api/settings/feedback", h.owner, `{"domain":" https://Feedback.Customer.test/ "}`)
	if code != http.StatusOK || out["domain"] != domain || out["domain_live"] != false || out["address"] != "https://analytics.example/feedback/acme" {
		t.Fatalf("setting the domain: %d %v", code, out)
	}
	author := h.signIn("u-1", "Ada")
	id := h.post(author, "Dark mode")

	// On the domain: the board at the root, with links at the root.
	rec := at(http.MethodGet, "/", nil, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "Dark mode") {
		t.Fatalf("board on the domain: %d", rec.Code)
	}
	for _, want := range []string{`href="/requests/` + id + `"`, `href="/?tab=done"`, `action="/"`} {
		if !strings.Contains(body, want) {
			t.Errorf("board on the domain lacks %s", want)
		}
	}
	if strings.Contains(body, "/feedback/acme") {
		t.Error("board on the domain links to the server address")
	}
	// The earlier platform's request links still lead to the request.
	if rec := at(http.MethodGet, "/entry/"+id, nil, nil); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/requests/"+id {
		t.Errorf("old request link on the domain: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := h.page(http.MethodGet, "/feedback/acme/entry/"+id, nil, nil); rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "/feedback/acme/requests/"+id {
		t.Errorf("old request link at the address: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	// Nothing of the console, the API or ingest answers there.
	for _, path := range []string{"/api/project", "/api/setup/status", "/health", "/login", "/events", "/feedback/acme"} {
		if rec := at(http.MethodGet, path, h.owner, nil, handlers.ProjectHeader, tProject); !isPortal404(rec) {
			t.Errorf("GET %s on the domain: %d %.80s", path, rec.Code, rec.Body)
		}
	}
	if rec := at(http.MethodPost, "/ingest/event", nil, url.Values{"x": {"1"}}); !isPortal404(rec) {
		t.Errorf("ingest on the domain: %d", rec.Code)
	}
	// The proxy may get a certificate for it, and for no other name.
	for name, want := range map[string]int{domain: http.StatusOK, "other.customer.test": http.StatusForbidden} {
		if rec := h.page(http.MethodGet, "/api/tls/allow?domain="+name, nil, nil); rec.Code != want {
			t.Errorf("certificate for %s: %d, want %d", name, rec.Code, want)
		}
	}

	// Plain HTTP on the domain proves nothing: the address keeps serving.
	if rec := h.page(http.MethodGet, "/feedback/acme", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("address before the domain answered: %d", rec.Code)
	}
	// The first HTTPS visit makes the domain the portal's address.
	if rec := at(http.MethodGet, "/", nil, nil, "X-Forwarded-Proto", "https"); rec.Code != http.StatusOK {
		t.Fatalf("HTTPS visit: %d", rec.Code)
	}
	if code, out := h.api(http.MethodGet, "/api/settings/feedback", h.owner, ""); code != http.StatusOK || out["domain_live"] != true || out["address"] != "https://"+domain {
		t.Errorf("after the HTTPS visit: %d %v", code, out)
	}
	if code, out := h.api(http.MethodGet, "/api/feedback", h.owner, ""); code != http.StatusOK || out["portal"].(map[string]any)["url"] != "https://"+domain {
		t.Errorf("Requests' portal link: %v", out["portal"])
	}
	for path, want := range map[string]string{
		"/feedback/acme": "https://" + domain + "/",
		"/feedback/acme/requests/" + id + "?auth.custom=t": "https://" + domain + "/requests/" + id + "?auth.custom=t",
	} {
		if rec := h.page(http.MethodGet, path, nil, nil); rec.Code != http.StatusFound || rec.Header().Get("Location") != want {
			t.Errorf("GET %s: %d %q, want a redirect to %s", path, rec.Code, rec.Header().Get("Location"), want)
		}
	}

	// Signing in comes back to the domain, with a cookie for its root. The
	// address carries no query string, so an app that appends
	// "?auth.custom=" to it as it is (as brolyz's does) still works.
	rec = at(http.MethodGet, "/signin?return="+url.QueryEscape("/?tab=done"), nil, nil, "X-Forwarded-Proto", "https")
	if loc := rec.Header().Get("Location"); !strings.HasSuffix(loc, "callback_url="+url.QueryEscape("https://"+domain+"/")) {
		t.Errorf("sign-in from a filtered board: %s", loc)
	}
	rec = at(http.MethodGet, "/signin?return=/requests/"+id, nil, nil, "X-Forwarded-Proto", "https")
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther ||
		loc != "https://app.example/sign-in?from=portal&callback_url="+url.QueryEscape("https://"+domain+"/requests/"+id) {
		t.Errorf("sign-in on the domain: %d %s", rec.Code, loc)
	}
	token := sign([]byte(tSecret), hs256, fmt.Sprintf(`{"userId":"u-2","username":"Grace","exp":%d}`, time.Now().Add(time.Hour).Unix()))
	rec = at(http.MethodGet, "/requests/"+id+"?auth.custom="+token, nil, nil, "X-Forwarded-Proto", "https")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/requests/"+id {
		t.Fatalf("token on the domain: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	var grace *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			grace = c
		}
	}
	if grace == nil || grace.Path != "/" || !grace.Secure {
		t.Fatalf("session cookie on the domain: %+v", grace)
	}

	// Voting and posting on the domain; a form from the server's own
	// address is another site there.
	origin := "https://" + domain
	rec = at(http.MethodPost, "/requests/"+id+"/vote", grace, url.Values{"return": {"/?sort=new"}}, "Origin", origin)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?sort=new" || h.votes(id) != 2 {
		t.Errorf("vote on the domain: %d %q, %d votes", rec.Code, rec.Header().Get("Location"), h.votes(id))
	}
	rec = at(http.MethodPost, "/requests/"+id+"/vote", grace, url.Values{"return": {"//evil.example/x"}}, "Origin", origin)
	if rec.Header().Get("Location") != "/" || h.votes(id) != 1 {
		t.Errorf("vote with an outside return address: %q, %d votes", rec.Header().Get("Location"), h.votes(id))
	}
	rec = at(http.MethodPost, "/new", grace, url.Values{"title": {"Export"}, "type": {"feature_request"}}, "Origin", "https://analytics.example")
	if rec.Code != http.StatusForbidden {
		t.Errorf("form from the server's address on the domain: %d, want 403", rec.Code)
	}
	rec = at(http.MethodPost, "/new", grace, url.Values{"title": {"Export"}, "type": {"feature_request"}}, "Origin", origin)
	if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/requests/") {
		t.Errorf("post on the domain: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := at(http.MethodPost, "/signout", grace, url.Values{}, "Origin", origin); rec.Header().Get("Location") != "/" {
		t.Errorf("sign-out on the domain: %q", rec.Header().Get("Location"))
	}

	// No other portal on the server takes the domain.
	ctx := context.Background()
	if _, err := h.s.Platform(store.ColProjects).InsertOne(ctx, models.Project{Id: "project-2", OrgId: tOrg, Name: "Second", RetentionDays: 90, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/settings/feedback", strings.NewReader(`{"domain":"feedback.customer.test"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(handlers.ProjectHeader, "project-2")
	req.AddCookie(h.owner)
	res := httptest.NewRecorder()
	h.r.ServeHTTP(res, req)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "domain") {
		t.Errorf("a second portal taking the domain: %d %s", res.Code, res.Body)
	}

	// A closed portal's domain shows the portal's not-found page, never
	// the console; a new domain starts over, and the address serves again.
	if code, _ := h.api(http.MethodPut, "/api/settings/feedback", h.owner, `{"on":false}`); code != http.StatusOK {
		t.Fatal("closing the portal")
	}
	if rec := at(http.MethodGet, "/", nil, nil); !isPortal404(rec) {
		t.Errorf("closed portal on its domain: %d", rec.Code)
	}
	code, out = h.api(http.MethodPut, "/api/settings/feedback", h.owner, `{"on":true,"domain":"ideas.customer.test"}`)
	if code != http.StatusOK || out["domain_live"] != false {
		t.Fatalf("changing the domain: %d %v", code, out)
	}
	if rec := h.page(http.MethodGet, "/feedback/acme", nil, nil); rec.Code != http.StatusOK {
		t.Errorf("address after the domain changed: %d", rec.Code)
	}
	if rec := at(http.MethodGet, "/", nil, nil); isPortal404(rec) || strings.Contains(rec.Body.String(), "Dark mode") {
		t.Errorf("the old domain still serves the portal: %d", rec.Code)
	}
	if rec := h.page(http.MethodGet, "/", nil, nil, "Host", "ideas.customer.test"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Dark mode") {
		t.Errorf("the new domain: %d", rec.Code)
	}
}
