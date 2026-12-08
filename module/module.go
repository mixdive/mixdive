// Package module is the feature-module system: Mixdive is a core — ingest,
// queue, worker, occurrence guard, apps & keys, auth, settings — with every
// analytics surface packaged as a module on top. A module is compiled into
// the one binary (this is Go: there is no runtime plugin loading, and the
// one-container promise stays intact), registered in the explicit list
// main.go builds, and enabled or disabled at runtime through the stored
// configuration (Settings → Modules; first selected on the welcome screen).
//
// Disabled means not processed and not shown: ingest still accepts and
// 202s everything — clients must never break against a differently
// configured server — but the worker moves nothing for a disabled module,
// its API routes answer 404, and its screens leave the console. Data a
// module stored before being disabled stays and ages out through the
// normal retention window; retention pruning and user deletion run for
// every registered module regardless of its state — a privacy operation
// does not care whether the screens are on.
package module

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// The module keys. Stable identifiers: they are stored in the
// configuration document's disabled_modules list and used in the settings
// API, so they never change.
const (
	// KeyEvents is event analytics: auto-registration, reports, properties,
	// favorites, measures — "send an event, get its report automatically".
	KeyEvents = "events"
	// KeyUsers is user analytics: profiles, per-user activity and roles,
	// the users screens and the deletion flow.
	KeyUsers = "users"
	// KeyEntities is data models: entities, data merging, per-model and
	// per-entity screens.
	KeyEntities = "entities"
	// KeyWeb is web analytics: the visitors, pages and technology screens,
	// device and session collection, and the identity merge.
	KeyWeb = "web"
)

// RouteDeps is what a module's route registrar receives: the two project
// route groups, the module's own gate middleware (requests on a disabled
// module's routes answer 404 "module disabled"), and the process
// dependencies its handler constructors need. Every route in both groups
// runs inside one project: the request names it, RequireProject checked
// the signed-in account's membership, and handlers reach its data only
// through handlers.Data(c, s). Registry lets a module's handler run every
// module's deletion hooks (the users module's delete flow).
//
// Public is the server's root, for the rare module with pages people
// outside the organization open (the feedback module's portal). Nothing
// there is signed in to the console and no project is resolved: such a
// route finds its project itself, checks the module is enabled there with
// Store.ModuleDisabled, and reaches the data only through Store.Data with
// that project's scope.
//
// Hosts is where such a module claims host names of its own (a portal on
// feedback.example.com), served by its handler instead of the server's
// routes; nil where there is no server to claim on.
type RouteDeps struct {
	Authed *gin.RouterGroup // any member of the project's organization
	Admin  *gin.RouterGroup // additionally the organization's owners and admins
	Public gin.IRouter
	Hosts  *Hosts
	Gate   gin.HandlerFunc
	Store  *store.Store
	Reg    *Registry
}

// DemoDeps is what a module's demo routes receive in demo mode, where
// there is no database: the same route groups as RouteDeps, the demo's own
// module gate, and what the sample company offers a module that brings its
// own sample data (the feedback module's requests are written by the
// sample's customers).
type DemoDeps struct {
	Authed *gin.RouterGroup
	Admin  *gin.RouterGroup
	Public gin.IRouter
	Gate   gin.HandlerFunc
	// ProjectId is the project a console request names; SampleProject is
	// the one the sample company's data belongs to (the others are empty).
	ProjectId     func(*gin.Context) string
	SampleProject string
	// People are the sample's users, the most recently seen first.
	People func() []DemoPerson
	// Photo turns a sample user's photo address into one the demo serves
	// on the address the request came in on.
	Photo func(c *gin.Context, picture string) string
	// ServerUrl is the sample company's server address.
	ServerUrl string
}

// DemoPerson is one of the sample company's users.
type DemoPerson struct {
	Id, Name, Picture   string
	FirstSeen, LastSeen time.Time
}

// ProcErr is a permanent processing error (malformed payloads, impossible
// requests): the worker fails the queue item immediately, no retries.
// Lives here so module worker code can return it; the worker's procErr is
// an alias of this type.
type ProcErr string

func (e ProcErr) Error() string { return string(e) }

// EventContext is what the worker knows about one event item when it hands
// it to module hooks: the core-normalized wire values (ids, users, refs and
// measures are wire concerns, so the core skeleton resolves them once and
// every module reads the same result). Envelope-level device/session/
// context stamps live on Item; the fields here are the item-level values
// that override them. Users is empty while user analytics is off and Refs
// while data models is off — the module gates applied at normalization.
type EventContext struct {
	Item *models.QueueItem
	// Scope is the project this item was ingested into (models.Project),
	// resolved once by the core skeleton from the queue item's app. Every
	// document a hook writes belongs to it: stamp it with sc.Stamp and key
	// it with sc.Id.
	Scope      store.Scope
	EventKey   string
	UserId     string // main actor; "" when anonymous (or user analytics is off)
	Users      []models.OccurrenceUser
	Refs       []models.ModelRef
	Count      int64 // normalized count measure (≥1)
	Sum        float64
	Duration   float64 // seconds
	Properties map[string]any
	DeviceId   string          // item-level
	SessionId  string          // item-level
	Context    json.RawMessage // item-level
	Timestamp  time.Time
}

// RecordContext is one model record as the core skeleton normalized it
// for the owning module: the data-models module for ordinary records, the
// user-analytics module when ModelKey is the built-in user model (its
// EntityId is then the client-supplied user id, never generated).
type RecordContext struct {
	Item      *models.QueueItem
	Scope     store.Scope // the project this record belongs to
	ModelKey  string
	EntityId  string
	Data      map[string]any
	DataInc   map[string]float64
	IncId     string
	Users     []models.OccurrenceUser // owners; empty while user analytics is off
	Refs      []models.ModelRef       // references to materialize
	DeviceId  string                  // item-level (identify)
	Timestamp time.Time
}

