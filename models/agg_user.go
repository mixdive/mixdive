package models

import "time"

// AggUser is a permanent per-user per-event-per-role counter —
// the source for the user detail "Event usage" table. It is what makes
// "likes I gave" and "likes I received" two different numbers on one page.
//
// Id is "<user_id>|<event_key>" for the default role and
// "<user_id>|<event_key>|<role>" for any other. The separate
// fields are authoritative (user ids and keys are client-supplied and could
// contain the separator).
type AggUser struct {
	Id        string    `bson:"_id"` // scoped AggUserId(…)
	ProjectId string    `bson:"project_id,omitempty"`
	UserId    string    `bson:"user_id"`
	EventKey  string    `bson:"event_key"`
	Role      string    `bson:"role,omitempty"` // empty means RoleActor
	Count     int64     `bson:"count"`
	LastUsed  time.Time `bson:"last_used"`
}

// AggUserId builds the storage id of a per-user counter, keeping the
// two-part shape for the default role.
func AggUserId(userId, eventKey, role string) string {
	id := userId + "|" + eventKey
	if role != "" && role != RoleActor {
		id += "|" + role
	}
	return id
}
