package tools_test

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// TestEventToolSchemas: every tool's input schema is a JSON object schema
// that refuses unknown fields, and its runner refuses them too.
func TestEventToolSchemas(t *testing.T) {
	f := newEventFixture(t)
	want := []string{"get_project", "list_events", "describe_event", "query_events", "funnel"}
	for _, name := range want {
		tool, ok := tools.Find(f.all, name)
		if !ok {
			t.Fatalf("tool %s not registered", name)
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
			t.Errorf("%s schema must be an object with additionalProperties false: %s", name, tool.Schema)
		}
		if tool.Description == "" || tool.Group == "" {
			t.Errorf("%s needs a description and a group", name)
		}
		if _, err := f.try(f.env(f.sc), name, `{"bogus":1}`); err == nil {
			t.Errorf("%s accepted an unknown field", name)
		}
	}
	core := tools.Core()
	groups := map[string]string{}
	for _, c := range core {
		if c.Module != "" {
			t.Errorf("core tool %s names module %q", c.Name, c.Module)
		}
		groups[c.Name] = c.Group
	}
	wantCore := map[string]string{"get_project": "project", "timeline": "memory", "knowledge": "memory", "propose_entry": "memory"}
	if len(groups) != len(wantCore) {
		t.Errorf("core tools = %v, want %v", groups, wantCore)
	}
	for name, g := range wantCore {
		if groups[name] != g {
			t.Errorf("core tool %s: group %q, want %q", name, groups[name], g)
		}
	}
	for _, tool := range f.reg.Get("events").Tools {
		if tool.Module != "events" || tool.Group != "analytics" {
			t.Errorf("%s: module %q group %q", tool.Name, tool.Module, tool.Group)
		}
	}
}

func TestGetProject(t *testing.T) {
	f := newEventFixture(t)
	for _, sc := range []store.Scope{f.sc, f.sc2} {
		res := f.call(t, f.env(sc), "get_project", `{}`)
		enc := tools.Encode(res)
		if strings.Contains(enc, "mx_") {
			t.Fatalf("get_project leaked an API key: %s", enc)
		}
		var d struct {
			Project          string `json:"project"`
			Today            string `json:"today"`
			RawRetentionDays int    `json:"raw_retention_days"`
			FirstEventDay    string `json:"first_event_day"`
			LastEventDay     string `json:"last_event_day"`
			Modules          []struct {
				Key     string `json:"key"`
				Enabled bool   `json:"enabled"`
			} `json:"modules"`
			Counts map[string]int64 `json:"counts"`
			Apps   []struct {
				Name     string `json:"name"`
				Platform string `json:"platform"`
				Active   bool   `json:"active"`
				Archived bool   `json:"archived"`
			} `json:"apps"`
		}
		eventData(t, res, &d)
		if d.Project != "Acme" || d.Today != f.day(0) || d.RawRetentionDays != 90 {
			t.Errorf("project = %+v", d)
		}
		if d.FirstEventDay != f.day(10) || d.LastEventDay != f.day(1) {
			t.Errorf("event days = %s..%s, want %s..%s", d.FirstEventDay, d.LastEventDay, f.day(10), f.day(1))
		}
		if len(d.Modules) != 4 {
			t.Errorf("modules = %+v", d.Modules)
		}
		// Seeded login, sign_up, page_view, session_end plus purchase,
		// search, the three funnel events and test_evt.
		wantCounts := map[string]int64{"registered_events": 10, "hidden_events": 2, "users": 5, "data_models": 0, "records": 0}
		if !reflect.DeepEqual(d.Counts, wantCounts) {
			t.Errorf("counts = %v, want %v", d.Counts, wantCounts)
		}
		if len(d.Apps) != 3 || d.Apps[0].Name != "Storefront" || d.Apps[0].Platform != "web" || !d.Apps[0].Active || d.Apps[0].Archived {
			t.Errorf("apps = %+v", d.Apps)
		}
	}

	// A disabled module's counts are left out.
	env := f.env(f.sc)
	env.Enabled = func(m string) bool { return m != "users" }
	var d struct {
		Counts map[string]int64 `json:"counts"`
	}
	eventData(t, f.call(t, env, "get_project", ``), &d)
	if _, ok := d.Counts["users"]; ok {
		t.Errorf("users counted while user analytics is off: %v", d.Counts)
	}
}

