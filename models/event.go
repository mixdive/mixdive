package models

import "time"

// Event is auto-registered the first time an occurrence with a new key
// arrives. The key — not a UUID — is the identifier: unique and
// immutable, exactly as sent by clients. Everything else is editable by
// admins in the web panel.
type Event struct {
	// Id is the project-scoped event key (see Key).
	Id string `bson:"_id"`
	// Key is the client-sent event key; Id is its project-scoped form
	// (store.Scope.Id), equal to it in the installation's first project.
	Key string `bson:"key,omitempty"`
	// ProjectId scopes the registration (models.Project): two projects
	// tracking "purchase" are two documents, keyed by store.Scope.Id.
	ProjectId   string `bson:"project_id,omitempty"`
	DisplayName string `bson:"display_name"`
	Description string `bson:"description"`
	Hidden      bool   `bson:"hidden"`
	// Favorite pins the event's report to the sidebar for quick access.
	// Global, not per-admin.
	Favorite bool `bson:"favorite,omitempty"`
	// Builtin marks a Mixdive-defined event (the BuiltinEvent definitions
	// below), present from setup onward. Otherwise an ordinary event — the
	// mark only labels it in the panel.
	Builtin   bool      `bson:"builtin,omitempty"`
	FirstSeen time.Time `bson:"first_seen"`
	LastSeen  time.Time `bson:"last_seen"`
	Platforms []string  `bson:"platforms"` // platforms seen so far
}

// BuiltinEvent describes one Mixdive-defined event. Like the built-in
// "user" model, these exist at the Mixdive level: every installation gets
// them out of the box, named before the first occurrence arrives. The keys
// follow Google Analytics 4's recommended events, so instrumented products
// speak a vocabulary analysts already know; the SDKs ship a constructor per
// key (mixdive.Login, mixdive.SignUp).
type BuiltinEvent struct {
	Key         string
	DisplayName string
	Description string
	// Hidden seeds the event with the hidden flag set: session_end is
	// telemetry, not a product event, and should not clutter the events
	// list. An admin can unhide it like any event.
	Hidden bool
}

// The built-in event keys.
const (
	BuiltinLogin      = "login"
	BuiltinSignUp     = "sign_up"
	BuiltinPageView   = "page_view"   // url, title, referrer
	BuiltinSessionEnd = "session_end" // the session-duration beacon
)

// The built-in event definitions. Each belongs to the feature module that
// declares it in its Seeds: login and sign_up to event analytics, page_view
// and session_end to web analytics. Seeding
// (store.SeedBuiltinEvents) upserts the seeds of every enabled module — at
// setup, at startup and when a module is enabled.
var (
	BuiltinEventLogin = BuiltinEvent{Key: BuiltinLogin, DisplayName: "Login",
		Description: "A user signed in. Built-in event; the method property says how (google, email, …)."}
	BuiltinEventSignUp = BuiltinEvent{Key: BuiltinSignUp, DisplayName: "Sign up",
		Description: "A user created an account. Built-in event; the method property says how (google, email, …)."}
	BuiltinEventPageView = BuiltinEvent{Key: BuiltinPageView, DisplayName: "Page view",
		Description: "A page or screen was viewed. Built-in event sent automatically by the web tag; url, title and referrer are its reserved properties."}
	BuiltinEventSessionEnd = BuiltinEvent{Key: BuiltinSessionEnd, DisplayName: "Session end", Hidden: true,
		Description: "A session's duration beacon, sent automatically by the web tag when the page is hidden. Telemetry — hidden by default."}
)
