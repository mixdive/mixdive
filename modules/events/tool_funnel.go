package events

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

const (
	// maxFunnelUsers is the most users a funnel's first step may have in
	// its range: each one is a group the database holds in memory.
	maxFunnelUsers = 200000
	// maxFunnelWindowHours bounds the conversion window (30 days).
	maxFunnelWindowHours = 720
)

func funnelTool() tools.Tool {
	return tools.Tool{
		Name:   "funnel",
		Module: module.KeyEvents,
		Group:  toolGroup,
		Description: "Conversion through 2 to 6 events in order. Counts the identified users who did step 1 in " +
			"the range, then how many of them did step 2 at or after their step 1, step 3 at or after their " +
			"step 2, and so on, with every step within window_hours of the user's first step 1 in the range " +
			"(later steps may fall after the range's last day). A step done only before the step it follows " +
			"does not count, and a step may repeat the one before it (the next occurrence counts). Anonymous " +
			"events (no user id) are not counted. Returns users per step, conversion from the previous step " +
			"and from step 1 (percent) and the overall conversion; with compare previous_period, the same for " +
			"the range of the same length just before. Reads raw events, so the range is shortened to the " +
			"retention window (the result says so). Refuses a range in which more than 200,000 users did " +
			"step 1; ask for a shorter range then. Defaults: the last 30 days, a 72-hour window. Event keys " +
			"must be exact; list_events has them.",
		Schema: toolSchema(
			`"steps":{"type":"array","items":{"type":"string","minLength":1,"maxLength":128},"minItems":2,"maxItems":6,"description":"2 to 6 event keys in funnel order."},`+
				rangeSchema+
				`,"window_hours":{"type":"integer","minimum":1,"maximum":720,"description":"Hours from a user's first step 1 within which every later step must happen. Default 72."}`+
				`,"compare":{"type":"string","enum":["none","previous_period"],"description":"previous_period adds the same funnel over the range just before. Default none."}`,
			"steps"),
		Run: runFunnel,
	}
}

type funnelInput struct {
	Steps []string `json:"steps"`
	rangeInput
	WindowHours int    `json:"window_hours"`
	Compare     string `json:"compare"`
}

type funnelStep struct {
	Step            int      `json:"step"`
	Event           string   `json:"event"`
	Name            string   `json:"name,omitempty"`
	Users           int64    `json:"users"`
	FromPreviousPct *float64 `json:"from_previous_pct,omitempty"`
	FromFirstPct    float64  `json:"from_first_pct"`
}

type funnelPrevious struct {
	Range                rangeJSON `json:"range"`
	Users                []int64   `json:"users"`
	FromFirstPct         []float64 `json:"from_first_pct"`
	OverallConversionPct float64   `json:"overall_conversion_pct"`
}

type funnelData struct {
	Range                rangeJSON       `json:"range"`
	WindowHours          int             `json:"window_hours"`
	Steps                []funnelStep    `json:"steps"`
	OverallConversionPct float64         `json:"overall_conversion_pct"`
	Previous             *funnelPrevious `json:"previous,omitempty"`
	ChangePts            *float64        `json:"overall_conversion_change_pts,omitempty"`
	Notes                []string        `json:"notes"`
}

