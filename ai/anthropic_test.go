package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const anthropicKey = "sk-ant-api03-SECRETSECRET"

var testTools = []ToolDef{
	{
		Name:        "event_totals",
		Description: "Totals of one event per day.",
		Schema:      json.RawMessage(`{"type":"object","properties":{"event":{"type":"string"},"days":{"type":"integer","minimum":1}},"required":["event"],"additionalProperties":false}`),
	},
	{
		Name:        "list_events",
		Description: "Every event the project received.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	},
}

func anthropicStart(input, created, read int) string {
	b, _ := json.Marshal(map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id": "msg_01", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": input, "cache_creation_input_tokens": created, "cache_read_input_tokens": read, "output_tokens": 1},
		},
	})
	return "message_start\n" + string(b)
}

const (
	thinkingStart = "content_block_start\n" + `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`
	thinkingSig   = "content_block_delta\n" + `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"EqQBCgIYAhIM1gbcDa9GJwZA2b3h+/sig=="}}`
	thinkingStop  = "content_block_stop\n" + `{"type":"content_block_stop","index":0}`
	messageStop   = "message_stop\n" + `{"type":"message_stop"}`
	ping          = "ping\n" + `{"type":"ping"}`
)

func textBlock(index int, parts ...string) []string {
	idx, _ := json.Marshal(index)
	ev := []string{"content_block_start\n" + `{"type":"content_block_start","index":` + string(idx) + `,"content_block":{"type":"text","text":""}}`}
	for _, p := range parts {
		pt, _ := json.Marshal(p)
		ev = append(ev, "content_block_delta\n"+`{"type":"content_block_delta","index":`+string(idx)+`,"delta":{"type":"text_delta","text":`+string(pt)+`}}`)
	}
	return append(ev, "content_block_stop\n"+`{"type":"content_block_stop","index":`+string(idx)+`}`)
}

func toolBlock(index int, id, name string, fragments ...string) []string {
	idx, _ := json.Marshal(index)
	ev := []string{"content_block_start\n" + `{"type":"content_block_start","index":` + string(idx) + `,"content_block":{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":{}}}`}
	for _, f := range fragments {
		ft, _ := json.Marshal(f)
		ev = append(ev, "content_block_delta\n"+`{"type":"content_block_delta","index":`+string(idx)+`,"delta":{"type":"input_json_delta","partial_json":`+string(ft)+`}}`)
	}
	return append(ev, "content_block_stop\n"+`{"type":"content_block_stop","index":`+string(idx)+`}`)
}

func messageDelta(stop string, output int) string {
	o, _ := json.Marshal(output)
	return "message_delta\n" + `{"type":"message_delta","delta":{"stop_reason":"` + stop + `","stop_sequence":null},"usage":{"output_tokens":` + string(o) + `}}`
}

func flat(groups ...any) []string {
	var out []string
	for _, g := range groups {
		switch v := g.(type) {
		case string:
			out = append(out, v)
		case []string:
			out = append(out, v...)
		}
	}
	return out
}

