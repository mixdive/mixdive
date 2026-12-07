package ask

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mixdive/mixdive/ai"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/tools"
)

// script is a provider that answers each turn from a list and records the
// requests it was sent.
type script struct {
	turns []ai.Response
	seen  []ai.Request
}

func (s *script) Name() string  { return "script" }
func (s *script) Model() string { return "scripted" }
func (s *script) Complete(_ context.Context, req ai.Request, onText func(string)) (*ai.Response, error) {
	s.seen = append(s.seen, req)
	if len(s.turns) == 0 {
		return nil, errors.New("script ran out of turns")
	}
	r := s.turns[0]
	s.turns = s.turns[1:]
	r.Message.Role = ai.RoleAssistant
	if onText != nil && r.Message.Text != "" {
		onText(r.Message.Text)
	}
	return &r, nil
}

func toolCall(id, name, input string) ai.ToolCall {
	return ai.ToolCall{Id: id, Name: name, Input: json.RawMessage(input)}
}

var countTool = tools.Tool{
	Name: "count_signups", Description: "Counts sign-ups.",
	Schema: json.RawMessage(`{"type":"object","properties":{"days":{"type":"integer"}},"additionalProperties":false}`),
	Run: func(_ context.Context, _ tools.Env, input json.RawMessage) (*tools.Result, error) {
		var in struct {
			Days int `json:"days"`
		}
		if err := tools.Decode(input, &in); err != nil {
			return nil, err
		}
		return &tools.Result{
			Data:  map[string]any{"days": in.Days, "signups": 58},
			Chart: &models.Chart{Kind: tools.ChartNumber, Title: "Sign-ups", Value: tools.F(58)},
		}, nil
	},
}

var failingTool = tools.Tool{
	Name: "broken", Description: "Always fails.", Schema: json.RawMessage(`{"type":"object"}`),
	Run: func(context.Context, tools.Env, json.RawMessage) (*tools.Result, error) {
		return nil, errors.New("unknown event key \"signup\"; see list_events")
	},
}

var panickingTool = tools.Tool{
	Name: "panics", Description: "Panics.", Schema: json.RawMessage(`{"type":"object"}`),
	Run: func(context.Context, tools.Env, json.RawMessage) (*tools.Result, error) { panic("boom") },
}

func newRun(p ai.Provider) *Run {
	return &Run{
		Provider: p, Tools: []tools.Tool{countTool, failingTool, panickingTool},
		Env:         tools.Env{Now: time.Date(2026, 11, 26, 9, 14, 0, 0, time.UTC), RetentionDays: 90},
		ProjectName: "Acme", Limits: Limits{MaxSteps: 4, MaxCalls: 3, Timeout: 5 * time.Second},
	}
}

