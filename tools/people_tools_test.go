package tools_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/tools"
)

// peopleToolNames are the tools of the users, entities and web modules.
var peopleToolNames = map[string][2]string{
	"top_users": {"users", "people"}, "find_users": {"users", "people"},
	"get_user": {"users", "people"}, "active_users": {"users", "people"},
	"list_models": {"entities", "records"}, "find_records": {"entities", "records"},
	"get_record":  {"entities", "records"},
	"web_traffic": {"web", "web"}, "web_breakdown": {"web", "web"},
}

// TestPeopleToolSchemas: every tool is registered by its module, names
// its module and group, has an object schema refusing unknown fields, and
// refuses them when run.
func TestPeopleToolSchemas(t *testing.T) {
	f := newPeopleFixture(t)
	for name, owner := range peopleToolNames {
		tool, ok := tools.Find(f.all, name)
		if !ok {
			t.Fatalf("tool %s not registered", name)
		}
		if tool.Module != owner[0] || tool.Group != owner[1] {
			t.Errorf("%s: module %q group %q, want %q %q", name, tool.Module, tool.Group, owner[0], owner[1])
		}
		var schema struct {
			Type                 string         `json:"type"`
			Properties           map[string]any `json:"properties"`
			AdditionalProperties *bool          `json:"additionalProperties"`
		}
		if err := json.Unmarshal(tool.Schema, &schema); err != nil {
			t.Fatalf("%s schema: %v", name, err)
		}
		if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
			t.Errorf("%s schema must be an object with additionalProperties false", name)
		}
		if len(tool.Description) < 200 {
			t.Errorf("%s: the description is too thin for a model to choose by", name)
		}
		if _, err := f.try(f.env(f.first), name, `{"bogus":1}`); err == nil {
			t.Errorf("%s accepted an unknown field", name)
		}
	}
	// A disabled module's tools are not offered.
	offered := tools.Offered(f.all, func(m string) bool { return m != "users" })
	for _, tool := range offered {
		if tool.Module == "users" {
			t.Errorf("%s offered while user analytics is off", tool.Name)
		}
	}
}

type peopleTop struct {
	Role   string           `json:"role"`
	Users  int              `json:"users"`
	Events int              `json:"events"`
	Top    []map[string]any `json:"top"`
	Note   string           `json:"note"`
}

// TestTopUsers: ranking is count-weighted, roles keep likes given and
// likes received apart, and an unknown event fails usefully.
func TestTopUsers(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var given peopleTop
	f.call(t, env, "top_users", `{"days":7,"event":"post_liked","role":"actor"}`, &given)
	if given.Users != 2 || given.Events != 4 || len(given.Top) != 2 {
		t.Fatalf("likes given = %+v", given)
	}
	if given.Top[0]["id"] != "u1" || peopleNum(t, given.Top[0], "events") != 3 || given.Top[0]["name"] != "Ada Lovelace" {
		t.Errorf("first liker = %v", given.Top[0])
	}
	if given.Top[1]["id"] != "u3" || peopleNum(t, given.Top[1], "events") != 1 || given.Top[1]["username"] != "linus" {
		t.Errorf("second liker = %v", given.Top[1])
	}

	var received peopleTop
	res := f.call(t, env, "top_users", `{"days":7,"event":"post_liked","role":"owner"}`, &received)
	if received.Users != 1 || received.Events != 4 || received.Top[0]["id"] != "u2" || peopleNum(t, received.Top[0], "events") != 4 {
		t.Errorf("likes received = %+v", received)
	}
	if res.Chart == nil || res.Chart.Kind != tools.ChartBar || res.Chart.Link != "/events/post_liked" ||
		len(res.Chart.Labels) != 1 || res.Chart.Labels[0] != "Grace Hopper" {
		t.Errorf("chart = %+v", res.Chart)
	}

	// Any role: every related user counts each event once; the purchase's
	// count of 2 weighs twice. u1 4 (3 likes + the comment), u2 4 (owner
	// of 4 likes), u3 3 (1 like + a purchase of 2).
	var anyRole peopleTop
	f.call(t, env, "top_users", `{"days":7}`, &anyRole)
	if anyRole.Role != "any" || anyRole.Users != 3 || anyRole.Events != 11 {
		t.Fatalf("any role = %+v", anyRole)
	}
	for i, want := range []struct {
		id     string
		events int
	}{{"u1", 4}, {"u2", 4}, {"u3", 3}} {
		if anyRole.Top[i]["id"] != want.id || peopleNum(t, anyRole.Top[i], "events") != want.events {
			t.Errorf("row %d = %v, want %s %d", i, anyRole.Top[i], want.id, want.events)
		}
	}

	var bought peopleTop
	f.call(t, env, "top_users", `{"event":"purchase","limit":1}`, &bought)
	if len(bought.Top) != 1 || bought.Top[0]["id"] != "u3" || peopleNum(t, bought.Top[0], "events") != 2 {
		t.Errorf("purchases = %+v", bought)
	}

	// A range reaching past the raw retention window is clamped and says so.
	var long peopleTop
	f.call(t, env, "top_users", `{"days":400}`, &long)
	if long.Events != 11 || !strings.Contains(long.Note, "kept 90 days") {
		t.Errorf("clamped range = %+v", long)
	}
	if _, err := f.try(env, "top_users", `{"event":"post_like"}`); err == nil || !strings.Contains(err.Error(), "unknown event") {
		t.Errorf("unknown event: %v", err)
	}
	if _, err := f.try(env, "top_users", `{"from":"2020-01-01","to":"2020-01-31"}`); err == nil {
		t.Error("a range before the retention window should fail")
	}
}

