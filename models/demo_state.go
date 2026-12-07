package models

import "time"

// DemoState marks a database demo mode (IS_DEMO=1, package demo)
// filled with its sample company. Demo mode only ever writes into an empty
// database or one carrying this mark; an installation set up through the
// setup form never carries it.
type DemoState struct {
	// SentUntil is how far the sample company's traffic has been sent:
	// the next send — at the next start or minute tick — sends what
	// happened after it.
	SentUntil time.Time `bson:"sent_until"`
}
