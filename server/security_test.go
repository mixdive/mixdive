package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"golang.org/x/crypto/bcrypt"

	"github.com/mixdive/mixdive/captcha"
	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// TestServerRoutes: Settings → Server answers the organization's owners
// and admins, and anyone else gets an unknown path's 404 — a member, an
// account in no organization. No route lets anyone create their own
// account or organization.
func TestServerRoutes(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	cookies := map[models.Role]*http.Cookie{}
	for _, role := range []models.Role{models.RoleOwner, models.RoleAdmin, models.RoleMember} {
		cookies[role] = signIn(t, s, role)
	}
	outsider := signInTo(t, s, "nobody@a.example", nil)
	// A token for the routes that name one: members and outsiders must not
	// reach it, so it is still there for the owner to revoke at the end.
	tok := models.AccessToken{Id: "tok-1", Hash: "h1", Name: "Cursor", AccountId: "someone", ProjectId: testProject, CreatedAt: time.Now().UTC()}
	if _, err := s.Platform(store.ColAccessTokens).InsertOne(context.Background(), tok); err != nil {
		t.Fatal(err)
	}
	routes := 0
	for _, rt := range r.Routes() {
		if !strings.HasPrefix(rt.Path, "/api/server") {
			continue
		}
		routes++
		path := strings.ReplaceAll(rt.Path, ":id", tok.Id)
		body := ""
		switch rt.Method {
		case http.MethodPut, http.MethodPost:
			body = `{"update_check":true}`
		}
		roles := map[models.Role]int{models.RoleOwner: http.StatusOK, models.RoleAdmin: http.StatusOK, models.RoleMember: http.StatusNotFound}
		if rt.Method == http.MethodDelete {
			// Revoking is checked once, by the owner, after everyone else
			// was refused.
			roles = map[models.Role]int{models.RoleMember: http.StatusNotFound}
		}
		for role, want := range roles {
			if rec := callIn(r, "", rt.Method, path, cookies[role], body); rec.Code != want {
				t.Errorf("%s %s as %s: %d %s, want %d", rt.Method, rt.Path, role, rec.Code, rec.Body, want)
			}
		}
		if rec := callIn(r, "", rt.Method, path, outsider, body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s with no membership: %d, want 404", rt.Method, rt.Path, rec.Code)
		}
		if rec := callIn(r, "", rt.Method, path, nil, body); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s signed out: %d, want 401", rt.Method, rt.Path, rec.Code)
		}
		if rt.Method == http.MethodDelete {
			if rec := callIn(r, "", rt.Method, path, cookies[models.RoleOwner], ""); rec.Code != http.StatusNoContent {
				t.Errorf("%s %s as owner: %d %s, want 204", rt.Method, rt.Path, rec.Code, rec.Body)
			}
		}
	}
	// Settings → Server, Settings → AI (read, save, test) and Settings → MCP
	// access (read, save, revoke a token).
	if routes != 8 {
		t.Fatalf("%d server-settings routes, want 8", routes)
	}
	// The server URL is always editable here.
	owner := cookies[models.RoleOwner]
	if rec := callIn(r, "", http.MethodPut, "/api/server", owner, `{"server_url":"https://analytics.b.example/"}`); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"server_url":"https://analytics.b.example"`) {
		t.Fatalf("changing the server URL: %d %s", rec.Code, rec.Body)
	}
	if rec := callIn(r, "", http.MethodPut, "/api/server", owner, `{"server_url":"ftp://x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a server URL that is not http(s): %d", rec.Code)
	}
	// Nothing creates an account or an organization from outside.
	for _, w := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/auth/signup", `{"name":"Eve","email":"eve@a.example","password":"long-enough"}`},
		{http.MethodPost, "/api/orgs", `{"name":"Mine","project_name":"Mine"}`},
		{http.MethodDelete, "/api/orgs/" + testOrg, `{"confirm":"Org org-test"}`},
	} {
		if rec := callIn(r, "", w.method, w.path, owner, w.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d, want 404", w.method, w.path, rec.Code)
		}
	}
	if n, _ := s.Platform(store.ColAccounts).CountDocuments(context.Background(), bson.M{"email": "eve@a.example"}); n != 0 {
		t.Fatal("an account was created from outside")
	}
}

