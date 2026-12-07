package events

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

const (
	// maxBreakdownValues is how many breakdown values keep their own
	// series; the rest fold into otherLabel.
	maxBreakdownValues = 10
	// maxQueryPoints is the most values a query result carries
	// (periods × series); a longer daily range is coarsened to fit.
	maxQueryPoints = 600
	// maxChartSeries is how many series the chart draws.
	maxChartSeries = 5
	otherLabel     = "(other)"
)

// The measures query_events computes.
const (
	measureCount       = "count"
	measureUniqueUsers = "unique_users"
	measureSum         = "sum"
	measureDuration    = "duration"
	measureAvgPerUser  = "avg_per_user"
)

func queryEventsTool() tools.Tool {
	return tools.Tool{
		Name:   "query_events",
		Module: module.KeyEvents,
		Group:  toolGroup,
		Description: "Time series and totals for 1 to 5 events: the tool for how many, how is it trending, " +
			"and which platform, app version or property value. " +
			"measure: count (events, each item's count measure included; the default), unique_users " +
			"(distinct identified users), sum (total of the events' sum measure, in whatever unit the app " +
			"sends, often revenue), duration (total of the duration measure, in seconds) or avg_per_user " +
			"(events per identified user). For unique_users and avg_per_user a series total is distinct over " +
			"the whole range, not the sum of its periods. " +
			"granularity: day (default), week (weeks start on Monday) or month; periods are named by their " +
			"first day, and the first and last period may be partial. " +
			"breakdown: none (one series per event; the default), platform (the sending app's platform: " +
			"web, ios, android, backend, other), app_version (the version the app sent; \"(not set)\" when " +
			"none) or property:<key> (that property's values; \"(not set)\" when the event lacked it; " +
			"describe_event lists the keys). A breakdown keeps the top 10 values and folds the rest into " +
			"\"(other)\", and its series sum the listed events (event_totals splits them). " +
			"compare: previous_period adds the totals of the range of the same length just before, and the " +
			"change in percent. " +
			"count, sum and duration (with no breakdown, or by platform) come from permanent daily totals " +
			"and reach back as far as data exists; unique_users, avg_per_user, property breakdowns, and " +
			"app_version with a measure other than count read raw events, kept only for the retention " +
			"window, so their range is shortened to it (the result says so). A daily range too long for 600 " +
			"values is coarsened to weeks or months (the result says so). Default range: the last 30 days. " +
			"Event keys must be exact; list_events has them.",
		Schema: toolSchema(
			`"events":{"type":"array","items":{"type":"string","minLength":1,"maxLength":128},"minItems":1,"maxItems":5,"description":"1 to 5 event keys, exactly as list_events returns them."},`+
				rangeSchema+
				`,"granularity":{"type":"string","enum":["day","week","month"],"description":"Period of each value. Default day."}`+
				`,"measure":{"type":"string","enum":["count","unique_users","sum","duration","avg_per_user"],"description":"What each value measures. Default count."}`+
				`,"breakdown":{"type":"string","pattern":"^(none|platform|app_version|property:.+)$","description":"none, platform, app_version or property:<key>. Default none."}`+
				`,"compare":{"type":"string","enum":["none","previous_period"],"description":"previous_period adds the previous range's totals and the change in percent. Default none."}`,
			"events"),
		Run: runQueryEvents,
	}
}

type queryEventsInput struct {
	Events []string `json:"events"`
	rangeInput
	Granularity string `json:"granularity"`
	Measure     string `json:"measure"`
	Breakdown   string `json:"breakdown"`
	Compare     string `json:"compare"`
}

type querySeries struct {
	Name          string    `json:"name"`
	Label         string    `json:"label,omitempty"`
	Values        []float64 `json:"values"`
	Total         float64   `json:"total"`
	PreviousTotal *float64  `json:"previous_total,omitempty"`
	ChangePct     *float64  `json:"change_pct,omitempty"`
}

type queryPrevious struct {
	Range rangeJSON `json:"range"`
	Total float64   `json:"total"`
}

