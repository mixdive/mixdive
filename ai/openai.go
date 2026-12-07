package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// openAIClient speaks Chat Completions: OpenAI itself, and every server
// that copies its API (Ollama, vLLM, LM Studio, OpenRouter, Azure OpenAI).
type openAIClient struct {
	provider string
	model    string
	url      string
	key      string
	// azure servers take the key in an "api-key" header.
	azure bool
	ep    endpoint
}

func newOpenAI(s Settings, base string, ep endpoint) *openAIClient {
	azure := false
	if u, err := url.Parse(base); err == nil {
		h := strings.ToLower(u.Hostname())
		azure = strings.HasSuffix(h, ".openai.azure.com") || strings.HasSuffix(h, ".cognitiveservices.azure.com")
	}
	return &openAIClient{
		provider: s.Provider,
		model:    s.Model,
		url:      joinURL(base, "/chat/completions"),
		key:      s.APIKey,
		azure:    azure,
		ep:       ep,
	}
}

func (c *openAIClient) Name() string  { return c.provider }
func (c *openAIClient) Model() string { return c.model }

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    *string          `json:"content"` // null on an assistant turn that only calls tools
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallId string           `json:"tool_call_id,omitempty"`
}

type openAIToolCall struct {
	Id       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type openAIRequest struct {
	Model         string          `json:"model"`
	Messages      []openAIMessage `json:"messages"`
	Tools         []openAITool    `json:"tools,omitempty"`
	Stream        bool            `json:"stream"`
	StreamOptions struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
	MaxCompletionTokens int `json:"max_completion_tokens,omitempty"`
	MaxTokens           int `json:"max_tokens,omitempty"`
}

// buildRequest renders a neutral request as Chat Completions.
//
// OpenAI gets max_completion_tokens (its reasoning models refuse
// max_tokens), defaulting to the agent's limit. A compatible server gets
// max_tokens, and only when the request sets one: servers such as vLLM
// refuse a limit larger than what is left of their context window, which
// for a small local model can be less than the agent's default.
func (c *openAIClient) buildRequest(req Request) openAIRequest {
	out := openAIRequest{Model: c.model, Stream: true, Messages: openAIMessages(req.System, req.Messages)}
	out.StreamOptions.IncludeUsage = true
	if c.provider == ProviderOpenAI {
		out.MaxCompletionTokens = req.MaxTokens
		if out.MaxCompletionTokens <= 0 {
			out.MaxCompletionTokens = defaultMaxTokens
		}
	} else if req.MaxTokens > 0 {
		out.MaxTokens = req.MaxTokens
	}
	for _, t := range req.Tools {
		var tool openAITool
		tool.Type = "function"
		tool.Function.Name = t.Name
		tool.Function.Description = t.Description
		tool.Function.Parameters = objectSchema(t.Schema)
		out.Tools = append(out.Tools, tool)
	}
	return out
}

// openAIMessages renders the conversation. Assistant turns are rebuilt
// from the neutral fields (Chat Completions has nothing a replay would
// need beyond them); each tool result becomes its own "tool" message.
func openAIMessages(system string, msgs []Message) []openAIMessage {
	str := func(s string) *string { return &s }
	var out []openAIMessage
	if system != "" {
		out = append(out, openAIMessage{Role: "system", Content: str(system)})
	}
	for _, m := range msgs {
		if m.Role == RoleAssistant {
			if m.Text == "" && len(m.ToolCalls) == 0 {
				continue
			}
			am := openAIMessage{Role: "assistant"}
			if m.Text != "" || len(m.ToolCalls) == 0 {
				am.Content = str(m.Text)
			}
			for _, tc := range m.ToolCalls {
				var call openAIToolCall
				call.Id = tc.Id
				call.Type = "function"
				call.Function.Name = tc.Name
				call.Function.Arguments = string(objectJSON(tc.Input))
				am.ToolCalls = append(am.ToolCalls, call)
			}
			out = append(out, am)
			continue
		}
		for _, r := range m.ToolResults {
			content := r.Content
			if r.IsError {
				content = "Error: " + content
			}
			out = append(out, openAIMessage{Role: "tool", ToolCallId: r.CallId, Content: str(content)})
		}
		if m.Text != "" {
			out = append(out, openAIMessage{Role: "user", Content: str(m.Text)})
		}
	}
	return out
}

func (c *openAIClient) Complete(ctx context.Context, req Request, onText func(string)) (*Response, error) {
	body, err := marshalJSON(c.buildRequest(req))
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("Accept", "text/event-stream")
	if c.key != "" {
		if c.azure {
			header.Set("api-key", c.key)
		} else {
			header.Set("Authorization", "Bearer "+c.key)
		}
	}
	return withRetry(ctx, func(ctx context.Context) (*Response, bool, time.Duration, error) {
		s, after, err := c.ep.post(ctx, c.url, header, body)
		if err != nil {
			return nil, false, after, err
		}
		defer s.Close()
		sink := &textSink{onText: onText}
		var resp *Response
		if mt, _, _ := mime.ParseMediaType(s.resp.Header.Get("Content-Type")); mt == "application/json" {
			// A server that ignored "stream" answers with one JSON object.
			resp, err = c.readWhole(s, sink)
		} else {
			resp, err = c.read(s, sink)
		}
		return resp, sink.streamed, 0, err
	})
}

// openAIError is the error object OpenAI-style servers send, in an error
// body or inside a stream.
type openAIError struct {
	Message string          `json:"message"`
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
}

func (e *openAIError) toAPIError(provider, secret string) *APIError {
	var code int
	var word string
	if json.Unmarshal(e.Code, &code) != nil {
		_ = json.Unmarshal(e.Code, &word)
	}
	kind := e.Type
	if kind == "" || kind == "error" {
		kind = word
	}
	return streamError(provider, kind, code, e.Message, secret)
}

type openAIUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	PromptTokensDetails *struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

// usage reports cached prompt tokens apart from the rest of the input.
func (u *openAIUsage) usage() Usage {
	if u == nil {
		return Usage{}
	}
	cached := 0
	if u.PromptTokensDetails != nil {
		cached = u.PromptTokensDetails.CachedTokens
	}
	if cached > u.PromptTokens {
		cached = u.PromptTokens
	}
	return Usage{InputTokens: u.PromptTokens - cached, OutputTokens: u.CompletionTokens, CacheReadTokens: cached}
}

type openAIDeltaCall struct {
	Index    *int   `json:"index"`
	Id       string `json:"id"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type openAIChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content   string            `json:"content"`
			Refusal   string            `json:"refusal"`
			ToolCalls []openAIDeltaCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *openAIUsage `json:"usage"`
	Error *openAIError `json:"error"`
}

// openAITurn assembles one streamed turn.
type openAITurn struct {
	model   string
	finish  string
	refusal bool
	usage   *openAIUsage
	calls   []*openAICall
	byIndex map[int]*openAICall
	think   thinkFilter
}

type openAICall struct {
	id   string
	name string
	args []byte          // the arguments string, as fragments arrive
	obj  json.RawMessage // arguments a server sent as an object
}

// addCalls merges streamed tool call fragments: by index when the server
// sends one, else by id, else onto the last call.
func (t *openAITurn) addCalls(deltas []openAIDeltaCall) {
	if t.byIndex == nil {
		t.byIndex = map[int]*openAICall{}
	}
	for _, d := range deltas {
		var call *openAICall
		switch {
		case d.Index != nil:
			call = t.byIndex[*d.Index]
			if call == nil {
				call = &openAICall{}
				t.byIndex[*d.Index] = call
				t.calls = append(t.calls, call)
			}
		case d.Id != "":
			for _, c := range t.calls {
				if c.id == d.Id {
					call = c
				}
			}
		case len(t.calls) > 0:
			call = t.calls[len(t.calls)-1]
		}
		if call == nil {
			call = &openAICall{}
			t.calls = append(t.calls, call)
		}
		if call.id == "" {
			call.id = d.Id
		}
		if call.name == "" {
			call.name = d.Function.Name
		}
		a := d.Function.Arguments
		var frag string
		switch {
		case len(a) == 0 || string(a) == "null":
		case json.Unmarshal(a, &frag) == nil:
			call.args = append(call.args, frag...)
		case isJSONObject(a):
			call.obj = compactJSON(a)
		}
	}
}

func (c *openAIClient) read(s *stream, sink *textSink) (*Response, error) {
	sr := newSSEReader(s)
	t := &openAITurn{think: thinkFilter{sink: sink}}
	done := false
	for !done {
		ev, err := sr.Next()
		if err == io.EOF {
			if t.finish == "" {
				return nil, s.endedEarly()
			}
			break
		}
		if err != nil {
			return nil, s.readError(err)
		}
		if ev.Done() {
			done = true
			continue
		}
		if strings.TrimSpace(ev.Data) == "" {
			continue
		}
		var ch openAIChunk
		if err := json.Unmarshal([]byte(ev.Data), &ch); err != nil {
			return nil, &APIError{Provider: c.provider, Message: "the answer could not be read: " + err.Error()}
		}
		if ch.Error != nil {
			return nil, ch.Error.toAPIError(c.provider, c.key)
		}
		if ch.Model != "" {
			t.model = ch.Model
		}
		if ch.Usage != nil {
			t.usage = ch.Usage
		}
		if len(ch.Choices) == 0 {
			continue
		}
		ch0 := ch.Choices[0]
		t.think.feed(ch0.Delta.Content)
		if ch0.Delta.Refusal != "" {
			t.refusal = true
		}
		t.addCalls(ch0.Delta.ToolCalls)
		if ch0.FinishReason != "" {
			t.finish = ch0.FinishReason
		}
	}
	return c.response(t, sink), nil
}

// readWhole reads a non-streamed answer.
func (c *openAIClient) readWhole(s *stream, sink *textSink) (*Response, error) {
	b, err := io.ReadAll(io.LimitReader(s, maxEventBytes))
	if err != nil {
		return nil, s.readError(err)
	}
	var whole struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string            `json:"content"`
				Refusal   string            `json:"refusal"`
				ToolCalls []openAIDeltaCall `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *openAIUsage `json:"usage"`
		Error *openAIError `json:"error"`
	}
	if err := json.Unmarshal(b, &whole); err != nil {
		return nil, &APIError{Provider: c.provider, Message: "the answer could not be read: " + err.Error()}
	}
	if whole.Error != nil {
		return nil, whole.Error.toAPIError(c.provider, c.key)
	}
	t := &openAITurn{model: whole.Model, usage: whole.Usage, think: thinkFilter{sink: sink}}
	if len(whole.Choices) > 0 {
		ch := whole.Choices[0]
		for i := range ch.Message.ToolCalls {
			n := i
			ch.Message.ToolCalls[i].Index = &n
		}
		t.think.feed(ch.Message.Content)
		t.refusal = ch.Message.Refusal != ""
		t.addCalls(ch.Message.ToolCalls)
		t.finish = ch.FinishReason
	}
	return c.response(t, sink), nil
}

