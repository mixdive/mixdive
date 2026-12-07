// Shared helpers of the user-analytics module's AI tools: input ranges,
// the raw-retention clamp, the bounded name lookups, and the privacy
// filter every value read from a profile or a payload goes through before
// a model sees it.
package users

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// toolGroup is the MCP exposure group of every tool in this module.
const toolGroup = "people"

// toolTimeLayout is how the tools write a moment: minute precision, UTC.
const toolTimeLayout = "2006-01-02T15:04Z"

// toolTime formats a moment for a tool result, "" when unknown.
func toolTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(toolTimeLayout)
}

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

// retainedDays is how many whole days of raw occurrences the installation
// keeps.
func retainedDays(env tools.Env) int {
	if env.RetentionDays > 0 {
		return env.RetentionDays
	}
	return models.DefaultRetentionDays
}

// rawRange clamps a range to the days raw occurrences still cover. Pruning
// removes occurrences older than the retention window, so the oldest whole
// day kept is today − (retention − 1). It returns the clamped range and a
// note saying what was cut ("" when nothing was), and fails when the whole
// range lies before what is kept.
func rawRange(env tools.Env, r tools.Range) (tools.Range, string, error) {
	keep := retainedDays(env)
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

// ---- privacy ----

// emailPattern finds an email address anywhere in a string.
var emailPattern = regexp.MustCompile(`[^\s@<>()"',;:]+@[^\s@<>()"',;:]+\.[A-Za-z]{2,}`)

// phonePattern matches a value that is an international phone number.
var phonePattern = regexp.MustCompile(`^(\+|00)[0-9][0-9 ().-]{6,}$`)

// hiddenEmail stands in for a name or id that is an email address.
const hiddenEmail = "[email hidden]"

// safeText returns s, or hiddenEmail when s contains an email address: an
// app that uses addresses as user ids or usernames must not have them
// handed to a model through this path either.
func safeText(s string) string {
	if strings.Contains(s, "@") && emailPattern.MatchString(s) {
		return hiddenEmail
	}
	return s
}

// privateKey says whether a data key names contact details, whose values
// are never returned and never filtered on.
func privateKey(k string) bool {
	k = strings.ToLower(k)
	for _, w := range []string{"email", "e_mail", "e-mail", "phone", "mobile", "msisdn", "telephone", "fax"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	switch k {
	case "mail", "tel", "gsm":
		return true
	}
	return false
}

// privateValue says whether a string value is contact details.
func privateValue(s string) bool {
	return (strings.Contains(s, "@") && emailPattern.MatchString(s)) || phonePattern.MatchString(strings.TrimSpace(s))
}

// maxValueRunes caps one string value in a result.
const maxValueRunes = 120

// clip shortens a string to n runes, marking the cut.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// compactData prepares stored data (custom profile data, record data,
// event properties) for a result: keys sorted with the first keys leading
// (a search's filter fields, so the budget never cuts what a row matched
// on), contact details left out, strings clipped, nested objects kept one
// level deep and arrays to their first five values — and at most maxKeys
// fields and budget bytes of JSON in all. It returns the kept fields and
// how many were left out for size.
func compactData(data map[string]any, maxKeys, budget int, first ...string) (map[string]any, int) {
	out := map[string]any{}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(first) > 0 {
		lead := make([]string, 0, len(keys))
		isLead := map[string]bool{}
		for _, k := range first {
			k = strings.SplitN(k, ".", 2)[0]
			if _, ok := data[k]; ok && !isLead[k] {
				isLead[k] = true
				lead = append(lead, k)
			}
		}
		for _, k := range keys {
			if !isLead[k] {
				lead = append(lead, k)
			}
		}
		keys = lead
	}
	more, used := 0, 2
	for _, k := range keys {
		if privateKey(k) {
			continue
		}
		v, ok := compactValue(data[k], 1)
		if !ok {
			continue
		}
		cost := len(k) + 4
		if b, err := json.Marshal(v); err == nil {
			cost += len(b)
		}
		if len(out) >= maxKeys || used+cost > budget {
			more++
			continue
		}
		used += cost
		out[k] = v
	}
	return out, more
}

// compactValue is compactData for one value; ok is false when the value
// must be left out. Strings below the top level are clipped shorter.
func compactValue(v any, depth int) (any, bool) {
	limit := maxValueRunes
	if depth > 1 {
		limit = maxValueRunes / 2
	}
	switch x := v.(type) {
	case nil:
		return nil, true
	case string:
		if privateValue(x) {
			return nil, false
		}
		return clip(x, limit), true
	case primitive.DateTime:
		return toolTime(x.Time()), true
	case time.Time:
		return toolTime(x), true
	case map[string]any:
		return compactNested(x, depth)
	case primitive.M:
		return compactNested(map[string]any(x), depth)
	case primitive.D:
		return compactNested(x.Map(), depth)
	case primitive.A:
		return compactArray([]any(x), depth)
	case []any:
		return compactArray(x, depth)
	case bool, int, int32, int64, float64, float32:
		return x, true
	default:
		// Anything else (binary, object ids) as its JSON text, clipped.
		b, err := json.Marshal(x)
		if err != nil {
			return nil, false
		}
		return clip(string(b), limit), true
	}
}

// compactNested keeps a nested object's first five fields, one level deep.
func compactNested(m map[string]any, depth int) (any, bool) {
	if depth >= 2 {
		return "{…}", true
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[string]any{}
	for _, k := range keys {
		if privateKey(k) || len(out) >= 5 {
			continue
		}
		if cv, ok := compactValue(m[k], depth+1); ok {
			out[k] = cv
		}
	}
	return out, true
}

// compactArray keeps an array's first five values.
func compactArray(a []any, depth int) (any, bool) {
	if depth >= 2 {
		return "[…]", true
	}
	out := make([]any, 0, 5)
	for _, v := range a {
		if len(out) >= 5 {
			break
		}
		if cv, ok := compactValue(v, depth+1); ok {
			out = append(out, cv)
		}
	}
	return out, true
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

// maxNameRunes caps a name, a username or a label in a result row.
const maxNameRunes = 80

// shortName prepares a name or a username for a result.
func shortName(s string) string { return clip(safeText(s), maxNameRunes) }

// displayName is what a result calls a user: the name, else the username.
func displayName(u models.User) string {
	if n := shortName(u.Name); n != "" {
		return n
	}
	return shortName(u.Username)
}

// ---- bounded lookups ----

// toolUserNames resolves user ids to their profiles' name and username
// (and last seen), for a page of rows.
func toolUserNames(ctx context.Context, s *store.ProjectData, sc store.Scope, ids []string) (map[string]models.User, error) {
	out := make(map[string]models.User, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	cur, err := s.C(store.ColUsers).Find(ctx,
		bson.M{"_id": bson.M{"$in": sc.Ids(ids)}},
		options.Find().SetProjection(bson.M{"user_id": 1, "name": 1, "username": 1, "last_seen": 1, "deleting": 1}).
			SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var us []models.User
	if err := cur.All(ctx, &us); err != nil {
		return nil, err
	}
	for _, u := range us {
		out[u.UserId] = u
	}
	return out, nil
}

// toolEventNames resolves event keys to display names, the key itself
// when none was set.
func toolEventNames(ctx context.Context, s *store.ProjectData, sc store.Scope, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = k
	}
	if len(keys) == 0 {
		return out, nil
	}
	cur, err := s.C(store.ColEvents).Find(ctx,
		bson.M{"_id": bson.M{"$in": sc.Ids(keys)}},
		options.Find().SetProjection(bson.M{"key": 1, "display_name": 1}).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var evs []models.Event
	if err := cur.All(ctx, &evs); err != nil {
		return nil, err
	}
	for _, e := range evs {
		if e.DisplayName != "" {
			out[e.Key] = e.DisplayName
		}
	}
	return out, nil
}

// toolEventExists reports whether an event key is registered in the
// project, so a misspelled key fails loudly instead of answering zero.
func toolEventExists(ctx context.Context, s *store.ProjectData, sc store.Scope, key string) (bool, error) {
	n, err := s.C(store.ColEvents).CountDocuments(ctx, bson.M{"_id": sc.Id(key)},
		options.Count().SetLimit(1).SetMaxTime(tools.QueryTimeout))
	return n > 0, err
}

// toolAppNames resolves app ids to names.
func toolAppNames(ctx context.Context, s *store.ProjectData, sc store.Scope, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		out[id] = "deleted app"
	}
	if len(ids) == 0 {
		return out, nil
	}
	cur, err := s.C(store.ColApps).Find(ctx,
		sc.Filter(bson.M{"_id": bson.M{"$in": ids}}),
		options.Find().SetProjection(bson.M{"name": 1}).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var apps []models.App
	if err := cur.All(ctx, &apps); err != nil {
		return nil, err
	}
	for _, a := range apps {
		out[a.Id] = a.Name
	}
	return out, nil
}

// toolRecordMeta resolves records to their label and the model display
// names, for related-record rows.
func toolRecordMeta(ctx context.Context, s *store.ProjectData, sc store.Scope, refs []models.ModelRef) (labels map[string]string, modelNames map[string]string, err error) {
	labels = make(map[string]string, len(refs))
	modelNames = map[string]string{}
	if len(refs) == 0 {
		return labels, modelNames, nil
	}
	ids := make([]string, 0, len(refs))
	keys := make([]string, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, sc.Id(models.EntityId(r.Model, r.Id)))
		if _, ok := modelNames[r.Model]; !ok {
			modelNames[r.Model] = r.Model
			keys = append(keys, r.Model)
		}
	}
	cur, err := s.C(store.ColEntities).Find(ctx, bson.M{"_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{"model_key": 1, "entity_id": 1, "data.name": 1, "data.title": 1}).
			SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, nil, err
	}
	var ents []models.Entity
	if err := cur.All(ctx, &ents); err != nil {
		return nil, nil, err
	}
	for _, e := range ents {
		labels[models.EntityId(e.ModelKey, e.EntityId)] = recordLabel(e.Data)
	}
	mcur, err := s.C(store.ColModels).Find(ctx, bson.M{"_id": bson.M{"$in": sc.Ids(keys)}},
		options.Find().SetProjection(bson.M{"key": 1, "display_name": 1}).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, nil, err
	}
	var ms []models.EntityModel
	if err := mcur.All(ctx, &ms); err != nil {
		return nil, nil, err
	}
	for _, m := range ms {
		if m.DisplayName != "" {
			modelNames[m.Key] = m.DisplayName
		}
	}
	return labels, modelNames, nil
}

// recordLabel is a record's human label for a result: its name, else its
// title, clipped and never an email address.
func recordLabel(data map[string]any) string {
	for _, k := range []string{"name", "title"} {
		if v, ok := data[k].(string); ok && strings.TrimSpace(v) != "" {
			return clip(safeText(v), 80)
		}
	}
	return ""
}

// errDatabase is the failure a tool reports for a database error: the
// model can retry or narrow the question, and the error's text (which may
// name collections) stays in the server log.
func errDatabase(err error) error {
	if err == context.DeadlineExceeded || strings.Contains(err.Error(), "exceeded time limit") ||
		strings.Contains(err.Error(), "context deadline exceeded") {
		return fmt.Errorf("the query took longer than %s; ask for a narrower range or a filter", tools.QueryTimeout)
	}
	return fmt.Errorf("the database could not answer: %v", err)
}