type peopleFound struct {
	Matches int              `json:"matches"`
	Users   []map[string]any `json:"users"`
}

// TestFindUsers: search by name, username or id, case-insensitive data
// filters, and contact details neither searched nor returned.
func TestFindUsers(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var byName peopleFound
	f.call(t, env, "find_users", `{"query":"ADA"}`, &byName)
	if byName.Matches != 1 || byName.Users[0]["id"] != "u1" || byName.Users[0]["organization"] != "Analytical Engines" {
		t.Fatalf("query ADA = %+v", byName)
	}
	data, _ := byName.Users[0]["data"].(map[string]any)
	if data["plan"] != "pro" || data["seats"] != float64(5) {
		t.Errorf("custom data = %v", data)
	}
	if _, ok := data["note"]; ok {
		t.Errorf("a custom value holding an email address was returned: %v", data)
	}

	var pro peopleFound
	f.call(t, env, "find_users", `{"data":{"plan":"pro"}}`, &pro)
	if pro.Matches != 2 {
		t.Errorf("plan pro (any case) = %+v", pro)
	}
	var seats peopleFound
	f.call(t, env, "find_users", `{"data":{"seats":5},"active_since":"`+f.day(1)+`"}`, &seats)
	if seats.Matches != 1 || seats.Users[0]["id"] != "u1" {
		t.Errorf("seats 5 = %+v", seats)
	}
	var limited peopleFound
	f.call(t, env, "find_users", `{"limit":1}`, &limited)
	if limited.Matches != 3 || len(limited.Users) != 1 {
		t.Errorf("limit 1 = %+v", limited)
	}

	// An email never matches, not even by its domain, and cannot be asked.
	var domain peopleFound
	f.call(t, env, "find_users", `{"query":"example.com"}`, &domain)
	if domain.Matches != 0 {
		t.Errorf("a search matched on an email address: %+v", domain)
	}
	for _, input := range []string{
		`{"query":"ada@example.com"}`,
		`{"query":"+90 532 000 00 01"}`,
		`{"data":{"contact_email":"billing@acme.example"}}`,
		`{"data":{"email":"ada@example.com"}}`,
		`{"data":{"phone":"x"}}`,
		`{"data":{"note":"write to ada@example.com"}}`,
	} {
		res, err := f.try(env, "find_users", input)
		if err == nil {
			t.Errorf("find_users %s was answered: %s", input, tools.Encode(res))
		}
	}
}

type peopleUser struct {
	User      map[string]any   `json:"user"`
	Usage     []map[string]any `json:"usage"`
	Platforms []map[string]any `json:"platforms"`
	Records   []map[string]any `json:"records"`
	Recent    []map[string]any `json:"recent"`
}

