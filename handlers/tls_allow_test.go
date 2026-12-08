// On-demand TLS permission tests (compose.yaml's proxy asks before it
// requests a certificate): the only name allowed is the host of the server
// URL the setup wizard stored, and nothing is allowed before setup.
//
// Mongo-backed like the received-log suite: MIXDIVE_TEST_MONGODB_URI,
// throwaway database, skipped when nothing answers.
package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// askAllow runs the handler the way the router does. The handler caches its
// answer for 30 s, so each call builds a fresh one: a test that reused it
// would be testing the cache instead of the decision.
func askAllow(t *testing.T, s *store.Store, domain string) int {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/tls/allow", TLSAllow(s, nil))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tls/allow?domain="+domain, nil))
	return rec.Code
}

func configure(t *testing.T, s *store.Store, serverUrl string) {
	t.Helper()
	cfg := models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema, ServerUrl: serverUrl,
		CreatedAt: time.Now().UTC(),
	}
	if _, err := s.Platform(store.ColConfig).ReplaceOne(context.Background(),
		bson.M{"_id": models.ConfigurationId}, cfg,
		options.Replace().SetUpsert(true)); err != nil {
		t.Fatal(err)
	}
}

func TestTLSAllowOnlyTheConfiguredHost(t *testing.T) {
	s := testStore(t)

	// Before setup nothing is allowed: an installation that has never been
	// configured must not be able to ask a certificate authority for a name.
	for _, d := range []string{"analytics.example.com", "", "example.com"} {
		if code := askAllow(t, s, d); code != http.StatusForbidden {
			t.Fatalf("unconfigured, domain %q: got %d, want 403", d, code)
		}
	}

	configure(t, s, "https://analytics.example.com")

	if code := askAllow(t, s, "analytics.example.com"); code != http.StatusOK {
		t.Fatalf("configured host: got %d, want 200", code)
	}
	// Caddy lowercases SNI, but a proxy that does not must not be the
	// difference between a certificate and an error page.
	if code := askAllow(t, s, "ANALYTICS.EXAMPLE.COM"); code != http.StatusOK {
		t.Fatalf("configured host in capitals: got %d, want 200", code)
	}
	// Anything else, including names that merely start or end with it.
	for _, d := range []string{
		"example.com", "evil.com", "analytics.example.com.evil.com",
		"www.analytics.example.com", "", "127.0.0.1",
	} {
		if code := askAllow(t, s, d); code != http.StatusForbidden {
			t.Fatalf("domain %q: got %d, want 403", d, code)
		}
	}

	// A path prefix in the server URL changes nothing about the host.
	configure(t, s, "https://analytics.example.com/mixdive")
	if code := askAllow(t, s, "analytics.example.com"); code != http.StatusOK {
		t.Fatalf("host with a path prefix: got %d, want 200", code)
	}

	// An http:// server URL is somebody who did not ask for HTTPS.
	configure(t, s, "http://analytics.example.com")
	if code := askAllow(t, s, "analytics.example.com"); code != http.StatusForbidden {
		t.Fatalf("http server URL: got %d, want 403", code)
	}
}

func TestCertificateHostRejectsWhatNobodyWillIssueFor(t *testing.T) {
	cases := map[string]string{
		"https://analytics.example.com":      "analytics.example.com",
		"https://Analytics.Example.COM":      "analytics.example.com",
		"https://analytics.example.com:8443": "analytics.example.com",
		"https://analytics.example.com/x/y":  "analytics.example.com",
		"http://analytics.example.com":       "",
		"https://localhost":                  "",
		"https://localhost:8443":             "",
		"https://192.168.1.10":               "",
		"https://[2001:db8::1]":              "",
		"https://intranet":                   "",
		"":                                   "",
		"not a url":                          "",
		"ftp://analytics.example.com":        "",
	}
	for in, want := range cases {
		if got := certificateHost(in); got != want {
			t.Errorf("certificateHost(%q) = %q, want %q", in, got, want)
		}
	}
}
