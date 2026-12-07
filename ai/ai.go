// Package ai connects Mixdive to the AI provider an admin chose under
// Settings → AI and runs the agent that answers questions with tools.
//
// Providers are hand-written HTTP clients (no SDK dependency): Anthropic,
// OpenAI, Google Gemini, and any OpenAI-compatible endpoint (Ollama, vLLM,
// LM Studio, Azure OpenAI, OpenRouter). They all speak the same
// provider-neutral types below; the agent (agent.go) never sees a wire
// format.
//
// What leaves the server: the question, the tool definitions and the tool
// results the agent produced (aggregates, capped in size). Never the
// database, never raw payloads. With a local model nothing leaves at all.
package ai

import (
	"context"
	"encoding/json"
	"fmt"
)

// Role is who said a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// Message is one turn of a conversation.
//
// A user turn carries Text, or ToolResults answering the previous
// assistant turn's ToolCalls (never both). An assistant turn carries Text
// and/or ToolCalls, plus Raw: the provider's own encoding of that turn,
// replayed verbatim on the next request. Anthropic requires thinking blocks
// to be sent back unchanged inside a tool loop, which is why the neutral
// fields alone are not enough. A provider that finds Raw empty (or written
// by another provider) rebuilds the turn from the neutral fields.
type Message struct {
	Role        Role
	Text        string
	ToolCalls   []ToolCall
	ToolResults []ToolResult
	// Raw is the provider's encoding of an assistant turn, and RawProvider
	// the provider (Settings.Provider) that wrote it.
	Raw         json.RawMessage
	RawProvider string
}

// ToolCall is the model asking to run one tool.
type ToolCall struct {
	Id    string
	Name  string
	Input json.RawMessage // a JSON object; "{}" when the model sent none
}

// ToolResult answers one ToolCall.
type ToolResult struct {
	CallId  string
	Name    string // the tool's name; Gemini needs it, others ignore it
	Content string // what the model reads, JSON or text
	IsError bool
}

// ToolDef describes a tool to the model.
type ToolDef struct {
	Name        string
	Description string
	Schema      json.RawMessage // JSON Schema of the input object
}

// Request is one model turn.
type Request struct {
	System    string
	Messages  []Message
	Tools     []ToolDef
	MaxTokens int // 0 means the provider's default for the agent (16000)
}

// Stop reasons, normalized across providers.
const (
	StopEnd       = "end_turn"   // the model finished its answer
	StopToolUse   = "tool_use"   // the model wants tools run
	StopMaxTokens = "max_tokens" // cut off by the output limit
	StopRefusal   = "refusal"    // the provider declined to answer
)

// Response is the model's turn.
type Response struct {
	Message    Message // Role is RoleAssistant
	StopReason string
	Usage      Usage
	Model      string // the model that actually answered, as the provider reports it
}

// Usage counts tokens for one request, or summed over a run. InputTokens
// excludes tokens read from the provider's prompt cache, which are counted
// apart in CacheReadTokens. Price each request on its own (Cost): some
// prices depend on one request's prompt size, so a summed Usage prices
// wrong.
type Usage struct {
	InputTokens     int `json:"input_tokens" bson:"input_tokens"`
	OutputTokens    int `json:"output_tokens" bson:"output_tokens"`
	CacheReadTokens int `json:"cache_read_tokens,omitempty" bson:"cache_read_tokens,omitempty"`
}

// Add sums two usages.
func (u Usage) Add(o Usage) Usage {
	return Usage{
		InputTokens:     u.InputTokens + o.InputTokens,
		OutputTokens:    u.OutputTokens + o.OutputTokens,
		CacheReadTokens: u.CacheReadTokens + o.CacheReadTokens,
	}
}

// Provider is one configured AI provider.
type Provider interface {
	// Name is the provider key (ProviderAnthropic, …).
	Name() string
	// Model is the configured model id.
	Model() string
	// Complete runs one model turn. onText, when not nil, receives the
	// answer's text as it streams, in order; the returned Response carries
	// the whole turn either way.
	Complete(ctx context.Context, req Request, onText func(string)) (*Response, error)
}

// Provider keys, as stored in Settings.Provider.
const (
	ProviderAnthropic        = "anthropic"
	ProviderOpenAI           = "openai"
	ProviderGemini           = "gemini"
	ProviderOpenAICompatible = "openai_compatible"
)

// Settings is what an admin configures. The API key is stored as given
// and never returned by any API (see models.AISettings).
type Settings struct {
	Provider string
	Model    string
	APIKey   string
	BaseURL  string // required for openai_compatible; optional override for the others
}

// APIError is a provider answering with an error status, or not answering.
type APIError struct {
	Provider  string
	Status    int    // HTTP status; 0 when the request never got an answer
	Message   string // the provider's own message, trimmed
	Retryable bool   // 429, 5xx, network
}

func (e *APIError) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("%s: %s", e.Provider, e.Message)
	}
	return fmt.Sprintf("%s answered %d: %s", e.Provider, e.Status, e.Message)
}
