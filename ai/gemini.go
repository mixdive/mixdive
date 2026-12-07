package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// geminiSkipSignature is the placeholder Gemini accepts in place of a
// thought signature on a function call it did not produce itself, such as
// a turn another provider answered.
const geminiSkipSignature = "skip_thought_signature_validator"

type geminiClient struct {
	model string
	url   string
	key   string
	ep    endpoint
}

func newGemini(s Settings, base string, ep endpoint) *geminiClient {
	model := strings.TrimPrefix(s.Model, "models/")
	prefix := "/v1beta"
	if strings.HasSuffix(strings.TrimRight(base, "/"), "/v1beta") {
		prefix = ""
	}
	return &geminiClient{
		model: model,
		url:   joinURL(base, prefix+"/models/"+url.PathEscape(model)+":streamGenerateContent") + "?alt=sse",
		key:   s.APIKey,
		ep:    ep,
	}
}

func (c *geminiClient) Name() string  { return ProviderGemini }
func (c *geminiClient) Model() string { return c.model }

// needsSignature reports models that refuse a replayed function call
// without a thought signature: every model after the 1.x and 2.x lines.
func (c *geminiClient) needsSignature() bool {
	return !strings.HasPrefix(c.model, "gemini-1") && !strings.HasPrefix(c.model, "gemini-2")
}

type geminiContent struct {
	Role  string            `json:"role,omitempty"`
	Parts []json.RawMessage `json:"parts"`
}

type geminiFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	Tools             []struct {
		FunctionDeclarations []geminiFunction `json:"functionDeclarations"`
	} `json:"tools,omitempty"`
	GenerationConfig struct {
		MaxOutputTokens int `json:"maxOutputTokens"`
	} `json:"generationConfig"`
}

// buildRequest renders a neutral request for generateContent. jsonPaths
// lists, per tool, the arguments whose schema had to be declared as a JSON
// string (see geminiSchema).
func (c *geminiClient) buildRequest(req Request) (geminiRequest, map[string][][]string) {
	var out geminiRequest
	if req.System != "" {
		out.SystemInstruction = &geminiContent{Parts: []json.RawMessage{mustJSON(map[string]string{"text": req.System})}}
	}
	out.Contents = c.contents(req.Messages)
	out.GenerationConfig.MaxOutputTokens = req.MaxTokens
	if out.GenerationConfig.MaxOutputTokens <= 0 {
		out.GenerationConfig.MaxOutputTokens = defaultMaxTokens
	}
	paths := map[string][][]string{}
	if len(req.Tools) > 0 {
		var decls []geminiFunction
		for _, t := range req.Tools {
			params, p := geminiSchema(objectSchema(t.Schema))
			if len(p) > 0 {
				paths[t.Name] = p
			}
			decls = append(decls, geminiFunction{Name: t.Name, Description: t.Description, Parameters: params})
		}
		out.Tools = append(out.Tools, struct {
			FunctionDeclarations []geminiFunction `json:"functionDeclarations"`
		}{decls})
	}
	return out, paths
}

