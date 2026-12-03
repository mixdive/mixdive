// Worker-side entity accounting: record merges are idempotent by
// construction and carry no counters; only occurrences move counters,
// behind the core guard.
package entities

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// maxEntityUsers bounds the user list kept on an entity document. Model
// records name owners, not crowds — a client sending more is misusing the
// field, and event-borne relations are counted, not listed.
// TODO: the cap is per payload; the stored array can still grow across
// many records, and there is no cumulative cap yet.
const maxEntityUsers = 16

// maxEntityRefs bounds how many links one record payload adds to its
// entity. A record names what it belongs to — an account, a workspace, a
// handful of products — not a crowd; a crowd is a list of occurrences.
// TODO: like the owners list, the cap is per payload, not cumulative.
const maxEntityRefs = 32

// eventPostGuard moves the per-entity counters for every entity the
// occurrence relates to, materializing entities that have never been
// upserted and recording which app contributed. The count measure
// multiplies every counter here too.
func (h *hooks) eventPostGuard(ctx context.Context, ec *module.EventContext, _ module.EventStamp) error {
	refs := ec.Refs
	if len(refs) == 0 {
		return nil
	}
	modelOps := make([]mongo.WriteModel, 0, len(refs))
	entityOps := make([]mongo.WriteModel, 0, len(refs))
	aggOps := make([]mongo.WriteModel, 0, len(refs))
	seenModel := make(map[string]bool, len(refs))
	for _, r := range refs {
		if !seenModel[r.Model] {
			seenModel[r.Model] = true
			modelOps = append(modelOps, registerModelOp(ec.Scope, r.Model, ec.Timestamp))
		}
		entityOps = append(entityOps, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": ec.Scope.Id(models.EntityId(r.Model, r.Id))}).
			SetUpdate(bson.M{
				"$setOnInsert": ec.Scope.Stamp(bson.M{"model_key": r.Model, "entity_id": r.Id}),
				"$inc":         bson.M{"occurrences": ec.Count, "apps." + ec.Item.AppId: ec.Count},
				"$min":         bson.M{"first_seen": ec.Timestamp},
				"$max":         bson.M{"last_seen": ec.Timestamp},
			}).SetUpsert(true))
		aggOps = append(aggOps, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": ec.Scope.Id(models.AggEntityId(r.Model, r.Id, ec.EventKey))}).
			SetUpdate(bson.M{
				"$setOnInsert": ec.Scope.Stamp(bson.M{"model_key": r.Model, "entity_id": r.Id, "event_key": ec.EventKey}),
				"$inc":         bson.M{"count": ec.Count},
				"$max":         bson.M{"last_seen": ec.Timestamp},
			}).SetUpsert(true))
	}
	opts := options.BulkWrite().SetOrdered(false)
	if _, err := h.s.Data(ec.Scope).C(store.ColModels).BulkWrite(ctx, modelOps, opts); err != nil {
		return err
	}
	if _, err := h.s.Data(ec.Scope).C(store.ColEntities).BulkWrite(ctx, entityOps, opts); err != nil {
		return err
	}
	_, err := h.s.Data(ec.Scope).C(store.ColAggEntity).BulkWrite(ctx, aggOps, opts)
	return err
}

