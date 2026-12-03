package models

import "time"

// UserModelKey is the reserved key of the built-in user model. It is
// listed in the panel alongside custom models but keeps its own storage
// (ColUsers), screens and deletion flow — a track record carrying it
// routes to the profile write path and a reference naming it is rejected,
// so users have exactly one write path.
const UserModelKey = "user"

// EntityModel is a kind of thing being tracked — "post", "order" — and is
// auto-registered the first time a record or a reference naming an unknown
// model key arrives. Like Event, the key is the identifier: unique and
// immutable, exactly as sent by clients; the display name and description
// are editable by admins in Settings → Data models. Unlike events, models
// have no hidden flag: every model is always listed.
type EntityModel struct {
	// Id is the project-scoped model key (see Key).
	Id string `bson:"_id"`
	// Key is the client-sent model key; Id is its project-scoped form
	// (store.Scope.Id), equal to it in the installation's first project.
	Key         string    `bson:"key,omitempty"`
	ProjectId   string    `bson:"project_id,omitempty"`
	DisplayName string    `bson:"display_name"`
	Description string    `bson:"description"`
	FirstSeen   time.Time `bson:"first_seen"`
	LastSeen    time.Time `bson:"last_seen"`
}
