package models

import "time"

// AppVersion is one version of one app, as first seen in an event's
// X-App-Version (collection app_versions, _id = scoped "app|version").
// It is how a new release is noticed: the first event of a version newer
// than every version the app was seen with before drafts a timeline entry
// for a member to describe. Collected data.
type AppVersion struct {
	Id        string    `bson:"_id"`
	ProjectId string    `bson:"project_id,omitempty"`
	AppId     string    `bson:"app_id"`
	Version   string    `bson:"version"`
	FirstSeen time.Time `bson:"first_seen"`
}