// TestSetup: the setup form creates the organization, its first project
// and the first owner, signed in; it runs once; and it refuses a form
// missing what it needs.
func TestSetup(t *testing.T) {
	r, s := testRouter(t)
	ctx := context.Background()
	form := func(org, project, url string) string {
		b, _ := json.Marshal(map[string]string{
			"organization": org, "project": project, "server_url": url,
			"name": "Ada", "email": "Ada@A.example", "password": "correct-horse",
		})
		return string(b)
	}
	for _, bad := range []string{form("", "Web", "https://a.example"), form("Acme", " ", "https://a.example"), form("Acme", "Web", "")} {
		if rec := callIn(r, "", http.MethodPost, "/api/setup", nil, bad); rec.Code != http.StatusBadRequest {
			t.Fatalf("incomplete form %s: %d %s", bad, rec.Code, rec.Body)
		}
	}
	if configured, _ := s.IsConfigured(ctx); configured {
		t.Fatal("a refused form configured the server")
	}
	rec := callIn(r, "", http.MethodPost, "/api/setup", nil, form("Acme", "Web shop", "https://a.example/"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Project struct{ Id, Name string } `json:"project"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || out.Project.Id == "" || out.Project.Name != "Web shop" {
		t.Fatalf("setup answered %s with cookies %v", rec.Body, cookies)
	}
	me := callIn(r, "", http.MethodGet, "/api/auth/me", cookies[0], "")
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), `"name":"Acme"`) || !strings.Contains(me.Body.String(), `"role":"owner"`) ||
		!strings.Contains(me.Body.String(), out.Project.Id) || !strings.Contains(me.Body.String(), `"email":"ada@a.example"`) {
		t.Fatalf("me after setup: %d %s", me.Code, me.Body)
	}
	if rec := callIn(r, out.Project.Id, http.MethodGet, "/api/events", cookies[0], ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"login"`) {
		t.Fatalf("the first project's built-in events: %d %s", rec.Code, rec.Body)
	}
	if rec := callIn(r, "", http.MethodPost, "/api/setup", nil, form("Again", "Again", "https://b.example")); rec.Code != http.StatusForbidden {
		t.Fatalf("a second setup: %d", rec.Code)
	}
	if n, _ := s.Platform(store.ColOrganizations).CountDocuments(ctx, bson.M{}); n != 1 {
		t.Fatalf("%d organizations after setup, want 1", n)
	}
}

// TestMembers: owners and admins create the accounts — nobody signs up —
// set a forgotten password, which signs the person out everywhere, and
// remove people, which deletes their account. Owners are changed only by
// owners, the last owner stays, and nobody removes themselves.
func TestMembers(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	ctx := context.Background()
	owner := signIn(t, s, models.RoleOwner)
	admin := signIn(t, s, models.RoleAdmin)
	member := signIn(t, s, models.RoleMember)
	base := "/api/orgs/" + testOrg + "/members"

	if rec := callIn(r, "", http.MethodPost, base, member, `{"name":"Eve","email":"eve@a.example","password":"long-enough"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("a member adding someone: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodPost, base, admin, `{"name":"Eve","email":"eve@a.example","role":"owner","password":"long-enough"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("an admin adding an owner: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodPost, base, admin, `{"name":"Grace","email":"grace@a.example","password":"short"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a short first password: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodPost, base, admin, `{"email":"grace@a.example","password":"long-enough"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no name: %d", rec.Code)
	}
	rec := callIn(r, "", http.MethodPost, base, admin, `{"name":"Grace","email":"Grace@A.example","role":"admin","password":"first-password"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("adding Grace: %d %s", rec.Code, rec.Body)
	}
	var added struct {
		Member struct {
			AccountId string `json:"account_id"`
		} `json:"member"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &added)
	grace := added.Member.AccountId
	if rec := callIn(r, "", http.MethodPost, base, admin, `{"name":"Grace","email":"grace@a.example","password":"first-password"}`); rec.Code != http.StatusConflict {
		t.Fatalf("adding Grace twice: %d", rec.Code)
	}
	gl := login(r, "grace@a.example", "first-password", "")
	if gl.Code != http.StatusOK {
		t.Fatalf("Grace signing in with her first password: %d %s", gl.Code, gl.Body)
	}
	graceSession := gl.Result().Cookies()[0]
	if rec := callIn(r, "", http.MethodGet, "/api/server", graceSession, ""); rec.Code != http.StatusOK {
		t.Fatalf("Grace, an admin, opening Settings → Server: %d", rec.Code)
	}

	// A new password, set by someone else: Grace is signed out everywhere.
	if rec := callIn(r, "", http.MethodPatch, base+"/"+grace, member, `{"password":"by-a-member"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("a member setting a password: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodPatch, base+"/"+grace, owner, `{"password":"second-password"}`); rec.Code != http.StatusOK {
		t.Fatalf("setting Grace's password: %d %s", rec.Code, rec.Body)
	}
	if rec := callIn(r, "", http.MethodGet, "/api/auth/me", graceSession, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("Grace's old session after a new password: %d", rec.Code)
	}
	if rec := login(r, "grace@a.example", "first-password", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("the old password: %d", rec.Code)
	}
	if rec := login(r, "grace@a.example", "second-password", ""); rec.Code != http.StatusOK {
		t.Fatalf("the new password: %d", rec.Code)
	}

	// Owners are an owner's business.
	ownerId := accountIdOf(t, s, "owner@a.example")
	if rec := callIn(r, "", http.MethodPatch, base+"/"+ownerId, admin, `{"password":"taken-over"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("an admin setting an owner's password: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodDelete, base+"/"+ownerId, admin, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("an admin removing an owner: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodPatch, base+"/"+ownerId, owner, `{"role":"admin"}`); rec.Code != http.StatusConflict {
		t.Fatalf("demoting the last owner: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodPatch, base+"/"+ownerId, owner, `{"password":"own-password"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("setting your own password here: %d", rec.Code)
	}
	if rec := callIn(r, "", http.MethodDelete, base+"/"+ownerId, owner, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("removing yourself: %d", rec.Code)
	}

	// Removing Grace deletes her account and signs her out.
	gl = login(r, "grace@a.example", "second-password", "")
	if rec := callIn(r, "", http.MethodDelete, base+"/"+grace, admin, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("removing Grace: %d %s", rec.Code, rec.Body)
	}
	if rec := callIn(r, "", http.MethodGet, "/api/auth/me", gl.Result().Cookies()[0], ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("Grace's session after removal: %d", rec.Code)
	}
	for _, col := range []string{store.ColAccounts, store.ColMemberships, store.ColSessions} {
		field := "account_id"
		if col == store.ColAccounts {
			field = "_id"
		}
		if n, _ := s.Platform(col).CountDocuments(ctx, bson.M{field: grace}); n != 0 {
			t.Errorf("%s still holds Grace after removal", col)
		}
	}
	if rec := login(r, "grace@a.example", "second-password", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("Grace signing in after removal: %d", rec.Code)
	}
}

// accountIdOf looks an account up by email.
func accountIdOf(t *testing.T, s *store.Store, email string) string {
	t.Helper()
	var a models.Account
	if err := s.Platform(store.ColAccounts).FindOne(context.Background(), bson.M{"email": email}).Decode(&a); err != nil {
		t.Fatal(err)
	}
	return a.Id
}

// login posts the sign-in form.
func login(r http.Handler, email, password, token string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"email": email, "password": password, "captcha_token": token})
	return callIn(r, "", http.MethodPost, "/api/auth/login", nil, string(body))
}

// addAccount stores an account with a password, as Settings → Members would.
func addAccount(t *testing.T, s *store.Store, email, password string) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Platform(store.ColAccounts).InsertOne(context.Background(), models.Account{
		Id: models.NewId(), Name: "Ada", Email: email, PasswordHash: string(hash), Active: true, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

// TestSignInLimit: ten wrong passwords for one email lock that email for
// the rest of the window — the right password included, unknown emails
// alike — another email is untouched, and once the window is over the
// right password works and clears the count.
func TestSignInLimit(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	addAccount(t, s, "ada@a.example", "correct-horse")
	addAccount(t, s, "grace@a.example", "battery-staple")

	for i := 0; i < handlers.SignInLimit; i++ {
		if rec := login(r, "ada@a.example", "guess", ""); rec.Code != http.StatusUnauthorized {
			t.Fatalf("guess %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := login(r, "ADA@a.example ", "correct-horse", "")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "15 minutes") {
		t.Fatalf("right password past the limit: %d %s (Retry-After %q)", rec.Code, rec.Body, rec.Header().Get("Retry-After"))
	}
	if rec := login(r, "grace@a.example", "battery-staple", ""); rec.Code != http.StatusOK {
		t.Fatalf("another account: %d %s", rec.Code, rec.Body)
	}
	for i := 0; i < handlers.SignInLimit; i++ {
		login(r, "nobody@a.example", "guess", "")
	}
	if rec := login(r, "nobody@a.example", "guess", ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("unknown email past the limit: %d (the answer must not tell the two apart)", rec.Code)
	}

	// The window ends: the right password works and the count is gone.
	ctx := context.Background()
	if _, err := s.Platform(store.ColSignInFailures).UpdateByID(ctx, "ada@a.example",
		bson.M{"$set": bson.M{"since": time.Now().Add(-handlers.SignInWindow - time.Second)}}); err != nil {
		t.Fatal(err)
	}
	if rec := login(r, "ada@a.example", "correct-horse", ""); rec.Code != http.StatusOK {
		t.Fatalf("after the window: %d %s", rec.Code, rec.Body)
	}
	if n, _ := s.Platform(store.ColSignInFailures).CountDocuments(ctx, bson.M{"_id": "ada@a.example"}); n != 0 {
		t.Fatal("a successful sign-in left the count behind")
	}
	// An old count starts again at one.
	if _, err := s.Platform(store.ColSignInFailures).UpdateByID(ctx, "nobody@a.example",
		bson.M{"$set": bson.M{"since": time.Now().Add(-handlers.SignInWindow - time.Second)}}); err != nil {
		t.Fatal(err)
	}
	login(r, "nobody@a.example", "guess", "")
	var f models.SignInFailures
	_ = s.Platform(store.ColSignInFailures).FindOne(ctx, bson.M{"_id": "nobody@a.example"}).Decode(&f)
	if f.Count != 1 {
		t.Fatalf("a count past its window went on to %d", f.Count)
	}
}

// fakeTurnstile answers like Turnstile's siteverify: one secret key, one
// good token.
type fakeTurnstile struct {
	calls atomic.Int32
	down  atomic.Bool
}

const (
	turnstileSecret = "0x4AAAAAAA-test-secret"
	turnstileGood   = "good-token"
)

func (f *fakeTurnstile) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		f.calls.Add(1)
		if f.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if err := req.ParseForm(); err != nil {
			t.Error(err)
		}
		if req.Form.Get("remoteip") != "" {
			t.Error("the visitor's address was sent to Cloudflare")
		}
		out := map[string]any{"success": false, "error-codes": []string{"invalid-input-response"}}
		switch {
		case req.Form.Get("secret") != turnstileSecret:
			out["error-codes"] = []string{"invalid-input-secret"}
		case req.Form.Get("response") == turnstileGood:
			out = map[string]any{"success": true}
		}
		_ = json.NewEncoder(w).Encode(out)
	})
}

// captchaRouter is a router whose captcha asks a fake Turnstile.
func captchaRouter(t *testing.T) (*gin.Engine, *store.Store, *fakeTurnstile) {
	t.Helper()
	ft := &fakeTurnstile{}
	srv := httptest.NewServer(ft.handler(t))
	t.Cleanup(srv.Close)
	r, s := testRouterWith(t, func(s *store.Store) Options {
		return Options{Captcha: &captcha.Verifier{URL: srv.URL, HTTP: srv.Client()}}
	})
	return r, s, ft
}

// TestCaptcha: off until an owner or admin turns it on, and turning it on
// takes a token the widget produced with the new keys, so a wrong pair can
// never lock everyone out. On, sign-in needs a good token; the secret key
// is never answered; an unreachable
// Cloudflare lets people in (the sign-in limit still stands); and an empty
// site key turns it off again.
func TestCaptcha(t *testing.T) {
	r, s, ft := captchaRouter(t)
	configure(t, s)
	op := signIn(t, s, models.RoleAdmin)
	addAccount(t, s, "ada@a.example", "correct-horse")
	ctx := context.Background()

	// Off: no token needed, nobody asked.
	if rec := login(r, "ada@a.example", "correct-horse", ""); rec.Code != http.StatusOK {
		t.Fatalf("captcha off: %d %s", rec.Code, rec.Body)
	}
	if ft.calls.Load() != 0 {
		t.Fatal("Cloudflare was called with the captcha off")
	}

	save := func(body string) *httptest.ResponseRecorder {
		return callIn(r, "", http.MethodPut, "/api/server", op, body)
	}
	if rec := save(`{"captcha_site_key":"0x4AAAA-site","captcha_secret_key":"wrong","captcha_token":"` + turnstileGood + `"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "secret key") {
		t.Fatalf("wrong secret: %d %s", rec.Code, rec.Body)
	}
	if rec := save(`{"captcha_site_key":"0x4AAAA-site","captcha_secret_key":"` + turnstileSecret + `","captcha_token":"stale"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a token that does not pass: %d %s", rec.Code, rec.Body)
	}
	if rec := save(`{"captcha_site_key":"0x4AAAA-site"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a site key alone: %d %s", rec.Code, rec.Body)
	}
	if cfg, _ := s.GetConfiguration(ctx); cfg.Captcha != nil {
		t.Fatal("a refused captcha was saved")
	}
	rec := save(`{"captcha_site_key":"0x4AAAA-site","captcha_secret_key":"` + turnstileSecret + `","captcha_token":"` + turnstileGood + `"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), turnstileSecret) || !strings.Contains(rec.Body.String(), `"captcha_on":true`) {
		t.Fatalf("turning it on: %d %s", rec.Code, rec.Body)
	}
	if cfg, _ := s.GetConfiguration(ctx); cfg.Captcha == nil || cfg.Captcha.SecretKey != turnstileSecret {
		t.Fatalf("captcha stored as %+v", cfg.Captcha)
	}
	if rec := callIn(r, "", http.MethodGet, "/api/setup/status", nil, ""); !strings.Contains(rec.Body.String(), `"captcha_site_key":"0x4AAAA-site"`) || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("setup status: %s", rec.Body)
	}
	if rec := callIn(r, "", http.MethodGet, "/api/server", op, ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), turnstileSecret) {
		t.Fatalf("Settings → Server answers the secret: %d %s", rec.Code, rec.Body)
	}

	// On.
	if rec := login(r, "ada@a.example", "correct-horse", ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"captcha":true`) {
		t.Fatalf("no token: %d %s", rec.Code, rec.Body)
	}
	if rec := login(r, "ada@a.example", "correct-horse", "forged"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad token: %d %s", rec.Code, rec.Body)
	}
	if rec := login(r, "ada@a.example", "correct-horse", turnstileGood); rec.Code != http.StatusOK {
		t.Fatalf("good token: %d %s", rec.Code, rec.Body)
	}
	// Cloudflare down: in, and logged.
	ft.down.Store(true)
	if rec := login(r, "ada@a.example", "correct-horse", "anything"); rec.Code != http.StatusOK {
		t.Fatalf("Cloudflare unreachable: %d %s", rec.Code, rec.Body)
	}
	ft.down.Store(false)

	// Off again.
	if rec := save(`{"captcha_site_key":""}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"captcha_on":false`) {
		t.Fatalf("turning it off: %d %s", rec.Code, rec.Body)
	}
	before := ft.calls.Load()
	if rec := login(r, "ada@a.example", "correct-horse", ""); rec.Code != http.StatusOK || ft.calls.Load() != before {
		t.Fatalf("captcha off again: %d, calls %d → %d", rec.Code, before, ft.calls.Load())
	}
}
