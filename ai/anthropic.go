package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// The Messages API version every request sends. On this version the API
// rejects temperature, top_p and top_k, so none is ever sent.
const anthropicVersion = "2026-10-21"

// anthropicFallbackBeta enables "fallbacks": "default": when a safety
// classifier declines a request, the API answers it with the model
// Anthropic recommends for that kind of decline instead of returning the
// refusal.
const anthropicFallbackBeta = "server-side-fallback-2026-07-01"

// defaultMaxTokens is the output limit when a request sets none. Thinking
// counts toward it.
const defaultMaxTokens = 16000

type anthropicClient struct {
	model string
	url   string
	key   string
	// direct is true when requests go to Anthropic itself rather than a
	// gateway; only then are the server-side fallback and automatic
	// caching of the conversation turned on, which a gateway may reject.
	direct bool
	ep     endpoint
}

func newAnthropic(s Settings, base string, ep endpoint) *anthropicClient {
	def, _ := Info(ProviderAnthropic)
	url := joinURL(base, "/v1/messages")
	if strings.HasSuffix(strings.TrimRight(base, "/"), "/v1") {
		url = joinURL(base, "/messages")
	}
	return &anthropicClient{
		model:  s.Model,
		url:    url,
		key:    s.APIKey,
		direct: strings.TrimRight(base, "/") == def.DefaultBaseURL,
		ep:     ep,
	}
}

func (c *anthropicClient) Name() string  { return ProviderAnthropic }
func (c *anthropicClient) Model() string { return c.model }

// anthropicHasFallback reports the models the server-side fallback is
// documented for. Older models never decline through a classifier, and
// the Haiku line has no fallback model.
func anthropicHasFallback(model string) bool {
	for _, p := range []string{"claude-opus-5", "claude-fable-5", "claude-sonnet-5-5", "claude-mythos-5"} {
		if strings.HasPrefix(model, p) {
			return true
		}
	}
	return false
}

type anthropicCache struct {
	Type string `json:"type"`
}

type anthropicSystem struct {
	Type         string          `json:"type"`
	Text         string          `json:"text"`
	CacheControl *anthropicCache `json:"cache_control,omitempty"`
}