// TestGetUser: profile without contact details, usage by role, related
// records named and touched, recent activity with scrubbed properties.
func TestGetUser(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var ada peopleUser
	res := f.call(t, env, "get_user", `{"id":"u1"}`, &ada)
	if ada.User["name"] != "Ada Lovelace" || ada.User["username"] != "ada" {
		t.Errorf("profile = %v", ada.User)
	}
	for _, k := range []string{"email", "phone", "picture"} {
		if _, ok := ada.User[k]; ok {
			t.Errorf("profile carries %s", k)
		}
	}
	if u := peopleRow(t, ada.Usage, "event", "post_liked"); u["role"] != "actor" || peopleNum(t, u, "events") != 3 {
		t.Errorf("usage = %v", ada.Usage)
	}
	if len(ada.Platforms) != 1 || ada.Platforms[0]["platform"] != "backend" || peopleNum(t, ada.Platforms[0], "events") != 4 {
		t.Errorf("platforms = %v", ada.Platforms)
	}
	if len(ada.Recent) != 4 {
		t.Errorf("recent = %v", ada.Recent)
	}
	comment := peopleRow(t, ada.Recent, "event", "comment")
	if props, _ := comment["properties"].(map[string]any); props["text"] != "Nice" || props["email"] != nil {
		t.Errorf("comment properties = %v", comment["properties"])
	}
	if res.Chart.Link != "/users/u1" {
		t.Errorf("link = %s", res.Chart.Link)
	}

	// Grace received the likes as owner and is named as p1's author.
	var grace peopleUser
	f.call(t, env, "get_user", `{"id":"u2"}`, &grace)
	if len(grace.Usage) != 1 || grace.Usage[0]["role"] != "owner" || peopleNum(t, grace.Usage[0], "events") != 4 {
		t.Errorf("grace usage = %v", grace.Usage)
	}
	if len(grace.Records) != 2 {
		t.Fatalf("grace records = %v", grace.Records)
	}
	owner, author := grace.Records[0], grace.Records[1]
	if owner["id"] != "p1" || owner["role"] != "owner" || peopleNum(t, owner, "events") != 4 || owner["named"] != false ||
		owner["label"] != "Hello world" || owner["model"] != "post" {
		t.Errorf("owner row = %v", owner)
	}
	if author["id"] != "p1" || author["role"] != "author" || peopleNum(t, author, "events") != 0 || author["named"] != true {
		t.Errorf("author row = %v", author)
	}

	if _, err := f.try(env, "get_user", `{"id":"nobody"}`); err == nil || !strings.Contains(err.Error(), "no user") {
		t.Errorf("unknown user: %v", err)
	}
}

type peopleActive struct {
	Users  int `json:"users"`
	Series struct {
		Periods []string  `json:"periods"`
		Users   []float64 `json:"users"`
	} `json:"series"`
	Previous *struct {
		Users     int      `json:"users"`
		ChangePct *float64 `json:"change_pct"`
	} `json:"previous"`
	Note string `json:"note"`
}

