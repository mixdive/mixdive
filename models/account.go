package models

import "time"

// Account is a person who signs in to the console. Nobody creates their
// own: the setup form creates the first, and the organization's owners and
// admins create the rest under Settings → Members. Each account is a member
// of the organization (Membership) with a role.
type Account struct {
	Id           string `bson:"_id"` // sorted UUID (models.NewId)
	Name         string `bson:"name"`
	Email        string `bson:"email"` // stored lowercase, unique
	PasswordHash string `bson:"password_hash"`
	// Active is false for an account that was switched off: it cannot
	// sign in, and its live sessions stop working. Every account is
	// created active.
	Active bool `bson:"active"`
	// LastProjectId is the project the account last opened — where signing
	// in lands. A project the account can no longer open is ignored.
	LastProjectId string    `bson:"last_project_id,omitempty"`
	CreatedAt     time.Time `bson:"created_at"`
}