func TestListEvents(t *testing.T) {
	f := newEventFixture(t)
	type row struct {
		Key         string  `json:"key"`
		Name        string  `json:"name"`
		Builtin     bool    `json:"builtin"`
		Hidden      bool    `json:"hidden"`
		Events      int64   `json:"events"`
		UniqueUsers *int64  `json:"unique_users"`
		SharePct    float64 `json:"share_pct"`
	}
	var d struct {
		TotalEventsRegistered int64    `json:"total_events_registered"`
		Matching              int      `json:"matching"`
		EventsInRange         int64    `json:"events_in_range"`
		Events                []row    `json:"events"`
		Notes                 []string `json:"notes"`
	}
	// Both projects hold the same traffic, and each must see only its own.
	for _, sc := range []store.Scope{f.sc, f.sc2} {
		res := f.call(t, f.env(sc), "list_events", `{}`)
		eventData(t, res, &d)
		wantCounts := map[string]int64{
			"search": 78, "login": 6, "purchase": 5, "sign_up": 5, "add_to_cart": 5,
			"view_item": 4, "checkout": 4, "page_view": 0,
		}
		wantUsers := map[string]int64{
			"search": 1, "login": 5, "purchase": 2, "sign_up": 5, "add_to_cart": 5,
			"view_item": 4, "checkout": 4, "page_view": 0,
		}
		if len(d.Events) != len(wantCounts) {
			t.Fatalf("listed %d events, want %d: %+v", len(d.Events), len(wantCounts), d.Events)
		}
		if d.Events[0].Key != "search" || d.Events[1].Key != "login" || d.Events[len(d.Events)-1].Key != "page_view" {
			t.Errorf("order = %+v", d.Events)
		}
		for i, e := range d.Events {
			if i > 0 && e.Events > d.Events[i-1].Events {
				t.Errorf("not sorted by events: %+v", d.Events)
			}
			if e.Events != wantCounts[e.Key] {
				t.Errorf("%s events = %d, want %d", e.Key, e.Events, wantCounts[e.Key])
			}
			if e.UniqueUsers == nil || *e.UniqueUsers != wantUsers[e.Key] {
				t.Errorf("%s unique users = %v, want %d", e.Key, e.UniqueUsers, wantUsers[e.Key])
			}
			if e.Hidden {
				t.Errorf("hidden event %s listed", e.Key)
			}
		}
		if d.EventsInRange != 107 || d.TotalEventsRegistered != 10 || d.Matching != 8 {
			t.Errorf("totals = in range %d, registered %d, matching %d", d.EventsInRange, d.TotalEventsRegistered, d.Matching)
		}
		if d.Events[0].SharePct != 72.9 {
			t.Errorf("search share = %v, want 72.9", d.Events[0].SharePct)
		}
		if res.Chart == nil || res.Chart.Kind != tools.ChartBar || res.Chart.Labels[0] != "search" {
			t.Errorf("chart = %+v", res.Chart)
		}
	}

	// Hidden events on request; search across key and display name.
	eventData(t, f.call(t, f.env(f.sc), "list_events", `{"include_hidden":true}`), &d)
	if d.Matching != 10 || d.EventsInRange != 108 {
		t.Errorf("with hidden: matching %d, in range %d", d.Matching, d.EventsInRange)
	}
	eventData(t, f.call(t, f.env(f.sc), "list_events", `{"search":"SIGN UP"}`), &d)
	if len(d.Events) != 1 || d.Events[0].Key != "sign_up" || d.Events[0].Name != "Sign up" || !d.Events[0].Builtin {
		t.Errorf("search = %+v", d.Events)
	}
	// A range before any traffic: registered events, zero counts.
	eventData(t, f.call(t, f.env(f.sc), "list_events", `{"from":"2020-01-01","to":"2020-01-31"}`), &d)
	if d.EventsInRange != 0 || len(d.Events) != 8 {
		t.Errorf("old range: %+v", d)
	}
}

