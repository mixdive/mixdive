package models

import "time"

// RoleActor is the default role of a user related to an item: the one
// who did the thing. The default role is stored as "".
const RoleActor = "actor"

// OccurrenceUser is one user related to an occurrence, with the role that
// says why. "Person A liked post B created by person C" is one
// occurrence with A as actor and C as owner.
type OccurrenceUser struct {
	Id   string `bson:"id"`
	Role string `bson:"role,omitempty"` // empty means RoleActor
}

// ActorRole normalizes a role, mapping empty to the default.
func ActorRole(role string) string {
	if role == "" {
		return RoleActor
	}
	return role
}

// ModelRef points at an entity an item touches without describing it.
// A reference to an entity that does not exist yet materializes it.
type ModelRef struct {
	Model string `bson:"model"`
	Id    string `bson:"id"`
}

// Occurrence is a processed event occurrence. Raw occurrences are
// retained for the configured window; aggregates are permanent.
//
// Its Id is the client-supplied item id when the payload carried one
// (docs/ingest-api.md), else a generated sorted UUID — either way
// at-least-once re-processing and client retries stay idempotent.
type Occurrence struct {
	Id       string `bson:"_id"` // client id, else server-generated
	EventKey string `bson:"event_key"`
	// ProjectId scopes the occurrence to its project (models.Project).
	// The _id is scoped too (store.Scope.Id), because a client-supplied
	// occurrence id would otherwise be able to collide across projects.
	ProjectId string `bson:"project_id,omitempty"`

	// UserId is the main actor: the payload's user_id, kept as a scalar so
	// every index, query and screen that reads one user works unchanged. An
	// item relating only non-actors falls back to its first related user.
	UserId string `bson:"user_id,omitempty"` // optional: anonymous if absent
	// Users carries every related user with its role, including the one
	// mirrored into UserId.
	Users []OccurrenceUser `bson:"users,omitempty"`
	// Models are the entities this occurrence relates to, whether named by
	// a reference or picked up from the same track call.
	Models []ModelRef `bson:"models,omitempty"`

	AppId    string   `bson:"app_id"`
	Platform Platform `bson:"platform"`
	// Version is the client app version from the X-App-Version header,
	// stamped at ingest; empty when the client sent none.
	Version string `bson:"version,omitempty"`
	// DeviceId/SessionId are the web-analytics stamps — the only
	// occurrence fields it adds. Every derived dimension lives on the
	// session document, not here.
	DeviceId  string `bson:"device_id,omitempty"`
	SessionId string `bson:"session_id,omitempty"`
	// Count/Sum/Duration are the item's measures: count multiplies every
	// counter this occurrence moves — stored only
	// when above 1, so absent means 1 — while sum and duration accumulate
	// into the daily buckets.
	Count      int64          `bson:"count,omitempty"`
	Sum        float64        `bson:"sum,omitempty"`
	Duration   float64        `bson:"duration,omitempty"` // seconds
	Properties map[string]any `bson:"properties,omitempty"`
	Timestamp  time.Time      `bson:"timestamp"`
}
