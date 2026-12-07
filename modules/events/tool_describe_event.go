package events

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// describeTopValues is how many values each flagged property shows.
const describeTopValues = 5

func describeEventTool() tools.Tool {
	return tools.Tool{
		Name:   "describe_event",
		Module: module.KeyEvents,
		Group:  toolGroup,
		Description: "Everything about one event over a date range: display name, description, built-in and " +
			"hidden flags, first and last time it was received (UTC), total events with the total of the " +
			"previous range of the same length and the change in percent, unique identified users, the " +
			"totals of its sum measure (in the unit the app sends, e.g. revenue) and duration measure (seconds) " +
			"when it carries them, events per platform, the property keys it has been sent with (whether an " +
			"admin flagged each for reports, and the data model a property links to), and the top values of " +
			"up to 3 flagged properties. Use it after list_events, before query_events, to learn what an " +
			"event carries and which property:<key> breakdowns exist. Event counts and measures come from " +
			"permanent daily totals; unique users and property values come from raw events, kept only for the " +
			"retention window (the result says when the range was shortened). Default range: the last 30 days. " +
			"An unknown key is an error; list_events has the keys.",
		Schema: toolSchema(`"event":{"type":"string","minLength":1,"maxLength":128,"description":"The event key, exactly as list_events returns it."},`+
			rangeSchema, "event"),
		Run: runDescribeEvent,
	}
}

type describeEventInput struct {
	Event string `json:"event"`
	rangeInput
}

type platformCount struct {
	Platform string `json:"platform"`
	Events   int64  `json:"events"`
}

type propertyInfo struct {
	Key     string `json:"key"`
	Report  bool   `json:"report,omitempty"`
	LinksTo string `json:"links_to,omitempty"`
}

type valueCount struct {
	Value  string `json:"value"`
	Events int64  `json:"events"`
}

type topValues struct {
	Property string       `json:"property"`
	Values   []valueCount `json:"values"`
	Other    int64        `json:"other,omitempty"`
}

type describeEventData struct {
	Key                    string          `json:"key"`
	Name                   string          `json:"name,omitempty"`
	Description            string          `json:"description,omitempty"`
	Builtin                bool            `json:"builtin,omitempty"`
	Hidden                 bool            `json:"hidden,omitempty"`
	FirstSeen              string          `json:"first_seen,omitempty"`
	LastSeen               string          `json:"last_seen,omitempty"`
	Range                  rangeJSON       `json:"range"`
	Events                 int64           `json:"events"`
	EventsPreviousRange    int64           `json:"events_previous_range"`
	ChangePct              *float64        `json:"change_pct,omitempty"`
	UniqueUsers            *int64          `json:"unique_users,omitempty"`
	Sum                    *float64        `json:"sum,omitempty"`
	SumPerEvent            *float64        `json:"sum_per_event,omitempty"`
	DurationSeconds        *float64        `json:"duration_seconds,omitempty"`
	DurationSecondsPerItem *float64        `json:"duration_seconds_per_event,omitempty"`
	Platforms              []platformCount `json:"platforms"`
	Properties             []propertyInfo  `json:"properties"`
	PropertiesTotal        int             `json:"properties_total,omitempty"`
	TopValues              []topValues     `json:"top_values,omitempty"`
	RawRange               *rangeJSON      `json:"raw_range,omitempty"`
	Notes                  []string        `json:"notes,omitempty"`
}

