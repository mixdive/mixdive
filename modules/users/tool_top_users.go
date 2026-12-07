package users

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// topUsersTool ranks users by their events in a range.
func topUsersTool() tools.Tool {
	return tools.Tool{
		Name:   "top_users",
		Module: module.KeyUsers,
		Group:  toolGroup,
		Description: "Ranks identified users by how many events they did in a date range (default: the last 30 days). " +
			"Reads raw events, so the range is clamped to the raw retention window (the result says so when it was). " +
			"Counts are weighted by each event's count measure, like the event report's Top users. " +
			"Optional event: one event key (exact, case-sensitive) to count only that event. " +
			"Optional role: count only users related in that role. \"actor\" is the user who did the event (the default role); " +
			"other roles are named by the app, e.g. \"owner\" for the person whose post was liked, which is how likes given (actor) " +
			"and likes received (owner) are told apart. Without role, every related user counts each event once. " +
			"Returns up to limit users (default 10, max 25) with id, name, username, events and last seen, " +
			"plus the distinct users and total events in the range. Anonymous events are not counted.",
		Schema: json.RawMessage(`{
		"type": "object",
		"additionalProperties": false,
		"properties": {
		` + rangeSchema + `,
		"event": {"type": "string", "description": "Count only this event key."},
		"role": {"type": "string", "description": "Count only users related in this role, e.g. \"actor\" or \"owner\"."},
		"limit": {"type": "integer", "minimum": 1, "maximum": 25, "description": "How many users to return (default 10)."}
		}
		}`),
		Run: func(ctx context.Context, env tools.Env, input json.RawMessage) (*tools.Result, error) {
			s := env.Data
			var in struct {
				rangeInput
				Event string `json:"event"`
				Role  string `json:"role"`
				Limit int    `json:"limit"`
			}
			if err := tools.Decode(input, &in); err != nil {
				return nil, err
			}
			return runTopUsers(ctx, s, env, in.rangeInput, strings.TrimSpace(in.Event), strings.TrimSpace(in.Role), in.Limit)
		},
	}
}