func TestAnthropicTextAnswer(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w, flat(
			anthropicStart(1200, 3000, 0),
			thinkingStart, thinkingSig, thinkingStop,
			ping,
			textBlock(1, "You had ", "42 signups ", "in the last 30 days."),
			messageDelta("end_turn", 85),
			messageStop,
		)...)
	})
	p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
	var chunks []string
	resp, err := p.Complete(context.Background(), Request{
		System:   "You answer questions.",
		Messages: []Message{{Role: RoleUser, Text: "How many signups?"}},
	}, collect(&chunks))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(chunks, "|"); got != "You had |42 signups |in the last 30 days." {
		t.Fatalf("streamed %q", got)
	}
	if resp.Message.Text != "You had 42 signups in the last 30 days." || resp.StopReason != StopEnd || resp.Model != "claude-opus-5-5" {
		t.Fatalf("response %+v", resp)
	}
	if resp.Usage != (Usage{InputTokens: 4200, OutputTokens: 85}) {
		t.Fatalf("usage %+v", resp.Usage)
	}
	if resp.Message.RawProvider != ProviderAnthropic || len(resp.Message.ToolCalls) != 0 {
		t.Fatalf("message %+v", resp.Message)
	}
	assertJSON(t, "raw", resp.Message.Raw, `[
		{"type":"thinking","thinking":"","signature":"EqQBCgIYAhIM1gbcDa9GJwZA2b3h+/sig=="},
		{"type":"text","text":"You had 42 signups in the last 30 days."}
	]`)

	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	r := reqs[0]
	if r.path != "/v1/messages" {
		t.Fatalf("path %s", r.path)
	}
	for k, want := range map[string]string{
		"X-Api-Key":         anthropicKey,
		"Anthropic-Version": "2026-10-21",
		"Anthropic-Beta":    "server-side-fallback-2026-07-01",
		"Content-Type":      "application/json",
	} {
		if got := r.header.Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}
	assertJSON(t, "request", r.body, `{
		"model":"claude-opus-5-5","max_tokens":16000,"stream":true,
		"system":[{"type":"text","text":"You answer questions.","cache_control":{"type":"ephemeral"}}],
		"messages":[{"role":"user","content":[{"type":"text","text":"How many signups?"}]}],
		"fallbacks":"default",
		"cache_control":{"type":"ephemeral"}
	}`)
}

func TestAnthropicParallelToolCallsAndFollowUp(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		if n == 0 {
			writeSSE(w, flat(
				anthropicStart(900, 0, 2900),
				thinkingStart, thinkingSig, thinkingStop,
				textBlock(1, "Let me check both."),
				toolBlock(2, "toolu_01A", "event_totals", "", `{"event": "sig`, `nup", "days": 30}`),
				toolBlock(3, "toolu_01B", "list_events"),
				messageDelta("tool_use", 140),
				messageStop,
			)...)
			return
		}
		writeSSE(w, flat(anthropicStart(300, 0, 3800), textBlock(0, "42 signups."), messageDelta("end_turn", 20), messageStop)...)
	})
	p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
	history := []Message{{Role: RoleUser, Text: "How many signups?"}}
	resp, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: history, Tools: testTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != StopToolUse || resp.Usage != (Usage{InputTokens: 900, OutputTokens: 140, CacheReadTokens: 2900}) {
		t.Fatalf("stop %s usage %+v", resp.StopReason, resp.Usage)
	}
	calls := resp.Message.ToolCalls
	if len(calls) != 2 || calls[0].Id != "toolu_01A" || calls[0].Name != "event_totals" || calls[1].Id != "toolu_01B" || calls[1].Name != "list_events" {
		t.Fatalf("calls %+v", calls)
	}
	assertJSON(t, "input 0", calls[0].Input, `{"event":"signup","days":30}`)
	assertJSON(t, "input 1", calls[1].Input, `{}`)
	wantRaw := `[
		{"type":"thinking","thinking":"","signature":"EqQBCgIYAhIM1gbcDa9GJwZA2b3h+/sig=="},
		{"type":"text","text":"Let me check both."},
		{"type":"tool_use","id":"toolu_01A","name":"event_totals","input":{"event":"signup","days":30}},
		{"type":"tool_use","id":"toolu_01B","name":"list_events","input":{}}
	]`
	assertJSON(t, "raw", resp.Message.Raw, wantRaw)

	history = append(history, resp.Message, Message{Role: RoleUser, ToolResults: []ToolResult{
		{CallId: "toolu_01A", Name: "event_totals", Content: `{"total":42}`},
		{CallId: "toolu_01B", Name: "list_events", Content: "the events module is disabled", IsError: true},
	}})
	resp2, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: history, Tools: testTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Message.Text != "42 signups." || resp2.StopReason != StopEnd {
		t.Fatalf("second answer %+v", resp2)
	}

	body := f.requests()[1].body
	// The assistant turn goes back byte for byte, signature included.
	if !bytes.Contains(body, resp.Message.Raw) {
		t.Fatalf("raw not replayed verbatim:\n%s\nin\n%s", resp.Message.Raw, body)
	}
	assertJSON(t, "follow-up request", body, `{
		"model":"claude-opus-5-5","max_tokens":16000,"stream":true,
		"system":[{"type":"text","text":"You answer questions.","cache_control":{"type":"ephemeral"}}],
		"tools":[
			{"name":"event_totals","description":"Totals of one event per day.","input_schema":{"type":"object","properties":{"event":{"type":"string"},"days":{"type":"integer","minimum":1}},"required":["event"],"additionalProperties":false}},
			{"name":"list_events","description":"Every event the project received.","input_schema":{"type":"object","properties":{},"additionalProperties":false}}
		],
		"messages":[
			{"role":"user","content":[{"type":"text","text":"How many signups?"}]},
			{"role":"assistant","content":`+wantRaw+`},
			{"role":"user","content":[
				{"type":"tool_result","tool_use_id":"toolu_01A","content":"{\"total\":42}"},
				{"type":"tool_result","tool_use_id":"toolu_01B","content":"the events module is disabled","is_error":true}
			]}
		],
		"fallbacks":"default",
		"cache_control":{"type":"ephemeral"}
	}`)
}