// TestActiveUsers: distinct main actors per day and over the range (u2,
// only ever an owner, is not active), per week, per event, and against
// the previous period.
func TestActiveUsers(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var daily peopleActive
	res := f.call(t, env, "active_users", `{"days":7}`, &daily)
	if daily.Users != 2 || len(daily.Series.Periods) != 7 {
		t.Fatalf("daily = %+v", daily)
	}
	want := map[string]float64{f.day(1): 2, f.day(2): 2, f.day(3): 1, f.day(0): 0, f.day(4): 0}
	for i, p := range daily.Series.Periods {
		if w, ok := want[p]; ok && daily.Series.Users[i] != w {
			t.Errorf("%s: %v active users, want %v", p, daily.Series.Users[i], w)
		}
	}
	if res.Chart.Kind != tools.ChartLine || len(res.Chart.Series[0].Values) != 7 {
		t.Errorf("chart = %+v", res.Chart)
	}

	var weekly peopleActive
	f.call(t, env, "active_users", `{"days":7,"granularity":"week"}`, &weekly)
	var sum float64
	for _, v := range weekly.Series.Users {
		sum += v
	}
	if weekly.Users != 2 || sum < 2 || sum > 4 || len(weekly.Series.Periods) < 1 || len(weekly.Series.Periods) > 2 {
		t.Errorf("weekly = %+v", weekly)
	}

	var buyers peopleActive
	f.call(t, env, "active_users", `{"days":7,"event":"purchase"}`, &buyers)
	if buyers.Users != 1 {
		t.Errorf("buyers = %+v", buyers)
	}

	// Today and yesterday (u1, u3) against the two days before (u1, u3).
	var cmp peopleActive
	f.call(t, env, "active_users", `{"days":2,"compare":"previous_period"}`, &cmp)
	if cmp.Users != 2 || cmp.Previous == nil || cmp.Previous.Users != 2 || cmp.Previous.ChangePct == nil || *cmp.Previous.ChangePct != 0 {
		t.Errorf("compare = %+v", cmp)
	}

	var long peopleActive
	f.call(t, env, "active_users", `{"days":300}`, &long)
	if !strings.Contains(long.Note, "kept 90 days") || long.Users != 2 {
		t.Errorf("long range = %+v", long)
	}
}

// TestListModels: custom models by record count, the built-in user model
// first.
func TestListModels(t *testing.T) {
	f := newPeopleFixture(t)
	var out struct {
		Models []map[string]any `json:"models"`
		Total  int              `json:"total"`
	}
	f.call(t, f.env(f.first), "list_models", `{}`, &out)
	if out.Total != 2 || len(out.Models) != 3 {
		t.Fatalf("models = %+v", out)
	}
	if out.Models[0]["key"] != "user" || peopleNum(t, out.Models[0], "records") != 3 {
		t.Errorf("user model = %v", out.Models[0])
	}
	if out.Models[1]["key"] != "post" || peopleNum(t, out.Models[1], "records") != 3 ||
		out.Models[2]["key"] != "topic" || peopleNum(t, out.Models[2], "records") != 1 {
		t.Errorf("models = %v", out.Models)
	}
}

type peopleRecords struct {
	Matches int              `json:"matches"`
	Records []map[string]any `json:"records"`
}

// TestFindRecords: search, numeric sort leaving non-numbers out, data
// filters, and the refusals.
func TestFindRecords(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var byScore peopleRecords
	res := f.call(t, env, "find_records", `{"model":"post","sort":"data.score"}`, &byScore)
	if byScore.Matches != 2 || byScore.Records[0]["id"] != "p2" || byScore.Records[1]["id"] != "p1" {
		t.Fatalf("by score = %+v", byScore)
	}
	if res.Chart.Link != "/models/post" || res.Chart.Kind != tools.ChartTable {
		t.Errorf("chart = %+v", res.Chart)
	}
	p1 := byScore.Records[1]
	if p1["label"] != "Hello world" || peopleNum(t, p1, "occurrences") != 5 {
		t.Errorf("p1 = %v", p1)
	}

	var hello peopleRecords
	f.call(t, env, "find_records", `{"model":"post","query":"HELLO"}`, &hello)
	if hello.Matches != 1 || hello.Records[0]["id"] != "p1" {
		t.Errorf("query hello = %+v", hello)
	}
	var busiest peopleRecords
	f.call(t, env, "find_records", `{"model":"post","sort":"occurrences","limit":1}`, &busiest)
	if busiest.Matches != 3 || len(busiest.Records) != 1 || busiest.Records[0]["id"] != "p1" {
		t.Errorf("by occurrences = %+v", busiest)
	}
	var ten peopleRecords
	f.call(t, env, "find_records", `{"model":"post","data":{"score":10}}`, &ten)
	if ten.Matches != 1 || ten.Records[0]["id"] != "p2" {
		t.Errorf("score 10 = %+v", ten)
	}

	for input, wantErr := range map[string]string{
		`{"model":"user"}`:                                              "find_users",
		`{"model":"posts"}`:                                             "unknown data model",
		`{"model":"post","data":{"author_email":"x"}}`:                  "contact details",
		`{"model":"post","sort":"title"}`:                               "sort must be",
		`{"model":"post","query":"author@example.com"}`:                 "email",
		`{"model":"post","sort":"data.$where"}`:                         "not a data field",
		`{"model":"post","data":{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6}}`: "at most",
	} {
		if _, err := f.try(env, "find_records", input); err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("find_records %s: %v, want an error naming %q", input, err, wantErr)
		}
	}
}