func runFunnel(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
	var in funnelInput
	if err := tools.Decode(input, &in); err != nil {
		return nil, err
	}
	steps, err := eventKeys(in.Steps, "steps", 2, 6, false)
	if err != nil {
		return nil, err
	}
	window := in.WindowHours
	if window == 0 {
		window = 72
	}
	if window < 1 || window > maxFunnelWindowHours {
		return nil, fmt.Errorf("window_hours must be between 1 and %d, got %d", maxFunnelWindowHours, in.WindowHours)
	}
	compare := in.Compare == "previous_period"
	if in.Compare != "" && in.Compare != "none" && !compare {
		return nil, fmt.Errorf("compare must be none or previous_period, got %q", in.Compare)
	}
	if !enabled(env, module.KeyUsers) {
		return nil, usersOff
	}
	r, err := tools.ResolveRange(env, in.Days, in.From, in.To, 30)
	if err != nil {
		return nil, err
	}
	notes := []string{"only identified users (events with a user id) are counted"}
	r, note, err := clampRaw(env, r)
	if err != nil {
		return nil, err
	}
	if note != "" {
		notes = append(notes, note)
	}

	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	evs, err := loadEvents(ctx, env, steps)
	if err != nil {
		return nil, err
	}
	win := time.Duration(window) * time.Hour

	users, err := funnelCounts(ctx, env, r, steps, win)
	if err != nil {
		return nil, err
	}
	out := funnelData{Range: rangeOut(r), WindowHours: window, Notes: notes}
	for i, e := range evs {
		st := funnelStep{Step: i + 1, Event: e.Key, Name: displayName(e), Users: users[i],
			FromFirstPct: pct(float64(users[i]), float64(users[0]))}
		if i > 0 {
			v := pct(float64(users[i]), float64(users[i-1]))
			st.FromPreviousPct = &v
		}
		out.Steps = append(out.Steps, st)
	}
	out.OverallConversionPct = pct(float64(users[len(users)-1]), float64(users[0]))
	if users[0] == 0 {
		out.Notes = append(out.Notes, "no identified user did step 1 in the range")
	}

	if compare {
		prev := r.Previous()
		if !rawCovers(env, prev) {
			out.Notes = append(out.Notes, "no comparison: the previous period starts before the raw retention window; "+
				"use a range of at most half the retention days")
		} else {
			pu, err := funnelCounts(ctx, env, prev, steps, win)
			if err != nil {
				return nil, err
			}
			fp := &funnelPrevious{Range: rangeOut(prev), Users: pu,
				OverallConversionPct: pct(float64(pu[len(pu)-1]), float64(pu[0]))}
			for _, n := range pu {
				fp.FromFirstPct = append(fp.FromFirstPct, pct(float64(n), float64(pu[0])))
			}
			out.Previous = fp
			if pu[0] > 0 && users[0] > 0 {
				d := round(out.OverallConversionPct-fp.OverallConversionPct, 1)
				out.ChangePts = &d
			}
		}
	}

	labels := make([]string, len(evs))
	values := make([]float64, len(evs))
	for i, e := range evs {
		labels[i] = strconv.Itoa(i+1) + ". " + nameOrKey(e)
		values[i] = float64(users[i])
	}
	return &tools.Result{
		Data: out,
		Chart: &tools.Chart{
			Kind:   tools.ChartBar,
			Title:  "Funnel · users per step · " + r.Label(),
			Unit:   "users",
			Labels: labels,
			Series: []tools.Series{{Name: "Users", Values: values}},
			Link:   eventLink(steps[0]),
		},
	}, nil
}