type anthropicTool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"input_schema"`
	CacheControl *anthropicCache `json:"cache_control,omitempty"`
}

type anthropicMessage struct {
	Role    string            `json:"role"`
	Content []json.RawMessage `json:"content"`
}

type anthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	Stream    bool               `json:"stream"`
	System    []anthropicSystem  `json:"system,omitempty"`
	Tools     []anthropicTool    `json:"tools,omitempty"`
	Messages  []anthropicMessage `json:"messages"`
	Fallbacks string             `json:"fallbacks,omitempty"`
	// CacheControl at the top level caches the conversation up to its
	// last block, so each step of a tool loop reads the previous steps
	// from the cache.
	CacheControl *anthropicCache `json:"cache_control,omitempty"`
}

// buildRequest renders a neutral request in the Messages API's shape.
//
// No thinking, sampling or tool_choice field is sent: the current models
// think adaptively when the field is absent, reject sampling parameters
// and forced tool choice, and "auto" is the default. The system prompt
// (or, without one, the last tool) carries a cache breakpoint so the tools
// and system prefix is read from the cache on every step of a tool loop.
func (c *anthropicClient) buildRequest(req Request) anthropicRequest {
	ephemeral := &anthropicCache{Type: "ephemeral"}
	out := anthropicRequest{
		Model:     c.model,
		MaxTokens: req.MaxTokens,
		Stream:    true,
		Messages:  anthropicMessages(req.Messages),
	}
	if out.MaxTokens <= 0 {
		out.MaxTokens = defaultMaxTokens
	}
	for _, t := range req.Tools {
		out.Tools = append(out.Tools, anthropicTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: objectSchema(t.Schema),
		})
	}
	if req.System != "" {
		out.System = []anthropicSystem{{Type: "text", Text: req.System, CacheControl: ephemeral}}
	} else if n := len(out.Tools); n > 0 {
		out.Tools[n-1].CacheControl = ephemeral
	}
	if c.direct {
		out.CacheControl = ephemeral
		if anthropicHasFallback(c.model) {
			out.Fallbacks = "default"
		}
	}
	return out
}

// anthropicMessages renders the conversation. An assistant turn this
// provider wrote is replayed from Raw exactly as it came (thinking blocks
// and their signatures included); any other turn is built from the
// neutral fields. Consecutive turns of the same role are merged, and turns
// left without content are dropped, since the API refuses both.
func anthropicMessages(msgs []Message) []anthropicMessage {
	var out []anthropicMessage
	for _, m := range msgs {
		var blocks []json.RawMessage
		role := "user"
		if m.Role == RoleAssistant {
			role = "assistant"
			blocks = anthropicAssistantBlocks(m)
		} else {
			for _, r := range m.ToolResults {
				b := map[string]any{"type": "tool_result", "tool_use_id": anthropicId(r.CallId)}
				if r.Content != "" {
					b["content"] = r.Content
				}
				if r.IsError {
					b["is_error"] = true
				}
				blocks = append(blocks, mustJSON(b))
			}
			if m.Text != "" {
				blocks = append(blocks, mustJSON(map[string]any{"type": "text", "text": m.Text}))
			}
		}
		if len(blocks) == 0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, blocks...)
			continue
		}
		out = append(out, anthropicMessage{Role: role, Content: blocks})
	}
	return out
}

func anthropicAssistantBlocks(m Message) []json.RawMessage {
	if m.RawProvider == ProviderAnthropic && len(m.Raw) > 0 {
		var blocks []json.RawMessage
		if json.Unmarshal(m.Raw, &blocks) == nil {
			return blocks
		}
	}
	var blocks []json.RawMessage
	if m.Text != "" {
		blocks = append(blocks, mustJSON(map[string]any{"type": "text", "text": m.Text}))
	}
	for _, tc := range m.ToolCalls {
		blocks = append(blocks, mustJSON(map[string]any{
			"type":  "tool_use",
			"id":    anthropicId(tc.Id),
			"name":  tc.Name,
			"input": objectJSON(tc.Input),
		}))
	}
	return blocks
}

// anthropicId keeps a tool call id within the characters the API accepts
// (letters, digits, "_" and "-"), so ids another provider minted still
// pair a tool_use with its tool_result.
func anthropicId(id string) string {
	if id == "" {
		return "call"
	}
	b := []byte(id)
	for i, ch := range b {
		ok := ch == '_' || ch == '-' || (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		if !ok {
			b[i] = '_'
		}
	}
	return string(b)
}

func (c *anthropicClient) Complete(ctx context.Context, req Request, onText func(string)) (*Response, error) {
	body, err := marshalJSON(c.buildRequest(req))
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("x-api-key", c.key)
	header.Set("anthropic-version", anthropicVersion)
	header.Set("Accept", "text/event-stream")
	if c.direct && anthropicHasFallback(c.model) {
		header.Set("anthropic-beta", anthropicFallbackBeta)
	}
	return withRetry(ctx, func(ctx context.Context) (*Response, bool, time.Duration, error) {
		s, after, err := c.ep.post(ctx, c.url, header, body)
		if err != nil {
			return nil, false, after, err
		}
		defer s.Close()
		sink := &textSink{onText: onText}
		resp, err := c.read(s, sink)
		return resp, sink.streamed, 0, err
	})
}

// anthropicUsage holds a usage object; nil fields were absent.
type anthropicUsage struct {
	InputTokens   *int `json:"input_tokens"`
	OutputTokens  *int `json:"output_tokens"`
	CacheCreation *int `json:"cache_creation_input_tokens"`
	CacheRead     *int `json:"cache_read_input_tokens"`
}

func (u *anthropicUsage) merge(o *anthropicUsage) {
	if o == nil {
		return
	}
	if o.InputTokens != nil {
		u.InputTokens = o.InputTokens
	}
	if o.OutputTokens != nil {
		u.OutputTokens = o.OutputTokens
	}
	if o.CacheCreation != nil {
		u.CacheCreation = o.CacheCreation
	}
	if o.CacheRead != nil {
		u.CacheRead = o.CacheRead
	}
}

// usage folds cache writes into InputTokens (they are input the request
// paid for) and reports cache reads apart.
func (u anthropicUsage) usage() Usage {
	v := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	return Usage{
		InputTokens:     v(u.InputTokens) + v(u.CacheCreation),
		OutputTokens:    v(u.OutputTokens),
		CacheReadTokens: v(u.CacheRead),
	}
}

type anthropicEvent struct {
	Type    string `json:"type"`
	Message *struct {
		Model string          `json:"model"`
		Usage *anthropicUsage `json:"usage"`
	} `json:"message"`
	Index        int             `json:"index"`
	ContentBlock json.RawMessage `json:"content_block"`
	Delta        *struct {
		Type        string          `json:"type"`
		Text        string          `json:"text"`
		PartialJSON string          `json:"partial_json"`
		Thinking    string          `json:"thinking"`
		Signature   string          `json:"signature"`
		Citation    json.RawMessage `json:"citation"`
		StopReason  string          `json:"stop_reason"`
	} `json:"delta"`
	Usage *anthropicUsage `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// anthropicBlock is one content block being assembled from the stream.
