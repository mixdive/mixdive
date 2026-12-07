package entities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// What get_record returns of each list.
const (
	toolRecordDataKeys = 30
	toolRecordRows     = 10
	toolPropertyKeys   = 6
)

// getRecordTool describes one record.
func getRecordTool() tools.Tool {
	return tools.Tool{
		Name:   "get_record",
		Module: module.KeyEntities,
		Group:  toolGroup,
		Description: "Describes one record of a data model (model: a key from list_models; id: the record id, exact, as " +
			"find_records returns it): its merged data (contact details left out), occurrences (lifetime events related " +
			"to it), first and last seen; its events by event key (top 10, lifetime counters); the users related to it " +
			"with their roles (top 10: users named on the record, e.g. an order's buyer, and users whose events touched it, " +
			"with their events in that role); its related records (top 10, with totals per model): \"links_to\" are " +
			"records this record names (an order's coupon), \"linked_from\" records that name it, \"shared_events\" the " +
			"events it shares with another record; and its 10 most recent events. User event counts, shared events and " +
			"recent events read raw events, so they cover the raw retention window only.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"required": ["model", "id"],
		"properties": {
		"model": {"type": "string", "description": "The data model key."},
		"id": {"type": "string", "description": "The record id."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				Model string `json:"model"`
				Id    string `json:"id"`
			}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			in.Model, in.Id = strings.TrimSpace(in.Model), strings.TrimSpace(in.Id)
			if in.Model == "" || in.Id == "" {
				return nil, errors.New("model and id are both required")
			}
			return runGetRecord(ctx, s, env, in.Model, in.Id)
		},
	}
}

func runGetRecord(ctx context.Context, s *store.ProjectData, env tools.Env, modelKey, id string) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope

	var e models.Entity
	err := s.C(store.ColEntities).FindOne(ctx, bson.M{"_id": sc.Id(models.EntityId(modelKey, id))},
		options.FindOne().SetMaxTime(tools.QueryTimeout)).Decode(&e)
	if errors.Is(err, mongo.ErrNoDocuments) {
		if _, ok, merr := toolModel(ctx, s, sc, modelKey); merr == nil && !ok {
			return nil, unknownModel(modelKey)
		}
		return nil, fmt.Errorf("no %s record with id %q (ids are exact); find_records searches them", modelKey, id)
	}
	if err != nil {
		return nil, errDatabase(err)
	}
	m, _, err := toolModel(ctx, s, sc, modelKey)
	if err != nil {
		return nil, errDatabase(err)
	}
	if m.Key == "" {
		m = models.EntityModel{Key: modelKey}
	}

	record := map[string]any{
		"model": modelKey, "model_name": modelName(m), "id": safeText(e.EntityId),
		"occurrences": e.Occurrences, "first_seen": toolTime(e.FirstSeen), "last_seen": toolTime(e.LastSeen),
	}
	if l := recordLabel(e.Data); l != "" {
		record["label"] = l
	}
	if d, more := compactData(e.Data, toolRecordDataKeys, 2500); len(d) > 0 {
		record["data"] = d
		if more > 0 {
			record["data_more"] = more
		}
	}

	events, eventsTotal, err := toolRecordEvents(ctx, s, sc, &e)
	if err != nil {
		return nil, errDatabase(err)
	}
	users, usersTotal, err := toolRecordUsers(ctx, s, sc, &e)
	if err != nil {
		return nil, errDatabase(err)
	}
	related, relatedTotal, byModel, err := toolRelatedRecords(ctx, s, sc, &e, toolRecordRows)
	if err != nil {
		return nil, errDatabase(err)
	}
	recent, err := toolRecordRecent(ctx, s, sc, &e)
	if err != nil {
		return nil, errDatabase(err)
	}

	data := map[string]any{
		"record": record, "events": events, "users": users,
		"related": related, "related_total": relatedTotal, "related_by_model": byModel,
		"recent": recent,
	}
	if eventsTotal > int64(len(events)) {
		data["events_total"] = eventsTotal
	}
	if usersTotal > int64(len(users)) {
		data["users_total"] = usersTotal
	}
	fitRows(data, "recent", "related", "users", "events")

	labels := make([]string, 0, len(events))
	values := make([]float64, 0, len(events))
	for _, ev := range events {
		labels = append(labels, ev["name"].(string))
		values = append(values, float64(ev["events"].(int64)))
	}
	title := modelName(m) + " · " + safeText(e.EntityId)
	if l := recordLabel(e.Data); l != "" {
		title = modelName(m) + " · " + l
	}
	return &tools.Result{
		Data: data,
		Chart: &tools.Chart{
			Kind: tools.ChartBar, Title: title + " · events", Unit: "events",
			Labels: labels, Series: []tools.Series{{Name: "Events", Values: values}},
			Link: recordLink(modelKey, e.EntityId),
		},
	}, nil
}

