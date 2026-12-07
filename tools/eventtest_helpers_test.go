// Fixture for the event tools' tests: a configured installation with two
// projects, each fed the same back-dated traffic through the real worker,
// and helpers that run a tool and read its data back.
//
// Mongo-backed like the worker suite: MIXDIVE_TEST_MONGODB_URI (default
// localhost:27017, deliberately not MONGODB_URI), a throwaway database per
// test, skipped when nothing answers.
package tools_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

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

// eventFixture is an installation with two projects holding identical
// traffic: every number a tool reports in one project must be exactly the
// single-project number, or the other project leaked in.
type eventFixture struct {
	s     *store.Store
	reg   *module.Registry
	q     *queue.Queue
	now   time.Time
	today time.Time
	sc    store.Scope // the installation's first project
	sc2   store.Scope // a second project with the same traffic
	all   []tools.Tool
}

// eventApps are one project's three apps, by platform.
type eventApps struct {
	web, ios, backend *models.App
}

func newEventFixture(t *testing.T) *eventFixture {
	t.Helper()
	s := testStore(t, "mixdive_test_events")
	ctx := context.Background()
	reg := module.NewRegistry(events.Mod(s), webstats.Mod(s), users.Mod(s), entities.Mod(s))
	now := time.Now().UTC()
	setupPlatform(t, s, reg, 90, models.Project{Id: "p-first", Name: "Acme"}, models.Project{Id: "p-second", Name: "Second"})

	f := &eventFixture{
		s: s, reg: reg, q: queue.New(s), now: now,
		today: now.Truncate(24 * time.Hour),
		sc:    store.Scope{ProjectId: "p-first"},
		sc2:   store.Scope{ProjectId: "p-second"},
		all:   append(tools.Core(), reg.Tools()...),
	}
	for _, sc := range []store.Scope{f.sc, f.sc2} {
		if err := s.SeedBuiltinEvents(ctx, sc, reg.SeedEvents(nil)); err != nil {
			t.Fatal(err)
		}
		f.feed(t, f.apps(t, sc))
	}
	f.drain(t)
	// An admin hid a junk key in both projects.
	if _, err := s.Database().Collection(store.ColEvents).UpdateMany(ctx,
		bson.M{"key": "test_evt"}, bson.M{"$set": bson.M{"hidden": true}}); err != nil {
		t.Fatal(err)
	}
	return f
}

// apps creates a project's web, iOS and backend apps.
func (f *eventFixture) apps(t *testing.T, sc store.Scope) eventApps {
	t.Helper()
	mk := func(name string, p models.Platform) *models.App {
		a := &models.App{
			Id: models.NewId(), ProjectId: sc.ProjectId, Name: name, Platform: p,
			APIKey: "mx_" + models.NewId(), Active: true, CreatedAt: f.now,
		}
		if _, err := f.s.Database().Collection(store.ColApps).InsertOne(context.Background(), a); err != nil {
			t.Fatal(err)
		}
		return a
	}
	return eventApps{
		web:     mk("Storefront", models.PlatformWeb),
		ios:     mk("iPhone app", models.PlatformIOS),
		backend: mk("Order service", models.PlatformBackend),
	}
}

// at is a moment daysAgo UTC days before today.
func (f *eventFixture) at(daysAgo, hour, minute int) time.Time {
	return f.today.AddDate(0, 0, -daysAgo).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

// day is the YYYY-MM-DD key of the day daysAgo days before today.
func (f *eventFixture) day(daysAgo int) string {
	return f.today.AddDate(0, 0, -daysAgo).Format(tools.DayLayout)
}

// send enqueues one /ingest/event body from app, as the ingest handler
// would; version is the X-App-Version header ("" for none).
func (f *eventFixture) send(t *testing.T, app *models.App, version string, body map[string]any) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.Enqueue(context.Background(), "event", app, queue.Meta{AppVersion: version}, b); err != nil {
		t.Fatal(err)
	}
}