func TestDescribeEvent(t *testing.T) {
	f := newEventFixture(t)
	ctx := context.Background()
	if _, err := f.s.Database().Collection(store.ColProperties).UpdateMany(ctx,
		bson.M{"scope_key": "purchase", "key": "plan"}, bson.M{"$set": bson.M{"report": true}}); err != nil {
		t.Fatal(err)
	}
	for _, sc := range []store.Scope{f.sc, f.sc2} {
		res := f.call(t, f.env(sc), "describe_event", `{"event":"purchase"}`)
		var d struct {
			Key                 string   `json:"key"`
			Events              int64    `json:"events"`
			EventsPreviousRange int64    `json:"events_previous_range"`
			ChangePct           *float64 `json:"change_pct"`
			UniqueUsers         *int64   `json:"unique_users"`
			Sum                 *float64 `json:"sum"`
			DurationSeconds     *float64 `json:"duration_seconds"`
			Platforms           []struct {
				Platform string `json:"platform"`
				Events   int64  `json:"events"`
			} `json:"platforms"`
			Properties []struct {
				Key    string `json:"key"`
				Report bool   `json:"report"`
			} `json:"properties"`
			TopValues []struct {
				Property string `json:"property"`
				Values   []struct {
					Value  string `json:"value"`
					Events int64  `json:"events"`
				} `json:"values"`
			} `json:"top_values"`
		}
		eventData(t, res, &d)
		if d.Events != 5 || d.EventsPreviousRange != 0 || d.ChangePct != nil {
			t.Errorf("events = %d (prev %d, change %v)", d.Events, d.EventsPreviousRange, d.ChangePct)
		}
		if d.UniqueUsers == nil || *d.UniqueUsers != 2 || d.Sum == nil || *d.Sum != 105 ||
			d.DurationSeconds == nil || *d.DurationSeconds != 10 {
			t.Errorf("users %v sum %v duration %v", d.UniqueUsers, d.Sum, d.DurationSeconds)
		}
		plat := map[string]int64{}
		for _, p := range d.Platforms {
			plat[p.Platform] = p.Events
		}
		if !reflect.DeepEqual(plat, map[string]int64{"web": 3, "ios": 1, "backend": 1}) {
			t.Errorf("platforms = %v", plat)
		}
		if len(d.Properties) != 1 || d.Properties[0].Key != "plan" || !d.Properties[0].Report {
			t.Errorf("properties = %+v", d.Properties)
		}
		if len(d.TopValues) != 1 {
			t.Fatalf("top values = %+v", d.TopValues)
		}
		vals := map[string]int64{}
		for _, v := range d.TopValues[0].Values {
			vals[v.Value] = v.Events
		}
		if !reflect.DeepEqual(vals, map[string]int64{"pro": 3, "basic": 1, "(not set)": 1}) {
			t.Errorf("plan values = %v", vals)
		}
		if res.Chart == nil || res.Chart.Link != "/events/purchase" || len(res.Chart.Labels) != 30 {
			t.Errorf("chart = %+v", res.Chart)
		}
	}

	_, err := f.try(f.env(f.sc), "describe_event", `{"event":"Purchase"}`)
	if err == nil || !strings.Contains(err.Error(), "list_events") || !strings.Contains(err.Error(), `"purchase"`) {
		t.Errorf("unknown key error = %v", err)
	}
}

