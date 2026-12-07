// Helpers shared by the event tools (tool_*.go): option sets that bound
// every query, the event lookup with its "did you mean" errors, the raw
// retention clamp, and the small formatting rules the results share.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// The tool group every event tool belongs to.
const toolGroup = "analytics"

// rangeSchema is the JSON Schema of the shared range inputs, spliced into
// each tool's properties.
const rangeSchema = `"days":{"type":"integer","minimum":1,"maximum":730,"description":"The last N UTC days, today included. Ignored when from or to is given."},` +
	`"from":{"type":"string","pattern":"^\\d{4}-\\d{2}-\\d{2}$","description":"First day of the range, YYYY-MM-DD (UTC, inclusive)."},` +
	`"to":{"type":"string","pattern":"^\\d{4}-\\d{2}-\\d{2}$","description":"Last day of the range, YYYY-MM-DD (UTC, inclusive). Default: today."}`

// toolSchema wraps properties (JSON object members) into an input schema
// that refuses unknown fields.
func toolSchema(properties string, required ...string) json.RawMessage {
	req := ""
	if len(required) > 0 {
		b, _ := json.Marshal(required)
		req = `,"required":` + string(b)
	}
	return json.RawMessage(`{"type":"object","properties":{` + properties + `}` + req + `,"additionalProperties":false}`)
}

// rangeInput is the range half of a tool's input.
type rangeInput struct {
	Days int    `json:"days"`
	From string `json:"from"`
	To   string `json:"to"`
}

// rangeJSON is how a result names its range: both days inclusive.
type rangeJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
	Days int    `json:"days"`
}

func rangeOut(r tools.Range) rangeJSON {
	return rangeJSON{
		From: r.From.Format(tools.DayLayout),
		To:   r.To.AddDate(0, 0, -1).Format(tools.DayLayout),
		Days: r.Days,
	}
}

func aggOpts() *options.AggregateOptions {
	return options.Aggregate().SetMaxTime(tools.QueryTimeout).SetAllowDiskUse(true)
}

func findOpts() *options.FindOptions {
	return options.Find().SetMaxTime(tools.QueryTimeout)
}

func countOpts() *options.CountOptions {
	return options.Count().SetMaxTime(tools.QueryTimeout)
}

// dbError turns a database failure into a message the model can act on.
func dbError(err error) error {
	if mongo.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the query took longer than %d seconds; ask for a shorter range, fewer events or no breakdown",
			int(tools.QueryTimeout.Seconds()))
	}
	return fmt.Errorf("database error: %v", err)
}

func enabled(env tools.Env, key string) bool {
	return env.Enabled == nil || env.Enabled(key)
}

// usersOff is the error of a tool that needs identified users while user
// analytics is disabled: occurrences then carry no user at all.
var usersOff = errors.New("user analytics is disabled in this project, so events carry no users; " +
	"use measure count, sum or duration instead")

// loadEvents reads the registered events named by keys, in the order
// given. An unknown key is an error naming list_events, with close
// matches when there are some.
func loadEvents(ctx context.Context, env tools.Env, keys []string) ([]models.Event, error) {
	sc := env.Scope
	cur, err := env.Data.C(store.ColEvents).Find(ctx,
		sc.Filter(bson.M{"_id": bson.M{"$in": sc.Ids(keys)}}),
		findOpts().SetProjection(bson.M{
			"key": 1, "display_name": 1, "description": 1, "hidden": 1, "builtin": 1,
			"favorite": 1, "first_seen": 1, "last_seen": 1, "platforms": 1,
		}))
	if err != nil {
		return nil, dbError(err)
	}
	var found []models.Event
	if err := cur.All(ctx, &found); err != nil {
		return nil, dbError(err)
	}
	byKey := make(map[string]models.Event, len(found))
	for _, e := range found {
		byKey[e.Key] = e
	}
	out := make([]models.Event, 0, len(keys))
	for _, k := range keys {
		e, ok := byKey[k]
		if !ok {
			msg := fmt.Sprintf("unknown event key %q; call list_events (it takes a search text) for the registered keys", k)
			if s := suggestKeys(ctx, env, k); len(s) > 0 {
				msg += "; close matches: " + strings.Join(quoteAll(s), ", ")
			}
			return nil, errors.New(msg)
		}
		out = append(out, e)
	}
	return out, nil
}

