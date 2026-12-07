package events

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// detectWindow is how recent a version's first event must be for it to
// count as a release: replayed or late history never drafts one.
const detectWindow = 14 * 24 * time.Hour

// noteVersion records the first sighting of an app version and, when it is
// a release — a version newer than every version the app was seen with
// before — drafts a timeline entry ("Acme iOS 2.3.0 first seen") for a
// member to say what changed. The first version an app is ever seen with
// drafts nothing: that is the app arriving, not a release, and it keeps an
// upgrade from flooding the timeline with every version already in use.
//
// Each (project, app, version) is upserted once per process; the entry's
// id is derived from the app and version, so two items racing on a new
// version draft one entry.
func (h *hooks) noteVersion(ctx context.Context, ec *module.EventContext) error {
	v, appId := ec.Item.AppVersion, ec.Item.AppId
	if v == "" || appId == "" {
		return nil
	}
	key := ec.Scope.ProjectId + "|" + appId + "|" + v
	if _, seen := h.versions.Load(key); seen {
		return nil
	}
	d := h.s.Data(ec.Scope)
	res, err := d.C(store.ColAppVersions).UpdateOne(ctx,
		bson.M{"_id": ec.Scope.Id(appId + "|" + v)},
		bson.M{
			"$setOnInsert": bson.M{"app_id": appId, "version": v},
			"$min":         bson.M{"first_seen": ec.Timestamp},
		}, options.Update().SetUpsert(true))
	if err != nil {
		return err
	}
	if res.UpsertedCount == 0 {
		h.versions.Store(key, true)
		return nil
	}
	if time.Since(ec.Timestamp) > detectWindow {
		h.versions.Store(key, true)
		return nil
	}
	cur, err := d.C(store.ColAppVersions).Find(ctx, bson.M{"app_id": appId, "version": bson.M{"$ne": v}},
		options.Find().SetProjection(bson.M{"version": 1}).SetLimit(500))
	if err != nil {
		return err
	}
	var others []models.AppVersion
	if err := cur.All(ctx, &others); err != nil {
		return err
	}
	if !isRelease(v, others) {
		h.versions.Store(key, true)
		return nil
	}
	// A release the team already put on the timeline (a deploy script, a
	// GitHub release, typed by hand) needs no draft.
	described, err := d.C(store.ColTimeline).CountDocuments(ctx, bson.M{
		"app_version": v,
		"status":      bson.M{"$in": bson.A{models.EntryConfirmed, models.EntryProposed}},
		"$or":         bson.A{bson.M{"apps": appId}, bson.M{"apps": bson.M{"$exists": false}}, bson.M{"apps": bson.M{"$size": 0}}},
	})
	if err != nil {
		return err
	}
	if described > 0 {
		h.versions.Store(key, true)
		return nil
	}
	var app models.App
	_ = d.C(store.ColApps).FindOne(ctx, bson.M{"_id": appId}).Decode(&app)
	name := app.Name
	if name == "" {
		name = "An app"
	}
	now := time.Now().UTC()
	_, err = d.C(store.ColTimeline).UpdateOne(ctx,
		bson.M{"_id": ec.Scope.Id("detected|" + appId + "|" + v)},
		bson.M{"$setOnInsert": bson.M{
			"kind": models.TimelineRelease, "title": name + " " + v + " first seen",
			"at": ec.Timestamp, "apps": bson.A{appId}, "app_version": v,
			"source": models.SourceDetected, "status": models.EntryNeedsDescription,
			"author_name": "Mixdive", "created_at": now, "updated_at": now,
		}}, options.Update().SetUpsert(true))
	if err != nil {
		return err
	}
	h.versions.Store(key, true)
	return nil
}

// isRelease reports whether v is a new release given the app's other
// versions: there must be some, and v must be newer than each of them that
// reads as dotted numbers. A version string that does not read as numbers
// ("2024.11-beta", a build hash) counts when nothing readable is newer.
func isRelease(v string, others []models.AppVersion) bool {
	if len(others) == 0 {
		return false
	}
	for _, o := range others {
		if models.ValidVersion(v) && models.ValidVersion(o.Version) && models.CompareVersions(v, o.Version) <= 0 {
			return false
		}
	}
	return true
}