func runTopUsers(ctx context.Context, s *store.ProjectData, env tools.Env, ri rangeInput, event, role string, limit int) (*tools.Result, error) {
	ctx, cancel := tools.WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	if limit <= 0 {
		limit = 10
	}
	if limit > tools.MaxRows {
		limit = tools.MaxRows
	}
	r, err := tools.ResolveRange(env, ri.Days, ri.From, ri.To, 30)
	if err != nil {
		return nil, err
	}
	r, note, err := rawRange(env, r)
	if err != nil {
		return nil, err
	}
	if event != "" {
		ok, err := toolEventExists(ctx, s, sc, event)
		if err != nil {
			return nil, errDatabase(err)
		}
		if !ok {
			return nil, fmt.Errorf("unknown event key %q (keys are exact and case-sensitive); list the events to find it", event)
		}
	}

	match := sc.Filter(bson.M{
		"timestamp": bson.M{"$gte": r.From, "$lt": r.To},
		"users.0":   bson.M{"$exists": true},
	})
	if event != "" {
		match["event_key"] = event
	}
	pipeline := []bson.M{{"$match": match}}
	weight := bson.M{"$ifNull": bson.A{"$count", 1}}
	if role == "" {
		// Every related user counts the occurrence once, whatever their
		// role (or roles) on it.
		pipeline = append(pipeline,
			bson.M{"$project": bson.M{"uids": bson.M{"$setUnion": bson.A{"$users.id"}}, "w": weight, "timestamp": 1}},
			bson.M{"$unwind": "$uids"},
			bson.M{"$group": bson.M{"_id": "$uids", "events": bson.M{"$sum": "$w"}, "last": bson.M{"$max": "$timestamp"}}},
		)
	} else {
		// The default role is stored as "actor" (or, on older documents,
		// left out), so asking for actor matches all three spellings.
		roleMatch := bson.M{"users.role": role}
		if role == models.RoleActor {
			roleMatch = bson.M{"$or": bson.A{
				bson.M{"users.role": models.RoleActor}, bson.M{"users.role": ""}, bson.M{"users.role": bson.M{"$exists": false}},
			}}
		}
		pipeline = append(pipeline,
			bson.M{"$project": bson.M{"users": 1, "w": weight, "timestamp": 1}},
			bson.M{"$unwind": "$users"},
			bson.M{"$match": roleMatch},
			bson.M{"$group": bson.M{"_id": "$users.id", "events": bson.M{"$sum": "$w"}, "last": bson.M{"$max": "$timestamp"}}},
		)
	}
	pipeline = append(pipeline, bson.M{"$facet": bson.M{
		"total": bson.A{bson.M{"$group": bson.M{"_id": nil, "users": bson.M{"$sum": 1}, "events": bson.M{"$sum": "$events"}}}},
		"top": bson.A{
			bson.M{"$sort": bson.D{{Key: "events", Value: -1}, {Key: "_id", Value: 1}}},
			bson.M{"$limit": limit},
		},
	}})
	cur, err := s.C(store.ColOccurrences).Aggregate(ctx, pipeline,
		options.Aggregate().SetMaxTime(tools.QueryTimeout))
	if err != nil {
		return nil, errDatabase(err)
	}
	type topRow struct {
		Id     string    `bson:"_id"`
		Events int64     `bson:"events"`
		Last   time.Time `bson:"last"`
	}
	var out []struct {
		Total []struct {
			Users  int64 `bson:"users"`
			Events int64 `bson:"events"`
		} `bson:"total"`
		Top []topRow `bson:"top"`
	}
	if err := cur.All(ctx, &out); err != nil {
		return nil, errDatabase(err)
	}
	var totalUsers, totalEvents int64
	var top []topRow
	if len(out) > 0 {
		if len(out[0].Total) > 0 {
			totalUsers, totalEvents = out[0].Total[0].Users, out[0].Total[0].Events
		}
		top = out[0].Top
	}

	ids := make([]string, 0, len(top))
	for _, t := range top {
		ids = append(ids, t.Id)
	}
	profiles, err := toolUserNames(ctx, s, sc, ids)
	if err != nil {
		return nil, errDatabase(err)
	}
	rows := make([]map[string]any, 0, len(top))
	labels := make([]string, 0, len(top))
	values := make([]float64, 0, len(top))
	for _, t := range top {
		u := profiles[t.Id]
		row := map[string]any{"id": safeText(t.Id), "events": t.Events}
		if n := shortName(u.Name); n != "" {
			row["name"] = n
		}
		if n := shortName(u.Username); n != "" {
			row["username"] = n
		}
		// The profile's last seen; the range's last event for a user
		// whose profile is gone.
		if !u.LastSeen.IsZero() {
			row["last_seen"] = toolTime(u.LastSeen)
		} else {
			row["last_seen"] = toolTime(t.Last)
		}
		rows = append(rows, row)
		label := displayName(u)
		if label == "" {
			label = safeText(t.Id)
		}
		labels = append(labels, label)
		values = append(values, float64(t.Events))
	}

	roleOut := role
	if roleOut == "" {
		roleOut = "any"
	}
	data := map[string]any{
		"range":  rangeJSON(r),
		"role":   roleOut,
		"users":  totalUsers,
		"events": totalEvents,
		"top":    rows,
	}
	if event != "" {
		data["event"] = event
	}
	if note != "" {
		data["note"] = note
	}
	fitRows(data, "top")
	title := "Top users"
	link := "/users"
	if event != "" {
		title += " · " + event
		link = "/events/" + url.PathEscape(event)
	}
	if role != "" {
		title += " (" + role + ")"
	}
	return &tools.Result{
		Data: data,
		Chart: &tools.Chart{
			Kind: tools.ChartBar, Title: title + " · " + r.Label(), Unit: "events",
			Labels: labels, Series: []tools.Series{{Name: "Events", Values: values}}, Link: link,
		},
	}, nil
}
