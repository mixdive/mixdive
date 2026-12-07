package demo

import (
	"context"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"golang.org/x/crypto/bcrypt"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/events"
	"github.com/mixdive/mixdive/modules/webstats"
	"github.com/mixdive/mixdive/store"
)

// What a request cannot carry, written the way the setup form and the
// sample's admins would have written it. Every write is keyed by a fixed id
// and replaces or upserts, and the configuration goes in last: it is what
// makes the database a set-up installation, so a setup cut short leaves an
// empty-looking database that the next start sets up again from the top.

// setup writes the sample company into an empty database: the
// organization, its projects, the members, the apps, the events' and
// models' settings, the property flags and links for the traffic after
// from, the visitor devices older than that traffic, and finally the
// configuration with the demo marker, sent up to from.
func (d *Demo) setup(ctx context.Context, ds *Dataset, from, now time.Time) error {
	upsert := func(col string, id string, doc any) error {
		_, err := d.s.Platform(col).ReplaceOne(ctx, bson.M{"_id": id}, doc, options.Replace().SetUpsert(true))
		return err
	}
	if err := upsert(store.ColOrganizations, ds.Organization.Id, ds.Organization); err != nil {
		return err
	}
	for _, p := range ds.Projects {
		if err := upsert(store.ColProjects, p.Id, p); err != nil {
			return err
		}
		if err := d.s.SeedBuiltinEvents(ctx, store.Scope{ProjectId: p.Id}, d.reg.SeedEvents(p.DisabledModules)); err != nil {
			return err
		}
	}
	if err := d.writeMembers(ctx, ds); err != nil {
		return err
	}

	sc := store.Scope{ProjectId: storeProjectId}
	apps := d.s.Data(sc).C(store.ColApps)
	for _, a := range ds.Apps {
		if _, err := apps.ReplaceOne(ctx, bson.M{"_id": a.Id}, a, options.Replace().SetUpsert(true)); err != nil {
			return err
		}
	}
	if err := d.writeSettings(ctx, sc, ds); err != nil {
		return err
	}
	if err := d.writePropertyFlags(ctx, sc, ds, from, now); err != nil {
		return err
	}
	if err := d.writeOlderDevices(ctx, sc, ds, now); err != nil {
		return err
	}

	conf := models.Configuration{
		Id: models.ConfigurationId, Schema: models.PlatformSchema,
		ServerUrl: ds.ServerUrl, CreatedAt: ds.Organization.CreatedAt,
		Demo: &models.DemoState{SentUntil: from},
	}
	return upsert(store.ColConfig, conf.Id, conf)
}

