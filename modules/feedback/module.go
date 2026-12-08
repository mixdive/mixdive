// Package feedback is the feedback-analytics module: a portal where a
// company's own users post requests and vote on each other's, signed in
// through the company's app, and the console screens where the team reads
// them beside what Mixdive knows about each person and marks where each
// one stands.
//
// The whole module lives in this folder: its collections (registered with
// the store in init), its console API, the portal (Go templates, nothing
// to build), its demo sample and its Ask tool. The console's screens are
// in web/src/modules/feedback. Taking the module out of the product is
// deleting both folders and the lines that list it (main.go, the web
// module list, the test registries).
//
// The module is opt-in: a project starts with it switched off, and the
// portal stays closed until an admin gives it an address and connects the
// company's sign-in under Settings → Feedback portal. A portal may also
// answer on a domain of its own (domain.go), which the module claims on
// the server's host table.
package feedback

import (
	"context"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// Key is the module's stable identifier (stored in a project's
// disabled_modules list).
const Key = "feedback"

// The module's own project collections. They hold what people wrote and
// what the team decided, not collected data: "Delete all collected data"
// keeps them, deleting the project removes them, and retention never
// prunes them.
const (
	colSettings = "feedback_settings" // one per project: the portal (Settings)
	colEntries  = "feedback_entries"  // the requests (Entry)
	colVotes    = "feedback_votes"    // one per person and request (Vote)
	colPeople   = "feedback_people"   // everyone who signed in to the portal (Person)
	colSessions = "feedback_sessions" // portal sign-ins (Session)
)

func init() {
	store.RegisterKeptCollections(colSettings, colEntries, colVotes, colPeople, colSessions)
}

// Mod returns the feedback module definition.
func Mod(s *store.Store) *module.Module {
	names := newDomains(s)
	return &module.Module{
		Key:         Key,
		Title:       "Feedback analytics",
		Tagline:     "Hear what your users ask for, and know who is asking.",
		Description: "A feedback portal your users sign in to with their account in your app: they post requests and vote, and you see every request with its votes beside what Mixdive knows about each person — how active they are and when they were last seen.",
		Why:         "Requests ranked by votes tell you what people want; knowing which of your active users want it tells you what to build next.",
		OptIn:       true,
		Routes: func(d module.RouteDeps) {
			d.Authed.GET("/feedback", d.Gate, EntriesList(d.Store))
			d.Authed.GET("/feedback/:id", d.Gate, EntryGet(d.Store))
			d.Authed.PATCH("/feedback/:id", d.Gate, EntryUpdate(d.Store))
			d.Admin.DELETE("/feedback/:id", d.Gate, EntryDelete(d.Store))
			d.Admin.GET("/settings/feedback", d.Gate, SettingsGet(d.Store))
			d.Admin.PUT("/settings/feedback", d.Gate, SettingsSave(d.Store, names))
			portalRoutes(d.Public, d.Store)
			claimDomains(d.Hosts, d.Store, names)
		},
		Indexes:      ensureIndexes,
		OnUserDelete: onUserDelete,
		Tools:        []tools.Tool{listFeedbackTool()},
		Demo:         demoRoutes,
	}
}

// ensureIndexes creates the module's indexes.
func ensureIndexes(ctx context.Context, db *mongo.Database) error {
	// A portal address, and a portal domain, names one project on the
	// whole server.
	_, err := db.Collection(colSettings).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "slug", Value: 1}}, Options: options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.M{"slug": bson.M{"$type": "string"}})},
		{Keys: bson.D{{Key: "domain", Value: 1}}, Options: options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.M{"domain": bson.M{"$type": "string"}})},
	})
	if err != nil {
		return err
	}
	// The board and the console's list: by status, ranked by votes or
	// by age; a person's own requests.
	_, err = db.Collection(colEntries).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "status", Value: 1}, {Key: "votes", Value: -1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "author_id", Value: 1}}},
	})
	if err != nil {
		return err
	}
	_, err = db.Collection(colVotes).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "entry_id", Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "user_id", Value: 1}}},
	})
	if err != nil {
		return err
	}
	// Sign-ins expire server-side.
	_, err = db.Collection(colSessions).Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)},
		{Keys: bson.D{{Key: store.ProjectField, Value: 1}, {Key: "user_id", Value: 1}}},
	})
	return err
}

// onUserDelete removes what the module keeps about a person whose user id
// is deleted in the project: their sign-ins, their votes (and the counts
// they made) and their portal profile. Their requests stay on the board
// for everyone who voted for them, with no author.
func onUserDelete(ctx context.Context, s *store.Store, sc store.Scope, userId string) error {
	d := s.Data(sc)
	if _, err := d.C(colSessions).DeleteMany(ctx, bson.M{"user_id": userId}); err != nil {
		return err
	}
	cur, err := d.C(colVotes).Find(ctx, bson.M{"user_id": userId}, options.Find().SetProjection(bson.M{"entry_id": 1}))
	if err != nil {
		return err
	}
	var votes []Vote
	if err := cur.All(ctx, &votes); err != nil {
		return err
	}
	for _, v := range votes {
		res, err := d.C(colVotes).DeleteOne(ctx, bson.M{"_id": v.Id})
		if err != nil {
			return err
		}
		if res.DeletedCount == 1 {
			if _, err := d.C(colEntries).UpdateByID(ctx, v.EntryId, bson.M{"$inc": bson.M{"votes": -1}}); err != nil {
				return err
			}
		}
	}
	if _, err := d.C(colEntries).UpdateMany(ctx, bson.M{"author_id": userId}, bson.M{"$unset": bson.M{"author_id": ""}}); err != nil {
		return err
	}
	_, err = d.C(colPeople).DeleteOne(ctx, bson.M{"_id": sc.Id(userId)})
	return err
}