// suggestKeys returns up to three registered keys whose key or display
// name contains q, case-insensitively (spaces also tried as underscores).
func suggestKeys(ctx context.Context, env tools.Env, q string) []string {
	q = strings.TrimSpace(q)
	if q == "" || len(q) > 128 {
		return nil
	}
	alts := []string{regexp.QuoteMeta(q)}
	if u := strings.ReplaceAll(q, " ", "_"); u != q {
		alts = append(alts, regexp.QuoteMeta(u))
	}
	or := bson.A{}
	for _, a := range alts {
		re := primitive.Regex{Pattern: a, Options: "i"}
		or = append(or, bson.M{"key": re}, bson.M{"display_name": re})
	}
	cur, err := env.Data.C(store.ColEvents).Find(ctx,
		env.Scope.Filter(bson.M{"$or": or}),
		findOpts().SetProjection(bson.M{"key": 1}).SetSort(bson.D{{Key: "last_seen", Value: -1}}).SetLimit(3))
	if err != nil {
		return nil
	}
	var evs []models.Event
	if cur.All(ctx, &evs) != nil {
		return nil
	}
	out := make([]string, 0, len(evs))
	for _, e := range evs {
		out = append(out, e.Key)
	}
	return out
}

func quoteAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strconv.Quote(s)
	}
	return out
}

// eventKeys validates a tool's event list: trimmed, non-empty, between
// min and max keys; dedupe drops repeated keys (a funnel keeps them: a
// step may repeat the one before it).
func eventKeys(raw []string, field string, min, max int, dedupe bool) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, k := range raw {
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, fmt.Errorf("%s contains an empty event key", field)
		}
		if seen[k] && dedupe {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	if len(out) < min || len(out) > max {
		return nil, fmt.Errorf("%s takes %d to %d event keys, got %d", field, min, max, len(out))
	}
	return out, nil
}

// rawFloor is the first whole UTC day raw occurrences still cover; zero
// when the retention is unknown.
func rawFloor(env tools.Env) time.Time {
	if env.RetentionDays <= 0 {
		return time.Time{}
	}
	today := env.Now.UTC().Truncate(24 * time.Hour)
	return today.AddDate(0, 0, -(env.RetentionDays - 1))
}

// clampRaw shortens r so it starts no earlier than the raw floor. It
// returns the note to show when it did, and an error when r ends before
// the floor (no raw event of it is kept).
func clampRaw(env tools.Env, r tools.Range) (tools.Range, string, error) {
	floor := rawFloor(env)
	if floor.IsZero() || !r.From.Before(floor) {
		return r, "", nil
	}
	if !r.To.After(floor) {
		return r, "", fmt.Errorf("raw events are kept for %d days (since %s) and this range ends before that; "+
			"choose a range from %s on, or use measure count, sum or duration, which reach back further",
			env.RetentionDays, floor.Format(tools.DayLayout), floor.Format(tools.DayLayout))
	}
	clamped := tools.Range{From: floor, To: r.To, Days: int(r.To.Sub(floor).Hours() / 24)}
	note := fmt.Sprintf("raw events are kept for %d days, so the range was shortened to start on %s",
		env.RetentionDays, floor.Format(tools.DayLayout))
	return clamped, note, nil
}

// rawCovers reports whether r lies entirely inside the raw window.
func rawCovers(env tools.Env, r tools.Range) bool {
	floor := rawFloor(env)
	return floor.IsZero() || !r.From.Before(floor)
}

