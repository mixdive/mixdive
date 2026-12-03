// The Technology screen through the real router and the real worker: a web
// visit, a native iOS app and a backend, each over its own API key.
// Mongo-backed (see helpers_test.go).
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

const (
	chromeWindows = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.6478.127 Safari/537.36"
	safariIPhone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"
	iosAppAgent   = "Acme/123 CFNetwork/1494.0.7 Darwin/23.4.0"
)

// ingestAs posts one ingest body over the given key with the request
// headers a client would send.
func ingestAs(t *testing.T, r http.Handler, path, key, userAgent, version, body string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("User-Agent", userAgent)
	if version != "" {
		req.Header.Set("X-App-Version", version)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ingest %s over %s: %d %s", path, key, rec.Code, rec.Body)
	}
}

// technologyRows reads one list of the report as value → measure.
func technologyRows(t *testing.T, body map[string]any, key, measure string) map[string]float64 {
	t.Helper()
	rows, ok := body[key].([]any)
	if !ok {
		t.Fatalf("%s is not a list: %v", key, body[key])
	}
	out := map[string]float64{}
	for _, row := range rows {
		m := row.(map[string]any)
		out[m["value"].(string)] = m[measure].(float64)
	}
	return out
}

func TestTechnologyReport(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	admin := signIn(t, s, models.RoleAdmin)
	ctx := context.Background()

	for _, app := range []models.App{
		{Id: "app-web", Name: "Storefront", Platform: models.PlatformWeb, APIKey: "mx_web_test"},
		{Id: "app-ios", Name: "iPhone app", Platform: models.PlatformIOS, APIKey: "mx_ios_test"},
	} {
		app.ProjectId, app.Active, app.CreatedAt = testProject, true, time.Now().UTC()
		if _, err := s.Database().Collection(store.ColApps).InsertOne(ctx, app); err != nil {
			t.Fatal(err)
		}
	}
	report := func() map[string]any {
		t.Helper()
		rec := call(r, http.MethodGet, "/api/reports/technology?days=7", admin, "")
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("technology: %d %s", rec.Code, rec.Body)
		}
		return body
	}
	process := func() {
		t.Helper()
		drain(t, s)
	}

	// Nothing yet: the hero, and every list an empty list rather than null.
	body := report()
	if body["has_data"] != false || body["sessions"] != float64(0) {
		t.Fatalf("empty installation: %v", body)
	}
	for _, key := range []string{"device_types", "browsers", "browser_versions", "os", "os_versions", "resolutions", "platforms", "app_versions"} {
		if rows, ok := body[key].([]any); !ok || len(rows) != 0 {
			t.Errorf("empty installation: %s = %v, want []", key, body[key])
		}
	}

	// A backend event without a version draws nothing on this screen.
	ingestAs(t, r, "/ingest/event", "mx_server_test", "Go-http-client/1.1", "", `{"event_key":"invoice_paid","id":"inv-1"}`)
	process()
	if body := report(); body["has_data"] != false {
		t.Fatalf("backend-only traffic set has_data: %v", body)
	}

	// Two web visits, one desktop and one phone, a session_end beacon, a
	// native iOS app sending a device and session over its HTTP library,
	// and a versioned backend event.
	ingestAs(t, r, "/ingest/track", "mx_web_test", chromeWindows, "",
		`{"device_id":"d1","session_id":"s1","context":{"resolution":"1920x1080"},
		  "items":[{"event":"page_view","id":"pv-1","properties":{"url":"/"}},
		           {"event":"session_end","id":"s1:end","properties":{"duration":40}}]}`)
	ingestAs(t, r, "/ingest/track", "mx_web_test", safariIPhone, "",
		`{"device_id":"d2","session_id":"s2","context":{"resolution":"390x844"},
		  "items":[{"event":"page_view","id":"pv-2","properties":{"url":"/"}}]}`)
	ingestAs(t, r, "/ingest/track", "mx_ios_test", iosAppAgent, "3.1.0",
		`{"device_id":"d3","session_id":"s3","items":[{"event":"app_opened","id":"open-1","count":2}]}`)
	ingestAs(t, r, "/ingest/event", "mx_server_test", "Go-http-client/1.1", "2026.10.1", `{"event_key":"invoice_paid","id":"inv-2"}`)

	// Another project's buckets are not this console's.
	if _, err := s.Database().Collection(store.ColAggDims).InsertOne(ctx, bson.M{
		"_id": "other|browser|Firefox|" + time.Now().UTC().Format("2006-01-02"), "project_id": "other",
		"dim": "browser", "value": "Firefox", "day": time.Now().UTC().Format("2006-01-02"), "sessions": 9,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Database().Collection(store.ColAggDaily).InsertOne(ctx, bson.M{
		"_id": "other|x", "project_id": "other", "event_key": "x", "app_id": "a",
		"day": time.Now().UTC().Format("2006-01-02"), "platform": "android", "count": 9,
	}); err != nil {
		t.Fatal(err)
	}
	process()

	body = report()
	if body["has_data"] != true || body["sessions"] != float64(3) {
		t.Fatalf("has_data %v, sessions %v, want true and 3", body["has_data"], body["sessions"])
	}
	expect := func(key, measure string, want map[string]float64) {
		t.Helper()
		got := technologyRows(t, body, key, measure)
		if len(got) != len(want) {
			t.Errorf("%s = %v, want %v", key, got, want)
			return
		}
		for v, n := range want {
			if got[v] != n {
				t.Errorf("%s = %v, want %v", key, got, want)
				return
			}
		}
	}
	// The iOS app's HTTP library is no browser; its platform is its OS
	// and makes it a mobile device.
	expect("browsers", "sessions", map[string]float64{"Chrome": 1, "Safari": 1})
	expect("browser_versions", "sessions", map[string]float64{"Chrome 126": 1, "Safari 17": 1})
	expect("os", "sessions", map[string]float64{"Windows": 1, "iOS": 2})
	expect("os_versions", "sessions", map[string]float64{"Windows 10.0": 1, "iOS 17.5": 1})
	expect("device_types", "sessions", map[string]float64{"desktop": 1, "mobile": 2})
	expect("resolutions", "sessions", map[string]float64{"1920x1080": 1, "390x844": 1})
	// Events per platform: the beacon is left out, the count measure
	// multiplies, and the unversioned backend event still counts here.
	expect("platforms", "events", map[string]float64{"web": 2, "ios": 2, "backend": 2})
	expect("app_versions", "events", map[string]float64{"3.1.0": 2, "2026.10.1": 1})
}
