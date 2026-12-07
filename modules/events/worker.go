// Worker-side event accounting. Registration and property collection run
// before the occurrence guard — idempotent upserts a replayed occurrence
// must still refresh; the daily and per-version buckets run behind it,
// exactly once per acknowledged occurrence.
package events

import (
	"context"
	"strings"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// maxPropertyKeyLen caps a collected property key — the item-id cap
// (docs/ingest-api.md).
const maxPropertyKeyLen = 128

// eventPreGuard auto-registers the event on first receipt and
// maintains last-seen + platforms-seen on every occurrence — replays
// included, which is why this runs before the guard. first_seen is $min,
// not $setOnInsert: seeded built-in events (login, sign_up) exist before
// their first occurrence, and $setOnInsert would leave theirs zero forever
// ($min also applies on insert, as for user profiles).
func (h *hooks) eventPreGuard(ctx context.Context, ec *module.EventContext) (module.EventStamp, error) {
	_, err := h.s.Data(ec.Scope).C(store.ColEvents).UpdateByID(ctx, ec.Scope.Id(ec.EventKey), bson.M{
		"$setOnInsert": ec.Scope.Stamp(bson.M{
			"key": ec.EventKey, "display_name": ec.EventKey, "hidden": false,
		}),
		"$set":      bson.M{"last_seen": ec.Timestamp},
		"$min":      bson.M{"first_seen": ec.Timestamp},
		"$addToSet": bson.M{"platforms": string(ec.Item.Platform)},
	}, options.Update().SetUpsert(true))
	if err != nil {
		return module.EventStamp{}, err
	}
	// Collect the property keys this occurrence carried, before the dedup
	// guard: registration is an idempotent upsert, and a replayed
	// occurrence must not un-collect anything.
	return module.EventStamp{}, h.registerProperties(ctx, ec)
}

// eventPostGuard moves the daily bucket per event per app (time series and
// breakdowns) and the per-version bucket. The count measure multiplies the
// counter, sum and duration accumulate beside it —
// measure fields are written only when carried, so buckets of measure-less
// events carry no sum or duration field.
func (h *hooks) eventPostGuard(ctx context.Context, ec *module.EventContext, _ module.EventStamp) error {
	day := ec.Timestamp.UTC().Format("2006-01-02")
	dailyInc := bson.M{"count": ec.Count}
	if ec.Sum != 0 {
		dailyInc["sum"] = ec.Sum
	}
	if ec.Duration > 0 {
		dailyInc["duration"] = ec.Duration
	}
	_, err := h.s.Data(ec.Scope).C(store.ColAggDaily).UpdateOne(ctx,
		bson.M{"_id": ec.Scope.Id(ec.EventKey + "|" + day + "|" + ec.Item.AppId)},
		bson.M{
			"$setOnInsert": ec.Scope.Stamp(bson.M{"event_key": ec.EventKey, "day": day, "app_id": ec.Item.AppId, "platform": ec.Item.Platform}),
			"$inc":         dailyInc,
		}, options.Update().SetUpsert(true))
	if err != nil {
		return err
	}
	// Daily bucket per event per client app version — only when the
	// ingest request said which version it was.
	if ec.Item.AppVersion != "" {
		_, err = h.s.Data(ec.Scope).C(store.ColAggVersion).UpdateOne(ctx,
			bson.M{"_id": ec.Scope.Id(models.AggVersionId(ec.EventKey, day, ec.Item.AppVersion))},
			bson.M{
				"$setOnInsert": ec.Scope.Stamp(bson.M{"event_key": ec.EventKey, "day": day, "version": ec.Item.AppVersion}),
				"$inc":         bson.M{"count": ec.Count},
			}, options.Update().SetUpsert(true))
		if err != nil {
			return err
		}
		// A version seen for the first time may be a release the
		// timeline should show.
		return h.noteVersion(ctx, ec)
	}
	return err
}

// registerProperties auto-registers the property keys an occurrence
// carried — the key-level twin of event auto-registration. Only names
// are collected; values stay schemaless. Keys containing '.' or '$' are
// skipped: a Mongo field path cannot address them, so no breakdown could
// ever read them back.
func (h *hooks) registerProperties(ctx context.Context, ec *module.EventContext) error {
	ops := make([]mongo.WriteModel, 0, len(ec.Properties))
	for k := range ec.Properties {
		if k == "" || len(k) > maxPropertyKeyLen || strings.ContainsAny(k, ".$") {
			continue
		}
		ops = append(ops, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": ec.Scope.Id(PropertyId(PropertyKindEvent, ec.EventKey, k))}).
			SetUpdate(bson.M{
				"$setOnInsert": ec.Scope.Stamp(bson.M{
					"kind": PropertyKindEvent, "scope_key": ec.EventKey, "key": k,
					"report": false, "first_seen": ec.Timestamp,
				}),
				"$max": bson.M{"last_seen": ec.Timestamp},
			}).SetUpsert(true))
	}
	if len(ops) == 0 {
		return nil
	}
	_, err := h.s.Data(ec.Scope).C(store.ColProperties).BulkWrite(ctx, ops, options.BulkWrite().SetOrdered(false))
	return err
}
