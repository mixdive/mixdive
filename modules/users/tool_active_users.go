package users

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// maxDailyPeriods is the longest range answered day by day; a longer one
// is answered week by week, which keeps the result small.
const maxDailyPeriods = 120

// activeUsersTool counts distinct active users per period.
func activeUsersTool() tools.Tool {
	return tools.Tool{
		Name:   "active_users",
		Module: module.KeyUsers,
		Group:  toolGroup,
		Description: "Counts distinct identified active users (DAU, WAU, MAU): users who did at least one event as its main " +
			"actor, per day, week (Monday to Sunday, UTC) or month over a date range (default: the last 30 days, per day), " +
			"plus the distinct users over the whole range (not the sum of the periods: a user active on two days counts once). " +
			"Optional event: count only users who did that event key. compare \"previous_period\" adds the same-length range " +
			"just before, with its total and the percent change. Reads raw events, so ranges are clamped to the raw retention " +
			"window and the result says so; a daily range longer than 120 days is answered per week. The first and last " +
			"week or month may be partial. Anonymous visitors are not users: web_traffic counts those.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"properties": {
		` + rangeSchema + `,
		"granularity": {"type": "string", "enum": ["day", "week", "month"], "description": "Period length (default day)."},
		"event": {"type": "string", "description": "Count only users who did this event key."},
		"compare": {"type": "string", "enum": ["previous_period"], "description": "Also answer the same-length range just before."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				rangeInput
				Granularity string `json:"granularity"`
				Event       string `json:"event"`
				Compare     string `json:"compare"`
			}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			switch in.Compare {
			case "", "previous_period":
			default:
				return nil, fmt.Errorf("compare must be \"previous_period\" or left out, got %q", in.Compare)
			}
			return runActiveUsers(ctx, s, env, in.rangeInput, in.Granularity, strings.TrimSpace(in.Event), in.Compare != "")
		},
	}
}

func runActiveUsers(ctx context.Context, s *store.ProjectData, env tools.Env, ri rangeInput, granularity, event string, compare bool) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	switch granularity {
	case "":
		granularity = "day"
	case "day", "week", "month":
	default:
		return nil, fmt.Errorf("granularity must be day, week or month, got %q", granularity)
	}
	r, err := tools.ResolveRange(env, ri.Days, ri.From, ri.To, 30)
	if err != nil {
		return nil, err
	}
	r, note, err := rawRange(env, r)
	if err != nil {
		return nil, err
	}
	var notes []string
	if note != "" {
		notes = append(notes, note)
	}
	if granularity == "day" && r.Days > maxDailyPeriods {
		granularity = "week"
		notes = append(notes, fmt.Sprintf("answered per week: the range is longer than %d days", maxDailyPeriods))
	}
	if event != "" {
		ok, err := toolEventExists(ctx, s, sc, event)
		if err != nil {
			return nil, errDatabase(err)
		}
		if !ok {
			return nil, fmt.Errorf("unknown event key %q (keys are exact and case-sensitive); list the events to find it", event)
		}
	}

	cur, err := activeUsersIn(ctx, s, sc, r, granularity, event)
	if err != nil {
		return nil, errDatabase(err)
	}
	labels := periodStarts(r, granularity)
	values := make([]float64, len(labels))
	for i, p := range labels {
		values[i] = float64(cur.byPeriod[p])
	}
	data := map[string]any{
		"range":       rangeJSON(r),
		"granularity": granularity,
		"users":       cur.total,
		"series":      map[string]any{"periods": labels, "users": values},
	}
	if event != "" {
		data["event"] = event
	}
	series := []tools.Series{{Name: "Active users", Values: values}}
	chart := &tools.Chart{Kind: tools.ChartLine, Unit: "users", Labels: labels, Link: "/users"}
	if event != "" {
		chart.Link = "/events/" + url.PathEscape(event)
	}

	if compare {
		prev, pnote, perr := rawRange(env, r.Previous())
		if perr != nil {
			notes = append(notes, "no previous period: it lies before the raw retention window")
		} else {
			if pnote != "" {
				notes = append(notes, "previous period clamped: "+pnote)
			}
			pc, err := activeUsersIn(ctx, s, sc, prev, granularity, event)
			if err != nil {
				return nil, errDatabase(err)
			}
			plabels := periodStarts(prev, granularity)
			pvalues := make([]float64, len(labels))
			for i := range labels {
				if i < len(plabels) {
					pvalues[i] = float64(pc.byPeriod[plabels[i]])
				}
			}
			prevOut := map[string]any{"range": rangeJSON(prev), "users": pc.total, "series": pvalues}
			if pc.total > 0 {
				prevOut["change_pct"] = math.Round(float64(cur.total-pc.total)/float64(pc.total)*1000) / 10
			}
			data["previous"] = prevOut
			series = append(series, tools.Series{Name: "Previous period", Values: pvalues})
		}
	}
	if len(notes) > 0 {
		data["note"] = strings.Join(notes, "; ")
	}
	chart.Series = series
	chart.Title = "Active users per " + granularity + " · " + r.Label()
	return &tools.Result{Data: data, Chart: chart}, nil
}

