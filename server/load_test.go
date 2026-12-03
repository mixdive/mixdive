package server

// The load test: many clients sending real traffic to a real server over
// HTTP, then the tick processing what they sent. It reports what an
// operator needs to size a database — requests per second and answer times
// for receiving, items per second for processing (and so how much one
// minute tick gets through) — and where the database spends its time: write
// operations and latency per collection, and MongoDB's write conflicts,
// which count writes that hit the same document at the same moment.
//
// It is skipped unless MIXDIVE_LOADTEST is set, and is meant to be run on
// its own against the database being sized:
//
//	MIXDIVE_LOADTEST=1 MIXDIVE_TEST_MONGODB_URI=mongodb://… \
//	  go test ./server -run TestLoad -v -timeout 30m
//
// MIXDIVE_LOADTEST_CLIENTS (default 32) clients each send
// MIXDIVE_LOADTEST_REQUESTS (default 200) requests, spread over
// MIXDIVE_LOADTEST_PROJECTS (default 4) projects; the tick processes them
// MIXDIVE_LOADTEST_PARALLEL (default worker.DrainParallel) items at a time.

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/worker"
)

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// loadRequest is one request a client sends: a web page view with its
// device and session, a backend event about a user and a record, or a
// profile update — the shapes real traffic is made of, in that rough mix.
func loadRequest(client, n int) (path string, body []byte, events int, ua string) {
	user := fmt.Sprintf("u%d", (client*7919+n)%5000)
	switch n % 10 {
	case 0, 1, 2, 3, 4, 5: // the web tag: a page view in a session
		device := fmt.Sprintf("d%d-%d", client, n/40)
		session := fmt.Sprintf("s%d-%d", client, n/20)
		body = []byte(fmt.Sprintf(`{"device_id":%q,"session_id":%q,"context":{"resolution":"1440x900","language":"en-US","referrer":"https://www.google.com/"},
			"items":[{"event":"page_view","user_id":%q,"properties":{"url":"/p/%d","title":"Page %d"}}]}`,
			device, session, user, n%50, n%50))
		return "/ingest/track", body, 1,
			"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	case 6, 7, 8: // a backend event about a user and an order
		body = []byte(fmt.Sprintf(`{"items":[
			{"event":"order_completed","user_id":%q,"sum":49.9,"properties":{"plan":"pro","coupon":"WELCOME"},"models":[{"model":"order","id":"o%d-%d"}]},
			{"model":"order","id":"o%d-%d","data":{"total":49.9,"items":2}}]}`, user, client, n, client, n))
		return "/ingest/track", body, 1, "Go-http-client/1.1"
	default: // a profile update
		body = []byte(fmt.Sprintf(`{"user_id":%q,"name":"User %s","email":"%s@example.com"}`, user, user, user))
		return "/ingest/user", body, 0, "Go-http-client/1.1"
	}
}

