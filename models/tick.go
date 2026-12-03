package models

import "time"

// TickId is the fixed _id of the one tick document.
const TickId = "tick"

// Tick is the bookkeeping of the minute tick (POST /api/tick): who holds it
// now, when the last one started, and when the hourly and once-per-version
// work last ran. One document for the whole platform, in the ticks
// collection, so every process of the platform sees the same clock.
type Tick struct {
	Id string `bson:"_id"` // always TickId
	// LeaseUntil is how long the running tick holds the lock; a tick whose
	// process died is taken over once it has passed.
	LeaseUntil time.Time `bson:"lease_until,omitempty"`
	// StartedAt is when the last tick started. A call sooner than a minute
	// after it does nothing, so calling the endpoint more often than the
	// scheduler does changes nothing.
	StartedAt time.Time `bson:"started_at,omitempty"`
	// PrunedAt is when retention last ran; it runs once an hour.
	PrunedAt time.Time `bson:"pruned_at,omitempty"`
	// SeededVersion is the version whose built-in events every project has
	// been given; a tick on a newer version gives them the new ones.
	SeededVersion string `bson:"seeded_version,omitempty"`
}