// toolRecordEvents reads the record's lifetime per-event counters, top
// toolRecordRows by events, and how many events touched it.
func toolRecordEvents(ctx context.Context, s *store.ProjectData, sc store.Scope, e *models.Entity) ([]map[string]any, int64, error) {
	col := s.C(store.ColAggEntity)
	filter := sc.Filter(bson.M{"model_key": e.ModelKey, "entity_id": e.EntityId})
	total, err := col.CountDocuments(ctx, filter, options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, 0, err
	}
	cur, err := col.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "count", Value: -1}, {Key: "event_key", Value: 1}}).
		SetLimit(toolRecordRows).SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, 0, err
	}
	var aggs []models.AggEntity
	if err := cur.All(ctx, &aggs); err != nil {
		return nil, 0, err
	}
	keys := make([]string, 0, len(aggs))
	for _, a := range aggs {
		keys = append(keys, a.EventKey)
	}
	names, err := toolEventNames(ctx, s, sc, keys)
	if err != nil {
		return nil, 0, err
	}
	out := make([]map[string]any, 0, len(aggs))
	for _, a := range aggs {
		out = append(out, map[string]any{
			"event": a.EventKey, "name": names[a.EventKey], "events": a.Count, "last": toolTime(a.LastSeen),
		})
	}
	return out, total, nil
}

// recordOccurrences matches the raw occurrences relating a record.
func recordOccurrences(sc store.Scope, e *models.Entity) bson.M {
	return sc.Filter(bson.M{"models": bson.M{"$elemMatch": bson.M{"model": e.ModelKey, "id": e.EntityId}}})
}

