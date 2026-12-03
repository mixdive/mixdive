package webstats

import "time"

// Device is one anonymous client device:
// permanent, keyed by the client-generated device id, which, like a user
// id, Mixdive never generates. Visitor analytics are the
// device lens; user analytics stay the user lens, and the link
// between the two is UserId below.
//
// Module-owned data: the struct lives in the
// webstats package, not models/ — nothing outside this module reads it.
type Device struct {
	// Id is the raw client-supplied device id, scoped to its project
	// (store.Scope.Id) — two projects' web tags mint ids independently.
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`

	// UserId links the device to the user who identified on it —
	// latest identify wins, so a shared computer follows whoever signed in
	// last. Unset for devices that never identified. There is no sweep
	// bookkeeping: the merge sweep runs on every identify, so a crashed
	// sweep resumes on the device's next identified item by construction.
	UserId   string    `bson:"user_id,omitempty"`
	LinkedAt time.Time `bson:"linked_at,omitempty"`

	FirstSeen time.Time `bson:"first_seen"`
	LastSeen  time.Time `bson:"last_seen"`
	Sessions  int64     `bson:"sessions,omitempty"`
	Platforms []string  `bson:"platforms,omitempty"`

	// Latest technology dimensions, refreshed once per new session.
	Os             string  `bson:"os,omitempty"`
	OsVersion      string  `bson:"os_version,omitempty"`
	Browser        string  `bson:"browser,omitempty"`
	BrowserVersion string  `bson:"browser_version,omitempty"`
	DeviceType     string  `bson:"device_type,omitempty"`
	Resolution     string  `bson:"resolution,omitempty"`
	Density        float64 `bson:"density,omitempty"`
	Language       string  `bson:"language,omitempty"`
	Country        string  `bson:"country,omitempty"`
	City           string  `bson:"city,omitempty"`

	// First-touch acquisition: the device's very first session's
	// referrer and campaign, $setOnInsert — never overwritten.
	ReferrerDomain string `bson:"referrer_domain,omitempty"`
	UtmSource      string `bson:"utm_source,omitempty"`
	UtmMedium      string `bson:"utm_medium,omitempty"`
	UtmCampaign    string `bson:"utm_campaign,omitempty"`
}
