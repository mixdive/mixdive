package webstats

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// Above these lengths web_traffic answers per week, then per month, so a
// long range stays a small result.
const (
	maxTrafficDays  = 92
	maxTrafficWeeks = 400
)

// webTrafficTool answers visitors, sessions and page views over time.
func webTrafficTool() tools.Tool {
	return tools.Tool{
		Name:   "web_traffic",
		Module: module.KeyWeb,
		Group:  toolGroup,
		Description: "Web and app traffic over a date range (default: the last 30 days): visitors (distinct devices, i.e. " +
			"browsers or app installs, identified by the web tag's device id), new visitors (devices first seen in the " +
			"period), returning visitors (visitors minus new), sessions (started in the period) and page views. Totals " +
			"for the whole range count each visitor once (not the sum of the days). The series is per day, or per week " +
			"(Monday start) / month when asked or when the range is longer than 92 / 400 days; days are UTC. " +
			"compare \"previous_period\" adds the same-length range just before with its totals and percent changes. " +
			"Read from permanent counters, so any range up to 730 days is complete. Visitors are not identified users: " +
			"active_users counts those.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"properties": {
		` + rangeSchema + `,
		"granularity": {"type": "string", "enum": ["day", "week", "month"], "description": "Period of the series (default: day, or longer for long ranges)."},
		"compare": {"type": "string", "enum": ["previous_period"], "description": "Also answer the same-length range just before."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				rangeInput
				Granularity string `json:"granularity"`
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
			return runWebTraffic(ctx, s, env, in.rangeInput, in.Granularity, in.Compare != "")
		},
	}
}

// trafficTotals are one range's headline numbers.
type trafficTotals struct {
	Visitors, New, Returning, Sessions, PageViews int64
}

func (t trafficTotals) json() map[string]any {
	return map[string]any{
		"visitors": t.Visitors, "new_visitors": t.New, "returning_visitors": t.Returning,
		"sessions": t.Sessions, "page_views": t.PageViews,
	}
}

func runWebTraffic(ctx context.Context, s *store.ProjectData, env tools.Env, ri rangeInput, granularity string, compare bool) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	r, err := tools.ResolveRange(env, ri.Days, ri.From, ri.To, 30)
	if err != nil {
		return nil, err
	}
	var note string
	switch granularity {
	case "":
		granularity = "day"
		if r.Days > maxTrafficWeeks {
			granularity = "month"
		} else if r.Days > maxTrafficDays {
			granularity = "week"
		}
	case "day":
		if r.Days > maxTrafficDays {
			granularity = "week"
			note = fmt.Sprintf("answered per week: the range is longer than %d days", maxTrafficDays)
		}
	case "week", "month":
	default:
		return nil, fmt.Errorf("granularity must be day, week or month, got %q", granularity)
	}

	totals, err := trafficTotalsIn(ctx, s, sc, r)
	if err != nil {
		return nil, errDatabase(err)
	}
	series, err := trafficSeries(ctx, s, sc, r, granularity)
	if err != nil {
		return nil, errDatabase(err)
	}
	data := map[string]any{
		"range":       rangeJSON(r),
		"granularity": granularity,
		"totals":      totals.json(),
		"series":      series,
	}
	if compare {
		prev := r.Previous()
		pt, err := trafficTotalsIn(ctx, s, sc, prev)
		if err != nil {
			return nil, errDatabase(err)
		}
		data["previous"] = map[string]any{
			"range":  rangeJSON(prev),
			"totals": pt.json(),
			"change_pct": map[string]any{
				"visitors": pct(totals.Visitors, pt.Visitors), "new_visitors": pct(totals.New, pt.New),
				"returning_visitors": pct(totals.Returning, pt.Returning),
				"sessions":           pct(totals.Sessions, pt.Sessions), "page_views": pct(totals.PageViews, pt.PageViews),
			},
		}
	}
	if note != "" {
		data["note"] = note
	}
	return &tools.Result{
		Data: data,
		Chart: &tools.Chart{
			Kind: tools.ChartLine, Title: "Visitors and sessions per " + granularity + " · " + r.Label(),
			Labels: series["periods"].([]string),
			Series: []tools.Series{
				{Name: "Visitors", Values: series["visitors"].([]float64)},
				{Name: "Sessions", Values: series["sessions"].([]float64)},
			},
			Link: "/visitors",
		},
	}, nil
}

