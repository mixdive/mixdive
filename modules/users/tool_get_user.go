package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// What get_user returns of each list.
const (
	toolUsageRows    = 15
	toolRecordRows   = 10
	toolActivityRows = 10
	toolCustomKeys   = 20
	toolPropertyKeys = 6
)

// getUserTool describes one user.
func getUserTool() tools.Tool {
	return tools.Tool{
		Name:   "get_user",
		Module: module.KeyUsers,
		Group:  toolGroup,
		Description: "Describes one user by their user id (exact, as the app sent it; find_users or top_users give ids): " +
			"profile (name, username, organization, gender, birth year, custom data fields; never email or phone), " +
			"first and last seen; lifetime event usage per event and role (top 15 by events, from the permanent counters: " +
			"role \"actor\" is what the user did, other roles what happened to them, e.g. \"owner\" for likes received); " +
			"the platforms their recent events came from; the data-model records related to them (top 10: records naming " +
			"the user, and records their events touched, with the user's own events on each in that role); and their 10 most " +
			"recent events with app and a properties preview. Platforms, record event counts and recent events read raw " +
			"events, so they cover the raw retention window only.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"required": ["id"],
		"properties": {
		"id": {"type": "string", "description": "The user id."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				Id string `json:"id"`
			}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			id := strings.TrimSpace(in.Id)
			if id == "" {
				return nil, errors.New("id is required")
			}
			return runGetUser(ctx, s, env, id)
		},
	}
}

func runGetUser(ctx context.Context, s *store.ProjectData, env tools.Env, id string) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope

	var u models.User
	err := s.C(store.ColUsers).FindOne(ctx, bson.M{"_id": sc.Id(id)},
		options.FindOne().SetProjection(bson.M{"email": 0, "phone": 0, "picture": 0}).SetMaxTime(tools.QueryTimeout)).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) || (err == nil && u.Deleting) {
		return nil, fmt.Errorf("no user with id %q (ids are exact); find_users searches by name, username or id", id)
	}
	if err != nil {
		return nil, errDatabase(err)
	}
	profile := profileRow(u)
	if custom, more := compactData(u.Custom, toolCustomKeys, 2500); len(custom) > 0 {
		profile["data"] = custom
		if more > 0 {
			profile["data_more"] = more
		}
	}

	usage, usageTotal, err := toolUserUsage(ctx, s, sc, id)
	if err != nil {
		return nil, errDatabase(err)
	}
	platforms, err := toolUserPlatforms(ctx, s, sc, id)
	if err != nil {
		return nil, errDatabase(err)
	}
	records, recordsTotal, err := toolUserRecords(ctx, s, sc, id, toolRecordRows)
	if err != nil {
		return nil, errDatabase(err)
	}
	recent, err := toolUserRecent(ctx, s, sc, id)
	if err != nil {
		return nil, errDatabase(err)
	}

	data := map[string]any{
		"user":               profile,
		"usage":              usage,
		"platforms":          platforms,
		"records":            records,
		"recent":             recent,
		"raw_retention_days": retainedDays(env),
	}
	if usageTotal > int64(len(usage)) {
		data["usage_rows_total"] = usageTotal
	}
	if recordsTotal > int64(len(records)) {
		data["records_total"] = recordsTotal
	}
	fitRows(data, "recent", "records", "usage")

	labels := make([]string, 0, len(usage))
	values := make([]float64, 0, len(usage))
	for _, r := range usage {
		label := r["name"].(string)
		if role := r["role"].(string); role != models.RoleActor {
			label += " (" + role + ")"
		}
		labels = append(labels, label)
		values = append(values, float64(r["events"].(int64)))
	}
	title := displayName(u)
	if title == "" {
		title = safeText(id)
	}
	return &tools.Result{
		Data: data,
		Chart: &tools.Chart{
			Kind: tools.ChartBar, Title: "Event usage · " + title, Unit: "events",
			Labels: labels, Series: []tools.Series{{Name: "Events", Values: values}},
			Link: "/users/" + url.PathEscape(id),
		},
	}, nil
}

// toolUserUsage reads the user's lifetime per-event-per-role counters, top
// toolUsageRows by events, and how many such rows exist.
func toolUserUsage(ctx context.Context, s *store.ProjectData, sc store.Scope, id string) ([]map[string]any, int64, error) {
	col := s.C(store.ColAggUser)
	filter := sc.Filter(bson.M{"user_id": id})
	total, err := col.CountDocuments(ctx, filter, options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, 0, err
	}
	cur, err := col.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "count", Value: -1}, {Key: "event_key", Value: 1}}).
		SetLimit(toolUsageRows).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, 0, err
	}
	var rows []models.AggUser
	if err := cur.All(ctx, &rows); err != nil {
		return nil, 0, err
	}
	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		keys = append(keys, r.EventKey)
	}
	names, err := toolEventNames(ctx, s, sc, keys)
	if err != nil {
		return nil, 0, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{
			"event": r.EventKey, "name": names[r.EventKey], "role": models.ActorRole(r.Role),
			"events": r.Count, "last": toolTime(r.LastUsed),
		})
	}
	return out, total, nil
}

// userOccurrences matches the raw occurrences relating the user in any role.
func userOccurrences(sc store.Scope, id string) bson.M {
	return sc.Filter(bson.M{"$or": bson.A{bson.M{"user_id": id}, bson.M{"users.id": id}}})
}