type peopleRecord struct {
	Record         map[string]any   `json:"record"`
	Events         []map[string]any `json:"events"`
	Users          []map[string]any `json:"users"`
	Related        []map[string]any `json:"related"`
	RelatedTotal   int              `json:"related_total"`
	RelatedByModel []map[string]any `json:"related_by_model"`
	Recent         []map[string]any `json:"recent"`
}

// TestGetRecord: data without contact details, events, related users by
// role, record links both ways and shared events.
func TestGetRecord(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var p1 peopleRecord
	res := f.call(t, env, "get_record", `{"model":"post","id":"p1"}`, &p1)
	if p1.Record["label"] != "Hello world" || peopleNum(t, p1.Record, "occurrences") != 5 {
		t.Errorf("record = %v", p1.Record)
	}
	if d, _ := p1.Record["data"].(map[string]any); d["score"] != float64(7) || d["author_email"] != nil {
		t.Errorf("data = %v", p1.Record["data"])
	}
	if e := peopleRow(t, p1.Events, "event", "post_liked"); peopleNum(t, e, "events") != 4 {
		t.Errorf("events = %v", p1.Events)
	}
	if len(p1.Users) != 4 {
		t.Fatalf("users = %v", p1.Users)
	}
	for i, want := range []struct {
		id, role string
		events   int
	}{{"u1", "actor", 4}, {"u2", "owner", 4}, {"u3", "actor", 1}, {"u2", "author", 0}} {
		u := p1.Users[i]
		if u["id"] != want.id || u["role"] != want.role || peopleNum(t, u, "events") != want.events {
			t.Errorf("user %d = %v, want %+v", i, u, want)
		}
	}
	if p1.Users[3]["named"] != true || p1.Users[0]["name"] != "Ada Lovelace" {
		t.Errorf("users = %v", p1.Users)
	}
	if p1.RelatedTotal != 2 || len(p1.Related) != 2 {
		t.Fatalf("related = %v", p1.Related)
	}
	topic, p2 := p1.Related[0], p1.Related[1]
	if topic["model"] != "topic" || topic["id"] != "t1" || topic["label"] != "Compilers" || peopleRelation(topic) != "links_to" {
		t.Errorf("topic row = %v", topic)
	}
	if p2["id"] != "p2" || peopleRelation(p2) != "shared_events" || peopleNum(t, p2, "shared_events") != 1 {
		t.Errorf("p2 row = %v", p2)
	}
	if res.Chart.Link != "/models/post/entities/p1" {
		t.Errorf("link = %s", res.Chart.Link)
	}
	if len(p1.Recent) != 5 {
		t.Errorf("recent = %v", p1.Recent)
	}

	// The other side of the link: the topic is linked from the post.
	var t1 peopleRecord
	f.call(t, env, "get_record", `{"model":"topic","id":"t1"}`, &t1)
	if t1.RelatedTotal != 1 || t1.Related[0]["id"] != "p1" || peopleRelation(t1.Related[0]) != "linked_from" {
		t.Errorf("topic related = %v", t1.Related)
	}
	if len(t1.Users) != 0 || len(t1.Events) != 0 || peopleNum(t, t1.Record, "occurrences") != 0 {
		t.Errorf("topic = %+v", t1)
	}

	if _, err := f.try(env, "get_record", `{"model":"post","id":"p9"}`); err == nil || !strings.Contains(err.Error(), "no post record") {
		t.Errorf("unknown record: %v", err)
	}
	if _, err := f.try(env, "get_record", `{"model":"nope","id":"p1"}`); err == nil || !strings.Contains(err.Error(), "unknown data model") {
		t.Errorf("unknown model: %v", err)
	}
}