// processRecord merges one entity's data (module.WorkerHooks
// ProcessRecord). It never increments a counter — that is exactly what
// lets it stay idempotent under at-least-once redelivery without carrying
// an id.
func (h *hooks) processRecord(ctx context.Context, rc *module.RecordContext) error {
	if _, err := h.s.Data(rc.Scope).C(store.ColModels).BulkWrite(ctx,
		[]mongo.WriteModel{registerModelOp(rc.Scope, rc.ModelKey, rc.Timestamp)}); err != nil {
		return err
	}
	set := bson.M{}
	for k, v := range rc.Data {
		// TODO: enforce value types (string|number|bool|object,
		// max 2 levels) and data-field explosion caps.
		set["data."+k] = v
	}
	update := bson.M{
		"$setOnInsert": rc.Scope.Stamp(bson.M{"model_key": rc.ModelKey, "entity_id": rc.EntityId, "occurrences": int64(0)}),
		"$min":         bson.M{"first_seen": rc.Timestamp},
		"$max":         bson.M{"last_seen": rc.Timestamp},
	}
	if len(set) > 0 {
		update["$set"] = set
	}
	// Users named on a model record are its owners — the author of a post.
	// Crowd relations (who liked it) arrive on occurrences and are counted,
	// not listed here. Past the cap the list is truncated rather than
	// dropped: losing every owner because one payload was over-eager would
	// be the worse failure, and this list has no second home. The core
	// skeleton already emptied the list while user analytics is off.
	addToSet := bson.M{}
	if users := rc.Users; len(users) > 0 {
		if len(users) > maxEntityUsers {
			users = users[:maxEntityUsers]
		}
		addToSet["users"] = bson.M{"$each": users}
	}
	// The record's references are kept as its links — a card's
	// account stays reachable from both screens — besides materializing
	// what they point at below. A record pointing at itself links nothing.
	if links := recordLinks(rc); len(links) > 0 {
		addToSet["refs"] = bson.M{"$each": links}
	}
	if len(addToSet) > 0 {
		update["$addToSet"] = addToSet
	}
	if _, err := h.s.Data(rc.Scope).C(store.ColEntities).UpdateOne(ctx,
		bson.M{"_id": rc.Scope.Id(models.EntityId(rc.ModelKey, rc.EntityId))}, update,
		options.Update().SetUpsert(true)); err != nil {
		return err
	}
	// Client-requested additions to numeric data fields. Unlike the merge
	// above, an increment is not idempotent by construction, so it is
	// guarded by its inc_id marker (store.ApplyDataInc) — the record-side
	// twin of the occurrence guard, with the same crash window.
	if err := h.s.ApplyDataInc(ctx, rc.Scope, store.ColEntities,
		rc.Scope.Id(models.EntityId(rc.ModelKey, rc.EntityId)), "data.", rc.DataInc, rc.IncId); err != nil {
		return err
	}
	// References on a record materialize what they point at — the model
	// registers, the entity exists from now on — but move no counter: only
	// an occurrence counts, which is what keeps a record idempotent.
	return h.materializeRefs(ctx, rc.Scope, rc.Refs, rc.Timestamp)
}

// recordLinks returns the links a record adds to its entity: its references
// without itself, at most maxEntityRefs. resolveRefs already dropped
// duplicates and empty ids, and normalized them the way the stored ids are.
func recordLinks(rc *module.RecordContext) []models.ModelRef {
	out := make([]models.ModelRef, 0, len(rc.Refs))
	for _, r := range rc.Refs {
		if r.Model == rc.ModelKey && r.Id == rc.EntityId {
			continue
		}
		if len(out) == maxEntityRefs {
			break
		}
		out = append(out, r)
	}
	return out
}

// materializeRefs registers each referenced model and brings its entity into
// existence with no counter movement.
func (h *hooks) materializeRefs(ctx context.Context, sc store.Scope, refs []models.ModelRef, ts time.Time) error {
	if len(refs) == 0 {
		return nil
	}
	modelOps := make([]mongo.WriteModel, 0, len(refs))
	entityOps := make([]mongo.WriteModel, 0, len(refs))
	seenModel := make(map[string]bool, len(refs))
	for _, r := range refs {
		if !seenModel[r.Model] {
			seenModel[r.Model] = true
			modelOps = append(modelOps, registerModelOp(sc, r.Model, ts))
		}
		entityOps = append(entityOps, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": sc.Id(models.EntityId(r.Model, r.Id))}).
			SetUpdate(bson.M{
				"$setOnInsert": sc.Stamp(bson.M{"model_key": r.Model, "entity_id": r.Id, "occurrences": int64(0)}),
				"$min":         bson.M{"first_seen": ts},
				"$max":         bson.M{"last_seen": ts},
			}).SetUpsert(true))
	}
	opts := options.BulkWrite().SetOrdered(false)
	if _, err := h.s.Data(sc).C(store.ColModels).BulkWrite(ctx, modelOps, opts); err != nil {
		return err
	}
	_, err := h.s.Data(sc).C(store.ColEntities).BulkWrite(ctx, entityOps, opts)
	return err
}

// registerModelOp auto-registers a model on first mention: display name
// defaults to the key, everything else is editable in Settings → Data models.
func registerModelOp(sc store.Scope, modelKey string, ts time.Time) mongo.WriteModel {
	return mongo.NewUpdateOneModel().
		SetFilter(bson.M{"_id": sc.Id(modelKey)}).
		SetUpdate(bson.M{
			"$setOnInsert": sc.Stamp(bson.M{"key": modelKey, "display_name": modelKey, "first_seen": ts}),
			"$max":         bson.M{"last_seen": ts},
		}).SetUpsert(true)
}
