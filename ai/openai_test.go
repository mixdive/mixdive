package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

const openAIKey = "sk-proj-SECRETSECRET"

func chunk(model, delta, finish string) string {
	f := "null"
	if finish != "" {
		f = `"` + finish + `"`
	}
	return `{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1795875487,"model":"` + model + `","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + f + `}]}`
}

const usageChunk = `{"id":"chatcmpl-1","object":"chat.completion.chunk","created":1795875487,"model":"gpt-5.1","choices":[],"usage":{"prompt_tokens":120,"completion_tokens":30,"total_tokens":150,"prompt_tokens_details":{"cached_tokens":100}}}`

func TestOpenAITextAnswerDropsReasoning(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w,
			chunk("gpt-5.1", `{"role":"assistant","content":""}`, ""),
			chunk("gpt-5.1", `{"content":"","reasoning":"The user wants"}`, ""),
			chunk("gpt-5.1", `{"reasoning_content":" the signup count."}`, ""),
			chunk("gpt-5.1", `{"content":"<thi"}`, ""),
			chunk("gpt-5.1", `{"content":"nk>secret plan</th"}`, ""),
			chunk("gpt-5.1", `{"content":"ink>\n\nYou had "}`, ""),
			chunk("gpt-5.1", `{"content":"42 signups <"}`, ""),
			chunk("gpt-5.1", `{"content":"3 days ago."}`, ""),
			chunk("gpt-5.1", `{}`, "stop"),
			usageChunk,
			"[DONE]",
		)
	})
	p := mustNew(t, Settings{Provider: ProviderOpenAI, Model: "gpt-5.1", APIKey: openAIKey}, f.client())
	var chunks []string
	resp, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: []Message{{Role: RoleUser, Text: "How many signups?"}}}, collect(&chunks))
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(chunks, "")
	if all != "You had 42 signups <3 days ago." || resp.Message.Text != all {
		t.Fatalf("streamed %q, text %q", all, resp.Message.Text)
	}
	if strings.Contains(all, "secret") || strings.Contains(all, "user wants") {
		t.Fatalf("reasoning leaked: %q", all)
	}
	if resp.StopReason != StopEnd || resp.Model != "gpt-5.1" || resp.Usage != (Usage{InputTokens: 20, OutputTokens: 30, CacheReadTokens: 100}) {
		t.Fatalf("response %+v", resp)
	}
	r := f.requests()[0]
	if r.path != "/v1/chat/completions" || r.header.Get("Authorization") != "Bearer "+openAIKey {
		t.Fatalf("path %s auth %q", r.path, r.header.Get("Authorization"))
	}
	assertJSON(t, "request", r.body, `{
		"model":"gpt-5.1",
		"messages":[{"role":"system","content":"You answer questions."},{"role":"user","content":"How many signups?"}],
		"stream":true,"stream_options":{"include_usage":true},
		"max_completion_tokens":16000
	}`)
}

func TestOpenAIParallelToolCallsAndFollowUp(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		if n == 0 {
			writeSSE(w,
				chunk("gpt-5.1", `{"role":"assistant","content":null,"tool_calls":[{"index":0,"id":"call_A","type":"function","function":{"name":"event_totals","arguments":""}}]}`, ""),
				chunk("gpt-5.1", `{"tool_calls":[{"index":0,"function":{"arguments":"{\"event\":"}}]}`, ""),
				chunk("gpt-5.1", `{"tool_calls":[{"index":1,"id":"call_B","type":"function","function":{"name":"list_events","arguments":""}}]}`, ""),
				chunk("gpt-5.1", `{"tool_calls":[{"index":0,"function":{"arguments":"\"signup\",\"days\":30}"}}]}`, ""),
				chunk("gpt-5.1", `{"tool_calls":[{"index":1,"function":{"arguments":"{}"}}]}`, ""),
				chunk("gpt-5.1", `{}`, "tool_calls"),
				usageChunk,
				"[DONE]",
			)
			return
		}
		writeSSE(w, chunk("gpt-5.1", `{"content":"42 signups."}`, ""), chunk("gpt-5.1", `{}`, "stop"), "[DONE]")
	})
	p := mustNew(t, Settings{Provider: ProviderOpenAI, Model: "gpt-5.1", APIKey: openAIKey}, f.client())
	history := []Message{{Role: RoleUser, Text: "How many signups?"}}
	resp, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: history, Tools: testTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := resp.Message.ToolCalls
	if resp.StopReason != StopToolUse || len(calls) != 2 || calls[0].Id != "call_A" || calls[1].Id != "call_B" || calls[1].Name != "list_events" {
		t.Fatalf("stop %s calls %+v", resp.StopReason, calls)
	}
	assertJSON(t, "input 0", calls[0].Input, `{"event":"signup","days":30}`)
	assertJSON(t, "input 1", calls[1].Input, `{}`)

	history = append(history, resp.Message, Message{Role: RoleUser, ToolResults: []ToolResult{
		{CallId: "call_A", Name: "event_totals", Content: `{"total":42}`},
		{CallId: "call_B", Name: "list_events", Content: "the events module is disabled", IsError: true},
	}})
	if _, err := p.Complete(context.Background(), Request{System: "You answer questions.", Messages: history, Tools: testTools}, nil); err != nil {
		t.Fatal(err)
	}
	assertJSON(t, "follow-up request", f.requests()[1].body, `{
		"model":"gpt-5.1",
		"messages":[
			{"role":"system","content":"You answer questions."},
			{"role":"user","content":"How many signups?"},
			{"role":"assistant","content":null,"tool_calls":[
				{"id":"call_A","type":"function","function":{"name":"event_totals","arguments":"{\"event\":\"signup\",\"days\":30}"}},
				{"id":"call_B","type":"function","function":{"name":"list_events","arguments":"{}"}}
			]},
			{"role":"tool","tool_call_id":"call_A","content":"{\"total\":42}"},
			{"role":"tool","tool_call_id":"call_B","content":"Error: the events module is disabled"}
		],
		"tools":[
			{"type":"function","function":{"name":"event_totals","description":"Totals of one event per day.","parameters":{"type":"object","properties":{"event":{"type":"string"},"days":{"type":"integer","minimum":1}},"required":["event"],"additionalProperties":false}}},
			{"type":"function","function":{"name":"list_events","description":"Every event the project received.","parameters":{"type":"object","properties":{},"additionalProperties":false}}}
		],
		"stream":true,"stream_options":{"include_usage":true},
		"max_completion_tokens":16000
	}`)
}

func TestOpenAICompatible(t *testing.T) {
	// Ollama's shape: a whole tool call in one chunk, finish "stop".
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w,
			chunk("qwen3", `{"role":"assistant","content":"","reasoning":"The user"}`, ""),
			chunk("qwen3", `{"content":"","tool_calls":[{"id":"call_ue5n29i4","index":0,"type":"function","function":{"name":"list_events","arguments":"{}"}}]}`, ""),
			chunk("qwen3", `{"content":"","tool_calls":[{"id":"call_x","index":1,"type":"function","function":{"name":"event_totals","arguments":"{event: signup}"}}]}`, ""),
			chunk("qwen3", `{}`, "stop"),
			"[DONE]",
		)
	})
	p := mustNew(t, Settings{Provider: ProviderOpenAICompatible, Model: "qwen3", BaseURL: f.srv.URL + "/v1"}, nil)
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Tools: testTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != StopToolUse || len(resp.Message.ToolCalls) != 2 || resp.Usage != (Usage{}) || resp.Model != "qwen3" {
		t.Fatalf("response %+v", resp)
	}
	// Broken arguments reach the tool wrapped, so it refuses them by name.
	assertJSON(t, "broken input", resp.Message.ToolCalls[1].Input, `{"invalid_json_arguments":"{event: signup}"}`)
	r := f.requests()[0]
	if r.header.Get("Authorization") != "" {
		t.Fatalf("keyless server got %q", r.header.Get("Authorization"))
	}
	// No output limit unless the request sets one.
	if strings.Contains(string(r.body), "max_tokens") || strings.Contains(string(r.body), "max_completion_tokens") {
		t.Fatalf("limit sent: %s", r.body)
	}
}

func TestOpenAIErrors(t *testing.T) {
	t.Run("rate limit retried once", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeError(w, 429, `{"error":{"message":"Rate limit reached for key `+openAIKey+` in organization org-1.","type":"requests","param":null,"code":"rate_limit_exceeded"}}`)
		})
		p := mustNew(t, Settings{Provider: ProviderOpenAI, Model: "gpt-5.1", APIKey: openAIKey}, f.client())
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		ae := asAPIError(t, err)
		if ae.Status != 429 || !ae.Retryable || len(f.requests()) != 2 {
			t.Fatalf("error %+v after %d requests", ae, len(f.requests()))
		}
		if strings.Contains(err.Error(), openAIKey) || ae.Message != "Rate limit reached for key [key] in organization org-1." {
			t.Fatalf("message %q", ae.Message)
		}
	})
	t.Run("bad request not retried", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeError(w, 400, `{"error":{"message":"Unsupported parameter: 'max_tokens'.","type":"invalid_request_error","param":"max_tokens","code":"unsupported_parameter"}}`)
		})
		p := mustNew(t, Settings{Provider: ProviderOpenAI, Model: "o9", APIKey: openAIKey}, f.client())
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		ae := asAPIError(t, err)
		if ae.Status != 400 || ae.Retryable || ae.Message != "Unsupported parameter: 'max_tokens'." || len(f.requests()) != 1 {
			t.Fatalf("error %+v after %d requests", ae, len(f.requests()))
		}
	})
	t.Run("plain text body", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			w.WriteHeader(404)
			io.WriteString(w, "404 page not found\n")
		})
		p := mustNew(t, Settings{Provider: ProviderOpenAICompatible, Model: "m", BaseURL: f.srv.URL}, nil)
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if ae := asAPIError(t, err); ae.Status != 404 || ae.Message != "404 page not found" {
			t.Fatalf("error %+v", ae)
		}
	})
	t.Run("error inside the stream", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, n int) {
			writeSSE(w, `{"error":{"message":"The server had an error while processing your request.","type":"server_error"}}`)
		})
		p := mustNew(t, Settings{Provider: ProviderOpenAI, Model: "gpt-5.1", APIKey: openAIKey}, f.client())
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if ae := asAPIError(t, err); ae.Status != 500 || !ae.Retryable || len(f.requests()) != 2 {
			t.Fatalf("error %+v after %d requests", ae, len(f.requests()))
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		p := mustNew(t, Settings{Provider: ProviderOpenAICompatible, Model: "m", BaseURL: "http://127.0.0.1:1/v1"}, nil)
		_, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, nil)
		if ae := asAPIError(t, err); ae.Status != 0 || !ae.Retryable || !strings.Contains(ae.Message, "refused") {
			t.Fatalf("error %+v", ae)
		}
	})
}

func TestOpenAIRefusal(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		writeSSE(w,
			chunk("gpt-5.1", `{"role":"assistant","content":"I can"}`, ""),
			chunk("gpt-5.1", `{"tool_calls":[{"index":0,"id":"call_A","type":"function","function":{"name":"event_totals","arguments":"{\"ev"}}]}`, ""),
			chunk("gpt-5.1", `{}`, "content_filter"),
			"[DONE]",
		)
	})
	p := mustNew(t, Settings{Provider: ProviderOpenAI, Model: "gpt-5.1", APIKey: openAIKey}, f.client())
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}, Tools: testTools}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != StopRefusal || len(resp.Message.ToolCalls) != 0 {
		t.Fatalf("response %+v", resp)
	}
}

func TestOpenAINonStreamingServer(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, n int) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		io.WriteString(w, `{"id":"x","model":"local","choices":[{"index":0,"message":{"role":"assistant","content":"<think>hmm</think>Hello."},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`)
	})
	p := mustNew(t, Settings{Provider: ProviderOpenAICompatible, Model: "local", BaseURL: f.srv.URL}, nil)
	var chunks []string
	resp, err := p.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}, collect(&chunks))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Message.Text != "Hello." || strings.Join(chunks, "") != "Hello." || resp.Usage != (Usage{InputTokens: 5, OutputTokens: 3}) {
		t.Fatalf("response %+v chunks %q", resp, chunks)
	}
}

func TestThinkFilter(t *testing.T) {
	cases := []struct {
		chunks []string
		want   string
	}{
		{[]string{"plain answer"}, "plain answer"},
		{[]string{"<think>a</think>b"}, "b"},
		{[]string{"<", "t", "h", "i", "n", "k", ">", "x", "<", "/", "think", ">", "\n\nok"}, "ok"},
		{[]string{"a < b and <thin", "g>"}, "a < b and <thing>"},
		{[]string{"one", "<think>never closed"}, "one"},
		{[]string{"x<think>y</think>z<think>w</think>!"}, "xz!"},
		{[]string{"ends with <th"}, "ends with <th"},
	}
	for _, c := range cases {
		sink := &textSink{}
		f := thinkFilter{sink: sink}
		for _, ch := range c.chunks {
			f.feed(ch)
		}
		f.flush()
		if got := string(sink.text); got != c.want {
			t.Errorf("%q: got %q, want %q", c.chunks, got, c.want)
		}
	}
}