func peopleRelation(row map[string]any) string {
	rel, _ := row["relation"].([]any)
	parts := make([]string, 0, len(rel))
	for _, r := range rel {
		parts = append(parts, r.(string))
	}
	return strings.Join(parts, ",")
}

type peopleTraffic struct {
	Granularity string         `json:"granularity"`
	Totals      map[string]int `json:"totals"`
	Series      struct {
		Periods   []string  `json:"periods"`
		Visitors  []float64 `json:"visitors"`
		Sessions  []float64 `json:"sessions"`
		PageViews []float64 `json:"page_views"`
	} `json:"series"`
	Previous *struct {
		Totals    map[string]int `json:"totals"`
		ChangePct map[string]any `json:"change_pct"`
	} `json:"previous"`
}

// TestWebTraffic: visitors, sessions and page views per day and in total.
func TestWebTraffic(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var out peopleTraffic
	res := f.call(t, env, "web_traffic", `{"days":7,"compare":"previous_period"}`, &out)
	want := map[string]int{"visitors": 2, "new_visitors": 2, "returning_visitors": 0, "sessions": 2, "page_views": 4}
	for k, v := range want {
		if out.Totals[k] != v {
			t.Errorf("%s = %d, want %d", k, out.Totals[k], v)
		}
	}
	byDay := map[string]int{}
	for i, p := range out.Series.Periods {
		byDay[p] = i
	}
	if len(out.Series.Periods) != 7 {
		t.Fatalf("periods = %v", out.Series.Periods)
	}
	d1, d2 := byDay[f.day(1)], byDay[f.day(2)]
	if out.Series.Visitors[d1] != 1 || out.Series.Sessions[d1] != 1 || out.Series.PageViews[d1] != 3 ||
		out.Series.Visitors[d2] != 1 || out.Series.PageViews[d2] != 1 {
		t.Errorf("series = %+v", out.Series)
	}
	if out.Previous == nil || out.Previous.Totals["visitors"] != 0 || out.Previous.ChangePct["visitors"] != nil {
		t.Errorf("previous = %+v", out.Previous)
	}
	if res.Chart.Link != "/visitors" || len(res.Chart.Series) != 2 {
		t.Errorf("chart = %+v", res.Chart)
	}

	// Per week, a visitor counts once a week however many days they came.
	var weekly peopleTraffic
	f.call(t, env, "web_traffic", `{"days":7,"granularity":"week"}`, &weekly)
	var visitors float64
	for _, v := range weekly.Series.Visitors {
		visitors += v
	}
	if weekly.Granularity != "week" || visitors < 2 || weekly.Totals["visitors"] != 2 {
		t.Errorf("weekly = %+v", weekly)
	}
	var long peopleTraffic
	f.call(t, env, "web_traffic", `{"days":730}`, &long)
	if long.Granularity != "month" || long.Totals["page_views"] != 4 {
		t.Errorf("two years = %s %v", long.Granularity, long.Totals)
	}
}

type peopleBreakdown struct {
	Measure string           `json:"measure"`
	Total   int              `json:"total"`
	Values  int              `json:"values"`
	Top     []map[string]any `json:"top"`
}