// toolUserPlatforms counts the user's raw events per platform, weighted by
// the count measure.
func toolUserPlatforms(ctx context.Context, s *store.ProjectData, sc store.Scope, id string) ([]map[string]any, error) {
	cur, err := s.C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": userOccurrences(sc, id)},
		{"$group": bson.M{"_id": "$platform", "events": bson.M{"$sum": bson.M{"$ifNull": bson.A{"$count", 1}}}}},
		{"$sort": bson.D{{Key: "events", Value: -1}, {Key: "_id", Value: 1}}},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Platform string `bson:"_id"`
		Events   int64  `bson:"events"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{"platform": r.Platform, "events": r.Events})
	}
	return out, nil
}

// toolUserRecords is the user page's Related records, bounded for a tool:
// per record and role, the records naming the user and the records the
// user's events touched, with the user's own count-weighted events on
// each (raw retention window) and whether the record names them.
func toolUserRecords(ctx context.Context, s *store.ProjectData, sc store.Scope, userId string, limit int) ([]map[string]any, int64, error) {
	role := bson.M{"$ifNull": bson.A{"$users.role", models.RoleActor}}
	cur, err := s.C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": sc.Filter(bson.M{"users.id": userId, "models.0": bson.M{"$exists": true}})},
		{"$project": bson.M{"users": 1, "models": 1, "w": bson.M{"$ifNull": bson.A{"$count", 1}}}},
		{"$unwind": "$users"},
		{"$match": bson.M{"users.id": userId}},
		{"$unwind": "$models"},
		{"$group": bson.M{
			"_id":    relKey("$models.model", "$models.id", role),
			"events": bson.M{"$sum": "$w"},
		}},
		{"$unionWith": bson.M{"coll": store.ColEntities, "pipeline": bson.A{
			bson.M{"$match": sc.Filter(bson.M{"users.id": userId})},
			bson.M{"$unwind": "$users"},
			bson.M{"$match": bson.M{"users.id": userId}},
			bson.M{"$project": bson.M{
				"_id":   relKey("$model_key", "$entity_id", role),
				"named": bson.M{"$literal": 1},
			}},
		}}},
		{"$group": bson.M{
			"_id":    "$_id",
			"events": bson.M{"$sum": "$events"},
			"named":  bson.M{"$max": bson.M{"$ifNull": bson.A{"$named", 0}}},
		}},
		{"$facet": bson.M{
			"total": bson.A{bson.M{"$count": "n"}},
			"top": bson.A{
				bson.M{"$sort": bson.D{
					{Key: "events", Value: -1}, {Key: "named", Value: -1},
					{Key: "_id.m", Value: 1}, {Key: "_id.i", Value: 1}, {Key: "_id.r", Value: 1},
				}},
				bson.M{"$limit": limit},
			},
		}},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, 0, err
	}
	var out []struct {
		Total []struct {
			N int64 `bson:"n"`
		} `bson:"total"`
		Top []struct {
			Id struct {
				Model string `bson:"m"`
				Id    string `bson:"i"`
				Role  string `bson:"r"`
			} `bson:"_id"`
			Events int64 `bson:"events"`
			Named  int   `bson:"named"`
		} `bson:"top"`
	}
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, err
	}
	rows := []map[string]any{}
	if len(out) == 0 {
		return rows, 0, nil
	}
	var total int64
	if len(out[0].Total) > 0 {
		total = out[0].Total[0].N
	}
	refs := make([]models.ModelRef, 0, len(out[0].Top))
	for _, r := range out[0].Top {
		refs = append(refs, models.ModelRef{Model: r.Id.Model, Id: r.Id.Id})
	}
	labels, modelNames, err := toolRecordMeta(ctx, s, sc, refs)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range out[0].Top {
		row := map[string]any{
			"model": r.Id.Model, "model_name": modelNames[r.Id.Model], "id": safeText(r.Id.Id),
			"role": models.ActorRole(r.Id.Role), "events": r.Events, "named": r.Named > 0,
		}
		if l := labels[models.EntityId(r.Id.Model, r.Id.Id)]; l != "" {
			row["label"] = l
		}
		rows = append(rows, row)
	}
	return rows, total, nil
}

// toolUserRecent lists the user's newest raw events, in any role.
func toolUserRecent(ctx context.Context, s *store.ProjectData, sc store.Scope, id string) ([]map[string]any, error) {
	cur, err := s.C(store.ColOccurrences).Find(ctx, userOccurrences(sc, id), options.Find().
		SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetLimit(toolActivityRows).
		SetProjection(bson.M{"event_key": 1, "app_id": 1, "users": 1, "properties": 1, "timestamp": 1, "count": 1}).
		SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, err
	}
	var occs []models.Occurrence
	if err := cur.All(ctx, &occs); err != nil {
		return nil, err
	}
	appIds := make([]string, 0, 4)
	seen := map[string]bool{}
	for _, o := range occs {
		if !seen[o.AppId] {
			seen[o.AppId] = true
			appIds = append(appIds, o.AppId)
		}
	}
	apps, err := toolAppNames(ctx, s, sc, appIds)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(occs))
	for _, o := range occs {
		row := map[string]any{"event": o.EventKey, "time": toolTime(o.Timestamp), "app": apps[o.AppId]}
		var roles []string
		for _, ou := range o.Users {
			if ou.Id == id {
				roles = append(roles, models.ActorRole(ou.Role))
			}
		}
		if len(roles) > 0 && !(len(roles) == 1 && roles[0] == models.RoleActor) {
			row["roles"] = roles
		}
		if o.Count > 1 {
			row["count"] = o.Count
		}
		if props, more := compactData(o.Properties, toolPropertyKeys, 250); len(props) > 0 {
			row["properties"] = props
			if more > 0 {
				row["properties_more"] = more
			}
		}
		out = append(out, row)
	}
	return out, nil
}