type queryEventsData struct {
	Events          []string           `json:"events"`
	Measure         string             `json:"measure"`
	Unit            string             `json:"unit,omitempty"`
	Granularity     string             `json:"granularity"`
	Breakdown       string             `json:"breakdown,omitempty"`
	Range           rangeJSON          `json:"range"`
	Periods         []string           `json:"periods"`
	Series          []querySeries      `json:"series"`
	BreakdownValues int                `json:"breakdown_values,omitempty"`
	EventTotals     map[string]float64 `json:"event_totals,omitempty"`
	Total           float64            `json:"total"`
	Previous        *queryPrevious     `json:"previous,omitempty"`
	ChangePct       *float64           `json:"change_pct,omitempty"`
	Notes           []string           `json:"notes,omitempty"`
}

// queryPlan is one validated query_events request.
type queryPlan struct {
	keys    []string
	measure string
	gran    string
	bd      string // "", "platform", "app_version" or "property"
	prop    string
}

// users reports whether the measure counts identified users, which makes
// the read raw and identified-only.
func (p *queryPlan) users() bool {
	return p.measure == measureUniqueUsers || p.measure == measureAvgPerUser
}

// raw reports whether the query reads raw occurrences rather than the
// permanent daily buckets.
func (p *queryPlan) raw() bool {
	return p.users() || p.bd == "property" || (p.bd == "app_version" && p.measure != measureCount)
}

func runQueryEvents(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
	var in queryEventsInput
	if err := tools.Decode(input, &in); err != nil {
		return nil, err
	}
	keys, err := eventKeys(in.Events, "events", 1, 5, true)
	if err != nil {
		return nil, err
	}
	p := &queryPlan{keys: keys, measure: in.Measure, gran: in.Granularity}
	switch p.measure {
	case "":
		p.measure = measureCount
	case measureCount, measureUniqueUsers, measureSum, measureDuration, measureAvgPerUser:
	default:
		return nil, fmt.Errorf("measure must be count, unique_users, sum, duration or avg_per_user, got %q", in.Measure)
	}
	switch p.gran {
	case "":
		p.gran = "day"
	case "day", "week", "month":
	default:
		return nil, fmt.Errorf("granularity must be day, week or month, got %q", in.Granularity)
	}
	switch bd := strings.TrimSpace(in.Breakdown); {
	case bd == "" || bd == "none":
	case bd == "platform" || bd == "app_version":
		p.bd = bd
	case strings.HasPrefix(bd, "property:"):
		p.bd, p.prop = "property", strings.TrimSpace(strings.TrimPrefix(bd, "property:"))
		if !validPropertyKey(p.prop) {
			return nil, fmt.Errorf("breakdown property:<key> needs a property key without '.' or '$', got %q", bd)
		}
	default:
		return nil, fmt.Errorf("breakdown must be none, platform, app_version or property:<key>, got %q", in.Breakdown)
	}
	compare := in.Compare == "previous_period"
	if in.Compare != "" && in.Compare != "none" && !compare {
		return nil, fmt.Errorf("compare must be none or previous_period, got %q", in.Compare)
	}
	if p.users() && !enabled(env, module.KeyUsers) {
		return nil, usersOff
	}
	r, err := tools.ResolveRange(env, in.Days, in.From, in.To, 30)
	if err != nil {
		return nil, err
	}

	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	evs, err := loadEvents(ctx, env, keys)
	if err != nil {
		return nil, err
	}
	if p.bd == "property" {
		n, err := env.Data.C(store.ColProperties).CountDocuments(ctx,
			env.Scope.Filter(bson.M{"kind": PropertyKindEvent, "scope_key": bson.M{"$in": keys}, "key": p.prop}),
			countOpts())
		if err != nil {
			return nil, dbError(err)
		}
		if n == 0 {
			return nil, fmt.Errorf("property %q was never sent with %s; describe_event lists an event's property keys",
				p.prop, strings.Join(quoteAll(keys), ", "))
		}
	}

	var notes []string
	if p.raw() {
		var note string
		if r, note, err = clampRaw(env, r); err != nil {
			return nil, err
		}
		if note != "" {
			notes = append(notes, note)
		}
	}
	series := len(keys)
	if p.bd != "" {
		series = maxBreakdownValues + 2 // the top values, (other) and (not set)
	}
	if g := fitGranularity(r, p.gran, series); g != p.gran {
		notes = append(notes, fmt.Sprintf("granularity changed from %s to %s: a result carries at most %d values",
			p.gran, g, maxQueryPoints))
		p.gran = g
	}

	cur, err := p.run(ctx, env, r, nil)
	if err != nil {
		return nil, err
	}
	var prev *queryResult
	var prevRange tools.Range
	if compare {
		prevRange = r.Previous()
		if p.raw() && !rawCovers(env, prevRange) {
			notes = append(notes, "no comparison: the previous period starts before the raw retention window; "+
				"use a range of at most half the retention days")
		} else if prev, err = p.run(ctx, env, prevRange, cur.top); err != nil {
			return nil, err
		}
	}
	if p.users() {
		notes = append(notes, "only identified events (with a user id) are counted")
	}
	if p.bd != "" && len(keys) > 1 {
		notes = append(notes, "breakdown series sum the listed events")
	}

	return p.assemble(evs, r, cur, prev, prevRange, notes), nil
}