func TestAnthropicGatewayGetsNoBetaFeatures(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w, flat(anthropicStart(10, 0, 0), textBlock(0, "ok"), messageDelta("end_turn", 1), messageStop)...)
	})
	p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey, BaseURL: f.srv.URL + "/v1/"}, nil)
	if _, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Tools: testTools[:1], MaxTokens: 500}, nil); err != nil {
		t.Fatal(err)
	}
	r := f.requests()[0]
	if r.path != "/v1/messages" || r.header.Get("Anthropic-Beta") != "" {
		t.Fatalf("path %s beta %q", r.path, r.header.Get("Anthropic-Beta"))
	}
	// Without a system prompt the breakpoint sits on the last tool.
	assertJSON(t, "request", r.body, `{
		"model":"claude-opus-5-5","max_tokens":500,"stream":true,
		"tools":[{"name":"event_totals","description":"Totals of one event per day.","input_schema":{"type":"object","properties":{"event":{"type":"string"},"days":{"type":"integer","minimum":1}},"required":["event"],"additionalProperties":false},"cache_control":{"type":"ephemeral"}}],
		"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}]
	}`)
}

func TestAnthropicErrorStatus(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeError(w, 401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key: `+anthropicKey+`"},"request_id":"req_011"}`)
	})
	p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
	_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
	ae := asAPIError(t, err)
	if ae.Provider != ProviderAnthropic || ae.Status != 401 || ae.Retryable {
		t.Fatalf("error %+v", ae)
	}
	if ae.Message != "invalid x-api-key: [key]" || strings.Contains(err.Error(), anthropicKey) {
		t.Fatalf("message %q", err.Error())
	}
	if n := len(f.requests()); n != 1 {
		t.Fatalf("a 401 was sent %d times", n)
	}
}

func TestAnthropicRetriesOnceBeforeText(t *testing.T) {
	overloaded := `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`
	t.Run("status", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			if n == 0 {
				w.Header().Set("Retry-After", "1")
				writeError(w, 529, overloaded)
				return
			}
			writeSSE(w, flat(anthropicStart(10, 0, 0), textBlock(0, "ok"), messageDelta("end_turn", 1), messageStop)...)
		})
		p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if err != nil || resp.Message.Text != "ok" || len(f.requests()) != 2 {
			t.Fatalf("resp %+v err %v requests %d", resp, err, len(f.requests()))
		}
	})
	t.Run("gives up after one retry", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeError(w, 500, `{"type":"error","error":{"type":"api_error","message":"Internal server error"}}`)
		})
		p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		ae := asAPIError(t, err)
		if ae.Status != 500 || !ae.Retryable || ae.Message != "Internal server error" || len(f.requests()) != 2 {
			t.Fatalf("error %+v after %d requests", ae, len(f.requests()))
		}
	})
	t.Run("stream error before text", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			if n == 0 {
				writeSSE(w, anthropicStart(10, 0, 0), "error\n"+overloaded)
				return
			}
			writeSSE(w, flat(anthropicStart(10, 0, 0), textBlock(0, "ok"), messageDelta("end_turn", 1), messageStop)...)
		})
		p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if err != nil || resp.Message.Text != "ok" || len(f.requests()) != 2 {
			t.Fatalf("resp %+v err %v requests %d", resp, err, len(f.requests()))
		}
	})
	t.Run("never after text", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeSSE(w, flat(anthropicStart(10, 0, 0), textBlock(0, "Half an ans"), "error\n"+overloaded)...)
		})
		p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
		var chunks []string
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, collect(&chunks))
		ae := asAPIError(t, err)
		if ae.Status != 529 || !ae.Retryable || len(f.requests()) != 1 || strings.Join(chunks, "") != "Half an ans" {
			t.Fatalf("error %+v requests %d chunks %q", ae, len(f.requests()), chunks)
		}
	})
	t.Run("stream cut short", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			if n == 0 {
				writeSSE(w, anthropicStart(10, 0, 0))
				return
			}
			writeSSE(w, flat(anthropicStart(10, 0, 0), textBlock(0, "ok"), messageDelta("end_turn", 1), messageStop)...)
		})
		p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
		resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if err != nil || resp.Message.Text != "ok" || len(f.requests()) != 2 {
			t.Fatalf("resp %+v err %v requests %d", resp, err, len(f.requests()))
		}
	})
}

