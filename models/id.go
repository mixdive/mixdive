package models

import "github.com/google/uuid"

// NewId returns a new sorted (time-ordered) UUID — UUIDv7. All Mixdive IDs
// are generated this way, so _id indexes stay append-friendly and rows sort
// by creation time naturally. Client-supplied ids (user ids, event and model
// keys, record ids, occurrence ids a client sent) are kept as sent; session
// tokens and API keys use handlers.NewToken.
func NewId() string {
	return uuid.Must(uuid.NewV7()).String()
}