// fitGranularity coarsens gran until periods × series fits
// maxQueryPoints.
func fitGranularity(r tools.Range, gran string, series int) string {
	for _, g := range []string{"day", "week", "month"} {
		if g == "day" && gran != "day" || g == "week" && gran == "month" {
			continue
		}
		if len(periodList(r, g))*series <= maxQueryPoints || g == "month" {
			return g
		}
	}
	return gran
}

// ---- computing ----

// acc accumulates one cell: events (count-weighted), the two measures and
// distinct users.
type acc struct {
	N     float64 `bson:"n"`
	Sum   float64 `bson:"sum"`
	Dur   float64 `bson:"dur"`
	Users float64 `bson:"users"`
}

func (a *acc) add(b acc) {
	a.N += b.N
	a.Sum += b.Sum
	a.Dur += b.Dur
	a.Users += b.Users
}

// value is the plan's measure of one cell.
func (p *queryPlan) value(a *acc) float64 {
	if a == nil {
		return 0
	}
	switch p.measure {
	case measureSum:
		return a.Sum
	case measureDuration:
		return a.Dur
	case measureUniqueUsers:
		return a.Users
	case measureAvgPerUser:
		if a.Users == 0 {
			return 0
		}
		return a.N / a.Users
	default:
		return a.N
	}
}

// queryResult is one range's numbers: per series and period, per series,
// per event and in all.
type queryResult struct {
	cells    map[string]map[string]*acc
	series   map[string]*acc
	events   map[string]*acc
	all      acc
	top      []any // breakdown values kept by name, best first
	distinct int   // distinct breakdown values before folding
}

func newQueryResult() *queryResult {
	return &queryResult{
		cells:  map[string]map[string]*acc{},
		series: map[string]*acc{},
		events: map[string]*acc{},
	}
}

// addCell adds an additive cell (no user measure) and rolls it up.
func (q *queryResult) addCell(series, period, event string, a acc) {
	q.cell(series, period).add(a)
	q.seriesAcc(series).add(a)
	q.eventAcc(event).add(a)
	q.all.add(a)
}

func (q *queryResult) cell(series, period string) *acc {
	m := q.cells[series]
	if m == nil {
		m = map[string]*acc{}
		q.cells[series] = m
	}
	a := m[period]
	if a == nil {
		a = &acc{}
		m[period] = a
	}
	return a
}

func (q *queryResult) seriesAcc(series string) *acc {
	a := q.series[series]
	if a == nil {
		a = &acc{}
		q.series[series] = a
	}
	return a
}

func (q *queryResult) eventAcc(event string) *acc {
	a := q.events[event]
	if a == nil {
		a = &acc{}
		q.events[event] = a
	}
	return a
}

// run computes one range. top fixes the breakdown values (the current
// range's, when computing the previous one); nil picks them.
func (p *queryPlan) run(ctx context.Context, env tools.Env, r tools.Range, top []any) (*queryResult, error) {
	switch {
	case p.raw():
		return p.runRaw(ctx, env, r, top)
	case p.bd == "app_version":
		return p.runVersions(ctx, env, r, top)
	default:
		return p.runDaily(ctx, env, r)
	}
}

