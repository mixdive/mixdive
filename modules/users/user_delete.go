package users

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

type userDeleteRequest struct {
	Confirm string `json:"confirm" binding:"required"`
}

// UserDelete permanently removes a user: profile, raw occurrences, and
// per-user aggregates in every role. Global aggregates are NOT decremented
// — totals remain, no longer linked to any identity (documented behavior).
// The request must repeat the user_id to confirm.
//
// Since an occurrence may relate to several users, one that another
// user still relates to is not deleted: this user's relation is pulled and
// the occurrence survives for the others. An occurrence left with no
// relation at all is deleted.
//
// Deletion is asynchronous: the request flags the profile `deleting`
// (excluded from lists immediately) and answers; the next minute tick
// removes the data (finishDeletions), and the profile document goes last —
// a 404 on the detail endpoint is the verifiable completion signal.
func UserDelete(s *store.Store, reg *module.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		sc := handlers.ProjectScope(c)
		id := c.Param("id")
		var req userDeleteRequest
		if err := c.ShouldBindJSON(&req); err != nil || req.Confirm != id {
			c.JSON(http.StatusBadRequest, gin.H{"error": "type the exact user ID to confirm deletion"})
			return
		}
		res, err := handlers.Data(c, s).C(store.ColUsers).UpdateByID(ctx, sc.Id(id),
			bson.M{"$set": bson.M{"deleting": true, "deleting_at": time.Now().UTC()}})
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if res.MatchedCount == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"deleting": true})
	}
}

// deleteUser removes one user's data in the given project and then the
// profile itself — the body of a deletion run. Every step is idempotent, so
// a run that stops halfway is finished by running it again.
func deleteUser(ctx context.Context, s *store.Store, reg *module.Registry, sc store.Scope, id string) error {
	// Detach first, delete second: pulling the relation from shared
	// occurrences leaves them owned only by other users, and the delete
	// below then removes exactly the ones nobody is left related to.
	if _, err := s.Data(sc).C(store.ColOccurrences).UpdateMany(ctx,
		sc.Filter(bson.M{"users.id": id}),
		bson.M{"$pull": bson.M{"users": bson.M{"id": id}}}); err != nil {
		return fmt.Errorf("detach occurrences: %w", err)
	}
	// The scalar user_id mirrors the main actor, so it must follow the
	// relation it mirrored — and by the worker's own rule
	// (worker.processEvent): first actor, else first user. Picking the first
	// surviving entry positionally would hand an owner or bystander the
	// deleted user's attribution in every report that groups by user_id.
	if _, err := s.Data(sc).C(store.ColOccurrences).UpdateMany(ctx,
		sc.Filter(bson.M{"user_id": id, "users.0": bson.M{"$exists": true}}),
		[]bson.M{{"$set": bson.M{"user_id": bson.M{"$ifNull": bson.A{
			bson.M{"$first": bson.M{"$map": bson.M{
				"input": bson.M{"$filter": bson.M{
					"input": "$users",
					"as":    "u",
					"cond": bson.M{"$in": bson.A{
						bson.M{"$ifNull": bson.A{"$$u.role", models.RoleActor}},
						bson.A{models.RoleActor, ""},
					}},
				}},
				"as": "a", "in": "$$a.id",
			}}},
			bson.M{"$first": "$users.id"},
		}}}}}); err != nil {
		return fmt.Errorf("remirror user_id: %w", err)
	}
	if _, err := s.Data(sc).C(store.ColOccurrences).DeleteMany(ctx, sc.Filter(bson.M{
		"user_id": id,
		"users":   bson.M{"$not": bson.M{"$elemMatch": bson.M{"id": bson.M{"$ne": id}}}},
	})); err != nil {
		return fmt.Errorf("occurrences: %w", err)
	}
	if _, err := s.Data(sc).C(store.ColAggUser).DeleteMany(ctx, sc.Filter(bson.M{"user_id": id})); err != nil {
		return fmt.Errorf("agg_user: %w", err)
	}
	// Module deletion hooks — e.g. the web-analytics
	// module unlinking devices and un-stamping sessions. They run for
	// every registered module, enabled or not: a deletion request reaches
	// leftover data too.
	for _, m := range reg.All() {
		if m.OnUserDelete == nil {
			continue
		}
		if err := m.OnUserDelete(ctx, s, sc, id); err != nil {
			return fmt.Errorf("module %s: %w", m.Key, err)
		}
	}
	if _, err := s.Data(sc).C(store.ColUsers).DeleteOne(ctx, bson.M{"_id": sc.Id(id)}); err != nil {
		return fmt.Errorf("profile: %w", err)
	}
	log.Printf("user delete %s: completed", id)
	return nil
}

// finishDeletions runs every user deletion that has been asked for: each
// profile flagged `deleting`, across every project, deleted in the project
// it belongs to — the module's Maintain hook, called by every minute tick
// within its budget. Every step of deleteUser is idempotent, so a run the
// budget cuts short is finished by a later tick, and only one tick runs at
// a time, so two runs of one deletion never overlap.
func (h *hooks) finishDeletions(ctx context.Context, reg *module.Registry) {
	s := h.s
	// Across every project: a deletion runs wherever it was asked for,
	// and then inside its own project's scope.
	cur, err := s.AllProjects(store.ColUsers).Find(ctx, bson.M{"deleting": true},
		options.Find().SetProjection(bson.M{"user_id": 1, store.ProjectField: 1}))
	if err != nil {
		log.Printf("user delete: find pending deletions: %v", err)
		return
	}
	var pending []models.User
	if err := cur.All(ctx, &pending); err != nil {
		log.Printf("user delete: find pending deletions: %v", err)
		return
	}
	for _, u := range pending {
		if ctx.Err() != nil {
			return
		}
		if err := deleteUser(ctx, s, reg, store.Scope{ProjectId: u.ProjectId}, u.UserId); err != nil {
			log.Printf("user delete %s: %v", u.UserId, err)
		}
	}
}