// occMatch is the $match of the occurrences of keys in [from, to) in the
// project; identified keeps only those with a user.
func occMatch(sc store.Scope, from, to time.Time, keys []string, identified bool) bson.M {
	m := bson.M{
		"event_key": bson.M{"$in": keys},
		"timestamp": bson.M{"$gte": from, "$lt": to},
	}
	if identified {
		m["user_id"] = bson.M{"$exists": true, "$ne": ""}
	}
	return sc.Filter(m)
}

// dayMatch is the agg_daily / agg_version $match of keys over r.
func dayMatch(sc store.Scope, r tools.Range, keys []string) bson.M {
	return sc.Filter(bson.M{
		"event_key": bson.M{"$in": keys},
		"day": bson.M{
			"$gte": r.From.Format(tools.DayLayout),
			"$lt":  r.To.Format(tools.DayLayout),
		},
	})
}

// countExpr weighs an occurrence by its count measure (absent means 1),
// the way every counter does.
var countExpr = bson.M{"$ifNull": bson.A{"$count", 1}}

// notSet labels a breakdown bucket for events that lacked the value.
const notSet = "(not set)"

// Property values are whatever the apps sent, so a breakdown could name
// people. Values shaped like an email address or an international phone
// number are never returned; their label says what they were instead.
var (
	emailShape = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	phoneShape = regexp.MustCompile(`^(\+[0-9][0-9 ().-]{6,20}[0-9]|\([0-9]{3}\) ?[0-9]{3}[ -][0-9]{4})$`)
)

// valueLabel renders a stored property value as a breakdown label.
func valueLabel(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		return notSet
	case string:
		t := strings.TrimSpace(x)
		switch {
		case t == "":
			return "(empty)"
		case emailShape.MatchString(t):
			return "(email address)"
		case phoneShape.MatchString(t):
			return "(phone number)"
		}
		s = x
	case bool:
		s = strconv.FormatBool(x)
	case int32:
		s = strconv.FormatInt(int64(x), 10)
	case int64:
		s = strconv.FormatInt(x, 10)
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	case primitive.DateTime:
		s = x.Time().UTC().Format(time.RFC3339)
	default:
		b, err := json.Marshal(plain(x))
		if err != nil {
			s = fmt.Sprint(x)
		} else {
			s = string(b)
		}
	}
	if len(s) > 100 {
		s = s[:100] + "…"
	}
	return s
}

// plain converts decoded BSON documents and arrays into maps and slices
// json can encode.
func plain(v any) any {
	switch x := v.(type) {
	case primitive.D:
		m := make(map[string]any, len(x))
		for _, e := range x {
			m[e.Key] = plain(e.Value)
		}
		return m
	case primitive.A:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = plain(e)
		}
		return out
	default:
		return v
	}
}

// displayName is an event's name when an admin gave it one, else "".
func displayName(e models.Event) string {
	if e.DisplayName == "" || e.DisplayName == e.Key {
		return ""
	}
	return e.DisplayName
}

// nameOrKey is what a chart calls an event.
func nameOrKey(e models.Event) string {
	if n := displayName(e); n != "" {
		return n
	}
	return e.Key
}

// eventLink is the console path of an event's report.
func eventLink(key string) string {
	return "/events/" + url.PathEscape(key)
}

func round(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

// changePct is the change from prev to cur in percent, one decimal; nil
// when prev is zero (no base to compare with).
func changePct(cur, prev float64) *float64 {
	if prev == 0 {
		return nil
	}
	v := round((cur-prev)/prev*100, 1)
	return &v
}

// pct is part of whole in percent, one decimal; 0 when whole is zero.
func pct(part, whole float64) float64 {
	if whole == 0 {
		return 0
	}
	return round(part/whole*100, 1)
}

func timeOut(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04Z")
}

// cut shortens free text an admin typed to n characters.
func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// eventTools is the module's tool list, set on Module.Tools.
func eventTools() []tools.Tool {
	return []tools.Tool{listEventsTool(), describeEventTool(), queryEventsTool(), funnelTool()}
}