func (c *openAIClient) response(t *openAITurn, sink *textSink) *Response {
	t.think.flush()
	resp := &Response{
		Message: Message{Role: RoleAssistant, Text: string(sink.text)},
		Usage:   t.usage.usage(),
		Model:   t.model,
	}
	if resp.Model == "" {
		resp.Model = c.model
	}
	for i, call := range t.calls {
		if call.name == "" {
			continue
		}
		id := call.id
		if id == "" {
			id = fmt.Sprintf("call_%d", i)
		}
		resp.Message.ToolCalls = append(resp.Message.ToolCalls, ToolCall{Id: id, Name: call.name, Input: call.input()})
	}
	switch t.finish {
	case "length":
		resp.StopReason = StopMaxTokens
	case "content_filter":
		resp.StopReason = StopRefusal
	default:
		resp.StopReason = StopEnd
		if t.refusal {
			resp.StopReason = StopRefusal
		} else if len(resp.Message.ToolCalls) > 0 {
			resp.StopReason = StopToolUse
		}
	}
	if resp.StopReason != StopToolUse {
		// Calls cut off by the output limit or a filter may be incomplete,
		// and must not run.
		resp.Message.ToolCalls = nil
	}
	return resp
}

// input returns the call's arguments as a JSON object. Arguments that are
// not one (local models sometimes write broken JSON) are wrapped so the
// tool refuses them by name and the model sees what it sent.
func (c *openAICall) input() json.RawMessage {
	if len(c.obj) > 0 {
		return c.obj
	}
	a := strings.TrimSpace(string(c.args))
	if a == "" {
		return json.RawMessage("{}")
	}
	if isJSONObject([]byte(a)) {
		return compactJSON([]byte(a))
	}
	return mustJSON(map[string]string{"invalid_json_arguments": a})
}

