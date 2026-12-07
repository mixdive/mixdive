// Package entities is the data-models feature module: models and
// entities, data merging with server-side increments, the per-model and
// per-entity screens and Settings → Data models. The built-in user model
// is deliberately not here: a user record routes to the user-analytics
// module's profile path.
package entities

import (
	"context"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// Mod returns the data-models module definition, its hooks bound to the
// store.
func Mod(s *store.Store) *module.Module {
	h := &hooks{s: s}
	return &module.Module{
		Key:         module.KeyEntities,
		Title:       "Data models",
		Tagline:     "Track your things, not just your events.",
		Description: "Posts, orders, projects, devices — declare nothing, send a record or relate an event to one, and every kind of thing gets a screen with live counters and its merged data per instance.",
		Why:         "Events tell you what happened; data models tell you what it happened to. One call can move an entity's counters and update its data at the same time.",
		Routes: func(d module.RouteDeps) {
			d.Authed.GET("/models", d.Gate, ModelsList(d.Store))
			d.Authed.GET("/models/:key/report", d.Gate, ModelReport(d.Store))
			d.Authed.GET("/models/:key/entities/:id", d.Gate, EntityDetail(d.Store))
			d.Admin.PATCH("/models/:key", d.Gate, ModelsUpdate(d.Store))
		},
		Hooks: &module.WorkerHooks{
			EventPostGuard: h.eventPostGuard,
			ProcessRecord:  h.processRecord,
		},
		Indexes:      ensureIndexes,
		OnUserDelete: onUserDelete,
		Tools:        []tools.Tool{listModelsTool(), findRecordsTool(), getRecordTool()},
	}
}

// hooks carries the module's worker-side integration.
type hooks struct{ s *store.Store }

// ensureIndexes creates the module's read indexes.
func ensureIndexes(ctx context.Context, db *mongo.Database) error {
	// Entity lists are read per model, ordered by recency, and searched by
	// entity id; users.id serves the user detail's related records;
	// refs serves a record screen's "linked from" side — the records
	// whose links name it, newest first.
	_, err := db.Collection(store.ColEntities).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "model_key", Value: 1}, {Key: "last_seen", Value: -1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "model_key", Value: 1}, {Key: "entity_id", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "users.id", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "refs.model", Value: 1}, {Key: "refs.id", Value: 1}, {Key: "last_seen", Value: -1}}},
	})
	if err != nil {
		return err
	}
	// Per-entity counters are read for one entity's detail screen and
	// rolled up per model.
	_, err = db.Collection(store.ColAggEntity).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "model_key", Value: 1}, {Key: "entity_id", Value: 1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "model_key", Value: 1}, {Key: "event_key", Value: 1}}},
	})
	if err != nil {
		return err
	}
	// Entity detail "recent occurrences": occurrences referencing one
	// entity, newest first.
	_, err = db.Collection(store.ColOccurrences).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "models.model", Value: 1}, {Key: "models.id", Value: 1}, {Key: "timestamp", Value: -1}},
	})
	return err
}

// onUserDelete detaches the user from every entity that lists them as an
// owner — run for every registered module regardless of enablement,
// like all deletion hooks.
func onUserDelete(ctx context.Context, s *store.Store, sc store.Scope, userId string) error {
	_, err := s.Data(sc).C(store.ColEntities).UpdateMany(ctx,
		sc.Filter(bson.M{"users.id": userId}),
		bson.M{"$pull": bson.M{"users": bson.M{"id": userId}}})
	return err
}
