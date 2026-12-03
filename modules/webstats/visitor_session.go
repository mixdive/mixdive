package webstats

import (
	"time"

	"github.com/mixdive/mixdive/models"
)

// VisitorSession is one client-declared visit: the client mints a
// session id and renews it after 30 minutes of inactivity; the server only
// accumulates — there is no correlation window and no stitching. Raw tier:
// pruned by the retention window like occurrences (unlike every agg_*).
//
// The name avoids models.Session, which is a dashboard login.
type VisitorSession struct {
	// Id is VisitorSessionId(device, session) — keyed per device, so
	// session-id collisions between two clients are impossible.
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`
	DeviceId  string `bson:"device_id"`
	SessionId string `bson:"session_id"`
	// UserId is the identified user, when any item of the session carried
	// one (or the retroactive merge attributed it).
	UserId string `bson:"user_id,omitempty"`

	AppId    string          `bson:"app_id"`
	Platform models.Platform `bson:"platform"`
	Version  string          `bson:"version,omitempty"`

	// Day is the creating item's UTC day ($setOnInsert): the one day every
	// daily aggregate attributes this session to.
	Day      string    `bson:"day"`
	Started  time.Time `bson:"started"`   // $min
	LastSeen time.Time `bson:"last_seen"` // $max
	// DurationSeconds arrives on the session_end beacon, applied $max
	// so repeated or late beacons only ever widen it.
	DurationSeconds int64 `bson:"duration_seconds,omitempty"`
	// Views counts page_view occurrences; Events counts every other event
	// except session_end. Both move behind the occurrence guard.
	Views  int64 `bson:"views,omitempty"`
	Events int64 `bson:"events,omitempty"`

	// Session-scoped dimensions, written $setOnInsert once — attribution
	// happens at session creation and never changes.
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
	ReferrerDomain string  `bson:"referrer_domain,omitempty"`
	UtmSource      string  `bson:"utm_source,omitempty"`
	UtmMedium      string  `bson:"utm_medium,omitempty"`
	UtmCampaign    string  `bson:"utm_campaign,omitempty"`
}

// VisitorSessionId builds the storage id of a session document.
func VisitorSessionId(deviceId, sessionId string) string {
	return deviceId + "|" + sessionId
}