// funnelCounts returns the users reaching each step for step-1 users in
// r. It refuses a first step with more than maxFunnelUsers users in r.
func funnelCounts(ctx context.Context, env tools.Env, r tools.Range, steps []string, win time.Duration) ([]int64, error) {
	if err := checkFunnelSize(ctx, env, r, steps[0]); err != nil {
		return nil, err
	}
	distinct := make([]string, 0, len(steps))
	seen := map[string]bool{}
	for _, s := range steps {
		if !seen[s] {
			seen[s] = true
			distinct = append(distinct, s)
		}
	}
	// Each user's earliest step 1 in the range anchors their funnel; the
	// later steps' times are collected per step, and each step then takes
	// its earliest time at or after the step before (strictly after when
	// the step repeats that event) and within the window.
	group := bson.M{
		"_id": "$user_id",
		"t0": bson.M{"$min": bson.M{"$cond": bson.A{
			bson.M{"$and": bson.A{bson.M{"$eq": bson.A{"$event_key", steps[0]}}, bson.M{"$lt": bson.A{"$timestamp", r.To}}}},
			"$timestamp", nil,
		}}},
	}
	for i := 1; i < len(steps); i++ {
		group["l"+strconv.Itoa(i)] = bson.M{"$push": bson.M{"$cond": bson.A{
			bson.M{"$eq": bson.A{"$event_key", steps[i]}}, "$timestamp", "$$REMOVE",
		}}}
	}
	winMs := win.Milliseconds()
	pipeline := []bson.M{
		{"$match": occMatch(env.Scope, r.From, r.To.Add(win), distinct, true)},
		{"$group": group},
		{"$match": bson.M{"t0": bson.M{"$ne": nil}}},
	}
	for i := 1; i < len(steps); i++ {
		prevT := "$t" + strconv.Itoa(i-1)
		after := "$gte"
		if steps[i] == steps[i-1] {
			after = "$gt"
		}
		pipeline = append(pipeline, bson.M{"$addFields": bson.M{
			"t" + strconv.Itoa(i): bson.M{"$cond": bson.A{
				bson.M{"$eq": bson.A{bson.M{"$ifNull": bson.A{prevT, nil}}, nil}},
				nil,
				bson.M{"$min": bson.M{"$filter": bson.M{
					"input": "$l" + strconv.Itoa(i),
					"as":    "x",
					"cond": bson.M{"$and": bson.A{
						bson.M{after: bson.A{"$$x", prevT}},
						bson.M{"$lte": bson.A{"$$x", bson.M{"$add": bson.A{"$t0", winMs}}}},
					}},
				}}},
			}},
		}})
	}
	final := bson.M{"_id": nil, "s0": bson.M{"$sum": 1}}
	for i := 1; i < len(steps); i++ {
		t := "$t" + strconv.Itoa(i)
		final["s"+strconv.Itoa(i)] = bson.M{"$sum": bson.M{"$cond": bson.A{
			bson.M{"$eq": bson.A{bson.M{"$ifNull": bson.A{t, nil}}, nil}}, 0, 1,
		}}}
	}
	pipeline = append(pipeline, bson.M{"$group": final})

	cur, err := env.Data.C(store.ColOccurrences).Aggregate(ctx, pipeline, aggOpts())
	if err != nil {
		return nil, dbError(err)
	}
	var rows []bson.M
	if err := cur.All(ctx, &rows); err != nil {
		return nil, dbError(err)
	}
	out := make([]int64, len(steps))
	if len(rows) == 0 {
		return out, nil
	}
	for i := range steps {
		out[i] = asInt64(rows[0]["s"+strconv.Itoa(i)])
	}
	return out, nil
}

// checkFunnelSize refuses a first step done by more than maxFunnelUsers
// users in r. The daily count bounds the users from above, so the exact
// distinct count runs only when the count alone exceeds the limit.
func checkFunnelSize(ctx context.Context, env tools.Env, r tools.Range, first string) error {
	cur, err := env.Data.C(store.ColAggDaily).Aggregate(ctx, []bson.M{
		{"$match": dayMatch(env.Scope, r, []string{first})},
		{"$group": bson.M{"_id": nil, "n": bson.M{"$sum": "$count"}}},
	}, aggOpts())
	if err != nil {
		return dbError(err)
	}
	var rows []struct {
		N float64 `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return dbError(err)
	}
	if len(rows) == 0 || rows[0].N <= maxFunnelUsers {
		return nil
	}
	ucur, err := env.Data.C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": occMatch(env.Scope, r.From, r.To, []string{first}, true)},
		{"$group": bson.M{"_id": "$user_id"}},
		{"$count": "n"},
	}, aggOpts())
	if err != nil {
		return dbError(err)
	}
	var urows []struct {
		N int64 `bson:"n"`
	}
	if err := ucur.All(ctx, &urows); err != nil {
		return dbError(err)
	}
	if len(urows) > 0 && urows[0].N > maxFunnelUsers {
		return fmt.Errorf("%d users did %q between %s and %s, more than the %d a funnel reads; ask for a shorter range",
			urows[0].N, first, rangeOut(r).From, rangeOut(r).To, maxFunnelUsers)
	}
	return nil
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int32:
		return int64(x)
	case int64:
		return x
	case float64:
		return int64(x)
	}
	return 0
}
