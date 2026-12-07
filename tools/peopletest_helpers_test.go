// Fixtures for the people, records and web tools' tests: a throwaway
// database, a configured installation with a second project beside it,
// one identical batch of profiles, records, events and page views sent
// into each through the real queue and worker, and a runner that checks
// every result's encoded size.
//
// Mongo-backed like the router and worker suites: MIXDIVE_TEST_MONGODB_URI
// (default localhost:27017, never MONGODB_URI), skipped when nothing
// answers.
package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/modules/entities"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/users"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// The browsers the page views arrive from.
const (
	peopleChromeMac   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	peopleFirefoxWin  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:127.0) Gecko/20100101 Firefox/127.0"
	peopleRetention   = 90
	peopleFirstApps   = "p1"
	peopleSecondApps  = "p2"
	peopleProjectName = "Acme"
)

// The contact details the fixtures carry and no result may contain.
var peoplePrivate = []string{
	"ada@example.com", "+90 532", "billing@acme.example", "+44 20", "author@example.com",
	"grace@example.com", "contact_email", "backup_phone", "author_email",
}

// peopleFixture is a fed installation with two projects.
type peopleFixture struct {
	s     *store.Store
	q     *queue.Queue
	reg   *module.Registry
	all   []tools.Tool
	now   time.Time
	first store.Scope
	other store.Scope
	// apps are the first project's apps, for tests that send more.
	apps peopleApps
}

func peopleRegistry(s *store.Store) *module.Registry {
	return module.NewRegistry(events.Mod(s), webstats.Mod(s), users.Mod(s), entities.Mod(s))
}

// newPeopleFixture connects to a throwaway database, configures the
// installation and a second project, feeds both the same data and drains
// the queue.
func newPeopleFixture(t *testing.T) *peopleFixture {
	t.Helper()
	s := testStore(t, "mixdive_test_people")
	reg := peopleRegistry(s)
	f := &peopleFixture{s: s, q: queue.New(s), reg: reg, all: reg.Tools(), now: time.Now().UTC()}
	setupPlatform(t, s, reg, peopleRetention,
		models.Project{Id: "p-first", Name: peopleProjectName}, models.Project{Id: "p-other", Name: "Other"})
	f.first = store.Scope{ProjectId: "p-first"}
	f.other = store.Scope{ProjectId: "p-other"}

	f.apps = f.newApps(t, f.first.ProjectId, peopleFirstApps)
	f.feed(t, f.apps)
	f.feed(t, f.newApps(t, f.other.ProjectId, peopleSecondApps))
	f.drain(t)
	return f
}

// peopleApps is one project's web and backend app.
type peopleApps struct{ web, backend *models.App }

