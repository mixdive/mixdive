package models

import "time"

// AggEntity is a permanent per-entity per-event counter — the source for
// the entity detail screen's "post_created 1 · post_liked 312" breakdown.
// Id is "<model_key>|<entity_id>|<event_key>" for idempotent upserts; the
// separate fields are authoritative because all three parts are
// client-supplied and could contain the separator.
type AggEntity struct {
	Id        string    `bson:"_id"` // scoped AggEntityId(…)
	ProjectId string    `bson:"project_id,omitempty"`
	ModelKey  string    `bson:"model_key"`
	EntityId  string    `bson:"entity_id"`
	EventKey  string    `bson:"event_key"`
	Count     int64     `bson:"count"`
	LastSeen  time.Time `bson:"last_seen"`
}

// AggEntityId builds the storage id of a per-entity per-event counter.
func AggEntityId(modelKey, entityId, eventKey string) string {
	return modelKey + "|" + entityId + "|" + eventKey
}
