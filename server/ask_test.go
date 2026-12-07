package server

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// scriptedModel is an OpenAI-compatible endpoint that answers each request
// with the next scripted turn and records what it was sent. No test calls a
// real model.
type scriptedModel struct {
	mu       sync.Mutex
	turns    []string // each a list of SSE data lines joined by "\n"
	received []string
	srv      *httptest.Server
}

func newScriptedModel(t *testing.T, turns ...string) *scriptedModel {
	m := &scriptedModel{turns: turns}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		n := len(m.received)
		m.received = append(m.received, string(body))
		m.mu.Unlock()
		if n >= len(m.turns) {
			http.Error(w, `{"error":{"message":"no more turns"}}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, line := range strings.Split(m.turns[n], "\n") {
			io.WriteString(w, "data: "+line+"\n\n")
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func modelChunk(delta, finish string) string {
	f := "null"
	if finish != "" {
		f = `"` + finish + `"`
	}
	return `{"id":"c1","object":"chat.completion.chunk","created":1,"model":"local-model","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + f + `}]}`
}

func toolTurn(id, name, args string) string {
	argsJSON, _ := json.Marshal(args)
	return strings.Join([]string{
		modelChunk(`{"role":"assistant","content":null,"tool_calls":[{"index":0,"id":"`+id+`","type":"function","function":{"name":"`+name+`","arguments":`+string(argsJSON)+`}}]}`, ""),
		modelChunk(`{}`, "tool_calls"),
		`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"local-model","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":50,"total_tokens":1050}}`,
		"[DONE]",
	}, "\n")
}

func textTurn(text string) string {
	t, _ := json.Marshal(text)
	return strings.Join([]string{
		modelChunk(`{"role":"assistant","content":`+string(t)+`}`, ""),
		modelChunk(`{}`, "stop"),
		`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"local-model","choices":[],"usage":{"prompt_tokens":1200,"completion_tokens":40,"total_tokens":1240}}`,
		"[DONE]",
	}, "\n")
}

// sseEvents reads a Server-Sent Events body into its events, in order.
func sseEvents(t *testing.T, body io.Reader) []struct {
	name string
	data map[string]any
} {
	t.Helper()
	var out []struct {
		name string
		data map[string]any
	}
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	name := ""
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "event: "); ok {
			name = v
		}
		if v, ok := strings.CutPrefix(line, "data: "); ok {
			var d map[string]any
			_ = json.Unmarshal([]byte(v), &d)
			out = append(out, struct {
				name string
				data map[string]any
			}{name, d})
		}
	}
	return out
}

// TestAskAnswersWithTools runs Ask end to end against a scripted model:
// the model reads the confirmed knowledge in its instructions, calls a tool
// that runs on this server's data, proposes a knowledge entry, and writes
// an answer whose evidence card comes from the tool, not the text. The
// question is saved, the proposal waits for a member, the month's usage
// counts it, and no request to the model carries the key-less provider's
// settings of another project's data.
func TestAskAnswersWithTools(t *testing.T) {
	r, s, a, b, _ := isolationFixture(t)
	ctx := context.Background()
	model := newScriptedModel(t,
		toolTurn("call_1", "query_events", `{"events":["purchase"],"days":30}`),
		toolTurn("call_2", "propose_entry", `{"memory":"knowledge","kind":"definition","title":"Buyer","text":"Someone who purchased"}`),
		textTurn("Purchases were **2** in the last 30 days.\n\n[[r1]]\n\nThe definition waits for a member."),
	)
	// Without a provider, Ask says so.
	rec := callIn(r, a.project, http.MethodPost, "/api/ask", a.owner, `{"question":"How many purchases?"}`)
	if ev := sseEvents(t, rec.Body); len(ev) != 1 || ev[0].name != "error" || ev[0].data["code"] != "not_configured" {
		t.Fatalf("Ask with no provider: %v", ev)
	}
	// A confirmed definition every answer reads.
	if rec := callIn(r, a.project, http.MethodPost, "/api/knowledge", a.owner,
		`{"kind":"definition","title":"Purchase","body":"KNOWLEDGEMARK a completed checkout"}`); rec.Code != http.StatusCreated {
		t.Fatalf("knowledge: %d %s", rec.Code, rec.Body)
	}
	if rec := callIn(r, "", http.MethodPut, "/api/server/ai", a.owner,
		`{"provider":"openai_compatible","model":"local-model","base_url":"`+model.srv.URL+`/v1","monthly_limit_usd":50}`); rec.Code != http.StatusOK {
		t.Fatalf("saving the provider: %d %s", rec.Code, rec.Body)
	}

	rec = callIn(r, a.project, http.MethodPost, "/api/ask", a.owner, `{"question":"How many purchases?"}`)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("Ask: %d %s", rec.Code, rec.Header())
	}
	events := sseEvents(t, rec.Body)
	names := []string{}
	for _, e := range events {
		names = append(names, e.name)
	}
	last := events[len(events)-1]
	if events[0].name != "start" || last.name != "done" {
		t.Fatalf("stream = %v", names)
	}
	done := last.data
	if done["status"] != "done" || !strings.Contains(done["answer"].(string), "[[r1]]") {
		t.Fatalf("answer: %v", done)
	}
	results := done["results"].([]any)
	if len(results) != 2 {
		t.Fatalf("results = %v", results)
	}
	r1 := results[0].(map[string]any)
	if r1["tool"] != "query_events" || r1["chart"] == nil || r1["error"] != "" {
		t.Errorf("r1 = %v", r1)
	}

	// What the model was sent: the rules, the confirmed knowledge, the
	// tools, and the tool's result computed on this project only.
	model.mu.Lock()
	sent := strings.Join(model.received, "\n")
	model.mu.Unlock()
	if !strings.Contains(sent, "KNOWLEDGEMARK") {
		t.Error("the confirmed knowledge did not reach the model")
	}
	for _, leak := range []string{b.secret, "SECRETCHARLIE"} {
		if strings.Contains(sent, leak) {
			t.Errorf("the model was sent %q of another project", leak)
		}
	}

	// Saved, the proposal waiting, the usage counted.
	d := s.Data(store.Scope{ProjectId: a.project})
	if n, _ := d.C(store.ColQuestions).CountDocuments(ctx, bson.M{"status": "done", "text": "How many purchases?"}); n != 1 {
		t.Errorf("saved questions = %d", n)
	}
	var prop models.KnowledgeEntry
	if err := d.C(store.ColKnowledge).FindOne(ctx, bson.M{"title": "Buyer"}).Decode(&prop); err != nil ||
		prop.Status != models.EntryProposed || prop.Source != models.SourceAsk {
		t.Errorf("the proposal: %+v %v", prop, err)
	}
	u, _ := s.AIUsageOf(ctx, store.MonthKey(prop.CreatedAt))
	if u.Questions != 1 || u.Unpriced != 1 || u.InputTokens == 0 {
		t.Errorf("usage = %+v", u)
	}
	// A confirmation makes it memory, in the confirmer's name.
	if rec := callIn(r, a.project, http.MethodPatch, "/api/knowledge/"+prop.Id, a.owner, `{"confirm":true}`); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"status":"confirmed"`) {
		t.Errorf("confirming: %d %s", rec.Code, rec.Body)
	}

	// Pinning the evidence card, and the dashboard re-running its tool.
	qid := done["id"].(string)
	if rec := callIn(r, a.project, http.MethodPost, "/api/pins", a.owner, `{"question_id":"`+qid+`","result_id":"r1"}`); rec.Code != http.StatusCreated {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body)
	}
	if rec := callIn(r, a.project, http.MethodPost, "/api/pins", a.owner, `{"question_id":"`+qid+`","result_id":"r2"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("pinning a proposal: %d, want 400", rec.Code)
	}
	rec = callIn(r, a.project, http.MethodGet, "/api/dashboard", a.owner, "")
	var dash struct {
		Cards []struct {
			Tool  string         `json:"tool"`
			Chart map[string]any `json:"chart"`
		} `json:"cards"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &dash)
	drawn := false
	for _, c := range dash.Cards {
		drawn = drawn || (c.Tool == "query_events" && c.Chart != nil)
	}
	if !drawn {
		t.Errorf("the pinned card was not re-run: %s", rec.Body)
	}

	// The key is never answered, and the spending limit stops Ask.
	rec = callIn(r, "", http.MethodPut, "/api/server/ai", a.owner, `{"api_key":"sk-SECRETKEY12345678"}`)
	if strings.Contains(rec.Body.String(), "SECRETKEY") || !strings.Contains(rec.Body.String(), `"key_hint":"…5678"`) {
		t.Errorf("the saved key came back: %s", rec.Body)
	}
	if _, err := s.Platform(store.ColAIUsage).UpdateOne(ctx, bson.M{"_id": u.Id}, bson.M{"$set": bson.M{"usd": 60}}); err != nil {
		t.Fatal(err)
	}
	rec = callIn(r, a.project, http.MethodPost, "/api/ask", a.owner, `{"question":"And today?"}`)
	if ev := sseEvents(t, rec.Body); len(ev) != 1 || ev[0].data["code"] != "limit_reached" {
		t.Errorf("Ask over the limit: %v", ev)
	}
	// Members may ask, but Settings → AI stays the owners' and admins'.
	member := signIn(t, s, models.RoleMember)
	if rec := callIn(r, "", http.MethodGet, "/api/server/ai", member, ""); rec.Code != http.StatusNotFound {
		t.Errorf("a member reading Settings → AI: %d, want 404", rec.Code)
	}
}
