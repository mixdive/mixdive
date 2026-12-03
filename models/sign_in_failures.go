package models

import "time"

// SignInFailures counts the failed sign-ins for one email address within
// one window (handlers.SignInWindow). Past the limit the address cannot
// sign in until the window ends, whatever password is typed — which is
// what makes guessing a password slow. The document goes when the window
// ends (TTL on ExpiresAt) or the next sign-in succeeds.
type SignInFailures struct {
	Id        string    `bson:"_id"` // the email, normalized
	Count     int       `bson:"count"`
	Since     time.Time `bson:"since"`
	ExpiresAt time.Time `bson:"expires_at"`
}
