// Worker-side user accounting: the per-user-per-event counters behind the
// occurrence guard, and the single profile write path both identify
// endpoints share.
package users

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// eventPostGuard moves the per-user-per-event-per-role counters and
// maintains each related user's first/last seen. Anonymous occurrences —
// no related user — count toward event totals only.
// The count measure multiplies each role counter: one occurrence of
// "bought 3 items" is 3 events on the buyer's page too.
func (h *hooks) eventPostGuard(ctx context.Context, ec *module.EventContext, _ module.EventStamp) error {
	users := ec.Users
	if len(users) == 0 {
		return nil
	}
	aggOps := make([]mongo.WriteModel, 0, len(users))
	userOps := make([]mongo.WriteModel, 0, len(users))
	seenUser := make(map[string]bool, len(users))
	for _, u := range users {
		role := models.ActorRole(u.Role)
		aggOps = append(aggOps, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": ec.Scope.Id(models.AggUserId(u.Id, ec.EventKey, role))}).
			SetUpdate(bson.M{
				"$setOnInsert": ec.Scope.Stamp(bson.M{"user_id": u.Id, "event_key": ec.EventKey, "role": role}),
				"$inc":         bson.M{"count": ec.Count},
				"$max":         bson.M{"last_used": ec.Timestamp},
			}).SetUpsert(true))
		// One occurrence relating a user twice in two roles still touches
		// their profile once.
		if seenUser[u.Id] {
			continue
		}
		seenUser[u.Id] = true
		// Events maintain the user's first/last seen even when no user-data
		// call ever arrives ($min/$max also apply on insert).
		userOps = append(userOps, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"_id": ec.Scope.Id(u.Id)}).
			SetUpdate(bson.M{
				"$setOnInsert": ec.Scope.Stamp(bson.M{"user_id": u.Id}),
				"$min":         bson.M{"first_seen": ec.Timestamp}, "$max": bson.M{"last_seen": ec.Timestamp},
			}).
			SetUpsert(true))
	}
	opts := options.BulkWrite().SetOrdered(false)
	if _, err := h.s.Data(ec.Scope).C(store.ColAggUser).BulkWrite(ctx, aggOps, opts); err != nil {
		return err
	}
	_, err := h.s.Data(ec.Scope).C(store.ColUsers).BulkWrite(ctx, userOps, opts)
	return err
}

// profileFields are the data keys that map onto the built-in user model's
// predefined columns instead of its custom data. All strings; the one
// numeric predefined field, birth_year, is handled on its own below.
var profileFields = map[string]bool{
	"name": true, "username": true, "email": true,
	"organization": true, "phone": true, "picture": true, "gender": true,
}

// birthYearField is the numeric predefined profile field.
const birthYearField = "birth_year"

// pictureField is the profile photo: a string like the other predefined
// fields, but kept only when models.PictureURL accepts it. Anything else is
// dropped, never moved into custom data, the birth-year rule.
const pictureField = "picture"

// validBirthYear says whether a payload number is storable as a birth year:
// positive and whole — anything else is ignored, never failed.
func validBirthYear(n float64) bool {
	return n > 0 && n <= math.MaxInt32 && n == math.Trunc(n)
}

// userPayload is the flat /ingest/user wire shape — this module's own
// format (docs/ingest-api.md).
type userPayload struct {
	// The ids decode through models.WireId: a string or a number,
	// trimmed — the same reading an event's user_id gets, so " u1 " here
	// and "u1" on an event are one person.
	UserId   models.WireId `json:"user_id"`
	Id       models.WireId `json:"id,omitempty"` // accepted alias for user_id
	Name     string        `json:"name,omitempty"`
	Username string        `json:"username,omitempty"`
	Email    string        `json:"email,omitempty"`
	// The extended predefined profile fields. BirthYear is decoded as a
	// float so a fractional value degrades to "ignored" instead of failing
	// the whole profile update.
	Organization string         `json:"organization,omitempty"`
	Phone        string         `json:"phone,omitempty"`
	Picture      string         `json:"picture,omitempty"`
	Gender       string         `json:"gender,omitempty"`
	BirthYear    float64        `json:"birth_year,omitempty"`
	Custom       map[string]any `json:"custom,omitempty"`
	// DeviceId identifies the sending device as this user — an
	// identify with no event. Returned to the core skeleton, which runs
	// every module's Identify hook with it.
	DeviceId models.WireId `json:"device_id,omitempty"`
}

