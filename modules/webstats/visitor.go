// Visitor accounting: devices, sessions, the
// daily visitor counters and the per-dimension session buckets. Every write
// here runs BEHIND the occurrence guard (EventPostGuard), and every
// increment additionally hangs off a set-only upsert's UpsertedCount — a
// redelivered item cannot re-enter, and a second occurrence for the same
// device/day/session cannot double-bump, because the marker or document it
// would create already exists. The crash window between guard and counters
// is the TODO at the worker's occurrence guard.
package webstats

import (
	"context"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// maxSessionDuration caps the session_end beacon's duration property:
// two full days, past which the value is telemetry noise, not a session.
const maxSessionDuration = 172800

// applyVisitor moves the visitor-side accounting for one occurrence whose
// item carried a device id. ec.UserId is the occurrence's main actor (""
// when anonymous); ec.Timestamp is the occurrence timestamp.
func (h *hooks) applyVisitor(ctx context.Context, ec *module.EventContext, vc visitorCtx) error {
	item, ts, sc := ec.Item, ec.Timestamp, ec.Scope
	day := ts.UTC().Format("2006-01-02")

	// Device document: identity half — seen bounds, platforms, and
	// first-touch acquisition, which only ever lands on insert.
	devUpdate := bson.M{
		"$min":      bson.M{"first_seen": ts},
		"$max":      bson.M{"last_seen": ts},
		"$addToSet": bson.M{"platforms": string(item.Platform)},
	}
	// The project always lands on insert, even when no first-touch value
	// did, so a device document can never exist unscoped.
	devUpdate["$setOnInsert"] = sc.Stamp(nonEmpty(bson.M{
		"referrer_domain": vc.referrerDomain,
		"utm_source":      vc.utmSource,
		"utm_medium":      vc.utmMedium,
		"utm_campaign":    vc.utmCampaign,
	}))
	devRes, err := h.s.Data(ec.Scope).C(store.ColDevices).UpdateByID(ctx,
		sc.Id(vc.deviceId), devUpdate, options.Update().SetUpsert(true))
	if err != nil {
		return err
	}

	// Device-day marker: pure $setOnInsert — the exactly-once signal
	// "this device was first seen today".
	markRes, err := h.s.Data(ec.Scope).C(store.ColAggDeviceDays).UpdateOne(ctx,
		bson.M{"_id": sc.Id(AggDeviceDayId(vc.deviceId, day))},
		bson.M{"$setOnInsert": sc.Stamp(bson.M{"device_id": vc.deviceId, "day": day})},
		options.Update().SetUpsert(true))
	if err != nil {
		return err
	}
	if markRes.UpsertedCount == 1 {
		// New device? The doc insert is the fast signal, but identify
		// runs before the guard and may have created the doc already — the
		// markers are the authority: a device is new when today's marker is
		// its only one. Gated by the day marker's insert above, so the check runs once
		// per device per day and the count stays exactly-once.
		newDevice := devRes.UpsertedCount == 1
		if !newDevice {
			n, cErr := h.s.Data(ec.Scope).C(store.ColAggDeviceDays).CountDocuments(ctx,
				sc.Filter(bson.M{"device_id": vc.deviceId, "day": bson.M{"$ne": day}}),
				options.Count().SetLimit(1))
			if cErr != nil {
				return cErr
			}
			newDevice = n == 0
		}
		inc := bson.M{"visitors": int64(1)}
		if newDevice {
			inc["new_visitors"] = int64(1)
		}
		if err := h.bumpAggVisitors(ctx, sc, day, inc); err != nil {
			return err
		}
	}

	if vc.sessionId == "" {
		return nil
	}

	// Session document: dimensions land $setOnInsert — attribution
	// happens once, at creation — while activity bounds and counters move
	// on every occurrence of the session.
	sessId := sc.Id(VisitorSessionId(vc.deviceId, vc.sessionId))
	onInsert := sc.Stamp(bson.M{
		"device_id":  vc.deviceId,
		"session_id": vc.sessionId,
		"app_id":     item.AppId,
		"platform":   string(item.Platform),
		"day":        day,
	})
	if item.AppVersion != "" {
		onInsert["version"] = item.AppVersion
	}
	for k, v := range nonEmpty(bson.M{
		"os": vc.os, "os_version": vc.osVersion,
		"browser": vc.browser, "browser_version": vc.browserVersion,
		"device_type": vc.deviceType, "resolution": vc.resolution,
		"language": vc.language, "country": vc.country, "city": vc.city,
		"referrer_domain": vc.referrerDomain,
		"utm_source":      vc.utmSource,
		"utm_medium":      vc.utmMedium,
		"utm_campaign":    vc.utmCampaign,
	}) {
		onInsert[k] = v
	}
	if vc.density > 0 {
		onInsert["density"] = vc.density
	}
	sessUpdate := bson.M{
		"$setOnInsert": onInsert,
		"$min":         bson.M{"started": ts},
		"$max":         bson.M{"last_seen": ts},
	}
	// The count measure multiplies the session's counters too — one
	// occurrence folding 3 happenings is 3 events of its session.
	switch ec.EventKey {
	case models.BuiltinPageView:
		sessUpdate["$inc"] = bson.M{"views": ec.Count}
	case models.BuiltinSessionEnd:
		// the beacon is telemetry — it counts neither as view nor event
	default:
		sessUpdate["$inc"] = bson.M{"events": ec.Count}
	}
	if ec.UserId != "" {
		sessUpdate["$set"] = bson.M{"user_id": ec.UserId}
	}
	sessRes, err := h.s.Data(ec.Scope).C(store.ColVisitorSessions).UpdateOne(ctx,
		bson.M{"_id": sessId}, sessUpdate, options.Update().SetUpsert(true))
	if err != nil {
		return err
	}

	if sessRes.UpsertedCount == 1 {
		if err := h.bumpAggVisitors(ctx, sc, day, bson.M{"sessions": int64(1)}); err != nil {
			return err
		}
		if err := h.applyDims(ctx, sc, vc, day); err != nil {
			return err
		}
		// Latest technology on the device — refreshed once per new
		// session, alongside its session count.
		latest := nonEmpty(bson.M{
			"os": vc.os, "os_version": vc.osVersion,
			"browser": vc.browser, "browser_version": vc.browserVersion,
			"device_type": vc.deviceType, "resolution": vc.resolution,
			"language": vc.language, "country": vc.country, "city": vc.city,
		})
		if vc.density > 0 {
			latest["density"] = vc.density
		}
		devTech := bson.M{"$inc": bson.M{"sessions": int64(1)}}
		if len(latest) > 0 {
			devTech["$set"] = latest
		}
		if _, err := h.s.Data(ec.Scope).C(store.ColDevices).UpdateByID(ctx,
			sc.Id(vc.deviceId), devTech); err != nil {
			return err
		}
	}

	// The duration beacon: $max, so repeated or late beacons only
	// ever widen the stored duration.
	if ec.EventKey == models.BuiltinSessionEnd {
		if d, ok := durationSeconds(ec.Properties); ok {
			if _, err := h.s.Data(ec.Scope).C(store.ColVisitorSessions).UpdateByID(ctx,
				sessId, bson.M{"$max": bson.M{"duration_seconds": d}}); err != nil {
				return err
			}
		}
	}
	return nil
}

// bumpAggVisitors moves counters on the day's agg_visitors row.
func (h *hooks) bumpAggVisitors(ctx context.Context, sc store.Scope, day string, inc bson.M) error {
	_, err := h.s.Data(sc).C(store.ColAggVisitors).UpdateOne(ctx,
		bson.M{"_id": sc.Id(day)},
		bson.M{"$setOnInsert": sc.Stamp(bson.M{"day": day}), "$inc": inc},
		options.Update().SetUpsert(true))
	return err
}

// applyDims buckets one new session under every dimension it has a value
// for: one bulk of at most 13 upserts.
func (h *hooks) applyDims(ctx context.Context, sc store.Scope, vc visitorCtx, day string) error {
	values := []struct{ dim, value string }{
		{DimOs, vc.os},
		{DimOsVersion, vc.osVersion},
		{DimBrowser, vc.browser},
		{DimBrowserVersion, vc.browserVersion},
		{DimDeviceType, vc.deviceType},
		{DimResolution, vc.resolution},
		{DimLanguage, vc.language},
		{DimCountry, vc.country},
		{DimCity, vc.city},
		{DimReferrer, vc.referrerDomain},
		{DimUtmSource, vc.utmSource},
		{DimUtmMedium, vc.utmMedium},
		{DimUtmCampaign, vc.utmCampaign},
	}
	ops := make([]mongo.WriteModel, 0, len(values))
	for _, d := range values {
		if d.value == "" {
			continue
		}
		ops = append(ops, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": sc.Id(AggDimId(d.dim, d.value, day))}).
			SetUpdate(bson.M{
				"$setOnInsert": sc.Stamp(bson.M{"dim": d.dim, "value": d.value, "day": day}),
				"$inc":         bson.M{"sessions": int64(1)},
			}).SetUpsert(true))
	}
	if len(ops) == 0 {
		return nil
	}
	_, err := h.s.Data(sc).C(store.ColAggDims).BulkWrite(ctx, ops,
		options.BulkWrite().SetOrdered(false))
	return err
}

// durationSeconds reads the session_end beacon's duration property,
// clamped to sane bounds.
func durationSeconds(props map[string]any) (int64, bool) {
	v, ok := props["duration"]
	if !ok {
		return 0, false
	}
	var d float64
	switch n := v.(type) {
	case float64:
		d = n
	case int:
		d = float64(n)
	case int64:
		d = float64(n)
	default:
		return 0, false
	}
	if d < 0 || d > maxSessionDuration {
		return 0, false
	}
	return int64(d), true
}

// nonEmpty filters a bson.M down to its non-empty string values.
func nonEmpty(m bson.M) bson.M {
	out := bson.M{}
	for k, v := range m {
		if s, ok := v.(string); ok && s != "" {
			out[k] = s
		}
	}
	return out
}
