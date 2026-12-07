package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Decode reads a tool's input into v. Unknown fields are refused, so a
// model that guessed a parameter name learns the right one from the error
// instead of having it silently ignored. An empty input decodes as {}.
func Decode(input json.RawMessage, v any) error {
	if len(bytes.TrimSpace(input)) == 0 {
		input = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid input: %v", err)
	}
	return nil
}

// Range is a span of whole UTC days, [From, To): To is the start of the day
// after the last day included.
type Range struct {
	From time.Time
	To   time.Time
	Days int
}

// DayLayout is how tools read and write days.
const DayLayout = "2006-01-02"

// ResolveRange turns a tool's range input into whole UTC days ending today
// (env.Now): either days (the last N days, today included; 0 means
// defaultDays) or explicit from/to days (YYYY-MM-DD, both inclusive). The
// span is capped at MaxRangeDays.
func ResolveRange(env Env, days int, from, to string, defaultDays int) (Range, error) {
	today := env.Now.UTC().Truncate(24 * time.Hour)
	if from != "" || to != "" {
		f, t := today, today
		var err error
		if from != "" {
			if f, err = time.Parse(DayLayout, from); err != nil {
				return Range{}, fmt.Errorf("from must be a day as YYYY-MM-DD, got %q", from)
			}
		}
		if to != "" {
			if t, err = time.Parse(DayLayout, to); err != nil {
				return Range{}, fmt.Errorf("to must be a day as YYYY-MM-DD, got %q", to)
			}
		}
		if from == "" {
			f = t.AddDate(0, 0, -(defaultDays - 1))
		}
		if t.Before(f) {
			return Range{}, fmt.Errorf("to (%s) is before from (%s)", to, from)
		}
		n := int(t.Sub(f).Hours()/24) + 1
		if n > MaxRangeDays {
			return Range{}, fmt.Errorf("the range is %d days; the widest allowed is %d", n, MaxRangeDays)
		}
		return Range{From: f, To: t.AddDate(0, 0, 1), Days: n}, nil
	}
	if days <= 0 {
		days = defaultDays
	}
	if days > MaxRangeDays {
		days = MaxRangeDays
	}
	return Range{From: today.AddDate(0, 0, -(days - 1)), To: today.AddDate(0, 0, 1), Days: days}, nil
}

// Previous is the range of the same length just before r.
func (r Range) Previous() Range {
	return Range{From: r.From.AddDate(0, 0, -r.Days), To: r.From, Days: r.Days}
}

// DayKeys lists the range's days as YYYY-MM-DD, oldest first.
func (r Range) DayKeys() []string {
	out := make([]string, 0, r.Days)
	for d := r.From; d.Before(r.To); d = d.AddDate(0, 0, 1) {
		out = append(out, d.Format(DayLayout))
	}
	return out
}

// Label describes the range for a chart title: "Nov 1 – Nov 28, 2026".
func (r Range) Label() string {
	last := r.To.AddDate(0, 0, -1)
	if r.From.Year() == last.Year() {
		return r.From.Format("Jan 2") + " – " + last.Format("Jan 2, 2006")
	}
	return r.From.Format("Jan 2, 2006") + " – " + last.Format("Jan 2, 2006")
}

// WithTimeout bounds one tool's database work to QueryTimeout.
func WithTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, QueryTimeout)
}

// F returns a pointer to v, for Chart.Value and Chart.Previous.
func F(v float64) *float64 { return &v }