func TestAnswerRunsToolsAndKeepsOnlyRealEvidence(t *testing.T) {
	p := &script{turns: []ai.Response{
		{StopReason: ai.StopToolUse, Message: ai.Message{ToolCalls: []ai.ToolCall{
			toolCall("c1", "count_signups", `{"days":7}`),
			toolCall("c2", "broken", `{}`),
		}}, Usage: ai.Usage{InputTokens: 100, OutputTokens: 10}},
		{StopReason: ai.StopEnd, Message: ai.Message{Text: "Sign-ups held at 58.\n\n[[r1]]\n\nMore detail. [[r2]] [[r7]] [[r1]]"},
			Usage: ai.Usage{InputTokens: 200, OutputTokens: 30}, Model: "scripted-1"},
	}}
	var events []Event
	out, err := newRun(p).Answer(context.Background(), "How many sign-ups?", func(e Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	// r1 has a chart; r2 failed (no chart); r7 does not exist; the second
	// r1 is a duplicate. Only the first r1 survives.
	if strings.Count(out.Answer, "[[") != 1 || !strings.Contains(out.Answer, "[[r1]]") {
		t.Errorf("answer markers not cleaned: %q", out.Answer)
	}
	if len(out.Results) != 2 || out.Results[0].Chart == nil || out.Results[1].Error == "" {
		t.Fatalf("results = %+v", out.Results)
	}
	if out.Usage.InputTokens != 300 || out.Usage.OutputTokens != 40 || out.Steps != 2 || out.Model != "scripted-1" {
		t.Errorf("outcome = %+v", out)
	}
	// The tool results went back in one user turn, with the result id and
	// the chart hint for the one that has a chart.
	last := p.seen[1].Messages[len(p.seen[1].Messages)-1]
	if last.Role != ai.RoleUser || len(last.ToolResults) != 2 {
		t.Fatalf("tool results turn = %+v", last)
	}
	if !strings.Contains(last.ToolResults[0].Content, "result_id: r1 (has a chart") ||
		!strings.Contains(last.ToolResults[0].Content, `"signups":58`) {
		t.Errorf("first result content = %q", last.ToolResults[0].Content)
	}
	if !last.ToolResults[1].IsError || !strings.Contains(last.ToolResults[1].Content, "list_events") {
		t.Errorf("failed result = %+v", last.ToolResults[1])
	}
	// The system prompt names the project and the date.
	if !strings.Contains(p.seen[0].System, `"Acme"`) || !strings.Contains(p.seen[0].System, "Thursday, November 26, 2026") {
		t.Errorf("system prompt = %q", p.seen[0].System[:200])
	}
	kinds := []string{}
	for _, e := range events {
		kinds = append(kinds, e.Type)
	}
	if got := strings.Join(kinds, ","); got != "tool,tool_done,tool,tool_done,text" {
		t.Errorf("events = %s", got)
	}
}

func TestAnswerStopsAtTheLimits(t *testing.T) {
	more := func() ai.Response {
		return ai.Response{StopReason: ai.StopToolUse, Message: ai.Message{ToolCalls: []ai.ToolCall{
			toolCall("a", "count_signups", `{}`), toolCall("b", "count_signups", `{}`),
		}}}
	}
	p := &script{turns: []ai.Response{more(), more(), more(),
		{StopReason: ai.StopEnd, Message: ai.Message{Text: "Done."}}}}
	out, err := newRun(p).Answer(context.Background(), "q", nil)
	if err != nil {
		t.Fatal(err)
	}
	// MaxCalls 3: the fourth call and the calls on the last tool turn
	// (step 3 of 4) are refused with the limit note.
	if len(out.Results) != 3 {
		t.Errorf("tools run = %d, want 3", len(out.Results))
	}
	refused := p.seen[3].Messages[len(p.seen[3].Messages)-1].ToolResults
	if !refused[0].IsError || !strings.Contains(refused[0].Content, "Limit reached") {
		t.Errorf("last turn's calls were not refused: %+v", refused)
	}
	if out.Answer != "Done." {
		t.Errorf("answer = %q", out.Answer)
	}
}

func TestAnswerSurvivesAPanickingToolAndAnUnknownTool(t *testing.T) {
	p := &script{turns: []ai.Response{
		{StopReason: ai.StopToolUse, Message: ai.Message{ToolCalls: []ai.ToolCall{
			toolCall("a", "panics", `{}`), toolCall("b", "no_such_tool", `{}`),
		}}},
		{StopReason: ai.StopEnd, Message: ai.Message{Text: "No data."}},
	}}
	out, err := newRun(p).Answer(context.Background(), "q", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Results[0].Error != "the tool failed unexpectedly" || !strings.Contains(out.Results[1].Error, "no tool named") {
		t.Errorf("results = %+v", out.Results)
	}
}

func TestAnswerReportsARefusalAndAnEmptyAnswer(t *testing.T) {
	p := &script{turns: []ai.Response{{StopReason: ai.StopRefusal}}}
	if _, err := newRun(p).Answer(context.Background(), "q", nil); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Errorf("refusal err = %v", err)
	}
	p = &script{turns: []ai.Response{{StopReason: ai.StopEnd}}}
	if _, err := newRun(p).Answer(context.Background(), "q", nil); !errors.Is(err, ErrNoAnswer) {
		t.Errorf("empty err = %v", err)
	}
}

func TestStripMarkers(t *testing.T) {
	if got := StripMarkers("A.\n\n[[r1]]\n\nB [[r22]]"); got != "A.\n\n\n\nB" {
		t.Errorf("got %q", got)
	}
}