// TestWebBreakdown: pages with views and visitors, a session dimension,
// and the event-measured platforms.
func TestWebBreakdown(t *testing.T) {
	f := newPeopleFixture(t)
	env := f.env(f.first)

	var pages peopleBreakdown
	res := f.call(t, env, "web_breakdown", `{"dimension":"pages","days":7}`, &pages)
	if pages.Measure != "views" || pages.Total != 4 || pages.Values != 2 || len(pages.Top) != 2 {
		t.Fatalf("pages = %+v", pages)
	}
	pricing := pages.Top[0]
	if pricing["value"] != "/pricing" || peopleNum(t, pricing, "views") != 3 || peopleNum(t, pricing, "visitors") != 2 ||
		pricing["title"] != "Pricing" || pricing["share"] != float64(75) {
		t.Errorf("pricing = %v", pricing)
	}
	if res.Chart.Link != "/pages" {
		t.Errorf("link = %s", res.Chart.Link)
	}

	var browsers peopleBreakdown
	res = f.call(t, env, "web_breakdown", `{"dimension":"browser","days":7}`, &browsers)
	if browsers.Measure != "sessions" || browsers.Total != 2 || len(browsers.Top) != 2 {
		t.Fatalf("browsers = %+v", browsers)
	}
	if browsers.Top[0]["value"] != "Chrome" || browsers.Top[1]["value"] != "Firefox" ||
		peopleNum(t, browsers.Top[0], "sessions") != 1 || browsers.Top[0]["share"] != float64(50) {
		t.Errorf("browsers = %v", browsers.Top)
	}
	if res.Chart.Link != "/technology" {
		t.Errorf("link = %s", res.Chart.Link)
	}

	// Platforms are measured in events: 4 page views, and the backend's
	// 4 likes, a comment and a purchase of count 2.
	var platforms peopleBreakdown
	f.call(t, env, "web_breakdown", `{"dimension":"platform","days":7}`, &platforms)
	if platforms.Measure != "events" || platforms.Total != 11 {
		t.Fatalf("platforms = %+v", platforms)
	}
	if b := peopleRow(t, platforms.Top, "value", "backend"); peopleNum(t, b, "events") != 7 {
		t.Errorf("backend = %v", b)
	}
	if w := peopleRow(t, platforms.Top, "value", "web"); peopleNum(t, w, "events") != 4 {
		t.Errorf("web = %v", w)
	}

	var limited peopleBreakdown
	f.call(t, env, "web_breakdown", `{"dimension":"pages","days":7,"limit":1}`, &limited)
	if len(limited.Top) != 1 || limited.Values != 2 {
		t.Errorf("limit 1 = %+v", limited)
	}
	if _, err := f.try(env, "web_breakdown", `{"dimension":"ip"}`); err == nil {
		t.Error("an unknown dimension was answered")
	}
}

// TestPeopleToolsStayInTheirProject: the second project holds the same
// data under the same ids, so any leak would double a number above; here
// its own scope reads exactly its own copy.
func TestPeopleToolsStayInTheirProject(t *testing.T) {
	f := newPeopleFixture(t)
	for _, sc := range []struct {
		name string
		env  tools.Env
	}{{"first", f.env(f.first)}, {"second", f.env(f.other)}} {
		var top peopleTop
		f.call(t, sc.env, "top_users", `{"days":7,"event":"post_liked","role":"owner"}`, &top)
		if top.Events != 4 || top.Users != 1 {
			t.Errorf("%s project: likes received = %+v", sc.name, top)
		}
		var found peopleFound
		f.call(t, sc.env, "find_users", `{}`, &found)
		if found.Matches != 3 {
			t.Errorf("%s project: users = %d", sc.name, found.Matches)
		}
		var user peopleUser
		f.call(t, sc.env, "get_user", `{"id":"u2"}`, &user)
		if peopleNum(t, user.Usage[0], "events") != 4 || len(user.Records) != 2 {
			t.Errorf("%s project: u2 = %+v", sc.name, user)
		}
		var active peopleActive
		f.call(t, sc.env, "active_users", `{"days":7}`, &active)
		if active.Users != 2 {
			t.Errorf("%s project: active = %d", sc.name, active.Users)
		}
		var ms struct {
			Models []map[string]any `json:"models"`
		}
		f.call(t, sc.env, "list_models", `{}`, &ms)
		if peopleNum(t, ms.Models[0], "records") != 3 || peopleNum(t, ms.Models[1], "records") != 3 {
			t.Errorf("%s project: models = %v", sc.name, ms.Models)
		}
		var recs peopleRecords
		f.call(t, sc.env, "find_records", `{"model":"post"}`, &recs)
		if recs.Matches != 3 {
			t.Errorf("%s project: posts = %d", sc.name, recs.Matches)
		}
		var rec peopleRecord
		f.call(t, sc.env, "get_record", `{"model":"post","id":"p1"}`, &rec)
		if peopleNum(t, rec.Record, "occurrences") != 5 || rec.RelatedTotal != 2 || len(rec.Users) != 4 ||
			peopleNum(t, rec.Users[0], "events") != 4 {
			t.Errorf("%s project: p1 = %+v", sc.name, rec)
		}
		var topic peopleRecord
		f.call(t, sc.env, "get_record", `{"model":"topic","id":"t1"}`, &topic)
		if topic.RelatedTotal != 1 {
			t.Errorf("%s project: t1 related = %v", sc.name, topic.Related)
		}
		var traffic peopleTraffic
		f.call(t, sc.env, "web_traffic", `{"days":7}`, &traffic)
		if traffic.Totals["visitors"] != 2 || traffic.Totals["page_views"] != 4 || traffic.Totals["sessions"] != 2 {
			t.Errorf("%s project: traffic = %v", sc.name, traffic.Totals)
		}
		for _, dim := range []string{"pages", "browser", "platform"} {
			var b peopleBreakdown
			f.call(t, sc.env, "web_breakdown", `{"dimension":"`+dim+`","days":7}`, &b)
			want := map[string]int{"pages": 4, "browser": 2, "platform": 11}[dim]
			if b.Total != want {
				t.Errorf("%s project: %s total = %d, want %d", sc.name, dim, b.Total, want)
			}
		}
	}
}