// runDaily reads the permanent daily buckets: count, sum and duration per
// event, optionally by platform.
func (p *queryPlan) runDaily(ctx context.Context, env tools.Env, r tools.Range) (*queryResult, error) {
	cur, err := env.Data.C(store.ColAggDaily).Aggregate(ctx, []bson.M{
		{"$match": dayMatch(env.Scope, r, p.keys)},
		{"$group": bson.M{
			"_id": bson.D{{Key: "d", Value: "$day"}, {Key: "e", Value: "$event_key"}, {Key: "p", Value: "$platform"}},
			"n":   bson.M{"$sum": "$count"}, "sum": bson.M{"$sum": "$sum"}, "dur": bson.M{"$sum": "$duration"},
		}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var rows []struct {
		Id struct {
			D string `bson:"d"`
			E string `bson:"e"`
			P string `bson:"p"`
		} `bson:"_id"`
		A acc `bson:",inline"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, dbError(err)
	}
	q := newQueryResult()
	for _, row := range rows {
		series := row.Id.E
		if p.bd == "platform" {
			series = valueLabel(row.Id.P)
		}
		q.addCell(series, periodKey(row.Id.D, p.gran), row.Id.E, row.A)
	}
	return q, nil
}

// runVersions breaks counts down by app version from the per-version
// buckets; what the daily buckets counted beyond them carried no version.
func (p *queryPlan) runVersions(ctx context.Context, env tools.Env, r tools.Range, top []any) (*queryResult, error) {
	db := env.Data
	match := dayMatch(env.Scope, r, p.keys)
	q := newQueryResult()
	if top == nil {
		var err error
		if q.top, q.distinct, err = topValuesOf(ctx, db.C(store.ColAggVersion), []bson.M{
			{"$match": match},
			{"$group": bson.M{"_id": "$version", "m": bson.M{"$sum": "$count"}}},
		}); err != nil {
			return nil, err
		}
	} else {
		q.top = top
	}
	cur, err := db.C(store.ColAggVersion).Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$group": bson.M{
			"_id": bson.D{{Key: "d", Value: "$day"}, {Key: "e", Value: "$event_key"},
				{Key: "s", Value: bson.M{"$indexOfArray": bson.A{bson.M{"$literal": q.top}, "$version"}}}},
			"n": bson.M{"$sum": "$count"},
		}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var rows []struct {
		Id struct {
			D string `bson:"d"`
			E string `bson:"e"`
			S any    `bson:"s"`
		} `bson:"_id"`
		N float64 `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, dbError(err)
	}
	versioned := map[string]float64{}
	for _, row := range rows {
		versioned[row.Id.D+"\x00"+row.Id.E] += row.N
		q.addCell(topLabel(row.Id.S, q.top), periodKey(row.Id.D, p.gran), row.Id.E, acc{N: row.N})
	}
	dcur, err := db.C(store.ColAggDaily).Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$group": bson.M{
			"_id": bson.D{{Key: "d", Value: "$day"}, {Key: "e", Value: "$event_key"}},
			"n":   bson.M{"$sum": "$count"},
		}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var daily []struct {
		Id struct {
			D string `bson:"d"`
			E string `bson:"e"`
		} `bson:"_id"`
		N float64 `bson:"n"`
	}
	if err := dcur.All(ctx, &daily); err != nil {
		return nil, dbError(err)
	}
	for _, row := range daily {
		if rest := row.N - versioned[row.Id.D+"\x00"+row.Id.E]; rest > 0 {
			q.addCell(notSet, periodKey(row.Id.D, p.gran), row.Id.E, acc{N: rest})
		}
	}
	return q, nil
}

// valueExpr is the breakdown's value on an occurrence; a missing value
// reads as null, the "(not set)" bucket.
func (p *queryPlan) valueExpr() any {
	switch p.bd {
	case "platform":
		return "$platform"
	case "app_version":
		return bson.M{"$ifNull": bson.A{"$version", nil}}
	case "property":
		return bson.M{"$ifNull": bson.A{"$properties." + p.prop, nil}}
	}
	return "$event_key"
}

// measureExpr is what a raw $group sums to rank breakdown values by an
// additive measure.
func (p *queryPlan) measureExpr() any {
	switch p.measure {
	case measureSum:
		return "$sum"
	case measureDuration:
		return "$duration"
	}
	return countExpr
}

// runRaw reads raw occurrences: the user measures, property breakdowns
// and versions of a non-count measure. Every occurrence weighs its count
// measure, the way the counters do.
func (p *queryPlan) runRaw(ctx context.Context, env tools.Env, r tools.Range, top []any) (*queryResult, error) {
	col := env.Data.C(store.ColOccurrences)
	match := occMatch(env.Scope, r.From, r.To, p.keys, p.users())
	q := newQueryResult()
	series := any("$event_key")
	if p.bd != "" {
		if top == nil {
			rank := []bson.M{{"$match": match},
				{"$group": bson.M{"_id": p.valueExpr(), "m": bson.M{"$sum": p.measureExpr()}}}}
			if p.users() {
				rank = []bson.M{{"$match": match},
					{"$group": bson.M{"_id": bson.D{{Key: "v", Value: p.valueExpr()}, {Key: "u", Value: "$user_id"}}}},
					{"$group": bson.M{"_id": "$_id.v", "m": bson.M{"$sum": 1}}}}
			}
			var err error
			if q.top, q.distinct, err = topValuesOf(ctx, col, rank); err != nil {
				return nil, err
			}
		} else {
			q.top = top
		}
		series = bson.M{"$indexOfArray": bson.A{bson.M{"$literal": q.top}, p.valueExpr()}}
	}
	label := func(s any) string {
		if p.bd == "" {
			str, _ := s.(string)
			return str
		}
		return topLabel(s, q.top)
	}

	if !p.users() {
		cur, err := col.Aggregate(ctx, []bson.M{
			{"$match": match},
			{"$group": bson.M{
				"_id": bson.D{{Key: "p", Value: periodExpr(p.gran)}, {Key: "s", Value: series}, {Key: "e", Value: "$event_key"}},
				"n":   bson.M{"$sum": countExpr}, "sum": bson.M{"$sum": "$sum"}, "dur": bson.M{"$sum": "$duration"},
			}},
		}, aggOpts())
		if err != nil {
			return nil, dbError(err)
		}
		var rows []struct {
			Id struct {
				P string `bson:"p"`
				S any    `bson:"s"`
				E string `bson:"e"`
			} `bson:"_id"`
			A acc `bson:",inline"`
		}
		if err := cur.All(ctx, &rows); err != nil {
			return nil, dbError(err)
		}
		for _, row := range rows {
			q.addCell(label(row.Id.S), row.Id.P, row.Id.E, row.A)
		}
		return q, nil
	}

	// Distinct users do not add up across periods, series or events, so
	// each level is counted on its own from the (period, series, event,
	// user) cells.
	pair := func(a, b string) bson.D {
		return bson.D{{Key: a, Value: "$_id." + a}, {Key: b, Value: "$_id." + b}}
	}
	usersOf := func(id any) bson.M {
		return bson.M{"$group": bson.M{"_id": id, "users": bson.M{"$sum": 1}, "n": bson.M{"$sum": "$n"}}}
	}
	cur, err := col.Aggregate(ctx, []bson.M{
		{"$match": match},
		{"$group": bson.M{
			"_id": bson.D{{Key: "p", Value: periodExpr(p.gran)}, {Key: "s", Value: series},
				{Key: "e", Value: "$event_key"}, {Key: "u", Value: "$user_id"}},
			"n": bson.M{"$sum": countExpr},
		}},
		{"$facet": bson.M{
			"cells": bson.A{
				bson.M{"$group": bson.M{"_id": bson.D{{Key: "p", Value: "$_id.p"}, {Key: "s", Value: "$_id.s"}, {Key: "u", Value: "$_id.u"}},
					"n": bson.M{"$sum": "$n"}}},
				usersOf(pair("p", "s")),
			},
			"series": bson.A{
				bson.M{"$group": bson.M{"_id": pair("s", "u"), "n": bson.M{"$sum": "$n"}}},
				usersOf("$_id.s"),
			},
			"events": bson.A{
				bson.M{"$group": bson.M{"_id": pair("e", "u"), "n": bson.M{"$sum": "$n"}}},
				usersOf("$_id.e"),
			},
			"all": bson.A{
				bson.M{"$group": bson.M{"_id": "$_id.u", "n": bson.M{"$sum": "$n"}}},
				usersOf(nil),
			},
		}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	type keyed struct {
		Id any `bson:"_id"`
		A  acc `bson:",inline"`
	}
	var res []struct {
		Cells []struct {
			Id struct {
				P string `bson:"p"`
				S any    `bson:"s"`
			} `bson:"_id"`
			A acc `bson:",inline"`
		} `bson:"cells"`
		Series []keyed `bson:"series"`
		Events []keyed `bson:"events"`
		All    []keyed `bson:"all"`
	}
	if err := cur.All(ctx, &res); err != nil {
		return nil, dbError(err)
	}
	if len(res) == 0 {
		return q, nil
	}
	for _, c := range res[0].Cells {
		q.cell(label(c.Id.S), c.Id.P).add(c.A)
	}
	for _, s := range res[0].Series {
		q.seriesAcc(label(s.Id)).add(s.A)
	}
	for _, e := range res[0].Events {
		k, _ := e.Id.(string)
		q.eventAcc(k).add(e.A)
	}
	if len(res[0].All) > 0 {
		q.all = res[0].All[0].A
	}
	return q, nil
}

// topValuesOf runs a pipeline ending in {_id: value, m: measure} and
// returns the maxBreakdownValues best values and how many there were.
func topValuesOf(ctx context.Context, col *store.Coll, pipeline []bson.M) ([]any, int, error) {
	pipeline = append(pipeline,
		bson.M{"$sort": bson.D{{Key: "m", Value: -1}, {Key: "_id", Value: 1}}},
		bson.M{"$facet": bson.M{
			"top":   bson.A{bson.M{"$limit": maxBreakdownValues}},
			"count": bson.A{bson.M{"$count": "n"}},
		}})
	cur, err := col.Aggregate(ctx, pipeline, aggOpts())
	if err != nil {
		return nil, 0, dbError(err)
	}
	var res []struct {
		Top []struct {
			Id any `bson:"_id"`
		} `bson:"top"`
		Count []struct {
			N int `bson:"n"`
		} `bson:"count"`
	}
	if err := cur.All(ctx, &res); err != nil {
		return nil, 0, dbError(err)
	}
	top := []any{}
	distinct := 0
	if len(res) > 0 {
		for _, t := range res[0].Top {
			top = append(top, t.Id)
		}
		if len(res[0].Count) > 0 {
			distinct = res[0].Count[0].N
		}
	}
	return top, distinct, nil
}

// topLabel names the series of a $indexOfArray position into top: the
// value's label, or otherLabel for a value outside it (-1).
func topLabel(s any, top []any) string {
	i := -1
	switch x := s.(type) {
	case int32:
		i = int(x)
	case int64:
		i = int(x)
	case float64:
		i = int(x)
	}
	if i < 0 || i >= len(top) {
		return otherLabel
	}
	return valueLabel(top[i])
}

// ---- periods ----

// periodStart is the first day of the period day falls in. Weeks start
// on Monday.
func periodStart(day time.Time, gran string) time.Time {
	switch gran {
	case "week":
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	case "month":
		return time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return day
}

// periodKey maps a bucket's day ("2006-01-02") to its period's key.
func periodKey(day, gran string) string {
	if gran == "day" {
		return day
	}
	t, err := time.Parse(tools.DayLayout, day)
	if err != nil {
		return day
	}
	return periodStart(t, gran).Format(tools.DayLayout)
}

// periodList lists the periods r touches, oldest first.
func periodList(r tools.Range, gran string) []string {
	var out []string
	last := ""
	for d := r.From; d.Before(r.To); d = d.AddDate(0, 0, 1) {
		if k := periodStart(d, gran).Format(tools.DayLayout); k != last {
			out = append(out, k)
			last = k
		}
	}
	return out
}

// periodExpr computes an occurrence's period key in the database, the
// same keys periodKey gives (UTC; weeks start on Monday).
func periodExpr(gran string) bson.M {
	var date any = "$timestamp"
	format := "%Y-%m-%d"
	switch gran {
	case "week":
		// $dayOfWeek is 1 on Sunday, so (dow+5)%7 days back is Monday.
		date = bson.M{"$subtract": bson.A{"$timestamp", bson.M{"$multiply": bson.A{
			bson.M{"$mod": bson.A{bson.M{"$add": bson.A{bson.M{"$dayOfWeek": "$timestamp"}, 5}}, 7}},
			int64(24 * time.Hour / time.Millisecond),
		}}}}
	case "month":
		format = "%Y-%m-01"
	}
	return bson.M{"$dateToString": bson.M{"format": format, "date": date}}
}

// ---- the result ----

func (p *queryPlan) unit() string {
	switch p.measure {
	case measureUniqueUsers:
		return "users"
	case measureDuration:
		return "s"
	case measureAvgPerUser:
		return "events per user"
	case measureSum:
		return ""
	}
	return "events"
}

func (p *queryPlan) phrase() string {
	switch p.measure {
	case measureUniqueUsers:
		return "unique users"
	case measureSum:
		return "sum"
	case measureDuration:
		return "duration (s)"
	case measureAvgPerUser:
		return "events per user"
	}
	return "events"
}

// assemble renders the computed ranges as the model's data and the chart.
func (p *queryPlan) assemble(evs []models.Event, r tools.Range, cur, prev *queryResult,
	prevRange tools.Range, notes []string) *tools.Result {
	periods := periodList(r, p.gran)
	names := map[string]string{}
	titles := make([]string, 0, len(evs))
	for _, e := range evs {
		names[e.Key] = displayName(e)
		titles = append(titles, nameOrKey(e))
	}

	var order []string
	if p.bd == "" {
		order = append(order, p.keys...)
	} else {
		for s := range cur.series {
			order = append(order, s)
		}
		sort.Slice(order, func(i, j int) bool {
			a, b := order[i], order[j]
			if (a == otherLabel) != (b == otherLabel) {
				return b == otherLabel
			}
			if va, vb := p.value(cur.series[a]), p.value(cur.series[b]); va != vb {
				return va > vb
			}
			return a < b
		})
	}

	out := queryEventsData{
		Events: p.keys, Measure: p.measure, Unit: p.unit(), Granularity: p.gran,
		Range: rangeOut(r), Periods: periods, Series: []querySeries{},
		Total: round(p.value(&cur.all), 2), Notes: notes,
	}
	if p.bd != "" {
		out.Breakdown = p.bd
		if p.bd == "property" {
			out.Breakdown = "property:" + p.prop
		}
		out.BreakdownValues = cur.distinct
		if len(p.keys) > 1 {
			out.EventTotals = map[string]float64{}
			for _, k := range p.keys {
				out.EventTotals[k] = round(p.value(cur.events[k]), 2)
			}
		}
	}
	for _, name := range order {
		qs := querySeries{Name: name, Values: make([]float64, len(periods)),
			Total: round(p.value(cur.series[name]), 2)}
		if p.bd == "" {
			qs.Label = names[name]
		}
		for i, per := range periods {
			qs.Values[i] = round(p.value(cur.cells[name][per]), 2)
		}
		if prev != nil {
			pt := round(p.value(prev.series[name]), 2)
			qs.PreviousTotal = &pt
			qs.ChangePct = changePct(qs.Total, pt)
		}
		out.Series = append(out.Series, qs)
	}
	if prev != nil {
		out.Previous = &queryPrevious{Range: rangeOut(prevRange), Total: round(p.value(&prev.all), 2)}
		out.ChangePct = changePct(out.Total, out.Previous.Total)
	}

	title := strings.Join(titles, ", ")
	if p.bd != "" {
		title += " by " + strings.TrimPrefix(out.Breakdown, "property:")
	}
	chart := &tools.Chart{
		Kind:   tools.ChartLine,
		Title:  title + " · " + p.phrase() + " per " + p.gran + " · " + r.Label(),
		Unit:   p.unit(),
		Labels: periods,
		Link:   eventLink(p.keys[0]),
	}
	for i, qs := range out.Series {
		if i == maxChartSeries {
			break
		}
		name := qs.Name
		if qs.Label != "" {
			name = qs.Label
		}
		chart.Series = append(chart.Series, tools.Series{Name: name, Values: qs.Values})
	}
	// One daily series compared: the previous period drawn day for day
	// beside it (the two ranges have the same number of days).
	if prev != nil && len(order) == 1 && p.gran == "day" {
		pp := periodList(prevRange, "day")
		vals := make([]float64, len(periods))
		for i := range vals {
			if i < len(pp) {
				vals[i] = round(p.value(prev.cells[order[0]][pp[i]]), 2)
			}
		}
		chart.Series = append(chart.Series, tools.Series{Name: "Previous period", Values: vals})
	}
	return &tools.Result{Data: out, Chart: chart}
}
