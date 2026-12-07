package ai

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	retryDelay = time.Millisecond
	maxRetryAfter = 10 * time.Millisecond
	os.Exit(m.Run())
}

// recorded is one request a fake provider received.
type recorded struct {
	path   string
	query  url.Values
	header http.Header
	body   []byte
}

// fakeProvider is an httptest server that records requests and answers
// the n-th one (0-based) with respond.
type fakeProvider struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []recorded
}

func newFake(t *testing.T, respond func(w http.ResponseWriter, n int)) *fakeProvider {
	t.Helper()
	f := &fakeProvider{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		n := len(f.reqs)
		f.reqs = append(f.reqs, recorded{path: r.URL.Path, query: r.URL.Query(), header: r.Header.Clone(), body: b})
		f.mu.Unlock()
		respond(w, n)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProvider) requests() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.reqs...)
}

// client sends every request to the fake server whatever its host, so a
// provider configured with its real default base URL can be tested.
func (f *fakeProvider) client() *http.Client {
	target, _ := url.Parse(f.srv.URL)
	return &http.Client{Transport: redirect{target: target}}
}

type redirect struct{ target *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme = r.target.Scheme
	req.URL.Host = r.target.Host
	req.Host = r.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

// writeSSE writes a streamed answer. Each event is "name\ndata" or, with
// no newline, data alone.
func writeSSE(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	for _, e := range events {
		if name, data, ok := strings.Cut(e, "\n"); ok {
			io.WriteString(w, "event: "+name+"\ndata: "+data+"\n\n")
		} else {
			io.WriteString(w, "data: "+e+"\n\n")
		}
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
	}
}

func writeError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

// assertJSON compares two JSON documents by value.
func assertJSON(t *testing.T, label string, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("%s: invalid JSON %s: %v", label, got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s: invalid expected JSON: %v", label, err)
	}
	if !reflect.DeepEqual(g, w) {
		var gb, wb bytes.Buffer
		json.Indent(&gb, got, "", "  ")
		json.Indent(&wb, []byte(want), "", "  ")
		t.Fatalf("%s differs\n got: %s\nwant: %s", label, gb.String(), wb.String())
	}
}

// collect returns an onText that appends to chunks.
func collect(chunks *[]string) func(string) {
	return func(s string) { *chunks = append(*chunks, s) }
}

func mustNew(t *testing.T, s Settings, hc *http.Client) Provider {
	t.Helper()
	p, err := New(s, hc)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p
}

func asAPIError(t *testing.T, err error) *APIError {
	t.Helper()
	ae, ok := err.(*APIError)
	if !ok {
		t.Fatalf("want *APIError, got %T: %v", err, err)
	}
	return ae
}
