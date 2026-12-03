// Identity merge — the one sanctioned exception to "accumulate, never
// correlate" (each item merges or counts on its own), designed to its
// idempotency standard: any item resolving both a device and a main-actor
// user links the device to that user (latest wins), and a new link sweeps
// the device's stored anonymous occurrences into the user's history. The
// per-occurrence conditional claim IS the exactly-once marker — no marker
// collection.
//
// This module also writes into collections it does not own
// (occurrences, agg_user, users): identity resolution is device-keyed, so
// it lives here, but what it repairs is user analytics. It only ever runs
// while both this module and user analytics are enabled — an occurrence
// processed with user analytics off is anonymous by construction, so there
// is never a main actor to link.
//
// identify runs BEFORE the occurrence guard, deliberately: a redelivered
// queue item re-enters here and resumes a crashed sweep,
// instead of being swallowed by the guard's early return.
package webstats

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// identify links a device to a user and runs the retroactive merge.
// The sweep runs on EVERY identify, not only on link changes: it is one
// indexed find that usually matches nothing, and always-sweeping is what
// claims post-logout anonymous browsing at the next login — and what makes
// a crashed sweep resume on the device's next identified item with no
// bookkeeping flag at all.
func (h *hooks) identify(ctx context.Context, sc store.Scope, deviceId, userId string, ts time.Time) error {
	_, err := h.s.Data(sc).C(store.ColDevices).UpdateByID(ctx, sc.Id(deviceId),
		bson.M{
			"$setOnInsert": sc.Stamp(bson.M{}),
			"$set":         bson.M{"user_id": userId, "linked_at": time.Now().UTC()},
			"$min":         bson.M{"first_seen": ts},
			"$max":         bson.M{"last_seen": ts},
		}, options.Update().SetUpsert(true))
	if err != nil {
		return err
	}
	return h.mergeSweep(ctx, sc, deviceId, userId)
}

// mergeSweep attributes the device's stored anonymous occurrences to the
// user. The conditional claim — set user_id only where it is absent —
// makes each occurrence's move exactly-once under at-least-once redelivery:
// ModifiedCount==0 means an earlier delivery already claimed it, and a
// device re-linking to a second user can never touch the first user's
// claimed history. Only occurrences still inside the retention window
// exist to be claimed; that bound is documented behavior.
func (h *hooks) mergeSweep(ctx context.Context, sc store.Scope, deviceId, userId string) error {
	// session_end beacons are telemetry, not user activity: they carry
	// no user when they arrive and must not gain one here — a merged user's
	// Event usage should never list them.
	cur, err := h.s.Data(sc).C(store.ColOccurrences).Find(ctx,
		sc.Filter(bson.M{
			"device_id": deviceId,
			"user_id":   bson.M{"$exists": false},
			"event_key": bson.M{"$ne": models.BuiltinSessionEnd},
		}),
		options.Find().SetProjection(bson.M{"event_key": 1, "timestamp": 1, "count": 1}))
	if err != nil {
		return err
	}
	defer cur.Close(ctx)

	type claimAgg struct {
		count    int64
		lastUsed time.Time
	}
	claimed := make(map[string]*claimAgg)
	var first, last time.Time
	for cur.Next(ctx) {
		var occ struct {
			Id        string    `bson:"_id"`
			EventKey  string    `bson:"event_key"`
			Timestamp time.Time `bson:"timestamp"`
			Count     int64     `bson:"count"`
		}
		if err := cur.Decode(&occ); err != nil {
			return err
		}
		res, err := h.s.Data(sc).C(store.ColOccurrences).UpdateOne(ctx,
			bson.M{"_id": occ.Id, "user_id": bson.M{"$exists": false}},
			bson.M{"$set": bson.M{
				"user_id": userId,
				"users":   []models.OccurrenceUser{{Id: userId}},
			}})
		if err != nil {
			return err
		}
		if res.ModifiedCount == 0 {
			continue // claimed by an earlier delivery of this sweep
		}
		a := claimed[occ.EventKey]
		if a == nil {
			a = &claimAgg{}
			claimed[occ.EventKey] = a
		}
		// An occurrence's count multiplies every counter it moves, here as
		// on arrival (absent means 1).
		if occ.Count > 1 {
			a.count += occ.Count
		} else {
			a.count++
		}
		if occ.Timestamp.After(a.lastUsed) {
			a.lastUsed = occ.Timestamp
		}
		if first.IsZero() || occ.Timestamp.Before(first) {
			first = occ.Timestamp
		}
		if occ.Timestamp.After(last) {
			last = occ.Timestamp
		}
	}
	if err := cur.Err(); err != nil {
		return err
	}

	if len(claimed) > 0 {
		// The claimed occurrences move the user's counters exactly as the
		// users module would have, had they arrived identified.
		aggOps := make([]mongo.WriteModel, 0, len(claimed))
		for eventKey, a := range claimed {
			aggOps = append(aggOps, mongo.NewUpdateOneModel().
				SetFilter(bson.M{"_id": sc.Id(models.AggUserId(userId, eventKey, models.RoleActor))}).
				SetUpdate(bson.M{
					"$setOnInsert": sc.Stamp(bson.M{"user_id": userId, "event_key": eventKey, "role": models.RoleActor}),
					"$inc":         bson.M{"count": a.count},
					"$max":         bson.M{"last_used": a.lastUsed},
				}).SetUpsert(true))
		}
		if _, err := h.s.Data(sc).C(store.ColAggUser).BulkWrite(ctx, aggOps,
			options.BulkWrite().SetOrdered(false)); err != nil {
			return err
		}
		// A merged history pulls the profile's first_seen back into the
		// anonymous era — $min/$max, as for every profile write.
		if _, err := h.s.Data(sc).C(store.ColUsers).UpdateByID(ctx, sc.Id(userId), bson.M{
			"$setOnInsert": sc.Stamp(bson.M{"user_id": userId}),
			"$min":         bson.M{"first_seen": first},
			"$max":         bson.M{"last_seen": last},
		}, options.Update().SetUpsert(true)); err != nil {
			return err
		}
	}

	// Anonymous session documents gain the user — idempotent, no counters.
	_, err = h.s.Data(sc).C(store.ColVisitorSessions).UpdateMany(ctx,
		sc.Filter(bson.M{"device_id": deviceId, "user_id": bson.M{"$exists": false}}),
		bson.M{"$set": bson.M{"user_id": userId}})
	return err
}
