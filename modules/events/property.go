package events

import "time"

// PropertyKindEvent is the one kind of collected key: an event's occurrence
// property.
const PropertyKindEvent = "event"

// Property is one collected event property key, auto-registered by the
// worker the first time an occurrence carries it — the key-level extension
// of event auto-registration. Values stay schemaless (Mixdive validates no
// event schema); only the names are collected, so the panel can list
// what is actually sent and let an admin promote a key to a report
// breakdown.
type Property struct {
	// Id is PropertyId(kind, scopeKey, key).
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`
	Kind      string `bson:"kind"`
	ScopeKey  string `bson:"scope_key"` // the event key it was seen on
	Key       string `bson:"key"`
	// Report gives the key a "By <key>" value-breakdown card on the
	// event's report.
	Report bool `bson:"report"`
	// RefModel links the property to a data model: its value on each new
	// occurrence is an entity id of that
	// model, and the occurrence relates to that entity as if it had
	// carried a models reference. Empty means not linked. Set by an admin
	// only — never inferred.
	RefModel  string    `bson:"ref_model,omitempty"`
	FirstSeen time.Time `bson:"first_seen"`
	LastSeen  time.Time `bson:"last_seen"`
}

// PropertyId is the id of one collected key: "<kind>|<event key>|<property>".
func PropertyId(kind, scopeKey, key string) string {
	return kind + "|" + scopeKey + "|" + key
}