// writeStats reads each collection's cumulative write operations and write
// latency (microseconds) from $collStats.
func writeStats(t *testing.T, s *store.Store) map[string][2]int64 {
	t.Helper()
	ctx := context.Background()
	names, err := s.Database().ListCollectionNames(ctx, bson.M{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][2]int64{}
	for _, name := range names {
		cur, err := s.Database().Collection(name).Aggregate(ctx, []bson.M{{"$collStats": bson.M{"latencyStats": bson.M{}}}})
		if err != nil {
			continue
		}
		var rows []struct {
			LatencyStats struct {
				Writes struct {
					Ops     int64 `bson:"ops"`
					Latency int64 `bson:"latency"`
				} `bson:"writes"`
			} `bson:"latencyStats"`
		}
		if err := cur.All(ctx, &rows); err == nil && len(rows) > 0 {
			out[name] = [2]int64{rows[0].LatencyStats.Writes.Ops, rows[0].LatencyStats.Writes.Latency}
		}
	}
	return out
}

// writeConflicts reads MongoDB's count of write conflicts: two operations
// updating one document at once, one of them retried.
func writeConflicts(t *testing.T, s *store.Store) int64 {
	t.Helper()
	var st struct {
		Metrics struct {
			Operation struct {
				WriteConflicts int64 `bson:"writeConflicts"`
			} `bson:"operation"`
		} `bson:"metrics"`
	}
	if err := s.Client.Database("admin").RunCommand(context.Background(), bson.M{"serverStatus": 1}).Decode(&st); err != nil {
		return -1
	}
	return st.Metrics.Operation.WriteConflicts
}

func TestLoad(t *testing.T) {
	if os.Getenv("MIXDIVE_LOADTEST") == "" {
		t.Skip("set MIXDIVE_LOADTEST=1 to run the load test")
	}
	clients := envInt("MIXDIVE_LOADTEST_CLIENTS", 32)
	perClient := envInt("MIXDIVE_LOADTEST_REQUESTS", 200)
	projects := envInt("MIXDIVE_LOADTEST_PROJECTS", 4)
	parallel := envInt("MIXDIVE_LOADTEST_PARALLEL", worker.DrainParallel)

	r, s := testRouter(t)
	configure(t, s)
	keys := []string{"mx_server_test"}
	for i := 1; i < projects; i++ {
		key := fmt.Sprintf("mx_load_%d", i)
		addProject(t, s, testOrg, fmt.Sprintf("project-load-%d", i), fmt.Sprintf("app-load-%d", i), key)
		keys = append(keys, key)
	}
	srv := httptest.NewServer(r)
	defer srv.Close()
	hc := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: clients}}

	statsBefore, conflictsBefore := writeStats(t, s), writeConflicts(t, s)
	var (
		mu        sync.Mutex
		latencies []time.Duration
		events    int
		failures  int
		wg        sync.WaitGroup
	)
	start := time.Now()
	for c := 0; c < clients; c++ {
		wg.Add(1)
		go func(c int) {
			defer wg.Done()
			key := keys[c%len(keys)]
			for n := 0; n < perClient; n++ {
				path, body, ev, ua := loadRequest(c, n)
				req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Api-Key", key)
				req.Header.Set("User-Agent", ua)
				req.Header.Set("X-App-Version", "2.4.1")
				t0 := time.Now()
				resp, err := hc.Do(req)
				d := time.Since(t0)
				mu.Lock()
				if err != nil || resp.StatusCode != http.StatusAccepted {
					failures++
				} else {
					latencies = append(latencies, d)
					events += ev
				}
				mu.Unlock()
				if err == nil {
					resp.Body.Close()
				}
			}
		}(c)
	}
	wg.Wait()
	ingestTime := time.Since(start)

	ctx := context.Background()
	queued, _ := s.Database().Collection(store.ColIncomingEvents).CountDocuments(ctx, bson.M{"status": models.QueueWaiting})
	total := clients * perClient
	statsMid, conflictsMid := writeStats(t, s), writeConflicts(t, s)

	// Processing: everything the requests stored, as consecutive ticks
	// would work through it.
	drainStart := time.Now()
	w := worker.New(s, queue.New(s), testRegistry(s))
	processed, failed, err := w.Drain(ctx, time.Now().Add(20*time.Minute), parallel)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
	drainTime := time.Since(drainStart)
	statsAfter, conflictsAfter := writeStats(t, s), writeConflicts(t, s)

	if failures > 0 {
		t.Errorf("%d of %d requests were not answered 202", failures, total)
	}
	if failed > 0 {
		t.Errorf("%d queue items failed", failed)
	}
	if n, _ := s.Database().Collection(store.ColIncomingEvents).CountDocuments(ctx, bson.M{"status": bson.M{"$ne": models.QueueProcessed}}); n != 0 {
		t.Errorf("%d queue items not processed at the end", n)
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	pct := func(p float64) time.Duration {
		if len(latencies) == 0 {
			return 0
		}
		return latencies[int(float64(len(latencies)-1)*p)]
	}
	t.Logf("traffic: %d clients × %d requests over %d projects = %d requests, %d events", clients, perClient, projects, total, events)
	rate := float64(processed) / max(drainTime.Seconds(), 0.001)
	t.Logf("receiving: %.0f requests/s, all %d stored in %s; answer time p50 %s, p95 %s, p99 %s",
		float64(total)/ingestTime.Seconds(), queued, ingestTime.Round(time.Millisecond),
		pct(0.50).Round(time.Millisecond), pct(0.95).Round(time.Millisecond), pct(0.99).Round(time.Millisecond))
	t.Logf("processing: %d items in %s, %d at a time = %.0f items/s, about %.0f per minute tick",
		processed, drainTime.Round(time.Millisecond), parallel, rate, rate*tickBudgetSeconds)
	if conflictsBefore >= 0 && conflictsMid >= 0 && conflictsAfter >= 0 {
		t.Logf("write conflicts (two writes on one document at once): receiving %d, processing %d",
			conflictsMid-conflictsBefore, conflictsAfter-conflictsMid)
	}
	logWrites(t, "receiving", statsBefore, statsMid)
	logWrites(t, "processing", statsMid, statsAfter)
}

// tickBudgetSeconds is how long one minute tick processes (worker's
// tickBudget), for the per-tick estimate.
const tickBudgetSeconds = 50

// logWrites lists the database write time per collection between two
// readings, the most first.
func logWrites(t *testing.T, phase string, before, after map[string][2]int64) {
	type row struct {
		name     string
		ops, lat int64
	}
	var rows []row
	for name, a := range after {
		b := before[name]
		if ops := a[0] - b[0]; ops > 0 {
			rows = append(rows, row{name, ops, a[1] - b[1]})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].lat > rows[j].lat })
	t.Logf("database write time while %s (most first):", phase)
	for _, rw := range rows {
		t.Logf("  %-18s %8d writes  %8.1f s total  %6.2f ms each", rw.name, rw.ops,
			float64(rw.lat)/1e6, float64(rw.lat)/float64(rw.ops)/1000)
	}
}