func runDescribeEvent(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
	var in describeEventInput
	if err := tools.Decode(input, &in); err != nil {
		return nil, err
	}
	keys, err := eventKeys([]string{in.Event}, "event", 1, 1, true)
	if err != nil {
		return nil, fmt.Errorf("event is required: the event key, as list_events returns it")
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
	e := evs[0]
	key := e.Key
	sc := env.Scope
	db := env.Data

	out := describeEventData{
		Key: key, Name: displayName(e), Description: cut(e.Description, 300),
		Builtin: e.Builtin, Hidden: e.Hidden,
		FirstSeen: timeOut(e.FirstSeen), LastSeen: timeOut(e.LastSeen),
		Range:      rangeOut(r),
		Platforms:  []platformCount{},
		Properties: []propertyInfo{},
	}

	// Totals, measures, platforms and the daily series: one pass over the
	// daily buckets of the range.
	cur, err := db.C(store.ColAggDaily).Aggregate(ctx, []bson.M{
		{"$match": dayMatch(sc, r, keys)},
		{"$group": bson.M{
			"_id": bson.D{{Key: "d", Value: "$day"}, {Key: "p", Value: "$platform"}},
			"n":   bson.M{"$sum": "$count"},
			"sum": bson.M{"$sum": "$sum"},
			"dur": bson.M{"$sum": "$duration"},
		}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var rows []struct {
		Id struct {
			D string `bson:"d"`
			P string `bson:"p"`
		} `bson:"_id"`
		N   int64   `bson:"n"`
		Sum float64 `bson:"sum"`
		Dur float64 `bson:"dur"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, dbError(err)
	}
	byDay := map[string]float64{}
	byPlatform := map[string]int64{}
	var sum, dur float64
	for _, row := range rows {
		out.Events += row.N
		byDay[row.Id.D] += float64(row.N)
		byPlatform[row.Id.P] += row.N
		sum += row.Sum
		dur += row.Dur
	}
	for p, n := range byPlatform {
		out.Platforms = append(out.Platforms, platformCount{Platform: p, Events: n})
	}
	sort.Slice(out.Platforms, func(i, j int) bool {
		if out.Platforms[i].Events != out.Platforms[j].Events {
			return out.Platforms[i].Events > out.Platforms[j].Events
		}
		return out.Platforms[i].Platform < out.Platforms[j].Platform
	})
	if sum != 0 {
		v := round(sum, 2)
		out.Sum = &v
		if out.Events > 0 {
			per := round(sum/float64(out.Events), 2)
			out.SumPerEvent = &per
		}
	}
	if dur > 0 {
		v := round(dur, 2)
		out.DurationSeconds = &v
		if out.Events > 0 {
			per := round(dur/float64(out.Events), 2)
			out.DurationSecondsPerItem = &per
		}
	}

	prev := r.Previous()
	pcur, err := db.C(store.ColAggDaily).Aggregate(ctx, []bson.M{
		{"$match": dayMatch(sc, prev, keys)},
		{"$group": bson.M{"_id": nil, "n": bson.M{"$sum": "$count"}}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var prows []struct {
		N int64 `bson:"n"`
	}
	if err := pcur.All(ctx, &prows); err != nil {
		return nil, dbError(err)
	}
	if len(prows) > 0 {
		out.EventsPreviousRange = prows[0].N
	}
	out.ChangePct = changePct(float64(out.Events), float64(out.EventsPreviousRange))

	// Registered properties: every key an occurrence carried.
	pc, err := db.C(store.ColProperties).Find(ctx,
		sc.Filter(bson.M{"kind": PropertyKindEvent, "scope_key": key}),
		findOpts().SetSort(bson.D{{Key: "report", Value: -1}, {Key: "key", Value: 1}}).
			SetProjection(bson.M{"key": 1, "report": 1, "ref_model": 1}).SetLimit(500))
	if err != nil {
		return nil, dbError(err)
	}
	var props []Property
	if err := pc.All(ctx, &props); err != nil {
		return nil, dbError(err)
	}
	var flagged []string
	for i, p := range props {
		if p.Report && len(flagged) < 3 {
			flagged = append(flagged, p.Key)
		}
		if i < tools.MaxRows {
			out.Properties = append(out.Properties, propertyInfo{Key: p.Key, Report: p.Report, LinksTo: p.RefModel})
		}
	}
	if len(props) > tools.MaxRows {
		out.PropertiesTotal = len(props)
		out.Notes = append(out.Notes, fmt.Sprintf("showing %d of %d property keys, flagged ones first",
			tools.MaxRows, len(props)))
	}

	// Raw reads: unique users and the flagged properties' values.
	usersOn := enabled(env, module.KeyUsers)
	if usersOn || len(flagged) > 0 {
		rr, note, err := clampRaw(env, r)
		if err != nil {
			out.Notes = append(out.Notes, "unique users and property values are left out: "+err.Error())
		} else {
			if note != "" {
				rj := rangeOut(rr)
				out.RawRange = &rj
				out.Notes = append(out.Notes, "unique users and property values: "+note)
			}
			if usersOn {
				uniq, err := usersPerEvent(ctx, env, rr.From, rr.To, keys)
				if err != nil {
					return nil, err
				}
				n := uniq[key]
				out.UniqueUsers = &n
			}
			for _, pk := range flagged {
				tv, err := propertyTopValues(ctx, env, rr, key, pk)
				if err != nil {
					return nil, err
				}
				out.TopValues = append(out.TopValues, tv)
			}
		}
	}
	if len(props) > 0 && len(flagged) == 0 {
		out.Notes = append(out.Notes, "no property is flagged for reports; query_events breaks any of them down, "+
			"e.g. breakdown property:"+props[0].Key)
	}

	series := make([]float64, 0, r.Days)
	labels := r.DayKeys()
	for _, d := range labels {
		series = append(series, byDay[d])
	}
	return &tools.Result{
		Data: out,
		Chart: &tools.Chart{
			Kind:   tools.ChartLine,
			Title:  nameOrKey(e) + " · events per day · " + r.Label(),
			Unit:   "events",
			Labels: labels,
			Series: []tools.Series{{Name: nameOrKey(e), Values: series}},
			Link:   eventLink(key),
		},
	}, nil
}

// propertyTopValues counts one property's values on one event's
// occurrences in r — anonymous ones included, each weighed by its count
// measure, so the values add up to the event's total (with the
// "(not set)" bucket for occurrences that lacked it).
func propertyTopValues(ctx context.Context, env tools.Env, r tools.Range, eventKey, prop string) (topValues, error) {
	field := "$properties." + prop
	cur, err := env.Data.C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": occMatch(env.Scope, r.From, r.To, []string{eventKey}, false)},
		{"$group": bson.M{"_id": bson.M{"$ifNull": bson.A{field, nil}}, "n": bson.M{"$sum": countExpr}}},
		{"$sort": bson.D{{Key: "n", Value: -1}, {Key: "_id", Value: 1}}},
		{"$facet": bson.M{
			"top":   bson.A{bson.M{"$limit": describeTopValues}},
			"total": bson.A{bson.M{"$group": bson.M{"_id": nil, "n": bson.M{"$sum": "$n"}}}},
		}},
	}, aggOpts())
	if err != nil {
		return topValues{}, dbError(err)
	}
	var res []struct {
		Top []struct {
			Id any   `bson:"_id"`
			N  int64 `bson:"n"`
		} `bson:"top"`
		Total []struct {
			N int64 `bson:"n"`
		} `bson:"total"`
	}
	if err := cur.All(ctx, &res); err != nil {
		return topValues{}, dbError(err)
	}
	tv := topValues{Property: prop, Values: []valueCount{}}
	if len(res) == 0 {
		return tv, nil
	}
	var shown int64
	for _, v := range res[0].Top {
		tv.Values = append(tv.Values, valueCount{Value: valueLabel(v.Id), Events: v.N})
		shown += v.N
	}
	if len(res[0].Total) > 0 {
		tv.Other = res[0].Total[0].N - shown
	}
	return tv, nil
}

// validPropertyKey reports whether a property key can be read back as a
// field path: the worker never registers keys with '.' or '$'.
func validPropertyKey(k string) bool {
	return k != "" && len(k) <= maxPropertyKeyLen && !strings.ContainsAny(k, ".$")
}