// TestPeopleResultsStaySmall: profiles, records, properties and pages far
// larger than a result may carry come back shortened, whole and under the
// size cap (call checks every encoded result).
func TestPeopleResultsStaySmall(t *testing.T) {
	f := newPeopleFixture(t)
	long := strings.Repeat("x", 500)
	fields := func(n int) string {
		parts := make([]string, 0, n)
		for i := 0; i < n; i++ {
			parts = append(parts, fmt.Sprintf(`"f%02d":{"text":%q,"inner":{"deep":%q},"list":[%q,%q,%q,%q,%q,%q]}`,
				i, long, long, long, long, long, long, long, long))
		}
		return strings.Join(parts, ",")
	}
	none := queue.Meta{}
	for i := 0; i < 30; i++ {
		f.send(t, f.apps.backend, "user", none, fmt.Sprintf(`{"user_id":"big-%02d-%s","name":%q,"username":%q,"custom":{%s}}`,
			i, strings.Repeat("i", 60), long, long, fields(40)))
		f.send(t, f.apps.backend, "entity", none, fmt.Sprintf(`{"model":"post","id":"bulk-%02d-%s","data":{"title":%q,%s},
			"models":[{"model":"post","id":"p1"}],"users":[{"id":"big-%02d-%s","role":"author"}]}`,
			i, strings.Repeat("i", 60), long, fields(40), i, strings.Repeat("i", 60)))
		f.send(t, f.apps.backend, "event", none, fmt.Sprintf(`{"event":"post_liked","user_id":"big-%02d-%s",
			"properties":{%s},"models":[{"model":"post","id":"p1"}],"timestamp":%q}`,
			i, strings.Repeat("i", 60), fields(40), f.at(1)))
		f.send(t, f.apps.web, "track", queue.Meta{UserAgent: peopleChromeMac, DeviceId: fmt.Sprintf("bd%d", i), SessionId: "bs"},
			fmt.Sprintf(`{"items":[{"event":"page_view","properties":{"url":"/%s/%d","title":%q},"timestamp":%q}]}`,
				long, i, long, f.at(1)))
	}
	f.drain(t)
	env := f.env(f.first)
	big := "big-00-" + strings.Repeat("i", 60)
	var cut struct {
		Cut int `json:"cut_for_size"`
	}
	f.call(t, env, "find_users", `{"limit":25}`, nil)
	f.call(t, env, "top_users", `{"limit":25}`, nil)
	f.call(t, env, "get_user", `{"id":"`+big+`"}`, nil)
	f.call(t, env, "find_records", `{"model":"post","limit":25}`, nil)
	f.call(t, env, "get_record", `{"model":"post","id":"p1"}`, &cut)
	f.call(t, env, "get_record", `{"model":"post","id":"bulk-00-`+strings.Repeat("i", 60)+`"}`, nil)
	f.call(t, env, "web_breakdown", `{"dimension":"pages","limit":25}`, nil)
	f.call(t, env, "active_users", `{"days":120}`, nil)
	f.call(t, env, "web_traffic", `{"days":92}`, nil)
	f.call(t, env, "list_models", `{}`, nil)
}
