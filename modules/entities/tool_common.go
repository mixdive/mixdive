// Shared helpers of the data-models module's AI tools: the bounded name
// lookups, record filters, and the privacy filter every value read from a
// record or a payload goes through before a model sees it. The privacy
// helpers mirror the user-analytics module's (modules/users,
// tool_common.go): modules do not import each other.
package entities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// toolGroup is the MCP exposure group of every tool in this module.
const toolGroup = "records"

// toolTimeLayout is how the tools write a moment: minute precision, UTC.
const toolTimeLayout = "2006-01-02T15:04Z"

// toolTime formats a moment for a tool result, "" when unknown.
func toolTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(toolTimeLayout)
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

// recordLink is the console path of one record's screen.
func recordLink(model, id string) string {
	return "/models/" + url.PathEscape(model) + "/entities/" + url.PathEscape(id)
}

// errDatabase is the failure a tool reports for a database error.
func errDatabase(err error) error {
	if err == context.DeadlineExceeded || strings.Contains(err.Error(), "exceeded time limit") ||
		strings.Contains(err.Error(), "context deadline exceeded") {
		return fmt.Errorf("the query took longer than %s; ask for a narrower question or a filter", tools.QueryTimeout)
	}
	return fmt.Errorf("the database could not answer: %v", err)
}

// ---- record filters ----

// maxDataFilters caps the equality filters one search takes.
const maxDataFilters = 5

// dataKeyPattern is what a data field name may look like: a field name, or
// a dotted path into a nested object.
var dataKeyPattern = regexp.MustCompile(`^[^.$\s][^$]*$`)

// checkDataKey validates a data field name a tool input names.
func checkDataKey(k string) error {
	if !dataKeyPattern.MatchString(k) || strings.Contains(k, "..") || strings.HasSuffix(k, ".") {
		return fmt.Errorf("%q is not a data field name", k)
	}
	if privateKey(k) {
		return fmt.Errorf("data field %q holds contact details, which cannot be searched or sorted on", k)
	}
	return nil
}

// recordFilter turns equality filters on record data into a query:
// text compares case-insensitively, numbers and booleans exactly.
func recordFilter(data map[string]any) (bson.M, error) {
	if len(data) > maxDataFilters {
		return nil, fmt.Errorf("at most %d data filters, got %d", maxDataFilters, len(data))
	}
	out := bson.M{}
	for k, v := range data {
		k = strings.TrimSpace(k)
		if err := checkDataKey(k); err != nil {
			return nil, err
		}
		field := "data." + k
		switch x := v.(type) {
		case string:
			if privateValue(x) {
				return nil, fmt.Errorf("data filter %q holds contact details, which cannot be searched", k)
			}
			out[field] = bson.M{"$regex": "^" + regexp.QuoteMeta(x) + "$", "$options": "i"}
		case float64, bool:
			out[field] = x
		default:
			return nil, fmt.Errorf("data filter %q must be a string, a number or a boolean", k)
		}
	}
	return out, nil
}

// ---- bounded lookups ----

// toolModel reads one data model of the project; ok is false when the
// key names none.
func toolModel(ctx context.Context, s *store.ProjectData, sc store.Scope, key string) (models.EntityModel, bool, error) {
	var m models.EntityModel
	err := s.C(store.ColModels).FindOne(ctx, bson.M{"_id": sc.Id(key)},
		options.FindOne().SetMaxTime(tools.QueryTimeout)).Decode(&m)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return m, false, nil
		}
		return m, false, err
	}
	return m, true, nil
}

// unknownModel is the error for a model key the project has no model for.
func unknownModel(key string) error {
	if key == models.UserModelKey {
		return fmt.Errorf("users are not records here: use find_users or get_user")
	}
	return fmt.Errorf("unknown data model %q (keys are exact and case-sensitive); list_models lists them", key)
}

// modelName is a model's display name, its key when none was set.
func modelName(m models.EntityModel) string {
	if m.DisplayName != "" {
		return m.DisplayName
	}
	return m.Key
}

// toolModelNames resolves model keys to display names.
func toolModelNames(ctx context.Context, s *store.ProjectData, sc store.Scope, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = k
	}
	if len(keys) == 0 {
		return out, nil
	}
	cur, err := s.C(store.ColModels).Find(ctx, bson.M{"_id": bson.M{"$in": sc.Ids(keys)}},
		options.Find().SetProjection(bson.M{"key": 1, "display_name": 1}).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var ms []models.EntityModel
	if err := cur.All(ctx, &ms); err != nil {
		return nil, err
	}
	for _, m := range ms {
		out[m.Key] = modelName(m)
	}
	return out, nil
}

// toolRecordLabels resolves records to their labels, keyed by
// models.EntityId(model, id).
func toolRecordLabels(ctx context.Context, s *store.ProjectData, sc store.Scope, refs []models.ModelRef) (map[string]string, error) {
	out := make(map[string]string, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, sc.Id(models.EntityId(r.Model, r.Id)))
	}
	cur, err := s.C(store.ColEntities).Find(ctx, bson.M{"_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{"model_key": 1, "entity_id": 1, "data.name": 1, "data.title": 1}).
			SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var ents []models.Entity
	if err := cur.All(ctx, &ents); err != nil {
		return nil, err
	}
	for _, e := range ents {
		out[models.EntityId(e.ModelKey, e.EntityId)] = recordLabel(e.Data)
	}
	return out, nil
}

// toolEventNames resolves event keys to display names.
func toolEventNames(ctx context.Context, s *store.ProjectData, sc store.Scope, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = k
	}
	if len(keys) == 0 {
		return out, nil
	}
	cur, err := s.C(store.ColEvents).Find(ctx, bson.M{"_id": bson.M{"$in": sc.Ids(keys)}},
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

// toolAppNames resolves app ids to names.
func toolAppNames(ctx context.Context, s *store.ProjectData, sc store.Scope, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		out[id] = "deleted app"
	}
	if len(ids) == 0 {
		return out, nil
	}
	cur, err := s.C(store.ColApps).Find(ctx, sc.Filter(bson.M{"_id": bson.M{"$in": ids}}),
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

// toolUserNames resolves user ids to what a result calls them: the name,
// else the username, never an email address.
func toolUserNames(ctx context.Context, s *store.ProjectData, sc store.Scope, ids []string) (map[string][2]string, error) {
	out := make(map[string][2]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	cur, err := s.C(store.ColUsers).Find(ctx, bson.M{"_id": bson.M{"$in": sc.Ids(ids)}},
		options.Find().SetProjection(bson.M{"user_id": 1, "name": 1, "username": 1}).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var us []models.User
	if err := cur.All(ctx, &us); err != nil {
		return nil, err
	}
	for _, u := range us {
		out[u.UserId] = [2]string{clip(safeText(u.Name), 80), clip(safeText(u.Username), 80)}
	}
	return out, nil
}
