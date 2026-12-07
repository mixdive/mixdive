// Package demo is Mixdive's demo mode (IS_DEMO=1): the whole console served
// from a sample company kept in memory, with no MongoDB, no ingestion and
// nothing to call on a schedule. It is read-only: every request that would
// change something answers 403 with "demo": true, and the console says so.
//
// The sample, Acme Ecommerce Company, is generated, not stored: case.go,
// catalog.go and sim.go simulate the company day by day for six months
// (people, devices, web and app sessions, orders, tickets) as the raw facts
// its clients would have sent. The engine derives every number a screen
// shows from those facts by the rules the worker and the read handlers
// apply to MongoDB (snapshot.go), and serves the console's read routes from
// the result (one handler per file, reusing production's JSON shapes, so a
// shape change breaks the build here instead of drifting).
//
// The sample is generated again for every UTC day, and the snapshot the
// handlers read is cut again at most once a minute, inside the request that
// finds it stale: events timestamped later today appear as their time comes,
// so a demo always looks current without anything running between requests.
// Generation is deterministic (same day, same sample), so the screens agree
// with each other across requests and across instances.
//
// The cost of serving without the database is that every read route has a
// demo twin here. TestServesEveryReadRoute compares the routes with the real
// router's, so a new screen cannot ship without one.
package demo

import (
	"sort"
	"time"

	"github.com/mixdive/mixdive/models"
)

// Account is one member of the sample organization: the account, its role
// and the password the sign-in page offers.
type Account struct {
	models.Account
	Role models.Role
}

// EventDef is a registered event as the sample's admins set it up: the
// event's name, description, hidden and favorite flags, plus the property
// keys flagged for a "By <key>" breakdown card and the properties linked to
// a data model (property key → model key).
type EventDef struct {
	models.Event
	ReportProperties []string
	PropertyLinks    map[string]string
}

// Session is one visitor session as the web tag produces it: a device, a
// session id, the session's technology, language, geography and
// acquisition, and the duration its end beacon reported. Its page views
// and events are the occurrences carrying the same device and session ids.
type Session struct {
	DeviceId  string
	SessionId string
	// UserId is the identified user, when the session carried one.
	UserId string

	AppId    string
	Platform models.Platform
	Version  string

	Started  time.Time
	LastSeen time.Time
	// DurationSeconds is the session_end beacon's value; zero when the
	// beacon never arrived.
	DurationSeconds int64

	Os, OsVersion           string
	Browser, BrowserVersion string
	DeviceType              string
	Resolution              string
	Language                string
	Country, City           string
	ReferrerDomain          string
	UtmSource, UtmMedium    string
	UtmCampaign             string
}

// Device is a visitor device first seen before the sample's history: what
// the earlier traffic left behind is written directly, so the device's
// visits inside the history count as returning, not new.
type Device struct {
	Id        string
	FirstSeen time.Time
}

// FailedItem is a request the sample's clients got wrong. It is sent like
// the others and fails in the worker, so Settings → Storage and Logs show
// what a failure looks like.
type FailedItem struct {
	AppId      string
	Reason     string
	Sample     string
	ReceivedAt time.Time
}

// Dataset is everything the simulation generates for one UTC day: the
// company's setup and the raw facts its clients sent, timestamped up to the
// end of that day. A case states what happened, never a number a report
// shows.
type Dataset struct {
	Organization models.Organization
	// Projects are the organization's projects. Every request goes to the
	// first; the others are set up and wait for their first event.
	Projects []models.Project
	// ServerUrl is the address the company's clients send to — what the
	// console's integration snippets show.
	ServerUrl string
	Accounts  []Account
	Apps      []models.App
	Events    []EventDef
	Models    []models.EntityModel
	// Entities are the model records with their data, users and links.
	Entities []models.Entity
	// Users are the profiles.
	Users []models.User
	// Occurrences are the events.
	Occurrences []models.Occurrence
	// Sessions are the web-tag sessions the web occurrences belong to.
	Sessions []Session
	// Devices are the visitor devices older than the history.
	Devices []Device
	// Failed are the requests that fail.
	Failed []FailedItem
}

// Company is the sample organization's name.
const Company = companyName

// sortOccurrences orders the raw occurrences by timestamp, ascending and
// stable: the snapshot's range reads binary-search this order.
func sortOccurrences(occs []models.Occurrence) {
	sort.SliceStable(occs, func(i, j int) bool {
		return occs[i].Timestamp.Before(occs[j].Timestamp)
	})
}