type anthropicBlock struct {
	fields    map[string]json.RawMessage // as content_block_start gave it
	typ       string
	text      []byte
	thinking  []byte
	signature []byte
	partial   []byte
	citations []json.RawMessage
}

// final renders the block as the non-streaming API would have returned it.
// ok is false for a tool call whose input is not a complete JSON object.
func (b *anthropicBlock) final() (json.RawMessage, bool) {
	f := make(map[string]json.RawMessage, len(b.fields)+2)
	for k, v := range b.fields {
		f[k] = v
	}
	switch b.typ {
	case "text":
		f["text"] = mustJSON(string(b.text))
		if len(b.citations) > 0 {
			f["citations"] = mustJSON(b.citations)
		}
	case "thinking":
		f["thinking"] = mustJSON(string(b.thinking))
		f["signature"] = mustJSON(string(b.signature))
	case "tool_use", "server_tool_use":
		if len(bytes.TrimSpace(b.partial)) > 0 {
			if !isJSONObject(b.partial) {
				return nil, false
			}
			f["input"] = compactJSON(b.partial)
		} else if !isJSONObject(f["input"]) {
			f["input"] = json.RawMessage("{}")
		}
	}
	return mustJSON(f), true
}

func (c *anthropicClient) read(s *stream, sink *textSink) (*Response, error) {
	sr := newSSEReader(s)
	var (
		model   string
		usage   anthropicUsage
		stop    string
		blocks  = map[int]*anthropicBlock{}
		stopped bool
	)
	for !stopped {
		ev, err := sr.Next()
		if err == io.EOF {
			return nil, s.endedEarly()
		}
		if err != nil {
			return nil, s.readError(err)
		}
		if ev.Data == "" {
			continue
		}
		var e anthropicEvent
		if err := json.Unmarshal([]byte(ev.Data), &e); err != nil {
			return nil, &APIError{Provider: ProviderAnthropic, Message: "the answer could not be read: " + err.Error()}
		}
		switch e.Type {
		case "message_start":
			if e.Message != nil {
				model = e.Message.Model
				usage.merge(e.Message.Usage)
			}
		case "content_block_start":
			b := &anthropicBlock{}
			if json.Unmarshal(e.ContentBlock, &b.fields) != nil || b.fields == nil {
				b.fields = map[string]json.RawMessage{}
			}
			b.typ = jsonString(b.fields["type"])
			switch b.typ {
			case "text":
				b.text = append(b.text, jsonString(b.fields["text"])...)
				sink.emit(string(b.text))
			case "thinking":
				b.thinking = append(b.thinking, jsonString(b.fields["thinking"])...)
				b.signature = append(b.signature, jsonString(b.fields["signature"])...)
			}
			blocks[e.Index] = b
		case "content_block_delta":
			b := blocks[e.Index]
			if b == nil || e.Delta == nil {
				continue
			}
			switch e.Delta.Type {
			case "text_delta":
				b.text = append(b.text, e.Delta.Text...)
				if b.typ == "text" {
					sink.emit(e.Delta.Text)
				}
			case "input_json_delta":
				b.partial = append(b.partial, e.Delta.PartialJSON...)
			case "thinking_delta":
				b.thinking = append(b.thinking, e.Delta.Thinking...)
			case "signature_delta":
				b.signature = append(b.signature, e.Delta.Signature...)
			case "citations_delta":
				if len(e.Delta.Citation) > 0 {
					b.citations = append(b.citations, e.Delta.Citation)
				}
			}
		case "message_delta":
			if e.Delta != nil && e.Delta.StopReason != "" {
				stop = e.Delta.StopReason
			}
			usage.merge(e.Usage)
		case "message_stop":
			stopped = true
		case "error":
			kind, msg := "", ""
			if e.Error != nil {
				kind, msg = e.Error.Type, e.Error.Message
			}
			return nil, streamError(ProviderAnthropic, kind, 0, msg, c.key)
		}
	}
	if model == "" {
		model = c.model
	}
	return anthropicResponse(model, stop, usage, blocks, sink), nil
}