func TestQueryEvents(t *testing.T) {
	f := newEventFixture(t)
	q := func(t *testing.T, sc store.Scope, input string) (eventQueryData, *tools.Result) {
		t.Helper()
		res := f.call(t, f.env(sc), "query_events", input)
		var d eventQueryData
		eventData(t, res, &d)
		return d, res
	}

	t.Run("day series", func(t *testing.T) {
		for _, sc := range []store.Scope{f.sc, f.sc2} {
			d, res := q(t, sc, `{"events":["purchase"],"days":14}`)
			if len(d.Periods) != 14 || d.Total != 5 {
				t.Fatalf("periods %d total %v", len(d.Periods), d.Total)
			}
			if d.valueAt(t, "purchase", f.day(9)) != 3 || d.valueAt(t, "purchase", f.day(2)) != 2 ||
				d.valueAt(t, "purchase", f.day(3)) != 0 {
				t.Errorf("series = %v", d.Series[0].Values)
			}
			if res.Chart.Kind != tools.ChartLine || len(res.Chart.Series) != 1 || res.Chart.Link != "/events/purchase" {
				t.Errorf("chart = %+v", res.Chart)
			}
			d, _ = q(t, sc, `{"events":["purchase"],"days":14,"measure":"sum"}`)
			if d.Total != 105 || d.valueAt(t, "purchase", f.day(9)) != 80 || d.valueAt(t, "purchase", f.day(2)) != 25 {
				t.Errorf("sum = %v %v", d.Total, d.Series[0].Values)
			}
			d, _ = q(t, sc, `{"events":["purchase"],"measure":"duration"}`)
			if d.Total != 10 {
				t.Errorf("duration = %v", d.Total)
			}
		}
	})

	t.Run("weeks start on Monday", func(t *testing.T) {
		d, _ := q(t, f.sc, `{"events":["sign_up"],"days":14,"granularity":"week"}`)
		want := map[string]float64{}
		for _, ago := range []int{10, 10, 9, 3, 3} {
			day := f.today.AddDate(0, 0, -ago)
			monday := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
			want[monday.Format(tools.DayLayout)]++
		}
		got := map[string]float64{}
		for i, p := range d.Periods {
			if pt, _ := time.Parse(tools.DayLayout, p); pt.Weekday() != time.Monday {
				t.Errorf("period %s is not a Monday", p)
			}
			if v := d.Series[0].Values[i]; v != 0 {
				got[p] = v
			}
		}
		if !reflect.DeepEqual(got, want) || d.Total != 5 {
			t.Errorf("weeks = %v, want %v (total %v)", got, want, d.Total)
		}
		d, _ = q(t, f.sc, `{"events":["sign_up"],"days":60,"granularity":"month","measure":"unique_users"}`)
		if d.Total != 5 {
			t.Errorf("monthly users total = %v", d.Total)
		}
	})

	t.Run("compare", func(t *testing.T) {
		d, res := q(t, f.sc, `{"events":["sign_up"],"days":7,"compare":"previous_period"}`)
		if d.Total != 2 || d.Previous == nil || d.Previous.Total != 3 || d.ChangePct == nil || *d.ChangePct != -33.3 {
			t.Errorf("compare = total %v previous %+v change %v", d.Total, d.Previous, d.ChangePct)
		}
		s := d.Series[0]
		if s.PreviousTotal == nil || *s.PreviousTotal != 3 || s.ChangePct == nil || *s.ChangePct != -33.3 {
			t.Errorf("series compare = %+v", s)
		}
		if len(res.Chart.Series) != 2 || eventSum(res.Chart.Series[1].Values) != 3 {
			t.Errorf("chart = %+v", res.Chart.Series)
		}
		d, _ = q(t, f.sc, `{"events":["purchase"],"days":7,"compare":"previous_period","measure":"unique_users"}`)
		if d.Total != 1 || d.Previous == nil || d.Previous.Total != 2 || *d.ChangePct != -50 {
			t.Errorf("users compare = %v %+v %v", d.Total, d.Previous, d.ChangePct)
		}
	})

	t.Run("platform", func(t *testing.T) {
		d, _ := q(t, f.sc, `{"events":["sign_up"],"breakdown":"platform"}`)
		if got := d.totals(); !reflect.DeepEqual(got, map[string]float64{"web": 2, "ios": 2, "backend": 1}) {
			t.Errorf("platforms = %v", got)
		}
		if d.Series[2].Name != "backend" {
			t.Errorf("order = %+v", d.Series)
		}
		d, _ = q(t, f.sc, `{"events":["sign_up","login"],"breakdown":"platform"}`)
		if got := d.totals(); !reflect.DeepEqual(got, map[string]float64{"web": 5, "ios": 4, "backend": 2}) {
			t.Errorf("platforms of two events = %v", got)
		}
		if !reflect.DeepEqual(d.EventTotals, map[string]float64{"sign_up": 5, "login": 6}) || d.Total != 11 {
			t.Errorf("event totals = %v total %v", d.EventTotals, d.Total)
		}
	})

	t.Run("app version", func(t *testing.T) {
		want := map[string]float64{"2.0": 1, "2.1": 1, "(not set)": 3}
		d, _ := q(t, f.sc, `{"events":["sign_up"],"breakdown":"app_version"}`)
		if got := d.totals(); !reflect.DeepEqual(got, want) || d.Total != 5 {
			t.Errorf("versions = %v total %v", got, d.Total)
		}
		d, _ = q(t, f.sc, `{"events":["sign_up"],"breakdown":"app_version","measure":"unique_users"}`)
		if got := d.totals(); !reflect.DeepEqual(got, want) {
			t.Errorf("versions by users = %v", got)
		}
	})

	t.Run("property", func(t *testing.T) {
		d, _ := q(t, f.sc, `{"events":["login"],"breakdown":"property:method"}`)
		if got := d.totals(); !reflect.DeepEqual(got, map[string]float64{"google": 3, "email": 2, "(not set)": 1}) {
			t.Errorf("methods = %v", got)
		}
		if d.BreakdownValues != 3 || d.Total != 6 {
			t.Errorf("values %d total %v", d.BreakdownValues, d.Total)
		}
		// Twelve terms weighted by their count: the top ten keep their
		// series, t11 (2) and t12 (1) fold into (other).
		for _, sc := range []store.Scope{f.sc, f.sc2} {
			d, res := q(t, sc, `{"events":["search"],"breakdown":"property:term","granularity":"week"}`)
			got := d.totals()
			if len(d.Series) != 11 || got["t01"] != 12 || got["t10"] != 3 || got["(other)"] != 3 || d.Total != 78 ||
				d.BreakdownValues != 12 || d.Series[0].Name != "t01" || d.Series[10].Name != "(other)" {
				t.Errorf("terms = %v (values %d, total %v)", got, d.BreakdownValues, d.Total)
			}
			if len(res.Chart.Series) != 5 {
				t.Errorf("chart series = %d, want 5", len(res.Chart.Series))
			}
		}
		if _, err := f.try(f.env(f.sc), "query_events", `{"events":["login"],"breakdown":"property:nope"}`); err == nil ||
			!strings.Contains(err.Error(), "describe_event") {
			t.Errorf("unknown property error = %v", err)
		}
	})

	t.Run("unique users", func(t *testing.T) {
		// u1's purchase counted 2 and the anonymous one counts for nobody.
		d, _ := q(t, f.sc, `{"events":["purchase"],"days":14,"measure":"unique_users"}`)
		if d.Total != 2 || d.valueAt(t, "purchase", f.day(9)) != 2 || d.valueAt(t, "purchase", f.day(2)) != 1 {
			t.Errorf("users = %v %v", d.Total, d.Series[0].Values)
		}
		d, _ = q(t, f.sc, `{"events":["purchase"],"measure":"avg_per_user"}`)
		if d.Total != 2 {
			t.Errorf("avg per user = %v, want 2 (4 identified events, 2 users)", d.Total)
		}
		// Distinct across events: five people signed up and logged in.
		d, _ = q(t, f.sc, `{"events":["sign_up","login"],"measure":"unique_users"}`)
		if d.Total != 5 || d.totals()["sign_up"] != 5 || d.totals()["login"] != 5 {
			t.Errorf("users across events = %v %v", d.Total, d.totals())
		}
		env := f.env(f.sc)
		env.Enabled = func(m string) bool { return m != "users" }
		if _, err := f.try(env, "query_events", `{"events":["purchase"],"measure":"unique_users"}`); err == nil {
			t.Error("unique users answered while user analytics is off")
		}
	})

	t.Run("personal values are never returned", func(t *testing.T) {
		a := f.apps(t, f.sc)
		for i, v := range []string{"ada@example.com", "grace@example.org", "+90 532 123 45 67", "(555) 123-4567", "2026-11-28", "plain"} {
			f.send(t, a.web, "", f.ev("contact_form", "u1", f.at(1, 8, i),
				map[string]any{"properties": map[string]any{"from": v}}))
		}
		f.drain(t)
		d, res := q(t, f.sc, `{"events":["contact_form"],"breakdown":"property:from"}`)
		enc := tools.Encode(res)
		for _, leak := range []string{"@example", "532", "555"} {
			if strings.Contains(enc, leak) {
				t.Errorf("result carries %q: %s", leak, enc)
			}
		}
		want := map[string]float64{"(email address)": 2, "(phone number)": 2, "2026-11-28": 1, "plain": 1}
		if got := d.totals(); !reflect.DeepEqual(got, want) {
			t.Errorf("labels = %v, want %v", got, want)
		}
	})

	t.Run("bounds", func(t *testing.T) {
		d, _ := q(t, f.sc, `{"events":["sign_up","login","purchase","search","checkout"],"days":365}`)
		if d.Granularity != "week" || len(d.Notes) == 0 || d.Total != 98 {
			t.Errorf("long range: granularity %s, notes %v, total %v", d.Granularity, d.Notes, d.Total)
		}
		// Raw reads are shortened to the retention window.
		d, _ = q(t, f.sc, `{"events":["purchase"],"days":365,"granularity":"month","measure":"unique_users"}`)
		if d.Total != 2 || !strings.Contains(strings.Join(d.Notes, " "), "90 days") {
			t.Errorf("clamped: %v %v", d.Total, d.Notes)
		}
		if _, err := f.try(f.env(f.sc), "query_events",
			`{"events":["purchase"],"from":"2020-01-01","to":"2020-02-01","measure":"unique_users"}`); err == nil {
			t.Error("a raw read entirely before retention answered")
		}
		if _, err := f.try(f.env(f.sc), "query_events", `{"events":["nope"]}`); err == nil ||
			!strings.Contains(err.Error(), "list_events") {
			t.Errorf("unknown event error = %v", err)
		}
		if _, err := f.try(f.env(f.sc), "query_events", `{"events":[]}`); err == nil {
			t.Error("no events accepted")
		}
	})
}