func (f *peopleFixture) newApps(t *testing.T, projectId, prefix string) peopleApps {
	t.Helper()
	a := peopleApps{
		web: &models.App{Id: prefix + "-web", ProjectId: projectId, Name: "Website", Platform: models.PlatformWeb,
			APIKey: "mx_" + prefix + "_web", Active: true, CreatedAt: f.now},
		backend: &models.App{Id: prefix + "-backend", ProjectId: projectId, Name: "Backend", Platform: models.PlatformBackend,
			APIKey: "mx_" + prefix + "_backend", Active: true, CreatedAt: f.now},
	}
	for _, app := range []*models.App{a.web, a.backend} {
		if _, err := f.s.Database().Collection(store.ColApps).InsertOne(context.Background(), app); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

// at is noon UTC n days before today.
func (f *peopleFixture) at(daysAgo int) string {
	return f.now.Truncate(24*time.Hour).AddDate(0, 0, -daysAgo).Add(12 * time.Hour).Format(time.RFC3339)
}

// day is the UTC day n days before today.
func (f *peopleFixture) day(daysAgo int) string {
	return f.now.Truncate(24*time.Hour).AddDate(0, 0, -daysAgo).Format(tools.DayLayout)
}

// send enqueues one request body the way the ingest handlers do.
func (f *peopleFixture) send(t *testing.T, app *models.App, kind string, meta queue.Meta, body string) {
	t.Helper()
	if !json.Valid([]byte(body)) {
		t.Fatalf("fixture body is not JSON: %s", body)
	}
	if _, err := f.q.Enqueue(context.Background(), kind, app, meta, []byte(body)); err != nil {
		t.Fatal(err)
	}
}

// feed sends one project's data:
//
//   - profiles u1 (Ada, with an email, a phone and contact details in its
//     custom data), u2 (Grace), u3 (username only);
//   - records topic t1, post p1 (authored by u2, linking to t1, with an
//     author email in its data), posts p2 and p3;
//   - likes on p1: u1 three times (days 1, 2, 3) and u3 once (day 1), each
//     with u2 as the owner; a comment by u1 on p1 and p2 (day 1) carrying
//     an email property; a purchase of count 2 by u3 (day 2);
//   - page views: device d1 in Chrome on day 1 (/pricing twice, /docs),
//     device d2 in Firefox on day 2 (/pricing once).
func (f *peopleFixture) feed(t *testing.T, a peopleApps) {
	t.Helper()
	none := queue.Meta{}
	f.send(t, a.backend, "user", none, `{"user_id":"u1","name":"Ada Lovelace","username":"ada",
		"email":"ada@example.com","phone":"+90 532 000 00 01","organization":"Analytical Engines",
		"custom":{"plan":"pro","seats":5,"contact_email":"billing@acme.example","backup_phone":"+44 20 7946 0000","note":"write to ada@example.com"}}`)
	f.send(t, a.backend, "user", none, `{"user_id":"u2","name":"Grace Hopper","username":"grace",
		"email":"grace@example.com","custom":{"plan":"free"}}`)
	f.send(t, a.backend, "user", none, `{"user_id":"u3","username":"linus","custom":{"plan":"Pro"}}`)

	f.send(t, a.backend, "entity", none, `{"model":"topic","id":"t1","data":{"name":"Compilers"}}`)
	f.send(t, a.backend, "entity", none, `{"model":"post","id":"p1",
		"data":{"title":"Hello world","score":7,"author_email":"author@example.com"},
		"users":[{"id":"u2","role":"author"}],"models":[{"model":"topic","id":"t1"}]}`)
	f.send(t, a.backend, "entity", none, `{"model":"post","id":"p2","data":{"title":"Second post","score":10}}`)
	f.send(t, a.backend, "entity", none, `{"model":"post","id":"p3","data":{"title":"Draft","score":"n/a"}}`)

	like := func(id, user string, daysAgo int) {
		f.send(t, a.backend, "event", none, fmt.Sprintf(`{"event":"post_liked","id":%q,"user_id":%q,
			"users":[{"id":"u2","role":"owner"}],"models":[{"model":"post","id":"p1"}],"timestamp":%q}`,
			id, user, f.at(daysAgo)))
	}
	like("like-1", "u1", 1)
	like("like-2", "u1", 2)
	like("like-3", "u1", 3)
	like("like-4", "u3", 1)
	f.send(t, a.backend, "event", none, fmt.Sprintf(`{"event":"comment","id":"c-1","user_id":"u1",
		"properties":{"text":"Nice","email":"ada@example.com"},
		"models":[{"model":"post","id":"p1"},{"model":"post","id":"p2"}],"timestamp":%q}`, f.at(1)))
	f.send(t, a.backend, "event", none, fmt.Sprintf(`{"event":"purchase","id":"buy-1","user_id":"u3","count":2,"timestamp":%q}`, f.at(2)))

	view := func(id, url, title string, daysAgo int) string {
		return fmt.Sprintf(`{"event":"page_view","id":%q,"properties":{"url":%q,"title":%q},"timestamp":%q}`,
			id, url, title, f.at(daysAgo))
	}
	f.send(t, a.web, "track", queue.Meta{UserAgent: peopleChromeMac, DeviceId: "d1", SessionId: "s1"},
		`{"device_id":"d1","session_id":"s1","items":[`+
			view("pv-1", "/pricing", "Pricing", 1)+","+view("pv-2", "/pricing", "Pricing", 1)+","+
			view("pv-3", "/docs", "Docs", 1)+`]}`)
	f.send(t, a.web, "track", queue.Meta{UserAgent: peopleFirefoxWin, DeviceId: "d2", SessionId: "s2"},
		`{"device_id":"d2","session_id":"s2","items":[`+view("pv-4", "/pricing", "Old pricing", 2)+`]}`)
}

// drain runs the real worker over everything queued and fails the test
// if any item failed.
func (f *peopleFixture) drain(t *testing.T) {
	t.Helper()
	drainQueue(t, f.s, f.q, f.reg)
}

// env is the tool environment of one project.
func (f *peopleFixture) env(sc store.Scope) tools.Env {
	return tools.Env{
		Data: f.s.Data(sc), Scope: sc, Project: &models.Project{Id: sc.ProjectId, Name: peopleProjectName}, Now: f.now, RetentionDays: peopleRetention,
		Enabled: func(string) bool { return true },
	}
}

// try runs one tool.
func (f *peopleFixture) try(env tools.Env, name, input string) (*tools.Result, error) {
	tool, ok := tools.Find(f.all, name)
	if !ok {
		return nil, fmt.Errorf("tool %s not registered", name)
	}
	return tool.Run(context.Background(), env, json.RawMessage(input))
}

// call runs one tool that must succeed, checks its encoded result is
// whole, under the size cap and free of every fixture's contact details,
// and decodes its data into v.
func (f *peopleFixture) call(t *testing.T, env tools.Env, name, input string, v any) *tools.Result {
	t.Helper()
	res, err := f.try(env, name, input)
	if err != nil {
		t.Fatalf("%s %s: %v", name, input, err)
	}
	enc := tools.Encode(res)
	if len(enc) >= tools.MaxResultBytes || strings.Contains(enc, "[truncated") {
		t.Errorf("%s %s: encoded result is %d bytes, over the cap", name, input, len(enc))
	}
	chart, _ := json.Marshal(res.Chart)
	for _, p := range peoplePrivate {
		if strings.Contains(enc, p) || strings.Contains(string(chart), p) {
			t.Errorf("%s %s: result contains %q: %s", name, input, p, enc)
		}
	}
	if v != nil {
		if err := json.Unmarshal([]byte(enc), v); err != nil {
			t.Fatalf("%s: decode %s: %v", name, enc, err)
		}
	}
	return res
}

// peopleRow finds the row whose field equals value.
func peopleRow(t *testing.T, rows []map[string]any, field, value string) map[string]any {
	t.Helper()
	for _, r := range rows {
		if r[field] == value {
			return r
		}
	}
	t.Fatalf("no row with %s = %q in %v", field, value, rows)
	return nil
}

// peopleNum reads a JSON number field as an int.
func peopleNum(t *testing.T, row map[string]any, field string) int {
	t.Helper()
	v, ok := row[field].(float64)
	if !ok {
		t.Fatalf("%s is not a number in %v", field, row)
	}
	return int(v)
}