// EventStamp is what EventPreGuard hands back: identities to stamp onto the
// stored occurrence, and an opaque State the worker returns to
// EventPostGuard so the module never derives the same item twice.
type EventStamp struct {
	DeviceId  string
	SessionId string
	State     any
}

// WorkerHooks is a module's worker-side integration surface — a struct of
// optional functions, so each module implements exactly the points it
// needs. Hooks run concurrently — the tick processes several items at once
// — so a hook keeps no unsynchronized state, and only while the module is enabled — except
// Prune and Maintain, which
// run for every registered module regardless: retention applies to stored
// data, not to screens, and unfinished privacy work finishes whatever the
// screens show. Hooks fire in registry order, which is why the registry's
// order is part of the contract (agg_daily before visitor accounting before
// user counters before entity counters).
type WorkerHooks struct {
	// EventRefs returns entity references derived from the item itself —
	// the events module's property links: a
	// property an admin linked to a model names an entity of it. The core
	// merges them into ec.Refs before the occurrence is written, so every
	// hook below and the stored occurrence see one list. Called only while
	// data models is enabled, like every other reference.
	EventRefs func(ctx context.Context, ec *EventContext) ([]models.ModelRef, error)
	// EventPreGuard runs before the occurrence guard on every event item.
	// This is where writes that must survive redelivery despite the guard
	// belong (event auto-registration and property collection, the identity
	// merge's resume, the session_end $max widening).
	EventPreGuard func(ctx context.Context, ec *EventContext) (EventStamp, error)
	// EventPostGuard runs once per admitted occurrence — behind the guard,
	// exactly-once under at-least-once redelivery.
	EventPostGuard func(ctx context.Context, ec *EventContext, stamp EventStamp) error
	// Identify handles the event-less identify paths (/ingest/user and the
	// user-model record): the item named the device that sent it.
	// itemDeviceId is the payload-level value; the envelope stamp is on item.
	Identify func(ctx context.Context, sc store.Scope, item *models.QueueItem, itemDeviceId, userId string, ts time.Time) error
	// ProcessUserItem applies one /ingest/user payload (the module parses
	// the raw body — the flat profile shape is its wire format). It returns
	// the resolved user id and item-level device id so the core skeleton
	// can run every module's Identify afterwards. Provided by the
	// user-analytics module.
	ProcessUserItem func(ctx context.Context, sc store.Scope, item *models.QueueItem) (userId, itemDeviceId string, err error)
	// ProcessUserRecord applies a track item carrying the built-in user
	// model. Provided by the user-analytics module; identify runs after,
	// like ProcessUserItem.
	ProcessUserRecord func(ctx context.Context, rc *RecordContext) error
	// ProcessRecord merges one ordinary model record. Provided by the
	// data-models module.
	ProcessRecord func(ctx context.Context, rc *RecordContext) error
	// Prune removes one project's raw-tier documents older than cutoff —
	// the project's own retention window. The tick calls it once per
	// project, once an hour.
	Prune func(ctx context.Context, sc store.Scope, cutoff time.Time)
	// Maintain does work a request asked for and marked, but did not do
	// itself — today the user-analytics module's user deletions: the
	// request flags the profile and answers, and the work runs here.
	// Called by every minute tick, across every project, within a time
	// budget (ctx's deadline); reg lets it run every module's deletion
	// hooks. Every step must be idempotent: work the budget cuts short
	// stays marked and the next tick picks it up. Errors are the hook's to
	// log.
	Maintain func(ctx context.Context, reg *Registry)
}

// Module is one Mixdive feature module: its user-facing metadata (the
// single source for the welcome screen's selection cards, Settings →
// Modules and the sidebar), and the hook surface it wires into core.
type Module struct {
	Key         string
	Title       string
	Tagline     string
	Description string
	// Why is the module's one-line pitch on the welcome screen and under
	// Settings → Modules.
	Why string
	// Requires lists module keys that must be enabled alongside this one
	// (web analytics requires event analytics — page views are events).
	Requires []string
	// Seeds are the built-in events this module defines, seeded whenever
	// the module is enabled (idempotent, store.SeedBuiltinEvents).
	Seeds []models.BuiltinEvent
	// OptIn modules start switched off: in a new project, and in every
	// project that existed before the module did (platform.IntroduceModules),
	// until an admin turns them on. For a module that is a product of its
	// own rather than another view of the same data (the feedback module,
	// which opens a public portal).
	OptIn bool

	// Routes registers the module's API routes.
	Routes func(RouteDeps)
	// Hooks is the worker integration (nil when none needed).
	Hooks *WorkerHooks
	// Indexes ensures the module's collection indexes; run at startup for
	// every registered module, enabled or not — data may already exist.
	Indexes func(ctx context.Context, db *mongo.Database) error
	// OnUserDelete removes or detaches the module's per-user data; run for
	// every registered module regardless of enablement (a deletion request
	// reaches leftover data too). The scope is the project the account
	// being deleted belongs to — a user id is only unique within one.
	OnUserDelete func(ctx context.Context, s *store.Store, sc store.Scope, userId string) error
	// Tools are the module's read-only tools for Ask and the MCP endpoint
	// (modules/<key>/tool_<name>.go). Each names this module's key as its
	// Module, so a disabled module's tools are not offered.
	Tools []tools.Tool
	// Demo registers the module's read routes in demo mode, serving its
	// own sample. Nil for the modules whose demo twins live in package
	// demo, where the sample company's events, users and records are
	// generated.
	Demo func(DemoDeps)
}