// processUserItem applies one flat /ingest/user payload (module.WorkerHooks
// ProcessUserItem).
func (h *hooks) processUserItem(ctx context.Context, sc store.Scope, item *models.QueueItem) (string, string, error) {
	var p userPayload
	if err := json.Unmarshal(item.Body, &p); err != nil {
		return "", "", module.ProcErr("malformed JSON: " + err.Error())
	}
	userId := string(p.UserId)
	if userId == "" {
		userId = string(p.Id)
	}
	if userId == "" {
		return "", "", module.ProcErr("malformed payload: missing required field")
	}
	set := bson.M{}
	for field, value := range map[string]string{
		"name": p.Name, "username": p.Username, "email": p.Email,
		"organization": p.Organization, "phone": p.Phone,
		pictureField: models.PictureURL(p.Picture), "gender": p.Gender,
	} {
		if value != "" {
			set[field] = value
		}
	}
	if validBirthYear(p.BirthYear) {
		set[birthYearField] = int(p.BirthYear)
	}
	if err := h.mergeUser(ctx, sc, userId, set, p.Custom, item.ReceivedAt); err != nil {
		return "", "", err
	}
	return userId, string(p.DeviceId), nil
}

// processUserRecord applies a track item carrying the built-in user model
// (module.WorkerHooks ProcessUserRecord). Its data keys land on the
// profile's predefined columns where they name one, and in custom data
// otherwise. Unlike every other item id, this one is never generated:
// Mixdive does not invent user ids.
func (h *hooks) processUserRecord(ctx context.Context, rc *module.RecordContext) error {
	userId := strings.TrimSpace(rc.EntityId)
	if userId == "" {
		return module.ProcErr("malformed payload: a user record needs an id")
	}
	set := bson.M{}
	custom := make(map[string]any, len(rc.Data))
	for k, v := range rc.Data {
		if s, ok := v.(string); ok && profileFields[k] {
			if k == pictureField {
				s = models.PictureURL(s)
			}
			if s != "" {
				set[k] = s
			}
			continue
		}
		// The one numeric predefined field: a valid year lands on the
		// profile, an invalid number is dropped — never custom data, which
		// would shadow the predefined field it failed to be.
		if n, ok := v.(float64); ok && k == birthYearField {
			if validBirthYear(n) {
				set[birthYearField] = int(n)
			}
			continue
		}
		custom[k] = v
	}
	if err := h.mergeUser(ctx, rc.Scope, userId, set, custom, rc.Timestamp); err != nil {
		return err
	}
	// Increments on a user record always target custom data — the
	// predefined profile fields are strings and have nothing to add to.
	// Guarded by inc_id exactly like entity increments (store.ApplyDataInc).
	return h.s.ApplyDataInc(ctx, rc.Scope, store.ColUsers, rc.Scope.Id(userId), "custom.",
		rc.DataInc, rc.IncId)
}

// mergeUser is the single write path for user profiles: merge
// semantics, only what was sent, nothing ever cleared.
func (h *hooks) mergeUser(ctx context.Context, sc store.Scope, userId string, set bson.M, custom map[string]any, ts time.Time) error {
	for k, v := range custom {
		// TODO: enforce value types (string|number|bool|object,
		// max 2 levels) and property-explosion caps.
		set["custom."+k] = v
	}
	// first/last seen move outward only, never backward: a record carrying
	// an old client timestamp must not drag a live user's last_seen down
	// (the entity branch and eventPostGuard use the same $min/$max rule).
	update := bson.M{
		"$setOnInsert": sc.Stamp(bson.M{"user_id": userId}),
		"$min":         bson.M{"first_seen": ts}, "$max": bson.M{"last_seen": ts},
	}
	if len(set) > 0 {
		update["$set"] = set
	}
	_, err := h.s.Data(sc).C(store.ColUsers).UpdateByID(ctx, sc.Id(userId), update,
		options.Update().SetUpsert(true))
	return err
}
