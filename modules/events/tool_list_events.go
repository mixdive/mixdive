package events

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// maxListedRegistry bounds how many event documents list_events reads.
// Auto-registration has no key cap, so a project flooded with junk keys
// must not make the tool unbounded.
const maxListedRegistry = 5000

func listEventsTool() tools.Tool {
	return tools.Tool{
		Name:   "list_events",
		Module: module.KeyEvents,
		Group:  toolGroup,
		Description: "Lists the project's registered events (every distinct event key ever received) ranked by " +
			"how often they happened in a date range: key, display name, description, built-in and hidden " +
			"flags, event count, unique identified users, share of all events in the range (percent) and " +
			"when the event was last received (UTC). Use it to find the exact key before describe_event, " +
			"query_events or funnel, and to answer what people do most. Counts include each item's count " +
			"measure (one item with count 3 counts 3) and come from permanent daily totals. Unique users " +
			"come from raw events, which are kept only for the retention window get_project reports, so on " +
			"a longer range they cover its retained part (the result says so). Returns at most 25 events, " +
			"most frequent first; use search to find others. Events an admin hid (junk or test keys) are " +
			"left out unless include_hidden is true. Default range: the last 30 days.",
		Schema: toolSchema(rangeSchema +
			`,"search":{"type":"string","maxLength":128,"description":"Case-insensitive text matched against the event key, display name and description."}` +
			`,"include_hidden":{"type":"boolean","description":"Also list events an admin hid. Default false."}`),
		Run: runListEvents,
	}
}

type listEventsInput struct {
	rangeInput
	Search        string `json:"search"`
	IncludeHidden bool   `json:"include_hidden"`
}

type listedEvent struct {
	Key         string  `json:"key"`
	Name        string  `json:"name,omitempty"`
	Description string  `json:"description,omitempty"`
	Builtin     bool    `json:"builtin,omitempty"`
	Hidden      bool    `json:"hidden,omitempty"`
	Events      int64   `json:"events"`
	UniqueUsers *int64  `json:"unique_users,omitempty"`
	SharePct    float64 `json:"share_pct"`
	LastSeen    string  `json:"last_seen,omitempty"`
}

type listEventsData struct {
	Range                 rangeJSON     `json:"range"`
	TotalEventsRegistered int64         `json:"total_events_registered"`
	Matching              int           `json:"matching"`
	EventsInRange         int64         `json:"events_in_range"`
	Events                []listedEvent `json:"events"`
	UniqueUsersRange      *rangeJSON    `json:"unique_users_range,omitempty"`
	Notes                 []string      `json:"notes,omitempty"`
}