// trafficTotalsIn reads a range's totals: visitors as distinct devices
// from the device-day markers (exact, unlike summing days), new visitors
// as devices first seen in the range, sessions from the daily visitor
// rows, page views from the page_view daily buckets — the Visitors and
// Pages screens' numbers.
func trafficTotalsIn(ctx context.Context, s *store.ProjectData, sc store.Scope, r tools.Range) (trafficTotals, error) {
	var t trafficTotals
	cur, err := s.C(store.ColAggDeviceDays).Aggregate(ctx, []bson.M{
		{"$match": sc.Filter(bson.M{"day": dayFilter(r)})},
		{"$group": bson.M{"_id": "$device_id"}},
		{"$count": "n"},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return t, err
	}
	var n []struct {
		N int64 `bson:"n"`
	}
	if err := cur.All(ctx, &n); err != nil {
		return t, err
	}
	if len(n) > 0 {
		t.Visitors = n[0].N
	}
	t.New, err = s.C(store.ColDevices).CountDocuments(ctx,
		sc.Filter(bson.M{"first_seen": bson.M{"$gte": r.From, "$lt": r.To}}),
		options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return t, err
	}
	t.Returning = max(t.Visitors-t.New, 0)
	sums, err := sumField(ctx, s, store.ColAggVisitors, sc.Filter(bson.M{"day": dayFilter(r)}), "$sessions")
	if err != nil {
		return t, err
	}
	t.Sessions = sums
	t.PageViews, err = sumField(ctx, s, store.ColAggDaily,
		sc.Filter(bson.M{"event_key": models.BuiltinPageView, "day": dayFilter(r)}), "$count")
	return t, err
}

// sumField sums one numeric field over a collection's matching documents.
func sumField(ctx context.Context, s *store.ProjectData, col string, match bson.M, field string) (int64, error) {
	cur, err := s.C(col).Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$group": bson.M{"_id": nil, "v": bson.M{"$sum": field}}},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return 0, err
	}
	var rows []struct {
		V int64 `bson:"v"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0].V, nil
}

// trafficSeries reads the per-period numbers as parallel arrays. A day's
// visitors come from its visitor row; a week's or a month's are counted
// from the device-day markers, so a device active on three days of a week
// is one visitor of that week.
func trafficSeries(ctx context.Context, s *store.ProjectData, sc store.Scope, r tools.Range, granularity string) (map[string]any, error) {
	periods := periodStarts(r, granularity)
	index := make(map[string]int, len(periods))
	for i, p := range periods {
		index[p] = i
	}
	visitors := make([]float64, len(periods))
	newV := make([]float64, len(periods))
	returning := make([]float64, len(periods))
	sessions := make([]float64, len(periods))
	views := make([]float64, len(periods))
	slot := func(day string) (int, bool) {
		d, err := time.Parse(tools.DayLayout, day)
		if err != nil {
			return 0, false
		}
		i, ok := index[periodStart(d, granularity).Format(tools.DayLayout)]
		return i, ok
	}

	cur, err := s.C(store.ColAggVisitors).Find(ctx, sc.Filter(bson.M{"day": dayFilter(r)}),
		options.Find().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var rows []AggVisitors
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if i, ok := slot(row.Day); ok {
			newV[i] += float64(row.NewVisitors)
			sessions[i] += float64(row.Sessions)
			if granularity == "day" {
				visitors[i] += float64(row.Visitors)
			}
		}
	}
	if granularity != "day" {
		day := bson.M{"$dateFromString": bson.M{"dateString": "$day", "format": "%Y-%m-%d"}}
		key := bson.M{"$dateToString": bson.M{"format": periodFormat(granularity), "date": day}}
		vcur, err := s.C(store.ColAggDeviceDays).Aggregate(ctx, []bson.M{
			{"$match": sc.Filter(bson.M{"day": dayFilter(r)})},
			{"$group": bson.M{"_id": bson.D{
				{Key: "p", Value: key},
				{Key: "d", Value: "$device_id"},
			}}},
			{"$group": bson.M{"_id": "$_id.p", "n": bson.M{"$sum": 1}}},
		}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
		if err != nil {
			return nil, err
		}
		var vrows []struct {
			Period string `bson:"_id"`
			N      int64  `bson:"n"`
		}
		if err := vcur.All(ctx, &vrows); err != nil {
			return nil, err
		}
		for _, v := range vrows {
			if i, ok := index[periodKeyStart(v.Period, granularity)]; ok {
				visitors[i] = float64(v.N)
			}
		}
	}
	pcur, err := s.C(store.ColAggDaily).Aggregate(ctx, []bson.M{
		{"$match": sc.Filter(bson.M{"event_key": models.BuiltinPageView, "day": dayFilter(r)})},
		{"$group": bson.M{"_id": "$day", "v": bson.M{"$sum": "$count"}}},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var prows []struct {
		Day string `bson:"_id"`
		V   int64  `bson:"v"`
	}
	if err := pcur.All(ctx, &prows); err != nil {
		return nil, err
	}
	for _, p := range prows {
		if i, ok := slot(p.Day); ok {
			views[i] += float64(p.V)
		}
	}
	for i := range periods {
		returning[i] = max(visitors[i]-newV[i], 0)
	}
	return map[string]any{
		"periods": periods, "visitors": visitors, "new_visitors": newV,
		"returning_visitors": returning, "sessions": sessions, "page_views": views,
	}, nil
}
