// Settings → Apps' Show key and the Visitors screen's first day, through
// the real router. Mongo-backed (see helpers_test.go).
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

func TestShowKeyRoute(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	admin := signIn(t, s, models.RoleAdmin)
	viewer := signIn(t, s, models.RoleMember)

	// The list stays masked; the key comes from its own admin-only read.
	rec := call(r, http.MethodGet, "/api/settings/apps", admin, "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "mx_server_test") {
		t.Fatalf("apps list: %d %s", rec.Code, rec.Body)
	}
	rec = call(r, http.MethodGet, "/api/settings/apps/app-1/key", admin, "")
	var got struct {
		App map[string]any `json:"app"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.App["api_key"] != "mx_server_test" || got.App["name"] != "Backend" {
		t.Fatalf("show key: %d %s", rec.Code, rec.Body)
	}
	if rec := call(r, http.MethodGet, "/api/settings/apps/app-1/key", viewer, ""); rec.Code != http.StatusForbidden {
		t.Errorf("viewer: %d, want 403", rec.Code)
	}
	if rec := call(r, http.MethodGet, "/api/settings/apps/app-1/key", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d, want 401", rec.Code)
	}
	if rec := call(r, http.MethodGet, "/api/settings/apps/nope/key", admin, ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown app: %d, want 404", rec.Code)
	}

	// Another project's app is not this console's to show.
	if _, err := s.Database().Collection(store.ColApps).InsertOne(context.Background(), models.App{
		Id: "app-2", ProjectId: "another-project", Name: "Theirs", Platform: models.PlatformWeb, APIKey: "mx_theirs", Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	if rec := call(r, http.MethodGet, "/api/settings/apps/app-2/key", admin, ""); rec.Code != http.StatusNotFound {
		t.Errorf("another project's app: %d %s, want 404", rec.Code, rec.Body)
	}
}

func TestVisitorsFirstDay(t *testing.T) {
	r, s := testRouter(t)
	configure(t, s)
	admin := signIn(t, s, models.RoleAdmin)
	firstDay := func() string {
		rec := call(r, http.MethodGet, "/api/reports/visitors?days=30", admin, "")
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("visitors: %d %s", rec.Code, rec.Body)
		}
		fd, ok := body["first_day"].(string)
		if !ok {
			t.Fatalf("visitors report has no first_day: %v", body)
		}
		return fd
	}
	if got := firstDay(); got != "" {
		t.Fatalf("before any visitor: first_day %q, want empty", got)
	}

	ctx := context.Background()
	rows := []any{
		bson.M{"_id": tsc.Id("2026-10-12"), "project_id": testProject, "day": "2026-10-12", "visitors": 4},
		bson.M{"_id": tsc.Id("2026-10-09"), "project_id": testProject, "day": "2026-10-09", "visitors": 1},
		// A row that only ever counted sessions is no visitor day, and
		// another project's older day is not this project's.
		bson.M{"_id": tsc.Id("2026-10-01"), "project_id": testProject, "day": "2026-10-01", "sessions": 1},
		bson.M{"_id": "other|2026-09-01", "project_id": "other", "day": "2026-09-01", "visitors": 7},
	}
	if _, err := s.Database().Collection(store.ColAggVisitors).InsertMany(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if got := firstDay(); got != "2026-10-09" {
		t.Fatalf("first_day %q, want 2026-10-09", got)
	}
}