func runListEvents(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
	var in listEventsInput
	if err := tools.Decode(input, &in); err != nil {
		return nil, err
	}
	r, err := tools.ResolveRange(env, in.Days, in.From, in.To, 30)
	if err != nil {
		return nil, err
	}
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	db := env.Data

	// Range totals per key, from the permanent daily buckets.
	cur, err := db.C(store.ColAggDaily).Aggregate(ctx, []bson.M{
		{"$match": sc.Filter(bson.M{"day": bson.M{
			"$gte": r.From.Format(tools.DayLayout), "$lt": r.To.Format(tools.DayLayout),
		}})},
		{"$group": bson.M{"_id": "$event_key", "v": bson.M{"$sum": "$count"}}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var sums []struct {
		Key string `bson:"_id"`
		V   int64  `bson:"v"`
	}
	if err := cur.All(ctx, &sums); err != nil {
		return nil, dbError(err)
	}
	totals := make(map[string]int64, len(sums))
	for _, s := range sums {
		totals[s.Key] = s.V
	}

	registered, err := db.C(store.ColEvents).CountDocuments(ctx, sc.Match(),
		countOpts())
	if err != nil {
		return nil, dbError(err)
	}

	// The share's base is every event the hidden filter lets through,
	// whatever the search: "this event is 12% of everything that happened".
	var inRange int64
	if in.IncludeHidden {
		for _, v := range totals {
			inRange += v
		}
	} else {
		hidden, err := hiddenKeys(ctx, env)
		if err != nil {
			return nil, err
		}
		for k, v := range totals {
			if !hidden[k] {
				inRange += v
			}
		}
	}

	filter := bson.M{}
	if !in.IncludeHidden {
		filter["hidden"] = bson.M{"$ne": true}
	}
	if q := strings.TrimSpace(in.Search); q != "" {
		re := primitive.Regex{Pattern: regexp.QuoteMeta(q), Options: "i"}
		filter["$or"] = bson.A{bson.M{"key": re}, bson.M{"display_name": re}, bson.M{"description": re}}
	}
	ecur, err := db.C(store.ColEvents).Find(ctx, sc.Filter(filter),
		findOpts().SetProjection(bson.M{
			"key": 1, "display_name": 1, "description": 1, "hidden": 1, "builtin": 1, "last_seen": 1,
		}).SetSort(bson.D{{Key: "last_seen", Value: -1}}).SetLimit(maxListedRegistry))
	if err != nil {
		return nil, dbError(err)
	}
	var evs []models.Event
	if err := ecur.All(ctx, &evs); err != nil {
		return nil, dbError(err)
	}
	sort.SliceStable(evs, func(i, j int) bool {
		ti, tj := totals[evs[i].Key], totals[evs[j].Key]
		if ti != tj {
			return ti > tj
		}
		if !evs[i].LastSeen.Equal(evs[j].LastSeen) {
			return evs[i].LastSeen.After(evs[j].LastSeen)
		}
		return evs[i].Key < evs[j].Key
	})

	out := listEventsData{
		Range:                 rangeOut(r),
		TotalEventsRegistered: registered,
		Matching:              len(evs),
		EventsInRange:         inRange,
		Events:                []listedEvent{},
	}
	if len(evs) == maxListedRegistry {
		out.Notes = append(out.Notes, fmt.Sprintf("only the %d most recently received matching events were ranked; use search", maxListedRegistry))
	}
	shown := evs
	if len(shown) > tools.MaxRows {
		shown = shown[:tools.MaxRows]
		out.Notes = append(out.Notes, fmt.Sprintf("showing the top %d of %d matching events; use search to find others",
			tools.MaxRows, len(evs)))
	}
	if len(evs) == 0 {
		if in.Search != "" {
			out.Notes = append(out.Notes, "no registered event matches the search")
		} else {
			out.Notes = append(out.Notes, "no event has been received yet")
		}
	}

	var uniq map[string]int64
	if enabled(env, module.KeyUsers) && len(shown) > 0 {
		ur, note, err := clampRaw(env, r)
		if err == nil {
			keys := make([]string, 0, len(shown))
			for _, e := range shown {
				keys = append(keys, e.Key)
			}
			uniq, err = usersPerEvent(ctx, env, ur.From, ur.To, keys)
			if err != nil {
				return nil, err
			}
			if note != "" {
				u := rangeOut(ur)
				out.UniqueUsersRange = &u
				out.Notes = append(out.Notes, "unique users: "+note)
			}
		} else {
			out.Notes = append(out.Notes, "unique users are left out: "+err.Error())
		}
	}

	for _, e := range shown {
		row := listedEvent{
			Key: e.Key, Name: displayName(e), Description: cut(e.Description, 160),
			Builtin: e.Builtin, Hidden: e.Hidden,
			Events: totals[e.Key], SharePct: pct(float64(totals[e.Key]), float64(inRange)),
			LastSeen: timeOut(e.LastSeen),
		}
		if uniq != nil {
			n := uniq[e.Key]
			row.UniqueUsers = &n
		}
		out.Events = append(out.Events, row)
	}

	res := &tools.Result{Data: out}
	if chart := listChart(shown, totals, r); chart != nil {
		res.Chart = chart
	}
	return res, nil
}

// listChart is a bar of the ten most frequent listed events.
func listChart(evs []models.Event, totals map[string]int64, r tools.Range) *tools.Chart {
	var labels []string
	var values []float64
	for _, e := range evs {
		if len(labels) == 10 || totals[e.Key] == 0 {
			break
		}
		labels = append(labels, nameOrKey(e))
		values = append(values, float64(totals[e.Key]))
	}
	if len(labels) == 0 {
		return nil
	}
	return &tools.Chart{
		Kind:   tools.ChartBar,
		Title:  "Most frequent events · " + r.Label(),
		Unit:   "events",
		Labels: labels,
		Series: []tools.Series{{Name: "Events", Values: values}},
		Link:   "/events",
	}
}

// hiddenKeys returns the keys of the project's hidden events.
func hiddenKeys(ctx context.Context, env tools.Env) (map[string]bool, error) {
	cur, err := env.Data.C(store.ColEvents).Find(ctx,
		env.Scope.Filter(bson.M{"hidden": true}),
		findOpts().SetProjection(bson.M{"key": 1}).SetLimit(maxListedRegistry))
	if err != nil {
		return nil, dbError(err)
	}
	var evs []models.Event
	if err := cur.All(ctx, &evs); err != nil {
		return nil, dbError(err)
	}
	out := make(map[string]bool, len(evs))
	for _, e := range evs {
		out[e.Key] = true
	}
	return out, nil
}

// usersPerEvent counts distinct identified users per event over
// [from, to) from raw occurrences.
func usersPerEvent(ctx context.Context, env tools.Env, from, to time.Time, keys []string) (map[string]int64, error) {
	cur, err := env.Data.C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": occMatch(env.Scope, from, to, keys, true)},
		{"$group": bson.M{"_id": bson.D{{Key: "e", Value: "$event_key"}, {Key: "u", Value: "$user_id"}}}},
		{"$group": bson.M{"_id": "$_id.e", "v": bson.M{"$sum": 1}}},
	}, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var rows []struct {
		Key string `bson:"_id"`
		V   int64  `bson:"v"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, dbError(err)
	}
	out := make(map[string]int64, len(rows))
	for _, row := range rows {
		out[row.Key] = row.V
	}
	return out, nil
}
