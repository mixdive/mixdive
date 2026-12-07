package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/store"
)

// projectModules are the feature modules a project can enable, keyed as the
// configuration stores them. This package cannot import package module
// (module imports tools), so the keys are listed here; a new module adds
// its line.
var projectModules = []struct{ Key, Name string }{
	{"events", "Event analytics"},
	{"web", "Web analytics"},
	{"users", "User analytics"},
	{"entities", "Data models"},
}

func projectTool() Tool {
	return Tool{
		Name:   "get_project",
		Module: "",
		Group:  "project",
		Description: "Start here. Describes the project this conversation is about: its name, today's date " +
			"(every day in every tool is a UTC day), which feature modules are enabled, how many days raw " +
			"events are kept and the first day they still cover, the first and last day any event was " +
			"counted, how many registered events, users, data models and records exist, and the apps that " +
			"send data (name, platform, active, archived). Call it once before other tools, so you know " +
			"what exists and which date ranges hold data. Counts of a disabled module are left out. " +
			"Takes no input.",
		Schema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		Run:    runProject,
	}
}

type projectModule struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type projectCounts struct {
	RegisteredEvents *int64 `json:"registered_events,omitempty"`
	HiddenEvents     *int64 `json:"hidden_events,omitempty"`
	Users            *int64 `json:"users,omitempty"`
	DataModels       *int64 `json:"data_models,omitempty"`
	Records          *int64 `json:"records,omitempty"`
}

type projectApp struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
	Active   bool   `json:"active"`
	Archived bool   `json:"archived"`
}

type projectData struct {
	Project          string          `json:"project"`
	Today            string          `json:"today"`
	Timezone         string          `json:"timezone"`
	Modules          []projectModule `json:"modules"`
	RawRetentionDays int             `json:"raw_retention_days,omitempty"`
	RawEventsSince   string          `json:"raw_events_since,omitempty"`
	FirstEventDay    string          `json:"first_event_day,omitempty"`
	LastEventDay     string          `json:"last_event_day,omitempty"`
	Counts           projectCounts   `json:"counts"`
	Apps             []projectApp    `json:"apps"`
	AppsTotal        int             `json:"apps_total,omitempty"`
	Notes            []string        `json:"notes,omitempty"`
}

// maxProjectApps bounds the apps read; an installation has a handful.
const maxProjectApps = 200

func runProject(ctx context.Context, env Env, input json.RawMessage) (*Result, error) {
	var in struct{}
	if err := Decode(input, &in); err != nil {
		return nil, err
	}
	ctx, cancel := WithTimeout(ctx)
	defer cancel()
	sc := env.Scope
	db := env.Data
	enabled := func(key string) bool { return env.Enabled == nil || env.Enabled(key) }

	name := ""
	if env.Project != nil {
		name = env.Project.Name
	}
	today := env.Now.UTC().Truncate(24 * time.Hour)
	out := projectData{
		Project:  name,
		Today:    today.Format(DayLayout),
		Timezone: "UTC",
		Apps:     []projectApp{},
	}
	for _, m := range projectModules {
		out.Modules = append(out.Modules, projectModule{Key: m.Key, Name: m.Name, Enabled: enabled(m.Key)})
	}
	if env.RetentionDays > 0 {
		out.RawRetentionDays = env.RetentionDays
		out.RawEventsSince = today.AddDate(0, 0, -(env.RetentionDays - 1)).Format(DayLayout)
	}

	count := func(col string, filter bson.M, what string) *int64 {
		n, err := db.C(col).CountDocuments(ctx, sc.Filter(filter),
			options.Count().SetMaxTime(QueryTimeout))
		if err != nil {
			out.Notes = append(out.Notes, "the "+what+" count could not be read in time")
			return nil
		}
		return &n
	}
	if enabled("events") {
		out.Counts.RegisteredEvents = count(store.ColEvents, bson.M{}, "event")
		out.Counts.HiddenEvents = count(store.ColEvents, bson.M{"hidden": true}, "hidden event")
		first, last, err := eventDaySpan(ctx, db, sc)
		if err != nil {
			return nil, projectDBError(err)
		}
		out.FirstEventDay, out.LastEventDay = first, last
		if first == "" {
			out.Notes = append(out.Notes, "no event has been counted yet")
		}
	}
	if enabled("users") {
		out.Counts.Users = count(store.ColUsers, bson.M{"deleting": bson.M{"$ne": true}}, "user")
	}
	if enabled("entities") {
		out.Counts.DataModels = count(store.ColModels, bson.M{}, "data model")
		out.Counts.Records = count(store.ColEntities, bson.M{}, "record")
	}

	// The API key is never selected: the projection names every field read.
	cur, err := db.C(store.ColApps).Find(ctx, sc.Filter(bson.M{}),
		options.Find().
			SetProjection(bson.M{"name": 1, "platform": 1, "active": 1, "archived_at": 1}).
			SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}).
			SetLimit(maxProjectApps).
			SetMaxTime(QueryTimeout))
	if err != nil {
		return nil, projectDBError(err)
	}
	var apps []struct {
		Name       string     `bson:"name"`
		Platform   string     `bson:"platform"`
		Active     bool       `bson:"active"`
		ArchivedAt *time.Time `bson:"archived_at"`
	}
	if err := cur.All(ctx, &apps); err != nil {
		return nil, projectDBError(err)
	}
	for i, a := range apps {
		if i == MaxRows {
			out.AppsTotal = len(apps)
			break
		}
		out.Apps = append(out.Apps, projectApp{
			Name: a.Name, Platform: a.Platform,
			Active: a.Active && a.ArchivedAt == nil, Archived: a.ArchivedAt != nil,
		})
	}
	if len(apps) == 0 {
		out.Notes = append(out.Notes, "no app exists yet, so nothing can be sent")
	}
	return &Result{Data: out}, nil
}

// eventDaySpan returns the first and last day any event was counted in
// the project's permanent daily totals, "" when none was.
func eventDaySpan(ctx context.Context, db *store.ProjectData, sc store.Scope) (string, string, error) {
	day := func(dir int) (string, error) {
		var row struct {
			Day string `bson:"day"`
		}
		err := db.C(store.ColAggDaily).FindOne(ctx, sc.Filter(bson.M{}),
			options.FindOne().
				SetSort(bson.D{{Key: "day", Value: dir}}).
				SetProjection(bson.M{"day": 1}).
				SetMaxTime(QueryTimeout)).Decode(&row)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return "", nil
		}
		return row.Day, err
	}
	first, err := day(1)
	if err != nil || first == "" {
		return "", "", err
	}
	last, err := day(-1)
	return first, last, err
}

func projectDBError(err error) error {
	if mongo.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the database did not answer within %d seconds; try again", int(QueryTimeout.Seconds()))
	}
	return fmt.Errorf("database error: %v", err)
}