func (f *eventFixture) ev(key, user string, ts time.Time, extra map[string]any) map[string]any {
	b := map[string]any{"event_key": key, "timestamp": ts.Format(time.RFC3339)}
	if user != "" {
		b["user_id"] = user
	}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

// feed sends one project's traffic. The numbers the tests assert are
// derived from this list, so read it beside them.
func (f *eventFixture) feed(t *testing.T, a eventApps) {
	t.Helper()
	// sign_up: 5 (web 2, iOS 2 with versions 2.0 and 2.1, backend 1).
	f.send(t, a.web, "", f.ev("sign_up", "u1", f.at(10, 10, 0), nil))
	f.send(t, a.web, "", f.ev("sign_up", "u2", f.at(10, 11, 0), nil))
	f.send(t, a.ios, "2.0", f.ev("sign_up", "u3", f.at(9, 10, 0), nil))
	f.send(t, a.ios, "2.1", f.ev("sign_up", "u4", f.at(3, 10, 0), nil))
	f.send(t, a.backend, "", f.ev("sign_up", "u5", f.at(3, 10, 0), nil))

	// purchase: count 2+1+1+1 = 5, sum 105, duration 10; plan pro ×3,
	// basic ×1, not set ×1 (the anonymous one).
	f.send(t, a.web, "", f.ev("purchase", "u1", f.at(9, 10, 0),
		map[string]any{"count": 2, "sum": 50, "duration": 10, "properties": map[string]any{"plan": "pro"}}))
	f.send(t, a.ios, "2.0", f.ev("purchase", "u2", f.at(9, 12, 0),
		map[string]any{"sum": 30, "properties": map[string]any{"plan": "basic"}}))
	f.send(t, a.web, "", f.ev("purchase", "u1", f.at(2, 10, 0),
		map[string]any{"sum": 20, "properties": map[string]any{"plan": "pro"}}))
	f.send(t, a.backend, "", f.ev("purchase", "", f.at(2, 11, 0), map[string]any{"sum": 5}))

	// login: 6; method google ×3, email ×2, not set ×1.
	method := func(m string) map[string]any { return map[string]any{"properties": map[string]any{"method": m}} }
	f.send(t, a.web, "", f.ev("login", "u1", f.at(5, 9, 0), method("google")))
	f.send(t, a.web, "", f.ev("login", "u2", f.at(5, 9, 30), method("google")))
	f.send(t, a.ios, "", f.ev("login", "u3", f.at(4, 9, 0), method("google")))
	f.send(t, a.ios, "", f.ev("login", "u4", f.at(4, 9, 30), method("email")))
	f.send(t, a.backend, "", f.ev("login", "u5", f.at(1, 9, 0), method("email")))
	f.send(t, a.web, "", f.ev("login", "u1", f.at(1, 9, 30), nil))

	// search: 12 terms t01..t12 carrying counts 12..1 = 78 events.
	for i := 1; i <= 12; i++ {
		f.send(t, a.backend, "", f.ev("search", "u1", f.at(6, 8, i),
			map[string]any{"count": 13 - i, "properties": map[string]any{"term": fmt.Sprintf("t%02d", i)}}))
	}

	// The funnel view_item → add_to_cart → checkout, 72 h window:
	// u1 completes it; u2 checks out four days later (outside the window);
	// u3 added to cart before viewing (out of order); u4 stops at the
	// cart; u5 never viewed. Last 30 days: 4 → 3 → 1.
	f.send(t, a.web, "", f.ev("view_item", "u1", f.at(8, 10, 0), nil))
	f.send(t, a.web, "", f.ev("add_to_cart", "u1", f.at(8, 11, 0), nil))
	f.send(t, a.web, "", f.ev("checkout", "u1", f.at(8, 12, 0), nil))
	f.send(t, a.web, "", f.ev("view_item", "u2", f.at(8, 10, 0), nil))
	f.send(t, a.web, "", f.ev("add_to_cart", "u2", f.at(8, 11, 0), nil))
	f.send(t, a.web, "", f.ev("checkout", "u2", f.at(4, 10, 0), nil))
	f.send(t, a.web, "", f.ev("add_to_cart", "u3", f.at(8, 9, 0), nil))
	f.send(t, a.web, "", f.ev("view_item", "u3", f.at(8, 10, 0), nil))
	f.send(t, a.web, "", f.ev("checkout", "u3", f.at(8, 11, 0), nil))
	f.send(t, a.web, "", f.ev("view_item", "u4", f.at(5, 10, 0), nil))
	f.send(t, a.web, "", f.ev("add_to_cart", "u4", f.at(5, 10, 30), nil))
	f.send(t, a.web, "", f.ev("add_to_cart", "u5", f.at(7, 10, 0), nil))
	f.send(t, a.web, "", f.ev("checkout", "u5", f.at(7, 11, 0), nil))

	// A junk key the fixture hides afterwards.
	f.send(t, a.backend, "", f.ev("test_evt", "", f.at(1, 12, 0), nil))
}

// drain runs the real worker over the queue; any failed item fails the
// test.
func (f *eventFixture) drain(t *testing.T) {
	t.Helper()
	drainQueue(t, f.s, f.q, f.reg)
}

func (f *eventFixture) env(sc store.Scope) tools.Env {
	return tools.Env{
		Data: f.s.Data(sc), Scope: sc, Project: &models.Project{Id: sc.ProjectId, Name: "Acme"}, Now: f.now, RetentionDays: 90,
		Enabled: func(string) bool { return true },
	}
}

// call runs a tool in env and returns its result, failing on an error.
// Every result must encode within the size cap without being cut.
func (f *eventFixture) call(t *testing.T, env tools.Env, name, input string) *tools.Result {
	t.Helper()
	res, err := f.try(env, name, input)
	if err != nil {
		t.Fatalf("%s %s: %v", name, input, err)
	}
	enc := tools.Encode(res)
	if len(enc) > tools.MaxResultBytes || strings.Contains(enc, "[truncated") {
		t.Fatalf("%s %s: result is %d bytes, over the cap", name, input, len(enc))
	}
	return res
}

func (f *eventFixture) try(env tools.Env, name, input string) (*tools.Result, error) {
	tool, ok := tools.Find(f.all, name)
	if !ok {
		return nil, fmt.Errorf("no tool %q", name)
	}
	return tool.Run(context.Background(), env, json.RawMessage(input))
}

// eventData decodes a result's data as the model reads it.
func eventData(t *testing.T, res *tools.Result, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(tools.Encode(res)), v); err != nil {
		t.Fatalf("decode %s: %v", tools.Encode(res), err)
	}
}

