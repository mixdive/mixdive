package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// Tenants for the isolation tests: each a project with one app, its own
// traffic and an owner. A server set up today holds one organization, so
// the sibling (c) is a second project of a's organization, opened by a's
// owner; b is a project of another organization, which a database can
// still hold, and which keeps the membership checks under test.
type tenant struct {
	org, project, app, key, secret string
	owner                          *http.Cookie
}

// feedTenant sends the same rich traffic into a tenant's project — events
// with users, roles, measures and record references, a profile, records
// that link to each other, a page view with device and session — every
// free-text value carrying the tenant's secret, so any leak of it into
// another tenant's response is findable by a plain substring search.
func feedTenant(t *testing.T, r http.Handler, tn tenant) {
	t.Helper()
	ua := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"
	sec := tn.secret
	ingestAs(t, r, "/ingest/track", tn.key, ua, "1.0.0", fmt.Sprintf(`{
		"device_id":"dev-1","session_id":"ses-1",
		"context":{"language":"en","referrer":"https://ref.example/%[1]s","utm_source":"%[1]s"},
		"items":[
			{"event":"page_view","id":"pv-1","properties":{"url":"/%[1]s","title":"%[1]s"}},
			{"event":"purchase","id":"occ-1","user_id":"u1","users":[{"id":"u2","role":"owner"}],
			 "count":2,"sum":9.5,"properties":{"note":"%[1]s","order_id":"o1"},"models":[{"model":"order","id":"o1"}]},
			{"model":"user","id":"u1","data":{"name":"Name %[1]s","plan":"%[1]s"}},
			{"model":"order","id":"o1","data":{"title":"%[1]s","total":9},"models":[{"model":"coupon","id":"c1"}]}
		]}`, sec))
	ingestAs(t, r, "/ingest/user", tn.key, ua, "", fmt.Sprintf(`{"user_id":"u2","name":"Other %s","email":"u2@%s.example"}`, sec, strings.ToLower(sec)))
}

// isolationFixture builds two tenants and feeds both through the real
// ingest and worker.
func isolationFixture(t *testing.T) (*gin.Engine, *store.Store, tenant, tenant, tenant) {
	t.Helper()
	r, s := testRouter(t)
	configure(t, s)
	addProject(t, s, testOrg, "project-c", "app-c", "mx_c_test")
	addProject(t, s, "org-b", "project-b", "app-b", "mx_b_test")
	a := tenant{org: testOrg, project: testProject, app: "app-1", key: "mx_server_test", secret: "SECRETALPHA"}
	b := tenant{org: "org-b", project: "project-b", app: "app-b", key: "mx_b_test", secret: "SECRETBRAVO"}
	c := tenant{org: testOrg, project: "project-c", app: "app-c", key: "mx_c_test", secret: "SECRETCHARLIE"}
	a.owner = signInTo(t, s, "alice@a.example", map[string]models.Role{a.org: models.RoleOwner})
	b.owner = signInTo(t, s, "bob@b.example", map[string]models.Role{b.org: models.RoleOwner})
	c.owner = a.owner
	feedTenant(t, r, a)
	feedTenant(t, r, b)
	feedTenant(t, r, c)
	drain(t, s)
	return r, s, a, b, c
}

// fillPath replaces a route's parameters with values that exist in the
// tenant's project. A parameter the test does not know fails the test: a
// new route must say here what to call it with, so it is covered too.
func fillPath(t *testing.T, path string, tn tenant) string {
	t.Helper()
	var out []string
	for _, seg := range strings.Split(path, "/") {
		if !strings.HasPrefix(seg, ":") {
			out = append(out, seg)
			continue
		}
		var v string
		switch {
		case seg == ":orgId":
			v = tn.org
		case seg == ":key" && strings.HasPrefix(path, "/api/models/"):
			v = "order"
		case seg == ":key":
			v = "purchase"
		case seg == ":id" && strings.HasPrefix(path, "/api/users/"):
			v = "u1"
		case seg == ":id" && strings.HasPrefix(path, "/api/models/"):
			v = "o1"
		case seg == ":id" && strings.HasPrefix(path, "/api/settings/apps/"):
			v = tn.app
		default:
			t.Errorf("route %s: the isolation test does not know what to fill %s with — add it to fillPath", path, seg)
			v = "x"
		}
		out = append(out, v)
	}
	return strings.Join(out, "/")
}