// activeCounts is one range's answer: distinct users per period start
// day, and over the whole range.
type activeCounts struct {
	byPeriod map[string]int64
	total    int64
}

// periodExpr buckets an occurrence's timestamp into its period's key
// (periodFormat).
func periodExpr(granularity string) bson.M {
	return bson.M{"$dateToString": bson.M{"format": periodFormat(granularity), "date": "$timestamp"}}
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

// activeUsersIn counts distinct main actors per period and over the range,
// in one aggregation over the range's raw occurrences.
func activeUsersIn(ctx context.Context, s *store.ProjectData, sc store.Scope, r tools.Range, granularity, event string) (activeCounts, error) {
	match := sc.Filter(bson.M{
		"timestamp": bson.M{"$gte": r.From, "$lt": r.To},
		"user_id":   bson.M{"$exists": true, "$ne": ""},
	})
	if event != "" {
		match["event_key"] = event
	}
	cur, err := s.C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$project": bson.M{"u": "$user_id", "p": periodExpr(granularity)}},
		{"$facet": bson.M{
			"periods": bson.A{
				bson.M{"$group": bson.M{"_id": bson.D{{Key: "p", Value: "$p"}, {Key: "u", Value: "$u"}}}},
				bson.M{"$group": bson.M{"_id": "$_id.p", "users": bson.M{"$sum": 1}}},
			},
			"total": bson.A{bson.M{"$group": bson.M{"_id": "$u"}}, bson.M{"$count": "n"}},
		}},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return activeCounts{}, err
	}
	var out []struct {
		Periods []struct {
			Period string `bson:"_id"`
			Users  int64  `bson:"users"`
		} `bson:"periods"`
		Total []struct {
			N int64 `bson:"n"`
		} `bson:"total"`
	}
	if err := cur.All(ctx, &out); err != nil {
		return activeCounts{}, err
	}
	res := activeCounts{byPeriod: map[string]int64{}}
	if len(out) > 0 {
		for _, p := range out[0].Periods {
			res.byPeriod[periodKeyStart(p.Period, granularity)] = p.Users
		}
		if len(out[0].Total) > 0 {
			res.total = out[0].Total[0].N
		}
	}
	return res, nil
}

// periodStarts lists the first day of every period overlapping the range,
// oldest first — the labels the counts are read under.
func periodStarts(r tools.Range, granularity string) []string {
	start := r.From
	step := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	switch granularity {
	case "week":
		back := (int(start.Weekday()) + 6) % 7 // days since Monday
		start = start.AddDate(0, 0, -back)
		step = func(t time.Time) time.Time { return t.AddDate(0, 0, 7) }
	case "month":
		start = time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
		step = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
	}
	var out []string
	for t := start; t.Before(r.To); t = step(t) {
		out = append(out, t.Format(tools.DayLayout))
	}
	return out
}