// thinkFilter passes answer text through to a sink, dropping the
// reasoning some local models write inline between <think> and </think>.
// Tags split across chunks are held back until they can be told apart from
// text. Leading whitespace of the answer is dropped too, since reasoning
// models tend to open with blank lines.
type thinkFilter struct {
	sink    *textSink
	inThink bool
	pending string
}

const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

func (f *thinkFilter) feed(s string) {
	if s == "" {
		return
	}
	s = f.pending + s
	f.pending = ""
	for s != "" {
		if f.inThink {
			i := strings.Index(s, thinkClose)
			if i < 0 {
				f.pending = partialSuffix(s, thinkClose)
				return
			}
			s = s[i+len(thinkClose):]
			f.inThink = false
			continue
		}
		i := strings.Index(s, thinkOpen)
		if i < 0 {
			p := partialSuffix(s, thinkOpen)
			f.out(s[:len(s)-len(p)])
			f.pending = p
			return
		}
		f.out(s[:i])
		s = s[i+len(thinkOpen):]
		f.inThink = true
	}
}

// flush releases text held back at the end of the answer; an unclosed
// <think> block is dropped.
func (f *thinkFilter) flush() {
	if !f.inThink {
		f.out(f.pending)
	}
	f.pending = ""
}

func (f *thinkFilter) out(s string) {
	if len(f.sink.text) == 0 {
		s = strings.TrimLeft(s, " \t\r\n")
	}
	f.sink.emit(s)
}

// partialSuffix returns the longest suffix of s that is a proper prefix of
// tag: the start of a tag that may complete in the next chunk.
func partialSuffix(s, tag string) string {
	for n := min(len(tag)-1, len(s)); n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return s[len(s)-n:]
		}
	}
	return ""
}
