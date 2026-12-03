package models

import "time"

// Entity is one instance of an EntityModel — post "p1". Its id is
// client-supplied; when a payload omits one, the server fills it with
// models.NewId() before the entity is written.
//
// Entities accumulate: any number of apps contribute to the same entity by
// carrying its id, and each contribution independently merges Data or moves a
// counter. Nothing correlates them, so late and out-of-order arrivals are
// correct by construction.
type Entity struct {
	Id        string `bson:"_id"` // scoped EntityId(ModelKey, EntityId)
	ProjectId string `bson:"project_id,omitempty"`
	ModelKey  string `bson:"model_key"`
	EntityId  string `bson:"entity_id"` // client-supplied, unique within the model

	// Data is the merged record: every model record for this entity is
	// applied key by key, last write wins per key.
	Data map[string]any `bson:"data,omitempty"`

	// Users are the entity's owners, as named on its model records — the
	// author of a post. Crowd relations (who liked it) arrive on
	// occurrences and are counted, not listed here, so this stays small.
	Users []OccurrenceUser `bson:"users,omitempty"`

	// Refs are the record's links: the entities its model records named in
	// `models` — a card's account, a project's workspace. Merged like
	// Users, added and never removed; they move no
	// counter. Ids are raw (unscoped), like an occurrence's Models.
	Refs []ModelRef `bson:"refs,omitempty"`

	// Occurrences counts every event occurrence related to this entity,
	// whether it named the entity through a reference or arrived in the
	// same track call.
	Occurrences int64 `bson:"occurrences"`

	// Apps counts contributions per app id, server-stamped from the API key
	// and therefore trustworthy.
	Apps map[string]int64 `bson:"apps,omitempty"`

	FirstSeen time.Time `bson:"first_seen"`
	LastSeen  time.Time `bson:"last_seen"`
}

// EntityId builds the storage id of an entity. Model keys and entity ids are
// both client-supplied and may contain the separator, so ModelKey/EntityId
// stay the authoritative fields — the same convention AggUser uses.
func EntityId(modelKey, entityId string) string {
	return modelKey + "|" + entityId
}
