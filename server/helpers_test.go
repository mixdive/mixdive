// Shared helpers for the router tests: a real router over a throwaway
// database, a request helper, a configured installation with one backend
// app, and the real worker draining what is left in the queue.
//
// Mongo-backed like the worker suite: MIXDIVE_TEST_MONGODB_URI (default
// localhost:27017 — deliberately not MONGODB_URI), throwaway database,
// skipped when nothing answers.
package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/modules/entities"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/feedback"
	"github.com/mixdive/mixdive/modules/users"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/worker"
)

func testRegistry(s *store.Store) *module.Registry {
	return module.NewRegistry(events.Mod(s), webstats.Mod(s), users.Mod(s), entities.Mod(s), feedback.Mod(s))
}

func testRouter(t *testing.T) (*gin.Engine, *store.Store) {
	t.Helper()
	return testRouterWith(t, func(*store.Store) Options { return Options{} })
}

// testRouterWith builds a router over a throwaway database with the
// options opts returns for its store.
func testRouterWith(t *testing.T, opts func(*store.Store) Options) (*gin.Engine, *store.Store) {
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
	reg := testRegistry(s)
	if err := reg.EnsureIndexes(ctx, s.Database()); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	return New(s, queue.New(s), reg, opts(s)), s
}

// The organization and project configure creates, and their scope.
const (
	testOrg     = "org-test"
	testProject = "project-test"
)

var tsc = store.Scope{ProjectId: testProject}

// configure writes what the setup form would: the server's configuration,
// the organization with one project, and one active backend app in it
// whose key the ingest helpers use.
func configure(t *testing.T, s *store.Store) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Platform(store.ColConfig).InsertOne(ctx, models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema, ServerUrl: "https://a.example", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	addProject(t, s, testOrg, testProject, "app-1", "mx_server_test")
}

// addProject creates an organization (once) and a project in it with one
// backend app.
func addProject(t *testing.T, s *store.Store, orgId, projectId, appId, key string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	_, _ = s.Platform(store.ColOrganizations).InsertOne(ctx, models.Organization{Id: orgId, Name: "Org " + orgId, CreatedAt: now})
	if _, err := s.Platform(store.ColProjects).InsertOne(ctx, models.Project{
		Id: projectId, OrgId: orgId, Name: "Project " + projectId, RetentionDays: 90, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Data(store.Scope{ProjectId: projectId}).C(store.ColApps).InsertOne(ctx, models.App{
		Id: appId, Name: "Backend", Platform: models.PlatformBackend,
		APIKey: key, Active: true, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

// drain runs the real worker over everything in the queue, as the minute
// tick would, and fails the test if any item failed.
func drain(t *testing.T, s *store.Store) {
	t.Helper()
	_, failed, err := worker.New(s, queue.New(s), testRegistry(s)).Drain(context.Background(), time.Now().Add(time.Minute), 1)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	if failed != 0 {
		t.Fatalf("drain: %d queue items failed", failed)
	}
}

// signIn stores an account with role in the test organization and a live
// session, and returns its session cookie.
func signIn(t *testing.T, s *store.Store, role models.Role) *http.Cookie {
	t.Helper()
	return signInTo(t, s, string(role)+"@a.example", map[string]models.Role{testOrg: role})
}

// signInTo stores an account that is a member of the given organizations
// with the given roles, and a live session, and returns its cookie.
func signInTo(t *testing.T, s *store.Store, email string, orgs map[string]models.Role) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	acct := models.Account{Id: models.NewId(), Name: "A", Email: email, Active: true, CreatedAt: now}
	if _, err := s.Platform(store.ColAccounts).InsertOne(ctx, acct); err != nil {
		t.Fatal(err)
	}
	for org, role := range orgs {
		if _, err := s.Platform(store.ColMemberships).InsertOne(ctx, models.Membership{
			Id: models.NewId(), AccountId: acct.Id, OrgId: org, Role: role, CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	token := handlers.NewToken(32)
	if _, err := s.Platform(store.ColSessions).InsertOne(ctx, models.Session{
		Id: token, AccountId: acct.Id, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: handlers.SessionCookie, Value: token}
}

// call sends a request inside the test project, the way the console does.
func call(r http.Handler, method, path string, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	return callIn(r, testProject, method, path, cookie, body)
}

// callIn sends a request naming project (empty names none).
func callIn(r http.Handler, project, method, path string, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if project != "" {
		req.Header.Set(handlers.ProjectHeader, project)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}
