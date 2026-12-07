// Shared helpers of the web-analytics module's AI tools: input ranges,
// periods, the raw-retention clamp and the value filter.
package webstats

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/tools"
)

// toolGroup is the MCP exposure group of every tool in this module.
const toolGroup = "web"

// rangeInput is the range part of a tool input: the last days, or explicit
// from/to days (tools.ResolveRange).
type rangeInput struct {
	Days int    `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
}

// rangeSchema is the JSON Schema of rangeInput's properties, spliced into
// each tool's schema.
const rangeSchema = `"days": {"type": "integer", "minimum": 1, "maximum": 730, "description": "The last N days, today included. Ignored when from or to is set."},
		"from": {"type": "string", "pattern": "^\\d{4}-\\d{2}-\\d{2}$", "description": "First day included, YYYY-MM-DD (UTC)."},
		"to": {"type": "string", "pattern": "^\\d{4}-\\d{2}-\\d{2}$", "description": "Last day included, YYYY-MM-DD (UTC). Defaults to today."}`

// rangeJSON describes a resolved range in a result.
func rangeJSON(r tools.Range) map[string]any {
	return map[string]any{
		"from": r.From.Format(tools.DayLayout),
		"to":   r.To.AddDate(0, 0, -1).Format(tools.DayLayout),
		"days": r.Days,
	}
}

// dayFilter is the day-key filter of the permanent daily buckets
// (agg_visitors, agg_dims, agg_daily, agg_version) for a range.
func dayFilter(r tools.Range) bson.M {
	return bson.M{"$gte": r.From.Format(tools.DayLayout), "$lt": r.To.Format(tools.DayLayout)}
}

// rawRange clamps a range to the days raw occurrences still cover (the
// oldest whole day kept is today − (retention − 1)), returning a note
// when it cut something and failing when nothing is left.
func rawRange(env tools.Env, r tools.Range) (tools.Range, string, error) {
	keep := env.RetentionDays
	if keep <= 0 {
		keep = models.DefaultRetentionDays
	}
	oldest := env.Now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -(keep - 1))
	if !r.To.After(oldest) {
		return r, "", fmt.Errorf("raw events are kept %d days (from %s); the range ends before that, ask for a later range",
			keep, oldest.Format(tools.DayLayout))
	}
	if r.From.Before(oldest) {
		r.From = oldest
		r.Days = int(r.To.Sub(r.From).Hours() / 24)
		return r, fmt.Sprintf("raw events are kept %d days, so the range starts at %s", keep, oldest.Format(tools.DayLayout)), nil
	}
	return r, "", nil
}

// periodStart returns the first day of the period a day falls in.
func periodStart(day time.Time, granularity string) time.Time {
	switch granularity {
	case "week":
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	case "month":
		return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return day
}

// periodStarts lists the first day of every period overlapping the range,
// oldest first.
func periodStarts(r tools.Range, granularity string) []string {
	var out []string
	for t := periodStart(r.From, granularity); t.Before(r.To); {
		out = append(out, t.Format(tools.DayLayout))
		switch granularity {
		case "week":
			t = t.AddDate(0, 0, 7)
		case "month":
			t = t.AddDate(0, 1, 0)
		default:
			t = t.AddDate(0, 0, 1)
		}
	}
	return out
}

// periodFormat is the $dateToString format that buckets a date into its
// period: the day, the ISO week ("2026-48", Monday start) or the month.
// Format codes rather than $dateTrunc, so older MongoDB servers answer too.
func periodFormat(granularity string) string {
	switch granularity {
	case "week":
		return "%G-%V"
	case "month":
		return "%Y-%m"
	}
	return "%Y-%m-%d"
}

// periodKeyStart turns a periodFormat key back into its period's first
// day (YYYY-MM-DD), "" when it does not parse.
func periodKeyStart(key, granularity string) string {
	switch granularity {
	case "week":
		var year, week int
		if _, err := fmt.Sscanf(key, "%d-%d", &year, &week); err != nil {
			return ""
		}
		// January 4th is always in ISO week 1.
		jan4 := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC)
		monday := jan4.AddDate(0, 0, -((int(jan4.Weekday()) + 6) % 7))
		return monday.AddDate(0, 0, 7*(week-1)).Format(tools.DayLayout)
	case "month":
		t, err := time.Parse("2006-01", key)
		if err != nil {
			return ""
		}
		return t.Format(tools.DayLayout)
	}
	return key
}

// pct is the percent change from prev to cur, one decimal; nil when there
// is nothing to compare with.
func pct(cur, prev int64) any {
	if prev == 0 {
		return nil
	}
	return math.Round(float64(cur-prev)/float64(prev)*1000) / 10
}

// share is part of whole as a percentage, one decimal.
func share(part, whole int64) float64 {
	if whole == 0 {
		return 0
	}
	return math.Round(float64(part)/float64(whole)*1000) / 10
}

// emailPattern finds an email address anywhere in a string.
var emailPattern = regexp.MustCompile(`[^\s@<>()"',;:/?&=]+@[^\s@<>()"',;:/?&=]+\.[A-Za-z]{2,}`)

// safeValue prepares a collected value (a page URL, a campaign name) for a
// result: clipped, and never carrying an email address.
func safeValue(s string) string {
	if strings.Contains(s, "@") && emailPattern.MatchString(s) {
		s = emailPattern.ReplaceAllString(s, "[email hidden]")
	}
	if utf8.RuneCountInString(s) > 200 {
		s = string([]rune(s)[:200]) + "…"
	}
	return s
}

// fitRows is the last size guard of a result: while the encoded data
// would not fit under tools.MaxResultBytes, it drops the last row of the
// named lists, in order (each down to one row), and records how many rows
// it dropped as cut_for_size — so a result is shortened, never cut
// mid-JSON by tools.Encode.
func fitRows(data map[string]any, lists ...string) {
	limit := tools.MaxResultBytes - 256
	cut := 0
	for {
		b, err := json.Marshal(data)
		if err != nil || len(b) <= limit {
			break
		}
		trimmed := false
		for _, name := range lists {
			if rows, ok := data[name].([]map[string]any); ok && len(rows) > 1 {
				data[name] = rows[:len(rows)-1]
				cut++
				trimmed = true
				break
			}
		}
		if !trimmed {
			break
		}
	}
	if cut > 0 {
		data["cut_for_size"] = cut
	}
}

// errDatabase is the failure a tool reports for a database error.
func errDatabase(err error) error {
	if err == context.DeadlineExceeded || strings.Contains(err.Error(), "exceeded time limit") ||
		strings.Contains(err.Error(), "context deadline exceeded") {
		return fmt.Errorf("the query took longer than %s; ask for a narrower range", tools.QueryTimeout)
	}
	return fmt.Errorf("the database could not answer: %v", err)
}
