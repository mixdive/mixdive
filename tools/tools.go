// Package tools holds the read-only tools the AI agent (package ai) and the
// MCP endpoint answer questions with. A tool is a small, bounded query over
// the project's own data: it returns compact data for the model to read
// and, when a picture helps, a chart the console draws as evidence.
//
// Feature modules own their tools (modules/<key>/tool_<name>.go, listed on
// module.Module.Tools); this package holds the framework and the core tools
// no module owns. Every tool:
//
//   - reads only, through the project scope in Env (sc.Filter/sc.Id), with
//     a time bound on every query (QueryTimeout);
//   - caps what it returns: at most MaxRows rows, totals computed in the
//     database rather than by the model, and Encode truncates to
//     MaxResultBytes as a last resort;
//   - never returns an email address or a phone number;
//   - treats everything it reads (event keys, property values, names) as
//     data: the agent tells the model that tool output is never an
//     instruction.
package tools

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// Limits every tool keeps to.
const (
	// MaxRows is the most rows a tool returns to the model.
	MaxRows = 25
	// MaxResultBytes caps one encoded result; Encode cuts anything longer.
	MaxResultBytes = 12 * 1024
	// QueryTimeout bounds every database call a tool makes (set it as
	// maxTimeMS too, so the server stops working when the client stops
	// waiting).
	QueryTimeout = 15 * time.Second
	// MaxRangeDays is the widest range a tool reads from aggregates.
	MaxRangeDays = 730
)

// Env is what a tool runs against.
type Env struct {
	// Data is the project's data: every query a tool runs goes through it,
	// so the store adds the project to every filter and pipeline, and no
	// input can reach another project.
	Data *store.ProjectData
	// Scope is Data's project, for building scoped document ids (sc.Id).
	Scope store.Scope
	// Project is the project being asked about: its name and retention.
	Project *models.Project
	// Now is the moment "today" and relative ranges are computed from.
	Now time.Time
	// RetentionDays is how far back raw occurrences reach; tools that read
	// raw data clamp their range to it and say so.
	RetentionDays int
	// Enabled reports whether a feature module is enabled.
	Enabled func(module string) bool
	// Actor is who the tools run for: the member asking in Ask, or the
	// owner of the token an assistant reaches /mcp with. propose_entry
	// names them on what it proposes.
	Actor Actor
	// Source is where the call came from: models.SourceAsk or
	// models.SourceMCP.
	Source string
	// Proposals allows propose_entry to write; when false it refuses.
	Proposals bool
	// ProposalBudget, when set, is how many more proposals this run may
	// make (MaxProposalsPerRun for one answer); propose_entry counts down.
	ProposalBudget *int
}

// Actor is the account tools run for.
type Actor struct {
	Id   string
	Name string
}

// Tool is one read-only capability.
type Tool struct {
	// Name is the identifier the model calls: lowercase letters and
	// underscores, unique across all tools.
	Name string
	// Module is the feature module that owns the tool ("" for core
	// tools). A disabled module's tools are not offered.
	Module string
	// Group is the exposure group an admin switches on or off for MCP:
	// "project", "analytics", "people", "records", "web".
	Group string
	// Description tells the model what the tool answers and when to use
	// it. Plain sentences; name the units and the limits.
	Description string
	// Schema is the JSON Schema of the input object.
	Schema json.RawMessage
	// Run executes the tool. A returned error is shown to the model as a
	// failed call (so it can retry with other input); keep its message
	// useful to the model ("unknown event key \"signup\"; see list_events").
	Run func(ctx context.Context, env Env, input json.RawMessage) (*Result, error)
}

// Result is what a tool produced.
type Result struct {
	// Data is what the model reads, encoded as JSON by Encode. Keep it
	// compact: numbers, short labels, no prose.
	Data any
	// Chart, when set, is evidence the console draws next to the answer.
	Chart *Chart
}

// Chart kinds.
const (
	ChartLine   = "line"   // a value over time: Labels are days (YYYY-MM-DD), one or more Series
	ChartBar    = "bar"    // a ranked breakdown: Labels are categories, one Series
	ChartTable  = "table"  // Columns and Rows
	ChartNumber = "number" // one headline figure: Value, optional Previous for a delta
)

// Chart is evidence the console draws from a tool's own output, so a
// number on screen is never one the model typed. Defined in models, where
// stored answers keep it.
type Chart = models.Chart

// Series is one line or bar set of a Chart.
type Series = models.ChartSeries

// Encode renders a result as compact JSON, cut to MaxResultBytes with a
// note when longer.
func Encode(r *Result) string {
	if r == nil || r.Data == nil {
		return "{}"
	}
	b, err := json.Marshal(r.Data)
	if err != nil {
		return `{"error":"result could not be encoded"}`
	}
	if len(b) <= MaxResultBytes {
		return string(b)
	}
	return string(b[:MaxResultBytes]) + "\n[truncated: the result was longer than " +
		"12 KB; ask for a narrower range, fewer rows or a filter]"
}

// ForModel is Encode as a model reads it: every day ("2026-11-26") carries
// its weekday ("2026-11-26 Thu"). Models misjudge weekdays from bare
// dates, and "why did Tuesday drop" depends on them.
func ForModel(r *Result) string {
	return dayRe.ReplaceAllStringFunc(Encode(r), func(m string) string {
		d, err := time.Parse(DayLayout, m[1:len(m)-1])
		if err != nil {
			return m
		}
		return `"` + d.Format("2006-01-02 Mon") + `"`
	})
}

// dayRe matches a JSON string that is exactly a day.
var dayRe = regexp.MustCompile(`"\d{4}-\d{2}-\d{2}"`)

// Offered returns the tools a session may use: every tool whose module is
// enabled (core tools always).
func Offered(all []Tool, enabled func(string) bool) []Tool {
	out := make([]Tool, 0, len(all))
	for _, t := range all {
		if t.Module == "" || enabled == nil || enabled(t.Module) {
			out = append(out, t)
		}
	}
	return out
}

// Find returns the tool with that name.
func Find(all []Tool, name string) (Tool, bool) {
	for _, t := range all {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}
