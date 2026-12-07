package demo_test

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mixdive/mixdive/demo"
)

// TestAskAnswersPreparedQuestions: a suggested question streams its
// prepared answer the way the real Ask streams a written one (start, the
// tools with their evidence, the text, done), every evidence card drawn
// from the sample; any other question gets the demo's own refusal.
func TestAskAnswersPreparedQuestions(t *testing.T) {
	srv, _ := newServer(t)
	cl, _ := login(t, srv, demo.DemoEmail)

	_, home := get(t, cl, srv.URL+"/api/home")
	suggestions, _ := home["suggestions"].([]any)
	if len(suggestions) < 3 {
		t.Fatalf("home suggestions = %v", home["suggestions"])
	}
	if ai, _ := home["ai"].(map[string]any); ai["demo"] != true || ai["configured"] != false {
		t.Errorf("home ai = %v, want the demo's prepared-answer state", home["ai"])
	}
	for _, q := range suggestions {
		res, err := cl.Post(srv.URL+"/api/ask", "application/json", strings.NewReader(`{"question":`+mustJSON(q)+`}`))
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("asking %q: %d %s", q, res.StatusCode, res.Header.Get("Content-Type"))
		}
		events := map[string]int{}
		var done map[string]any
		var text strings.Builder
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		event := ""
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
				events[event]++
			case strings.HasPrefix(line, "data: "):
				var v map[string]any
				_ = json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &v)
				if event == "text" {
					text.WriteString(v["text"].(string))
				}
				if event == "done" {
					done = v
				}
			}
		}
		res.Body.Close()
		if events["start"] != 1 || events["tool"] == 0 || events["tool"] != events["tool_done"] || events["text"] == 0 || done == nil {
			t.Fatalf("asking %q streamed %v", q, events)
		}
		if done["answer"] != text.String() || !strings.Contains(text.String(), "[[r1]]") {
			t.Errorf("asking %q: the streamed text and the stored answer differ, or carry no evidence", q)
		}
		cards := 0
		for _, r := range done["results"].([]any) {
			if ch, _ := r.(map[string]any)["chart"].(map[string]any); ch != nil {
				cards++
			}
		}
		if cards == 0 {
			t.Errorf("asking %q: no evidence card", q)
		}
		// The same answer opens from the team's list.
		code, got := get(t, cl, srv.URL+"/api/questions/"+done["id"].(string))
		if code != http.StatusOK || got["question"] != q {
			t.Errorf("opening %q: %d %v", q, code, got["question"])
		}
	}

	res, err := cl.Post(srv.URL+"/api/ask", "application/json", strings.NewReader(`{"question":"What is our churn?"}`))
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden || body["demo"] != true || body["error"] != demo.ReadOnlyAskMessage {
		t.Errorf("a free question: %d %v, want the demo's refusal", res.StatusCode, body)
	}
}

// TestSampleHasMemory: the sample company's timeline, knowledge and
// dashboard are there for the screens that show them — with a detected
// version waiting for a description and proposals waiting for a member —
// and the project nothing was sent to has none of it.
func TestSampleHasMemory(t *testing.T) {
	srv, _ := newServer(t)
	cl, ph := login(t, srv, demo.DemoEmail)

	_, tl := get(t, cl, srv.URL+"/api/timeline?days=90")
	entries, _ := tl["entries"].([]any)
	waiting, _ := tl["waiting"].([]any)
	series, _ := tl["series"].([]any)
	if len(entries) < 6 || len(series) != 90 {
		t.Fatalf("timeline: %d entries, %d days", len(entries), len(series))
	}
	kinds := map[string]bool{}
	for _, e := range entries {
		kinds[e.(map[string]any)["kind"].(string)] = true
	}
	for _, k := range []string{"release", "campaign", "pricing", "incident"} {
		if !kinds[k] {
			t.Errorf("the timeline has no %s", k)
		}
	}
	statuses := map[string]bool{}
	for _, e := range waiting {
		statuses[e.(map[string]any)["status"].(string)] = true
	}
	if !statuses["needs_description"] || !statuses["proposed"] {
		t.Errorf("waiting = %v, want a detected version and a proposal", statuses)
	}

	_, kn := get(t, cl, srv.URL+"/api/knowledge")
	if e, _ := kn["entries"].([]any); len(e) < 5 {
		t.Errorf("knowledge entries = %d", len(e))
	}
	if p, _ := kn["proposals"].([]any); len(p) != 1 {
		t.Errorf("knowledge proposals = %v", kn["proposals"])
	}

	_, dash := get(t, cl, srv.URL+"/api/dashboard")
	cards, _ := dash["cards"].([]any)
	if len(cards) < 3 {
		t.Fatalf("dashboard cards = %d", len(cards))
	}
	for _, c := range cards {
		if ch, _ := c.(map[string]any)["chart"].(map[string]any); ch == nil {
			t.Errorf("card %v draws nothing", c.(map[string]any)["title"])
		}
	}

	ph.project = emptyProjectId(t, cl, srv.URL)
	for path, key := range map[string]string{"/api/timeline": "entries", "/api/knowledge": "entries", "/api/dashboard": "cards", "/api/questions": "questions"} {
		_, body := get(t, cl, srv.URL+path)
		if list, _ := body[key].([]any); len(list) != 0 {
			t.Errorf("the empty project's %s has %d", path, len(list))
		}
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// emptyProjectId is the sample's second project, which nothing was sent to.
func emptyProjectId(t *testing.T, cl *http.Client, base string) string {
	t.Helper()
	_, me := get(t, cl, base+"/api/auth/me")
	for _, o := range me["organizations"].([]any) {
		for _, p := range o.(map[string]any)["projects"].([]any) {
			if id := p.(map[string]any)["id"].(string); id != storeId {
				return id
			}
		}
	}
	t.Fatal("no second project")
	return ""
}