// geminiPart is the part of a content part this client reads.
type geminiPart struct {
	Text             *string `json:"text"`
	Thought          bool    `json:"thought"`
	ThoughtSignature string  `json:"thoughtSignature"`
	FunctionCall     *struct {
		Id   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"functionCall"`
}

// contents renders the conversation. A model turn this provider wrote is
// replayed from Raw, thought signatures included; any other is built from
// the neutral fields. Tool results become functionResponse parts in the
// order of the calls they answer, carrying the call's id when Gemini gave
// it one.
func (c *geminiClient) contents(msgs []Message) []geminiContent {
	var out []geminiContent
	var prev *Message // the last assistant turn
	for i := range msgs {
		m := msgs[i]
		var parts []json.RawMessage
		role := "user"
		if m.Role == RoleAssistant {
			role = "model"
			parts = c.modelParts(m)
			prev = &msgs[i]
		} else {
			parts = geminiResponses(m.ToolResults, prev)
			if m.Text != "" {
				parts = append(parts, mustJSON(map[string]string{"text": m.Text}))
			}
		}
		if len(parts) == 0 {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Parts = append(out[n-1].Parts, parts...)
			continue
		}
		out = append(out, geminiContent{Role: role, Parts: parts})
	}
	return out
}

func (c *geminiClient) modelParts(m Message) []json.RawMessage {
	if m.RawProvider == ProviderGemini && len(m.Raw) > 0 {
		var content geminiContent
		if json.Unmarshal(m.Raw, &content) == nil && len(content.Parts) > 0 {
			return content.Parts
		}
	}
	var parts []json.RawMessage
	if m.Text != "" {
		parts = append(parts, mustJSON(map[string]string{"text": m.Text}))
	}
	for i, tc := range m.ToolCalls {
		part := map[string]any{"functionCall": map[string]any{"name": tc.Name, "args": objectJSON(tc.Input)}}
		if i == 0 && c.needsSignature() {
			part["thoughtSignature"] = geminiSkipSignature
		}
		parts = append(parts, mustJSON(part))
	}
	return parts
}

// geminiResponses renders tool results. Gemini pairs a response with its
// call by name and position (and by id when the call had one), so results
// are put in the order of prev's calls.
func geminiResponses(results []ToolResult, prev *Message) []json.RawMessage {
	if len(results) == 0 {
		return nil
	}
	order := map[string]int{}
	names := map[string]string{}
	native := map[string]bool{}
	if prev != nil {
		for i, tc := range prev.ToolCalls {
			order[tc.Id] = i
			names[tc.Id] = tc.Name
		}
		if prev.RawProvider == ProviderGemini {
			var content geminiContent
			_ = json.Unmarshal(prev.Raw, &content)
			for _, raw := range content.Parts {
				var p geminiPart
				if json.Unmarshal(raw, &p) == nil && p.FunctionCall != nil && p.FunctionCall.Id != "" {
					native[p.FunctionCall.Id] = true
				}
			}
		}
	}
	sorted := make([]ToolResult, len(results))
	copy(sorted, results)
	rank := func(r ToolResult) int {
		if i, ok := order[r.CallId]; ok {
			return i
		}
		return len(order)
	}
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && rank(sorted[j]) < rank(sorted[j-1]); j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	var parts []json.RawMessage
	for _, r := range sorted {
		name := r.Name
		if name == "" {
			name = names[r.CallId]
		}
		var response map[string]any
		if r.IsError {
			response = map[string]any{"error": r.Content}
		} else if json.Valid([]byte(r.Content)) && strings.TrimSpace(r.Content) != "" {
			response = map[string]any{"output": json.RawMessage(r.Content)}
		} else {
			response = map[string]any{"output": r.Content}
		}
		fr := map[string]any{"name": name, "response": response}
		if native[r.CallId] {
			fr["id"] = r.CallId
		}
		parts = append(parts, mustJSON(map[string]any{"functionResponse": fr}))
	}
	return parts
}

func (c *geminiClient) Complete(ctx context.Context, req Request, onText func(string)) (*Response, error) {
	greq, paths := c.buildRequest(req)
	body, err := marshalJSON(greq)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("x-goog-api-key", c.key)
	header.Set("Accept", "text/event-stream")
	return withRetry(ctx, func(ctx context.Context) (*Response, bool, time.Duration, error) {
		s, after, err := c.ep.post(ctx, c.url, header, body)
		if err != nil {
			return nil, false, after, err
		}
		defer s.Close()
		sink := &textSink{onText: onText}
		resp, err := c.read(s, sink, paths)
		return resp, sink.streamed, 0, err
	})
}

type geminiChunk struct {
	Candidates []struct {
		Content *struct {
			Parts []json.RawMessage `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata *struct {
		PromptTokenCount        int `json:"promptTokenCount"`
		CandidatesTokenCount    int `json:"candidatesTokenCount"`
		ThoughtsTokenCount      int `json:"thoughtsTokenCount"`
		CachedContentTokenCount int `json:"cachedContentTokenCount"`
		ToolUsePromptTokenCount int `json:"toolUsePromptTokenCount"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
	Error        *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

func (c *geminiClient) read(s *stream, sink *textSink, paths map[string][][]string) (*Response, error) {
	sr := newSSEReader(s)
	var (
		parts   []json.RawMessage
		plain   []bool // parts[i] holds nothing but text, and may be extended
		finish  string
		blocked bool
		model   string
		usage   Usage
	)
	for {
		ev, err := sr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, s.readError(err)
		}
		if strings.TrimSpace(ev.Data) == "" {
			continue
		}
		var ch geminiChunk
		if err := json.Unmarshal([]byte(ev.Data), &ch); err != nil {
			return nil, &APIError{Provider: ProviderGemini, Message: "the answer could not be read: " + err.Error()}
		}
		if ch.Error != nil {
			return nil, streamError(ProviderGemini, ch.Error.Status, ch.Error.Code, ch.Error.Message, c.key)
		}
		if ch.ModelVersion != "" {
			model = ch.ModelVersion
		}
		if u := ch.UsageMetadata; u != nil {
			in := u.PromptTokenCount + u.ToolUsePromptTokenCount - u.CachedContentTokenCount
			usage = Usage{InputTokens: max(in, 0), OutputTokens: u.CandidatesTokenCount + u.ThoughtsTokenCount, CacheReadTokens: u.CachedContentTokenCount}
		}
		if ch.PromptFeedback != nil && ch.PromptFeedback.BlockReason != "" {
			blocked = true
		}
		if len(ch.Candidates) == 0 {
			continue
		}
		cand := ch.Candidates[0]
		if cand.Content != nil {
			for _, raw := range cand.Content.Parts {
				var p geminiPart
				if json.Unmarshal(raw, &p) != nil {
					continue
				}
				if p.Text != nil && !p.Thought {
					sink.emit(*p.Text)
				}
				// Consecutive bare text parts are one text split by the
				// stream; joining them keeps the replay compact. A part
				// with anything else (a signature above all) stays as
				// it came.
				onlyText := p.Text != nil && !p.Thought && hasOnlyKey(raw, "text")
				if n := len(parts); onlyText && n > 0 && plain[n-1] {
					var prev geminiPart
					_ = json.Unmarshal(parts[n-1], &prev)
					parts[n-1] = mustJSON(map[string]string{"text": *prev.Text + *p.Text})
					continue
				}
				parts = append(parts, compactJSON(raw))
				plain = append(plain, onlyText)
			}
		}
		if cand.FinishReason != "" {
			finish = cand.FinishReason
		}
	}
	if finish == "" && !blocked {
		return nil, s.endedEarly()
	}
	if model == "" {
		model = c.model
	}
	return geminiResponse(model, finish, blocked, usage, parts, sink, paths), nil
}

// geminiResponse assembles the turn. Function calls get ids: Gemini's own
// when it sent one, else one derived from the turn's content and the
// call's position, so the same turn always yields the same ids. A turn cut
// off by a filter or the output limit keeps no function calls.
func geminiResponse(model, finish string, blocked bool, usage Usage, parts []json.RawMessage, sink *textSink, paths map[string][][]string) *Response {
	reason := geminiStop(finish)
	if blocked {
		reason = StopRefusal
	}
	cut := reason == StopRefusal || reason == StopMaxTokens
	var kept []json.RawMessage
	var calls []ToolCall
	sum := sha256.New()
	for _, raw := range parts {
		sum.Write(raw)
	}
	digest := hex.EncodeToString(sum.Sum(nil))[:12]
	for _, raw := range parts {
		var p geminiPart
		_ = json.Unmarshal(raw, &p)
		if p.FunctionCall != nil {
			if cut {
				continue
			}
			id := p.FunctionCall.Id
			if id == "" {
				id = fmt.Sprintf("gemini_%s_%d", digest, len(calls))
			}
			calls = append(calls, ToolCall{
				Id:    id,
				Name:  p.FunctionCall.Name,
				Input: geminiFixArgs(objectJSON(p.FunctionCall.Args), paths[p.FunctionCall.Name]),
			})
		}
		kept = append(kept, raw)
	}
	resp := &Response{
		Message:    Message{Role: RoleAssistant, Text: string(sink.text), ToolCalls: calls, RawProvider: ProviderGemini},
		StopReason: reason,
		Usage:      usage,
		Model:      model,
	}
	if len(kept) > 0 {
		resp.Message.Raw = mustJSON(geminiContent{Role: "model", Parts: kept})
	}
	if reason == StopEnd && len(calls) > 0 {
		resp.StopReason = StopToolUse
	}
	return resp
}

func geminiStop(s string) string {
	switch s {
	case "MAX_TOKENS":
		return StopMaxTokens
	case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "IMAGE_SAFETY":
		return StopRefusal
	}
	return StopEnd
}

// hasOnlyKey reports whether a JSON object has exactly one key, k.
func hasOnlyKey(raw json.RawMessage, k string) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	_, ok := m[k]
	return ok && len(m) == 1
}