func TestAnthropicRefusal(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w, flat(
			anthropicStart(500, 0, 0),
			textBlock(0, "I can help with part of this"),
			toolBlock(1, "toolu_01C", "event_totals", `{"ev`),
			"message_delta\n"+`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":"cyber"}},"usage":{"output_tokens":12}}`,
			messageStop,
		)...)
	})
	p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Tools: testTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != StopRefusal || len(resp.Message.ToolCalls) != 0 {
		t.Fatalf("stop %s calls %+v", resp.StopReason, resp.Message.ToolCalls)
	}
	assertJSON(t, "raw", resp.Message.Raw, `[{"type":"text","text":"I can help with part of this"}]`)
}

func TestAnthropicMidAnswerFallback(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w, flat(
			anthropicStart(500, 0, 0),
			thinkingStart, thinkingSig, thinkingStop,
			textBlock(1, "Looking at "),
			toolBlock(2, "toolu_01D", "event_totals", `{"event":"signup"}`),
			"content_block_start\n"+`{"type":"content_block_start","index":3,"content_block":{"type":"fallback","from":{"model":"claude-opus-5-5"},"to":{"model":"claude-opus-4-8"}}}`,
			"content_block_stop\n"+`{"type":"content_block_stop","index":3}`,
			textBlock(4, "the signups."),
			messageDelta("end_turn", 30),
			messageStop,
		)...)
	})
	p := mustNew(t, Settings{Provider: ProviderAnthropic, Model: "claude-opus-5-5", APIKey: anthropicKey}, f.client())
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Tools: testTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != StopEnd || len(resp.Message.ToolCalls) != 0 || resp.Message.Text != "Looking at the signups." {
		t.Fatalf("response %+v", resp)
	}
	// Before the fallback marker only text is kept for the replay.
	assertJSON(t, "raw", resp.Message.Raw, `[
		{"type":"text","text":"Looking at "},
		{"type":"fallback","from":{"model":"claude-opus-5-5"},"to":{"model":"claude-opus-4-8"}},
		{"type":"text","text":"the signups."}
	]`)
}

func TestAnthropicRebuildsOtherProvidersTurns(t *testing.T) {
	msgs := anthropicMessages([]Message{
		{Role: RoleUser, Text: "q"},
		{Role: RoleAssistant, Text: "checking", ToolCalls: []ToolCall{{Id: "call:1", Name: "list_events"}},
			Raw: json.RawMessage(`{"role":"model","parts":[]}`), RawProvider: ProviderGemini},
		{Role: RoleUser, ToolResults: []ToolResult{{CallId: "call:1", Content: "[]"}}},
		{Role: RoleUser, Text: "and?"},
		{Role: RoleAssistant},
	})
	b, _ := json.Marshal(msgs)
	assertJSON(t, "messages", b, `[
		{"role":"user","content":[{"type":"text","text":"q"}]},
		{"role":"assistant","content":[{"type":"text","text":"checking"},{"type":"tool_use","id":"call_1","name":"list_events","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"[]"},{"type":"text","text":"and?"}]}
	]`)
}