func TestFunnel(t *testing.T) {
	f := newEventFixture(t)
	type step struct {
		Event           string   `json:"event"`
		Users           int64    `json:"users"`
		FromPreviousPct *float64 `json:"from_previous_pct"`
		FromFirstPct    float64  `json:"from_first_pct"`
	}
	type funnel struct {
		Steps                []step  `json:"steps"`
		OverallConversionPct float64 `json:"overall_conversion_pct"`
		Previous             *struct {
			Users []int64 `json:"users"`
		} `json:"previous"`
	}
	users := func(fn funnel) []int64 {
		out := []int64{}
		for _, s := range fn.Steps {
			out = append(out, s.Users)
		}
		return out
	}
	steps := `"steps":["view_item","add_to_cart","checkout"]`

	for _, sc := range []store.Scope{f.sc, f.sc2} {
		var fn funnel
		res := f.call(t, f.env(sc), "funnel", `{`+steps+`}`)
		eventData(t, res, &fn)
		// u3 added to cart before viewing; u2 checked out after the
		// window; u5 never viewed.
		if got := users(fn); !reflect.DeepEqual(got, []int64{4, 3, 1}) {
			t.Errorf("funnel = %v, want [4 3 1]", got)
		}
		if *fn.Steps[1].FromPreviousPct != 75 || *fn.Steps[2].FromPreviousPct != 33.3 ||
			fn.Steps[2].FromFirstPct != 25 || fn.OverallConversionPct != 25 || fn.Steps[0].FromPreviousPct != nil {
			t.Errorf("conversions = %+v", fn)
		}
		if res.Chart == nil || res.Chart.Kind != tools.ChartBar || res.Chart.Labels[0] != "1. view_item" {
			t.Errorf("chart = %+v", res.Chart)
		}
	}

	var fn funnel
	// A one-hour window keeps the carts (at most an hour after the view)
	// and drops u1's checkout two hours after.
	eventData(t, f.call(t, f.env(f.sc), "funnel", `{`+steps+`,"window_hours":1}`), &fn)
	if got := users(fn); !reflect.DeepEqual(got, []int64{4, 3, 0}) {
		t.Errorf("one-hour funnel = %v", got)
	}
	// The last week: u4 views and adds; the week before holds u1, u2, u3.
	eventData(t, f.call(t, f.env(f.sc), "funnel", `{`+steps+`,"days":7,"compare":"previous_period"}`), &fn)
	if got := users(fn); !reflect.DeepEqual(got, []int64{1, 1, 0}) {
		t.Errorf("last week = %v", got)
	}
	if fn.Previous == nil || !reflect.DeepEqual(fn.Previous.Users, []int64{3, 2, 1}) {
		t.Errorf("previous week = %+v", fn.Previous)
	}
	// A repeated step counts the next occurrence: u1 logged in twice.
	eventData(t, f.call(t, f.env(f.sc), "funnel", `{"steps":["login","login"],"window_hours":720}`), &fn)
	if got := users(fn); !reflect.DeepEqual(got, []int64{5, 1}) {
		t.Errorf("repeat funnel = %v", got)
	}

	if _, err := f.try(f.env(f.sc), "funnel", `{"steps":["view_item"]}`); err == nil {
		t.Error("a one-step funnel answered")
	}
	if _, err := f.try(f.env(f.sc), "funnel", `{"steps":["view_item","nope"]}`); err == nil ||
		!strings.Contains(err.Error(), "list_events") {
		t.Errorf("unknown step error = %v", err)
	}
}

// TestEventToolsStayInTheirProject: a third, empty project sees nothing of
// the two that hold traffic.
func TestEventToolsStayInTheirProject(t *testing.T) {
	f := newEventFixture(t)
	env := f.env(store.Scope{ProjectId: "empty-project"})
	var list struct {
		EventsInRange int64             `json:"events_in_range"`
		Events        []json.RawMessage `json:"events"`
	}
	eventData(t, f.call(t, env, "list_events", `{}`), &list)
	if list.EventsInRange != 0 || len(list.Events) != 0 {
		t.Errorf("empty project lists %+v", list)
	}
	if _, err := f.try(env, "query_events", `{"events":["purchase"]}`); err == nil {
		t.Error("an event of another project was found")
	}
	res := f.call(t, env, "get_project", `{}`)
	if !bytes.Contains([]byte(tools.Encode(res)), []byte(`"registered_events":0`)) {
		t.Errorf("empty project = %s", tools.Encode(res))
	}
}

func eventSum(vs []float64) float64 {
	var s float64
	for _, v := range vs {
		s += v
	}
	return s
}
