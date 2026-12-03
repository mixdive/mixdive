package models

import "time"

// Organization is the company or team a Mixdive server belongs to. A
// server has one, created by the setup form: it owns the projects and has
// the members (Membership).
type Organization struct {
	Id        string    `bson:"_id"` // sorted UUID (models.NewId)
	Name      string    `bson:"name"`
	CreatedAt time.Time `bson:"created_at"`
}