// eventQuerySeries reads query_events' series by name.
type eventQuerySeries struct {
	Name          string    `json:"name"`
	Values        []float64 `json:"values"`
	Total         float64   `json:"total"`
	PreviousTotal *float64  `json:"previous_total"`
	ChangePct     *float64  `json:"change_pct"`
}

type eventQueryData struct {
	Granularity     string             `json:"granularity"`
	Periods         []string           `json:"periods"`
	Series          []eventQuerySeries `json:"series"`
	BreakdownValues int                `json:"breakdown_values"`
	EventTotals     map[string]float64 `json:"event_totals"`
	Total           float64            `json:"total"`
	Previous        *struct {
		Total float64 `json:"total"`
	} `json:"previous"`
	ChangePct *float64 `json:"change_pct"`
	Notes     []string `json:"notes"`
}

func (d eventQueryData) byName() map[string]eventQuerySeries {
	out := map[string]eventQuerySeries{}
	for _, s := range d.Series {
		out[s.Name] = s
	}
	return out
}

func (d eventQueryData) totals() map[string]float64 {
	out := map[string]float64{}
	for _, s := range d.Series {
		out[s.Name] = s.Total
	}
	return out
}

// valueAt is a series' value in the period starting on day.
func (d eventQueryData) valueAt(t *testing.T, series, day string) float64 {
	t.Helper()
	s, ok := d.byName()[series]
	if !ok {
		t.Fatalf("no series %q in %+v", series, d.Series)
	}
	for i, p := range d.Periods {
		if p == day {
			return s.Values[i]
		}
	}
	t.Fatalf("no period %s in %v", day, d.Periods)
	return 0
}