// toolRecordUsers lists the users related to a record per role: the
// owners its own records name (listed even without an event, at zero) and
// everyone whose occurrence referenced it, count-weighted, top
// toolRecordRows by events, plus how many (user, role) pairs exist.
func toolRecordUsers(ctx context.Context, s *store.ProjectData, sc store.Scope, e *models.Entity) ([]map[string]any, int64, error) {
	cur, err := s.C(store.ColOccurrences).Aggregate(ctx, []bson.M{
		{"$match": recordOccurrences(sc, e)},
		{"$project": bson.M{"users": 1, "w": bson.M{"$ifNull": bson.A{"$count", 1}}}},
		{"$unwind": "$users"},
		{"$group": bson.M{
			"_id": bson.D{
				{Key: "id", Value: "$users.id"},
				{Key: "role", Value: bson.M{"$ifNull": bson.A{"$users.role", models.RoleActor}}},
			},
			"v": bson.M{"$sum": "$w"},
		}},
		{"$facet": bson.M{
			"total": bson.A{bson.M{"$count": "n"}},
			"top": bson.A{
				bson.M{"$sort": bson.D{{Key: "v", Value: -1}, {Key: "_id.id", Value: 1}, {Key: "_id.role", Value: 1}}},
				bson.M{"$limit": toolRecordRows + len(e.Users)},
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
				Id   string `bson:"id"`
				Role string `bson:"role"`
			} `bson:"_id"`
			V int64 `bson:"v"`
		} `bson:"top"`
	}
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, err
	}
	type pair struct{ id, role string }
	type row struct {
		pair
		events int64
		named  bool
	}
	byPair := map[pair]*row{}
	var rows []*row
	add := func(p pair) *row {
		if r, ok := byPair[p]; ok {
			return r
		}
		r := &row{pair: p}
		byPair[p] = r
		rows = append(rows, r)
		return r
	}
	var total int64
	if len(out) > 0 {
		if len(out[0].Total) > 0 {
			total = out[0].Total[0].N
		}
		for _, t := range out[0].Top {
			add(pair{t.Id.Id, models.ActorRole(t.Id.Role)}).events = t.V
		}
	}
	// Owners named on the record are listed even when no event names
	// them: a record moves no counter, so they sit at zero.
	for _, u := range e.Users {
		p := pair{u.Id, models.ActorRole(u.Role)}
		if _, counted := byPair[p]; !counted {
			total++
		}
		add(p).named = true
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].events != rows[j].events {
			return rows[i].events > rows[j].events
		}
		return rows[i].named && !rows[j].named
	})
	if len(rows) > toolRecordRows {
		rows = rows[:toolRecordRows]
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.id)
	}
	names, err := toolUserNames(ctx, s, sc, ids)
	if err != nil {
		return nil, 0, err
	}
	res := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		item := map[string]any{"id": safeText(r.id), "role": r.role, "events": r.events}
		if n := names[r.id]; n[0] != "" {
			item["name"] = n[0]
		} else if n[1] != "" {
			item["username"] = n[1]
		}
		if r.named {
			item["named"] = true
		}
		res = append(res, item)
	}
	return res, total, nil
}

