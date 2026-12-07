package entities

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// listModelsTool lists the project's data models.
func listModelsTool() tools.Tool {
	return tools.Tool{
		Name:   "list_models",
		Module: module.KeyEntities,
		Group:  toolGroup,
		Description: "Lists the project's data models: the kinds of things the app sends records of (orders, posts, " +
			"workspaces), each registered the first time it was sent. For each: key (what find_records and get_record " +
			"take), display name, description, how many records exist, and when the model was first and last seen. " +
			"The built-in user model leads the list with its number of user profiles; users are read with find_users " +
			"and get_user, not as records. At most 25 models, most records first, with the total number of models.",
		Schema: json.RawMessage(`{"type": "object", "additionalProperties": false, "properties": {}}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct{}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			return runListModels(ctx, s, env)
		},
	}
}

func runListModels(ctx context.Context, s *store.ProjectData, env tools.Env) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope

	cur, err := s.C(store.ColModels).Find(ctx, sc.Match(), options.Find().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	var ms []models.EntityModel
	if err := cur.All(ctx, &ms); err != nil {
		return nil, errDatabase(err)
	}
	// Records per model: one grouping over the project's records.
	countCur, err := s.C(store.ColEntities).Aggregate(ctx, []bson.M{
		{"$match": sc.Match()},
		{"$group": bson.M{"_id": "$model_key", "n": bson.M{"$sum": 1}}},
	}, options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	var counts []struct {
		Model string `bson:"_id"`
		N     int64  `bson:"n"`
	}
	if err := countCur.All(ctx, &counts); err != nil {
		return nil, errDatabase(err)
	}
	records := make(map[string]int64, len(counts))
	for _, c := range counts {
		records[c.Model] = c.N
	}
	sort.Slice(ms, func(i, j int) bool {
		if records[ms[i].Key] != records[ms[j].Key] {
			return records[ms[i].Key] > records[ms[j].Key]
		}
		return ms[i].Key < ms[j].Key
	})

	users, err := s.C(store.ColUsers).CountDocuments(ctx,
		sc.Filter(bson.M{"deleting": bson.M{"$ne": true}}), options.Count().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	userRow := map[string]any{"key": models.UserModelKey, "name": "Users", "builtin": true, "records": users}
	var newest models.User
	err = s.C(store.ColUsers).FindOne(ctx, sc.Match(), options.FindOne().
		SetSort(bson.D{{Key: "last_seen", Value: -1}}).SetProjection(bson.M{"last_seen": 1}).
		SetMaxTime(tools.QueryTimeout)).Decode(&newest)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, errDatabase(err)
	}
	if !newest.LastSeen.IsZero() {
		userRow["last_seen"] = toolTime(newest.LastSeen)
	}

	rows := []map[string]any{userRow}
	labels := []string{"Users"}
	values := []float64{float64(users)}
	for i := range ms {
		if i >= tools.MaxRows {
			break
		}
		m := ms[i]
		row := map[string]any{
			"key": m.Key, "name": modelName(m), "records": records[m.Key],
			"first_seen": toolTime(m.FirstSeen), "last_seen": toolTime(m.LastSeen),
		}
		if m.Description != "" {
			row["description"] = clip(m.Description, 200)
		}
		rows = append(rows, row)
		labels = append(labels, modelName(m))
		values = append(values, float64(records[m.Key]))
	}
	data := map[string]any{"models": rows, "total": len(ms)}
	fitRows(data, "models")
	return &tools.Result{
		Data: data,
		Chart: &tools.Chart{
			Kind: tools.ChartBar, Title: "Records per data model", Unit: "records",
			Labels: labels, Series: []tools.Series{{Name: "Records", Values: values}},
		},
	}, nil
}
