//go:build live

// Run with: go test -tags live ./ai -run TestLiveOllama -v

package ai

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveOllama runs a real two-step tool loop against a local Ollama
// through the OpenAI-compatible client. It only builds with the "live" tag,
// so a plain go test never calls a model; it reads MIXDIVE_TEST_OLLAMA_URL
// and MIXDIVE_TEST_OLLAMA_MODEL when set.
func TestLiveOllama(t *testing.T) {
	base := os.Getenv("MIXDIVE_TEST_OLLAMA_URL")
	if base == "" {
		base = "http://localhost:11434/v1"
	}
	model := os.Getenv("MIXDIVE_TEST_OLLAMA_MODEL")
	if model == "" {
		model = "qwen3.8:27b-mlx"
	}
	p := mustNew(t, Settings{Provider: ProviderOpenAICompatible, Model: model, BaseURL: base}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	tools := []ToolDef{{
		Name:        "get_time",
		Description: "Returns the current time in UTC. Call it whenever the user asks what time it is.",
		Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}}
	system := "You answer questions briefly. You cannot know the time without the get_time tool."
	history := []Message{{Role: RoleUser, Text: "What time is it right now?"}}

	var streamed []string
	first, err := p.Complete(ctx, Request{System: system, Messages: history, Tools: tools}, collect(&streamed))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("step 1: stop %s, %d calls, usage %+v, text %q", first.StopReason, len(first.Message.ToolCalls), first.Usage, first.Message.Text)
	if first.StopReason != StopToolUse || len(first.Message.ToolCalls) == 0 {
		t.Fatalf("no tool call: %+v", first)
	}
	var results []ToolResult
	for _, tc := range first.Message.ToolCalls {
		if tc.Name != "get_time" || tc.Id == "" || !isJSONObject(tc.Input) {
			t.Fatalf("unexpected call %+v", tc)
		}
		results = append(results, ToolResult{CallId: tc.Id, Name: tc.Name, Content: `{"time":"14:32 UTC"}`})
	}
	history = append(history, first.Message, Message{Role: RoleUser, ToolResults: results})

	streamed = nil
	second, err := p.Complete(ctx, Request{System: system, Messages: history, Tools: tools}, collect(&streamed))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("step 2: stop %s, usage %+v, model %s, text %q", second.StopReason, second.Usage, second.Model, second.Message.Text)
	text := second.Message.Text
	if second.StopReason != StopEnd || strings.TrimSpace(text) == "" {
		t.Fatalf("no final answer: %+v", second)
	}
	if strings.Join(streamed, "") != text {
		t.Fatalf("streamed text %q differs from the answer %q", strings.Join(streamed, ""), text)
	}
	if strings.Contains(text, "<think>") || strings.Contains(text, "</think>") {
		t.Fatalf("reasoning in the answer: %q", text)
	}
	if !strings.Contains(text, "14:32") && !strings.Contains(text, "2:32") {
		t.Errorf("the answer does not use the tool's time: %q", text)
	}
	if second.Usage.OutputTokens == 0 {
		t.Errorf("no usage reported")
	}
}
