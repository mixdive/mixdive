package models

import "time"

// QueueStatus of a raw ingested request.
type QueueStatus string

const (
	// QueueWaiting covers both never-claimed items and items a tick
	// currently holds: a lease is a time-bounded claim, not a status, which
	// is what makes the items of a tick that died retry by construction.
	QueueWaiting   QueueStatus = "waiting"
	QueueProcessed QueueStatus = "processed"
	QueueFailed    QueueStatus = "failed" // malformed payload, or retries used up
)

// QueueItem is the raw ingested request persisted before any processing.
// The tick claims items oldest-first, by Id.
type QueueItem struct {
	Id    string `bson:"_id"`  // sorted UUID (models.NewId) — also the queue's order
	Kind  string `bson:"kind"` // "event" | "user" | "entity" | "track" | "item" | "timeline"
	AppId string `bson:"app_id"`
	// ProjectId is the project the API key's app belongs to
	// (models.Project), stamped at enqueue: the worker scopes every
	// document it writes for this item to it, never to a request-time
	// lookup.
	ProjectId string   `bson:"project_id,omitempty"`
	Platform  Platform `bson:"platform"`
	// AppVersion is the client's X-App-Version header, if any.
	AppVersion string `bson:"app_version,omitempty"`

	// Request context captured at enqueue as cheap string copies —
	// the worker only ever sees this document, never the HTTP request.
	// UserAgent and AcceptLanguage are scrubbed ($unset) when the item
	// resolves; the client IP is never captured at all.
	UserAgent      string `bson:"user_agent,omitempty"`
	AcceptLanguage string `bson:"accept_language,omitempty"`
	// GeoCountry/GeoCity are the values of the trusted geo headers —
	// already derived, nothing to scrub.
	GeoCountry string `bson:"geo_country,omitempty"`
	GeoCity    string `bson:"geo_city,omitempty"`
	// DeviceId/SessionId/Context are the envelope-level collection fields
	// on /ingest/track and /ingest/batch; an item-level value overrides
	// them in the worker.
	DeviceId  string `bson:"device_id,omitempty"`
	SessionId string `bson:"session_id,omitempty"`
	Context   []byte `bson:"context,omitempty"` // raw context JSON, parsed in the worker

	Body        []byte      `bson:"body"` // raw request payload
	Status      QueueStatus `bson:"status"`
	FailReason  string      `bson:"fail_reason,omitempty"`
	ReceivedAt  time.Time   `bson:"received_at"`
	ProcessedAt time.Time   `bson:"processed_at,omitempty"` // set by Resolve (processing-rate stat)

	// Lease bookkeeping: a claim sets LeaseUntil and bumps Attempts in
	// the same atomic findAndModify, so two processes can never hold the
	// same item at once. An expired lease makes the item claimable again —
	// that is the whole retry mechanism for processes that died or stalled.
	LeaseUntil time.Time `bson:"lease_until,omitempty"`
	Attempts   int       `bson:"attempts,omitempty"`
	// LastError records why the most recent attempt was released for retry
	// (transient errors only — permanent ones resolve to failed immediately).
	LastError string `bson:"last_error,omitempty"`
}
