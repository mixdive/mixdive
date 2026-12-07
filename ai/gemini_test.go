package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const geminiKey = "AIzaSySECRETSECRET"

var geminiTools = append(append([]ToolDef(nil), testTools...), ToolDef{
	Name:        "find_users",
	Description: "Users whose profile matches.",
	Schema: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"properties":{
		"data":{"type":"object","description":"Equality filters on profile fields."},
		"sort":{"type":"string","enum":["last_seen","events"],"default":"events"},
		"limit":{"type":["integer","null"],"minimum":1,"maximum":25,"format":"uint8"},
		"since":{"type":"string","format":"date"}
	}}`),
})

func gemChunk(parts string, finish string, usage string) string {
	f := ""
	if finish != "" {
		f = `,"finishReason":"` + finish + `"`
	}
	u := ""
	if usage != "" {
		u = `,"usageMetadata":` + usage
	}
	return `{"candidates":[{"content":{"parts":` + parts + `,"role":"model"},"index":0` + f + `}]` + u + `,"modelVersion":"gemini-3-pro","responseId":"r1"}`
}

func TestGeminiTextAnswer(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w,
			gemChunk(`[{"text":"You had "}]`, "", `{"promptTokenCount":100,"candidatesTokenCount":2,"totalTokenCount":102}`),
			gemChunk(`[{"text":"42 signups."}]`, "", `{"promptTokenCount":100,"candidatesTokenCount":5,"totalTokenCount":105}`),
			gemChunk(`[{"text":"","thoughtSignature":"CiQBVKhc7xSIG=="}]`, "STOP", `{"promptTokenCount":100,"candidatesTokenCount":8,"thoughtsTokenCount":40,"cachedContentTokenCount":60,"totalTokenCount":148}`),
		)
	})
	p := mustNew(t, Settings{Provider: ProviderGemini, Model: "models/gemini-3-pro", APIKey: geminiKey}, f.client())
	var chunks []string
	resp, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: []Message{{Role: RoleUser, Text: "How many signups?"}}}, collect(&chunks))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(chunks, "|") != "You had |42 signups." || resp.Message.Text != "You had 42 signups." {
		t.Fatalf("chunks %q text %q", chunks, resp.Message.Text)
	}
	if resp.StopReason != StopEnd || resp.Model != "gemini-3-pro" || resp.Usage != (Usage{InputTokens: 40, OutputTokens: 48, CacheReadTokens: 60}) {
		t.Fatalf("response %+v", resp)
	}
	if resp.Message.RawProvider != ProviderGemini {
		t.Fatalf("raw provider %q", resp.Message.RawProvider)
	}
	assertJSON(t, "raw", resp.Message.Raw, `{"role":"model","parts":[{"text":"You had 42 signups."},{"text":"","thoughtSignature":"CiQBVKhc7xSIG=="}]}`)
	r := f.requests()[0]
	if r.path != "/v1beta/models/gemini-3-pro:streamGenerateContent" || r.query.Get("alt") != "sse" {
		t.Fatalf("path %s query %v", r.path, r.query)
	}
	if r.header.Get("X-Goog-Api-Key") != geminiKey || strings.Contains(r.path+r.query.Encode(), geminiKey) {
		t.Fatalf("key not in the header only")
	}
	assertJSON(t, "request", r.body, `{
		"systemInstruction":{"parts":[{"text":"You answer questions."}]},
		"contents":[{"role":"user","parts":[{"text":"How many signups?"}]}],
		"generationConfig":{"maxOutputTokens":16000}
	}`)
}

func TestGeminiParallelCallsAndFollowUp(t *testing.T) {
	calls := `[{"functionCall":{"name":"event_totals","args":{"event":"signup","days":30}},"thoughtSignature":"SIG1"},{"functionCall":{"name":"find_users","args":{"data":"{\"plan\":\"pro\"}","limit":5}}}]`
	f := newFake(t, func(w http.ResponseWriter, n int) {
		if n == 0 {
			writeSSE(w, gemChunk(calls, "STOP", `{"promptTokenCount":300,"candidatesTokenCount":20,"totalTokenCount":320}`))
			return
		}
		writeSSE(w, gemChunk(`[{"text":"42 signups, 3 on Pro."}]`, "STOP", ""))
	})
	p := mustNew(t, Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: geminiKey}, f.client())
	history := []Message{{Role: RoleUser, Text: "How many signups, and who is on Pro?"}}
	resp, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: history, Tools: geminiTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tc := resp.Message.ToolCalls
	if resp.StopReason != StopToolUse || len(tc) != 2 || tc[0].Name != "event_totals" || tc[1].Name != "find_users" {
		t.Fatalf("response %+v", resp)
	}
	if !strings.HasPrefix(tc[0].Id, "gemini_") || !strings.HasSuffix(tc[0].Id, "_0") || !strings.HasSuffix(tc[1].Id, "_1") {
		t.Fatalf("ids %q %q", tc[0].Id, tc[1].Id)
	}
	// The same turn always yields the same ids.
	var parts []json.RawMessage
	_ = json.Unmarshal([]byte(calls), &parts)
	for i := range parts {
		parts[i] = compactJSON(parts[i])
	}
	if r2 := geminiResponse("m", "STOP", false, Usage{}, parts, &textSink{}, nil); r2.Message.ToolCalls[0].Id != tc[0].Id {
		t.Fatalf("ids not stable: %q vs %q", r2.Message.ToolCalls[0].Id, tc[0].Id)
	}
	assertJSON(t, "input 0", tc[0].Input, `{"event":"signup","days":30}`)
	// The JSON-in-a-string argument comes back as an object.
	assertJSON(t, "input 1", tc[1].Input, `{"data":{"plan":"pro"},"limit":5}`)
	assertJSON(t, "raw", resp.Message.Raw, `{"role":"model","parts":`+calls+`}`)

	// Results arrive in the other order; they go back in call order.
	history = append(history, resp.Message, Message{Role: RoleUser, ToolResults: []ToolResult{
		{CallId: tc[1].Id, Name: "find_users", Content: "no such field: plan", IsError: true},
		{CallId: tc[0].Id, Name: "event_totals", Content: `{"total":42}`},
	}})
	resp2, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: history, Tools: geminiTools}, nil)
	if err != nil || resp2.Message.Text != "42 signups, 3 on Pro." {
		t.Fatalf("second answer %+v %v", resp2, err)
	}
	assertJSON(t, "follow-up request", f.requests()[1].body, `{
		"systemInstruction":{"parts":[{"text":"You answer questions."}]},
		"contents":[
			{"role":"user","parts":[{"text":"How many signups, and who is on Pro?"}]},
			{"role":"model","parts":`+calls+`},
			{"role":"user","parts":[
				{"functionResponse":{"name":"event_totals","response":{"output":{"total":42}}}},
				{"functionResponse":{"name":"find_users","response":{"error":"no such field: plan"}}}
			]}
		],
		"tools":[{"functionDeclarations":[
			{"name":"event_totals","description":"Totals of one event per day.","parameters":{"type":"object","properties":{"event":{"type":"string"},"days":{"type":"integer","minimum":1}},"required":["event"]}},
			{"name":"list_events","description":"Every event the project received."},
			{"name":"find_users","description":"Users whose profile matches.","parameters":{"type":"object","properties":{
				"data":{"type":"string","description":"Equality filters on profile fields. Write it as a JSON object."},
				"sort":{"type":"string","enum":["last_seen","events"]},
				"limit":{"type":"integer","nullable":true,"minimum":1,"maximum":25},
				"since":{"type":"string"}
			}}}
		]}],
		"generationConfig":{"maxOutputTokens":16000}
	}`)
}

func TestGeminiNativeCallIds(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		if n == 0 {
			writeSSE(w, gemChunk(`[{"functionCall":{"id":"fc_7","name":"list_events","args":{}}}]`, "STOP", ""))
			return
		}
		writeSSE(w, gemChunk(`[{"text":"done"}]`, "STOP", ""))
	})
	p := mustNew(t, Settings{Provider: ProviderGemini, Model: "gemini-2.5-flash", APIKey: geminiKey}, f.client())
	history := []Message{{Role: RoleUser, Text: "q"}}
	resp, err := p.Complete(context.Background(), Request{Messages: history, Tools: testTools}, nil)
	if err != nil || len(resp.Message.ToolCalls) != 1 || resp.Message.ToolCalls[0].Id != "fc_7" {
		t.Fatalf("response %+v %v", resp, err)
	}
	history = append(history, resp.Message, Message{Role: RoleUser, ToolResults: []ToolResult{{CallId: "fc_7", Content: "[]"}}})
	if _, err := p.Complete(context.Background(), Request{Messages: history, Tools: testTools}, nil); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Contents []geminiContent `json:"contents"`
	}
	_ = json.Unmarshal(f.requests()[1].body, &body)
	assertJSON(t, "function response", body.Contents[2].Parts[0], `{"functionResponse":{"id":"fc_7","name":"list_events","response":{"output":[]}}}`)
}

func TestGeminiRebuildsOtherProvidersTurns(t *testing.T) {
	c := newGemini(Settings{Model: "gemini-3-pro"}, "https://generativelanguage.googleapis.com", endpoint{})
	contents := c.contents([]Message{
		{Role: RoleUser, Text: "q"},
		{Role: RoleAssistant, Text: "checking", ToolCalls: []ToolCall{{Id: "toolu_1", Name: "list_events", Input: json.RawMessage(`{}`)}},
			Raw: json.RawMessage(`[{"type":"text","text":"checking"}]`), RawProvider: ProviderAnthropic},
		{Role: RoleUser, ToolResults: []ToolResult{{CallId: "toolu_1", Content: "not json"}}},
	})
	b, _ := json.Marshal(contents)
	assertJSON(t, "contents", b, `[
		{"role":"user","parts":[{"text":"q"}]},
		{"role":"model","parts":[{"text":"checking"},{"functionCall":{"name":"list_events","args":{}},"thoughtSignature":"skip_thought_signature_validator"}]},
		{"role":"user","parts":[{"functionResponse":{"name":"list_events","response":{"output":"not json"}}}]}
	]`)
}

func TestGeminiErrors(t *testing.T) {
	t.Run("status", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeError(w, 400, `[{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"API_KEY_INVALID"}]}}]`)
		})
		p := mustNew(t, Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: geminiKey}, f.client())
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		ae := asAPIError(t, err)
		if ae.Status != 400 || ae.Retryable || ae.Message != "API key not valid. Please pass a valid API key." || len(f.requests()) != 1 {
			t.Fatalf("error %+v", ae)
		}
	})
	t.Run("unavailable retried", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			if n == 0 {
				writeError(w, 503, `{"error":{"code":503,"message":"The model is overloaded. Please try again later.","status":"UNAVAILABLE"}}`)
				return
			}
			writeSSE(w, gemChunk(`[{"text":"ok"}]`, "STOP", ""))
		})
		p := mustNew(t, Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: geminiKey}, f.client())
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if err != nil || resp.Message.Text != "ok" || len(f.requests()) != 2 {
			t.Fatalf("resp %+v err %v", resp, err)
		}
	})
}

func TestGeminiRefusal(t *testing.T) {
	t.Run("safety finish", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeSSE(w, gemChunk(`[{"text":"I can"},{"functionCall":{"name":"list_events","args":{}}}]`, "SAFETY", ""))
		})
		p := mustNew(t, Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: geminiKey}, f.client())
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Tools: testTools}, nil)
		if err != nil || resp.StopReason != StopRefusal || len(resp.Message.ToolCalls) != 0 {
			t.Fatalf("resp %+v err %v", resp, err)
		}
		assertJSON(t, "raw", resp.Message.Raw, `{"role":"model","parts":[{"text":"I can"}]}`)
	})
	t.Run("blocked prompt", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeSSE(w, `{"promptFeedback":{"blockReason":"PROHIBITED_CONTENT"},"usageMetadata":{"promptTokenCount":12,"totalTokenCount":12},"modelVersion":"gemini-3-pro"}`)
		})
		p := mustNew(t, Settings{Provider: ProviderGemini, Model: "gemini-3-pro", APIKey: geminiKey}, f.client())
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if err != nil || resp.StopReason != StopRefusal || resp.Message.Raw != nil || resp.Usage.InputTokens != 12 {
			t.Fatalf("resp %+v err %v", resp, err)
		}
	})
}

func TestGeminiSchema(t *testing.T) {
	got, paths := geminiSchema(json.RawMessage(`{
		"type":"object",
		"$defs":{"range":{"type":"object","properties":{"from":{"type":"string","format":"date-time"},"to":{"type":"string"}},"additionalProperties":false}},
		"properties":{
			"range":{"$ref":"#/$defs/range","description":"Days to read."},
			"kind":{"oneOf":[{"const":"a"},{"type":"null"}]},
			"level":{"type":"integer","enum":[1,2,3]},
			"tags":{"type":"array","items":{"type":"object","additionalProperties":true}},
			"any":{}
		},
		"required":["range","missing"]
	}`))
	assertJSON(t, "schema", got, `{
		"type":"object",
		"properties":{
			"range":{"type":"object","description":"Days to read.","properties":{"from":{"type":"string","format":"date-time"},"to":{"type":"string"}}},
			"kind":{"type":"string","enum":["a"],"nullable":true},
			"level":{"type":"integer","description":"One of: 1, 2, 3."},
			"tags":{"type":"array","items":{"type":"string","description":"Write it as a JSON object."}},
			"any":{"type":"string"}
		},
		"required":["range"]
	}`)
	if len(paths) != 1 || strings.Join(paths[0], ".") != "tags.[]" {
		t.Fatalf("paths %q", paths)
	}
	fixed := geminiFixArgs(json.RawMessage(`{"tags":["{\"a\":1}","not json"]}`), paths)
	assertJSON(t, "fixed", fixed, `{"tags":[{"a":1},"not json"]}`)
	if s, _ := geminiSchema(json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)); s != nil {
		t.Fatalf("empty object kept: %s", s)
	}
}
