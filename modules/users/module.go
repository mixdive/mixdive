// Package users is the user-analytics feature module: user profiles, the
// users screens, per-user activity with roles and the deletion flow.
//
// With this module disabled, Mixdive tracks no individuals at all: the core
// skeleton stores no user relation on occurrences, no profile is written,
// and the user screens leave the console, for deployments that must not
// track individuals.
package users

import (
	"context"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// Mod returns the user-analytics module definition, its hooks bound to the
// store.
func Mod(s *store.Store) *module.Module {
	h := &hooks{s: s}
	return &module.Module{
		Key:         module.KeyUsers,
		Title:       "User analytics",
		Tagline:     "Know who does what — profiles, activity and clean deletion.",
		Description: "Attach your own user ids to events and Mixdive keeps a profile per user: their activity by event and role, the data you send about them, and a deletion flow that removes an individual on request.",
		Why:         "See your product through the people using it — which users are active, what each one does, and who your top users are — with user data that never leaves your server.",
		Routes: func(d module.RouteDeps) {
			d.Authed.GET("/users", d.Gate, UsersList(d.Store))
			d.Authed.GET("/users/:id", d.Gate, UserDetail(d.Store))
			d.Admin.DELETE("/users/:id", d.Gate, UserDelete(d.Store, d.Reg))
		},
		Hooks: &module.WorkerHooks{
			EventPostGuard:    h.eventPostGuard,
			ProcessUserItem:   h.processUserItem,
			ProcessUserRecord: h.processUserRecord,
			// The delete request only flags the profile; the minute tick
			// removes the data.
			Maintain: h.finishDeletions,
		},
		Indexes: ensureIndexes,
		Tools:   []tools.Tool{topUsersTool(), findUsersTool(), getUserTool(), activeUsersTool()},
	}
}

// hooks carries the module's worker-side integration.
type hooks struct{ s *store.Store }

// ensureIndexes creates the module's read indexes: the users list by
// recency, per-user counters by user, the per-user occurrence reads
// (detail activity, deletion, role relations), and the unfinished-deletion
// lookup every minute tick makes.
func ensureIndexes(ctx context.Context, db *mongo.Database) error {
	_, err := db.Collection(store.ColUsers).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "last_seen", Value: -1}},
	})
	if err != nil {
		return err
	}
	// Partial: only profiles being deleted are in it, so finishDeletions —
	// which runs on every minute tick — reads a handful of entries
	// instead of scanning every profile, and the index costs nothing on
	// the rest.
	_, err = db.Collection(store.ColUsers).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "deleting", Value: 1}},
		Options: options.Index().SetPartialFilterExpression(bson.M{"deleting": true}),
	})
	if err != nil {
		return err
	}
	_, err = db.Collection(store.ColAggUser).Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "user_id", Value: 1}},
	})
	if err != nil {
		return err
	}
	// User detail activity + per-user 30d counts and deletion; the
	// multikey counterpart covers every related user in any role. Only
	// one array field per compound index, which is satisfied here:
	// timestamp is scalar.
	_, err = db.Collection(store.ColOccurrences).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "user_id", Value: 1}, {Key: "timestamp", Value: -1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "users.id", Value: 1}, {Key: "timestamp", Value: -1}}},
	})
	return err
}