// toolRelatedRecords is the record screen's Related records, bounded for
// a tool: links to, linked from and shared events in one aggregation (the
// same pipeline as relatedRecords), the top limit rows, the total and the
// total per model.
func toolRelatedRecords(ctx context.Context, s *store.ProjectData, sc store.Scope, e *models.Entity, limit int) ([]map[string]any, int64, []map[string]any, error) {
	self := bson.M{"model": e.ModelKey, "id": e.EntityId}
	pipeline := []bson.M{
		{"$match": sc.Filter(bson.M{"models": bson.M{"$elemMatch": self}})},
		{"$project": bson.M{"models": 1, "w": bson.M{"$ifNull": bson.A{"$count", 1}}}},
		{"$unwind": "$models"},
		{"$match": bson.M{"$nor": bson.A{bson.M{"models.model": e.ModelKey, "models.id": e.EntityId}}}},
		{"$group": bson.M{"_id": recKey("$models.model", "$models.id"), "events": bson.M{"$sum": "$w"}}},
		{"$unionWith": bson.M{"coll": store.ColEntities, "pipeline": bson.A{
			bson.M{"$match": sc.Filter(bson.M{"refs": bson.M{"$elemMatch": self}})},
			bson.M{"$project": bson.M{"_id": recKey("$model_key", "$entity_id"), "from": bson.M{"$literal": 1}}},
		}}},
	}
	if len(e.Refs) > 0 {
		ids := make([]string, 0, len(e.Refs))
		for _, r := range e.Refs {
			ids = append(ids, sc.Id(models.EntityId(r.Model, r.Id)))
		}
		pipeline = append(pipeline, bson.M{"$unionWith": bson.M{"coll": store.ColEntities, "pipeline": bson.A{
			bson.M{"$match": bson.M{"_id": bson.M{"$in": ids}}},
			bson.M{"$project": bson.M{"_id": recKey("$model_key", "$entity_id"), "to": bson.M{"$literal": 1}}},
		}}})
	}
	pipeline = append(pipeline,
		bson.M{"$group": bson.M{
			"_id":    "$_id",
			"events": bson.M{"$sum": "$events"},
			"to":     bson.M{"$max": bson.M{"$ifNull": bson.A{"$to", 0}}},
			"from":   bson.M{"$max": bson.M{"$ifNull": bson.A{"$from", 0}}},
		}},
		bson.M{"$facet": bson.M{
			"total": bson.A{bson.M{"$count": "n"}},
			"models": bson.A{
				bson.M{"$group": bson.M{"_id": "$_id.m", "n": bson.M{"$sum": 1}}},
				bson.M{"$sort": bson.D{{Key: "n", Value: -1}, {Key: "_id", Value: 1}}},
				bson.M{"$limit": tools.MaxRows},
			},
			"top": bson.A{
				bson.M{"$sort": bson.D{
					{Key: "to", Value: -1}, {Key: "events", Value: -1}, {Key: "from", Value: -1},
					{Key: "_id.m", Value: 1}, {Key: "_id.i", Value: 1},
				}},
				bson.M{"$limit": limit},
			},
		}},
	)
	cur, err := s.C(store.ColOccurrences).Aggregate(ctx, pipeline,
		options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, 0, nil, err
	}
	var out []struct {
		Total []struct {
			N int64 `bson:"n"`
		} `bson:"total"`
		Models []struct {
			Model string `bson:"_id"`
			N     int64  `bson:"n"`
		} `bson:"models"`
		Top []relatedRow `bson:"top"`
	}
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, nil, err
	}
	rows, byModel := []map[string]any{}, []map[string]any{}
	if len(out) == 0 {
		return rows, 0, byModel, nil
	}
	res := out[0]
	var total int64
	if len(res.Total) > 0 {
		total = res.Total[0].N
	}
	keys := make([]string, 0, len(res.Models)+len(res.Top))
	for _, m := range res.Models {
		keys = append(keys, m.Model)
	}
	refs := make([]models.ModelRef, 0, len(res.Top))
	for _, r := range res.Top {
		refs = append(refs, models.ModelRef{Model: r.Id.Model, Id: r.Id.Id})
		keys = append(keys, r.Id.Model)
	}
	names, err := toolModelNames(ctx, s, sc, keys)
	if err != nil {
		return nil, 0, nil, err
	}
	labels, err := toolRecordLabels(ctx, s, sc, refs)
	if err != nil {
		return nil, 0, nil, err
	}
	for _, m := range res.Models {
		byModel = append(byModel, map[string]any{"model": m.Model, "name": names[m.Model], "records": m.N})
	}
	for _, r := range res.Top {
		row := map[string]any{"model": r.Id.Model, "model_name": names[r.Id.Model], "id": safeText(r.Id.Id)}
		if l := labels[models.EntityId(r.Id.Model, r.Id.Id)]; l != "" {
			row["label"] = l
		}
		var relation []string
		if r.To > 0 {
			relation = append(relation, "links_to")
		}
		if r.From > 0 {
			relation = append(relation, "linked_from")
		}
		if r.Events > 0 {
			relation = append(relation, "shared_events")
			row["shared_events"] = r.Events
		}
		row["relation"] = relation
		rows = append(rows, row)
	}
	return rows, total, byModel, nil
}

// toolRecordRecent lists the newest raw events relating a record.
func toolRecordRecent(ctx context.Context, s *store.ProjectData, sc store.Scope, e *models.Entity) ([]map[string]any, error) {
	cur, err := s.C(store.ColOccurrences).Find(ctx, recordOccurrences(sc, e), options.Find().
		SetSort(bson.D{{Key: "timestamp", Value: -1}}).SetLimit(toolRecordRows).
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
		if len(o.Users) > 0 {
			users := make([]map[string]string, 0, len(o.Users))
			for _, u := range o.Users {
				users = append(users, map[string]string{"id": safeText(u.Id), "role": models.ActorRole(u.Role)})
			}
			row["users"] = users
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