// anthropicResponse assembles the turn. Raw is the content array to send
// back next time, with two edits the API asks for: after a mid-answer
// fallback, the blocks the declining model produced before the last
// "fallback" marker are dropped except its text; and a turn cut off by a
// refusal or the output limit keeps no tool calls, whose input may be
// incomplete and which must not be run.
func anthropicResponse(model, stop string, usage anthropicUsage, blocks map[int]*anthropicBlock, sink *textSink) *Response {
	idx := make([]int, 0, len(blocks))
	for i := range blocks {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	boundary := -1
	for n, i := range idx {
		if blocks[i].typ == "fallback" {
			boundary = n
		}
	}
	reason := anthropicStop(stop)
	cut := reason == StopRefusal || reason == StopMaxTokens

	resp := &Response{
		Message:    Message{Role: RoleAssistant, Text: string(sink.text), RawProvider: ProviderAnthropic},
		StopReason: reason,
		Usage:      usage.usage(),
		Model:      model,
	}
	var content []json.RawMessage
	for n, i := range idx {
		b := blocks[i]
		if n < boundary && b.typ != "text" && b.typ != "fallback" {
			continue
		}
		if b.typ == "tool_use" && cut {
			continue
		}
		raw, ok := b.final()
		if !ok {
			continue
		}
		content = append(content, raw)
		if b.typ == "tool_use" {
			var tu struct {
				Id    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			}
			_ = json.Unmarshal(raw, &tu)
			resp.Message.ToolCalls = append(resp.Message.ToolCalls, ToolCall{Id: tu.Id, Name: tu.Name, Input: tu.Input})
		}
	}
	if len(content) > 0 {
		resp.Message.Raw = mustJSON(content)
	}
	switch {
	case reason == StopEnd && len(resp.Message.ToolCalls) > 0:
		resp.StopReason = StopToolUse
	case reason == StopToolUse && len(resp.Message.ToolCalls) == 0:
		resp.StopReason = StopEnd
	}
	return resp
}

func anthropicStop(s string) string {
	switch s {
	case "tool_use":
		return StopToolUse
	case "max_tokens", "model_context_window_exceeded":
		return StopMaxTokens
	case "refusal":
		return StopRefusal
	}
	return StopEnd
}
