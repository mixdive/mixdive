package models

import "time"

// Session is a server-side console login session. The browser
// cookie carries only the opaque token stored as _id.
//
// Tokens are NOT models.NewId(): session ids must be unguessable, and
// UUIDv7 is deliberately time-ordered. handlers.NewToken generates them
// from crypto/rand.
type Session struct {
	Id        string    `bson:"_id"`
	AccountId string    `bson:"account_id"`
	CreatedAt time.Time `bson:"created_at"`
	ExpiresAt time.Time `bson:"expires_at"`
}