// writeMembers writes the sample's members as the code states them, with
// their memberships, and clears their failed sign-ins. Start runs it on
// every start, not only on the first, so the account the sign-in form is
// filled in with always exists with the sample's password, also in a
// database loaded by an older build.
func (d *Demo) writeMembers(ctx context.Context, ds *Dataset) error {
	upsert := func(col string, id string, doc any) error {
		_, err := d.s.Platform(col).ReplaceOne(ctx, bson.M{"_id": id}, doc, options.Replace().SetUpsert(true))
		return err
	}
	// Every account signs in with the sample's public password, hashed as
	// Settings → Members hashes a first password.
	hash, err := bcrypt.GenerateFromPassword([]byte(Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	emails := make([]string, 0, len(ds.Accounts))
	for _, a := range ds.Accounts {
		acct := a.Account
		acct.PasswordHash = string(hash)
		if err := upsert(store.ColAccounts, acct.Id, acct); err != nil {
			return err
		}
		m := models.Membership{Id: acct.Id + "|" + ds.Organization.Id, AccountId: acct.Id, OrgId: ds.Organization.Id,
			Role: a.Role, CreatedAt: acct.CreatedAt}
		if err := upsert(store.ColMemberships, m.Id, m); err != nil {
			return err
		}
		emails = append(emails, acct.Email)
	}
	_, err = d.s.Platform(store.ColSignInFailures).DeleteMany(ctx, bson.M{"_id": bson.M{"$in": emails}})
	return err
}

// writeSettings registers the sample's events and models with the names,
// descriptions and flags its admins gave them. The worker names an event or
// model only when it first registers it, so the names stand through the
// traffic.
func (d *Demo) writeSettings(ctx context.Context, sc store.Scope, ds *Dataset) error {
	var ops []mongo.WriteModel
	for _, def := range ds.Events {
		id := sc.Id(def.Key)
		ops = append(ops,
			mongo.NewUpdateOneModel().SetFilter(bson.M{"_id": id}).SetUpdate(bson.M{
				"$setOnInsert": sc.Stamp(bson.M{"key": def.Key}),
				"$set": bson.M{
					"display_name": orDefault(def.DisplayName, def.Key), "description": def.Description,
					"hidden": def.Hidden, "favorite": def.Favorite,
				},
			}).SetUpsert(true))
	}
	if _, err := d.s.Data(sc).C(store.ColEvents).BulkWrite(ctx, ops, options.BulkWrite().SetOrdered(true)); err != nil {
		return err
	}
	ops = ops[:0]
	for _, m := range ds.Models {
		ops = append(ops,
			mongo.NewUpdateOneModel().SetFilter(bson.M{"_id": sc.Id(m.Key)}).SetUpdate(bson.M{
				"$setOnInsert": sc.Stamp(bson.M{"key": m.Key, "first_seen": m.FirstSeen, "last_seen": m.LastSeen}),
				"$set":         bson.M{"display_name": orDefault(m.DisplayName, m.Key), "description": m.Description},
			}).SetUpsert(true))
	}
	_, err := d.s.Data(sc).C(store.ColModels).BulkWrite(ctx, ops, options.BulkWrite().SetOrdered(true))
	return err
}

// writePropertyFlags sets the property flags before the traffic: the
// properties flagged for a breakdown card, and the ones linked to a data
// model, which only relate the events processed after the link. Each
// property is registered the way the worker registers it on its first
// event, then updated the way the event's settings dialog updates it. A
// property nothing sent stays unregistered: the console cannot flag one
// either.
func (d *Demo) writePropertyFlags(ctx context.Context, sc store.Scope, ds *Dataset, from, now time.Time) error {
	first := map[string]map[string]time.Time{}
	for i := range ds.Occurrences {
		o := &ds.Occurrences[i]
		if !o.Timestamp.After(from) || o.Timestamp.After(now) {
			continue
		}
		for k := range o.Properties {
			pm := first[o.EventKey]
			if pm == nil {
				pm = map[string]time.Time{}
				first[o.EventKey] = pm
			}
			if at, ok := pm[k]; !ok || o.Timestamp.Before(at) {
				pm[k] = o.Timestamp
			}
		}
	}
	var ops []mongo.WriteModel
	for _, def := range ds.Events {
		set := map[string]bson.M{}
		for _, k := range def.ReportProperties {
			if set[k] == nil {
				set[k] = bson.M{}
			}
			set[k]["report"] = true
		}
		for k, m := range def.PropertyLinks {
			if set[k] == nil {
				set[k] = bson.M{}
			}
			set[k]["ref_model"] = m
		}
		keys := make([]string, 0, len(set))
		for k := range set {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			at, ok := first[def.Key][k]
			if !ok || strings.ContainsAny(k, ".$") {
				continue
			}
			id := sc.Id(events.PropertyId(events.PropertyKindEvent, def.Key, k))
			ops = append(ops,
				mongo.NewUpdateOneModel().SetFilter(bson.M{"_id": id}).SetUpdate(bson.M{
					"$setOnInsert": sc.Stamp(bson.M{
						"kind": events.PropertyKindEvent, "scope_key": def.Key, "key": k,
						"report": false, "first_seen": at,
					}),
					"$max": bson.M{"last_seen": at},
				}).SetUpsert(true),
				mongo.NewUpdateOneModel().SetFilter(bson.M{"_id": id}).SetUpdate(bson.M{"$set": set[k]}))
		}
	}
	if len(ops) == 0 {
		return nil
	}
	_, err := d.s.Data(sc).C(store.ColProperties).BulkWrite(ctx, ops, options.BulkWrite().SetOrdered(true))
	return err
}

// writeOlderDevices writes what the visitor devices older than the sample's
// history left behind: the device document and the marker of the day it was
// first seen — the two things the worker consults to tell a returning
// visitor from a new one. No visitor count moves for that day.
func (d *Demo) writeOlderDevices(ctx context.Context, sc store.Scope, ds *Dataset, now time.Time) error {
	var devOps, markOps []mongo.WriteModel
	for _, dev := range ds.Devices {
		if dev.Id == "" || dev.FirstSeen.After(now) {
			continue
		}
		day := handlers.DayKey(dev.FirstSeen)
		devOps = append(devOps, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": sc.Id(dev.Id)}).
			SetUpdate(bson.M{
				"$setOnInsert": sc.Stamp(bson.M{}),
				"$min":         bson.M{"first_seen": dev.FirstSeen},
				"$max":         bson.M{"last_seen": dev.FirstSeen},
			}).SetUpsert(true))
		markOps = append(markOps, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": sc.Id(webstats.AggDeviceDayId(dev.Id, day))}).
			SetUpdate(bson.M{"$setOnInsert": sc.Stamp(bson.M{"device_id": dev.Id, "day": day})}).
			SetUpsert(true))
	}
	if len(devOps) == 0 {
		return nil
	}
	opts := options.BulkWrite().SetOrdered(false)
	if _, err := d.s.Data(sc).C(store.ColDevices).BulkWrite(ctx, devOps, opts); err != nil {
		return err
	}
	_, err := d.s.Data(sc).C(store.ColAggDeviceDays).BulkWrite(ctx, markOps, opts)
	return err
}