// TestNoProjectSeesAnother walks every GET route the router registers,
// as each tenant's owner: inside their own project every answer must carry
// none of another project's data — a sibling project of the same
// organization included — and naming another organization's project must
// answer 404, the same answer as a project that does not exist.
func TestNoProjectSeesAnother(t *testing.T) {
	r, _, a, b, c := isolationFixture(t)
	routes := r.Routes()
	public := map[string]bool{"/api/health": true, "/api/setup/status": true, "/api/tls/allow": true}
	checked := 0
	for _, rt := range routes {
		if rt.Method != http.MethodGet || !strings.HasPrefix(rt.Path, "/api/") || public[rt.Path] {
			continue
		}
		if rt.Path == "/api/server" {
			// The server's own settings name no project: totals and
			// settings, never a project's data.
			rec := call(r, http.MethodGet, rt.Path, a.owner, "")
			for _, leak := range []string{a.secret, b.secret, c.secret} {
				if strings.Contains(rec.Body.String(), leak) {
					t.Errorf("GET %s answers %q", rt.Path, leak)
				}
			}
			continue
		}
		for _, pair := range [][3]tenant{{a, b, c}, {b, a, c}, {c, b, a}} {
			me, other, sibling := pair[0], pair[1], pair[2]
			path := fillPath(t, rt.Path, me)
			rec := callIn(r, me.project, http.MethodGet, path, me.owner, "")
			if rec.Code != http.StatusOK {
				t.Errorf("GET %s as %s in their own project: %d %s", path, me.org, rec.Code, rec.Body)
				continue
			}
			body := rec.Body.String()
			leaks := []string{other.secret, other.project, other.org, other.app, strings.ToLower(other.secret),
				sibling.secret, sibling.app, strings.ToLower(sibling.secret)}
			// The account's own projects are listed by /api/auth/me — the
			// switcher's rows — so a sibling's id is expected there alone.
			if rt.Path != "/api/auth/me" || sibling.org != me.org {
				leaks = append(leaks, sibling.project)
			}
			for _, leak := range leaks {
				if strings.Contains(body, leak) {
					t.Errorf("GET %s as %s: the answer contains %q of the other tenant", path, me.org, leak)
				}
			}
			// Naming the other tenant's project, or its organization.
			otherPath := fillPath(t, rt.Path, tenant{org: other.org, app: other.app})
			rec = callIn(r, other.project, http.MethodGet, otherPath, me.owner, "")
			if rec.Code != http.StatusNotFound && !(rt.Path == "/api/auth/me" && rec.Code == http.StatusOK) {
				t.Errorf("GET %s as %s naming %s: %d, want 404", otherPath, me.org, other.project, rec.Code)
			}
			if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), other.secret) {
				t.Errorf("GET %s as %s naming %s leaked its data", otherPath, me.org, other.project)
			}
			checked++
		}
	}
	if checked < 20 {
		t.Fatalf("only %d route checks ran — the route walk is broken", checked)
	}
	// The own project's data really is there, so the absence checks above
	// are not vacuous.
	if rec := call(r, http.MethodGet, "/api/events/purchase/log", a.owner, ""); !strings.Contains(rec.Body.String(), a.secret) {
		t.Errorf("project a's own data is missing from its log: %s", rec.Body)
	}
}

// TestNoProjectChangesAnother: every write a member can make inside their
// own project, aimed at the other tenant's things by id, finds nothing to
// change — and the other tenant's data is intact afterwards.
func TestNoProjectChangesAnother(t *testing.T) {
	r, s, a, b, c := isolationFixture(t)
	ctx := context.Background()
	// Inside a's project, the apps of b and of a's own sibling project c
	// name nothing.
	for _, app := range []string{b.app, c.app} {
		for _, w := range []struct{ method, path, body string }{
			{http.MethodPatch, "/api/settings/apps/" + app, `{"name":"taken"}`},
			{http.MethodPost, "/api/settings/apps/" + app + "/rotate", ""},
			{http.MethodGet, "/api/settings/apps/" + app + "/key", ""},
		} {
			if rec := callIn(r, a.project, w.method, w.path, a.owner, w.body); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s as a: %d %s, want 404", w.method, w.path, rec.Code, rec.Body)
			}
		}
	}
	// Naming b's project at all is refused before anything runs.
	for _, w := range []struct{ method, path, body string }{
		{http.MethodPatch, "/api/events/purchase", `{"display_name":"taken"}`},
		{http.MethodDelete, "/api/users/u1", ""},
		{http.MethodPut, "/api/settings/general", `{"project_name":"taken"}`},
		{http.MethodPost, "/api/settings/data/delete", `{"confirm":"Project project-b"}`},
		{http.MethodDelete, "/api/project", `{"confirm":"Project project-b"}`},
	} {
		if rec := callIn(r, b.project, w.method, w.path, a.owner, w.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s as a naming b's project: %d %s, want 404", w.method, w.path, rec.Code, rec.Body)
		}
	}
	// b's organization is not a's either.
	for _, w := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/orgs/" + b.org + "/members", ""},
		{http.MethodPost, "/api/orgs/" + b.org + "/members", `{"email":"alice@a.example","role":"owner"}`},
		{http.MethodPost, "/api/orgs/" + b.org + "/projects", `{"name":"mine now"}`},
		{http.MethodPatch, "/api/orgs/" + b.org, `{"name":"mine now"}`},
	} {
		if rec := callIn(r, "", w.method, w.path, a.owner, w.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s as a: %d %s, want 404", w.method, w.path, rec.Code, rec.Body)
		}
	}
	// a deletes its own u1 — the same user id b and c have — and theirs
	// stay.
	if rec := callIn(r, a.project, http.MethodDelete, "/api/users/u1", a.owner, `{"confirm":"u1"}`); rec.Code >= 300 {
		t.Fatalf("a deleting its own u1: %d %s", rec.Code, rec.Body)
	}
	for _, tn := range []tenant{b, c} {
		if n, _ := s.Data(store.Scope{ProjectId: tn.project}).C(store.ColUsers).CountDocuments(ctx, bson.M{"user_id": "u1", "deleting": bson.M{"$ne": true}}); n != 1 {
			t.Errorf("%s's u1 was touched by a's deletion", tn.project)
		}
	}
	bScope := store.Scope{ProjectId: b.project}
	var app models.App
	if err := s.Data(bScope).C(store.ColApps).FindOne(ctx, bson.M{"_id": b.app}).Decode(&app); err != nil || app.Name != "Backend" || app.APIKey != b.key {
		t.Errorf("b's app changed: %+v %v", app, err)
	}
	if rec := callIn(r, b.project, http.MethodGet, "/api/project", b.owner, ""); !strings.Contains(rec.Body.String(), "Project project-b") {
		t.Errorf("b's project changed: %s", rec.Body)
	}
}
