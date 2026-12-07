package users

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// maxDataFilters caps the equality filters one search takes.
const maxDataFilters = 5

// profileFilterFields are the predefined profile fields a data filter may
// name directly; any other key filters custom data. Contact details are
// not among them, on purpose.
var profileFilterFields = map[string]bool{
	"name": true, "username": true, "organization": true, "gender": true, birthYearField: true,
}

// dataKeyPattern is what a filter key may look like: a field name, or a
// dotted path into a nested object.
var dataKeyPattern = regexp.MustCompile(`^[^.$\s][^$]*$`)

// findUsersTool searches user profiles.
func findUsersTool() tools.Tool {
	return tools.Tool{
		Name:   "find_users",
		Module: module.KeyUsers,
		Group:  toolGroup,
		Description: "Searches the project's user profiles. query matches the name, the username or the user id " +
			"(case-insensitive, anywhere in the text); email addresses and phone numbers are never searched or returned. " +
			"data filters profiles by equality on profile fields, e.g. {\"plan\": \"pro\", \"seats\": 5}: keys are custom data " +
			"fields as the app sent them (dotted paths reach nested objects), or the predefined organization, gender, " +
			"birth_year; text compares case-insensitively, numbers and booleans exactly; up to 5 filters. " +
			"active_since (YYYY-MM-DD) keeps users last seen on or after that day. Filters combine with AND. " +
			"Returns up to limit profiles (default 10, max 25), most recently seen first, with id, name, username, " +
			"organization, first and last seen and a few custom fields, plus the total number of matches. " +
			"Use get_user for one user's activity.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"properties": {
		"query": {"type": "string", "description": "Text to find in a name, username or user id."},
		"data": {"type": "object", "description": "Equality filters on profile fields: field name to a string, number or boolean."},
		"active_since": {"type": "string", "pattern": "^\\d{4}-\\d{2}-\\d{2}$", "description": "Only users last seen on or after this day, YYYY-MM-DD (UTC)."},
		"limit": {"type": "integer", "minimum": 1, "maximum": 25, "description": "How many profiles to return (default 10)."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				Query       string         `json:"query"`
				Data        map[string]any `json:"data"`
				ActiveSince string         `json:"active_since"`
				Limit       int            `json:"limit"`
			}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			return runFindUsers(ctx, s, env, strings.TrimSpace(in.Query), in.Data, in.ActiveSince, in.Limit)
		},
	}
}

// profileFilter turns the data filters into a query on the users
// collection.
func profileFilter(data map[string]any) (bson.M, error) {
	if len(data) > maxDataFilters {
		return nil, fmt.Errorf("at most %d data filters, got %d", maxDataFilters, len(data))
	}
	out := bson.M{}
	for k, v := range data {
		k = strings.TrimSpace(k)
		if !dataKeyPattern.MatchString(k) || strings.Contains(k, "..") || strings.HasSuffix(k, ".") {
			return nil, fmt.Errorf("data filter key %q is not a field name", k)
		}
		if privateKey(k) || k == "email" || k == "phone" || k == "picture" {
			return nil, fmt.Errorf("data filter %q names contact details, which cannot be searched", k)
		}
		field := "custom." + k
		if profileFilterFields[k] {
			field = k
		}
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

func runFindUsers(ctx context.Context, s *store.ProjectData, env tools.Env, query string, data map[string]any, activeSince string, limit int) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	if limit <= 0 {
		limit = 10
	}
	if limit > tools.MaxRows {
		limit = tools.MaxRows
	}
	if strings.Contains(query, "@") || privateValue(query) {
		return nil, fmt.Errorf("profiles cannot be searched by email address or phone number; search by name, username or user id")
	}
	filter, err := profileFilter(data)
	if err != nil {
		return nil, err
	}
	filter = sc.Filter(filter)
	filter["deleting"] = bson.M{"$ne": true}
	if query != "" {
		re := bson.M{"$regex": regexp.QuoteMeta(query), "$options": "i"}
		filter["$or"] = bson.A{bson.M{"user_id": re}, bson.M{"name": re}, bson.M{"username": re}}
	}
	if activeSince != "" {
		day, err := time.Parse(tools.DayLayout, activeSince)
		if err != nil {
			return nil, fmt.Errorf("active_since must be a day as YYYY-MM-DD, got %q", activeSince)
		}
		filter["last_seen"] = bson.M{"$gte": day}
	}

	col := s.C(store.ColUsers)
	total, err := col.CountDocuments(ctx, filter, options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	cur, err := col.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "last_seen", Value: -1}, {Key: "_id", Value: 1}}).
		SetLimit(int64(limit)).
		SetProjection(bson.M{"email": 0, "phone": 0, "picture": 0}).
		SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	var us []models.User
	if err := cur.All(ctx, &us); err != nil {
		return nil, errDatabase(err)
	}

	// The filtered fields first, so a search for {"plan": "pro"} shows
	// the plan it matched on.
	filterKeys := make([]string, 0, len(data))
	for k := range data {
		filterKeys = append(filterKeys, strings.TrimSpace(k))
	}
	sort.Strings(filterKeys)

	rows := make([]map[string]any, 0, len(us))
	tableRows := make([][]string, 0, len(us))
	for _, u := range us {
		row := profileRow(u)
		if custom, more := compactData(u.Custom, 5, 250, filterKeys...); len(custom) > 0 {
			row["data"] = custom
			if more > 0 {
				row["data_more"] = more
			}
		}
		rows = append(rows, row)
		tableRows = append(tableRows, []string{
			safeText(u.UserId), displayName(u), toolTime(u.LastSeen),
		})
	}
	out := map[string]any{"matches": total, "users": rows}
	fitRows(out, "users")
	if shown := len(out["users"].([]map[string]any)); total > int64(shown) {
		out["shown"] = shown
	}
	return &tools.Result{
		Data: out,
		Chart: &tools.Chart{
			Kind: tools.ChartTable, Title: "Matching users", Columns: []string{"User", "Name", "Last seen"},
			Rows: tableRows, Link: "/users",
		},
	}, nil
}

// profileRow is the compact profile shape the search and get_user share:
// never the email, the phone or the photo.
func profileRow(u models.User) map[string]any {
	row := map[string]any{"id": safeText(u.UserId)}
	for k, v := range map[string]string{
		"name": u.Name, "username": u.Username, "organization": u.Organization, "gender": u.Gender,
	} {
		if v = shortName(v); v != "" && !privateValue(v) {
			row[k] = v
		}
	}
	if u.BirthYear > 0 {
		row[birthYearField] = u.BirthYear
	}
	row["first_seen"] = toolTime(u.FirstSeen)
	row["last_seen"] = toolTime(u.LastSeen)
	return row
}
