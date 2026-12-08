// Package store owns the MongoDB connection and the only three ways to
// reach a collection:
//
//   - Data(sc) — one project's collected data, scoped by construction
//     (project_data.go). Every handler and worker hook uses this.
//   - Platform(col) — the platform's own collections: accounts,
//     organizations, memberships, projects, sessions, configuration and
//     the queue's counters.
//   - AllProjects(col) — a project collection across every project, for
//     the few places that must see all of them (API-key lookup at ingest,
//     the worker's queue claim, retention pruning, Settings → Server's figures).
//     access_test.go lists the files allowed to call it.
//
// One database, no other storage dependencies — this is a load-bearing
// product decision, not an implementation shortcut.
package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
)

// Platform collections.
const (
	ColConfig         = "config"
	ColAccounts       = "accounts"
	ColOrganizations  = "organizations"
	ColMemberships    = "memberships"
	ColProjects       = "projects"
	ColSessions       = "sessions"         // console login sessions
	ColCounters       = "counters"         // per-project queue totals
	ColTicks          = "ticks"            // the minute tick's lock and clock (models.Tick)
	ColSignInFailures = "sign_in_failures" // failed sign-ins per email, for the sign-in limit (models.SignInFailures)
	ColAIUsage        = "ai_usage"         // the server's AI spending per UTC month (models.AIUsage)
	ColAccessTokens   = "access_tokens"    // personal tokens for /mcp (models.AccessToken)
)

// Project collections: every document carries project_id.
const (
	ColApps   = "apps"
	ColEvents = "events"
	ColUsers  = "users"
	// ColIncomingEvents is the ingestion queue: raw requests
	// land here fast-ack and the worker consumes them oldest-first.
	ColIncomingEvents = "incoming_events"
	ColOccurrences    = "occurrences"
	ColAggDaily       = "agg_daily"   // per-event, per-app/platform daily buckets
	ColAggUser        = "agg_user"    // per-user per-event-per-role counters
	ColModels         = "models"      // registered data models
	ColEntities       = "entities"    // one document per entity
	ColAggEntity      = "agg_entity"  // per-entity per-event counters
	ColAggVersion     = "agg_version" // per-event per-day per-app-version buckets
	ColIncMarkers     = "inc_markers" // applied data_inc ids — the increments' idempotency guard
	ColProperties     = "properties"  // collected event properties

	// Web analytics: devices, visitor sessions and their aggregates.
	ColDevices         = "devices"          // one permanent document per device id
	ColVisitorSessions = "visitor_sessions" // raw session docs — pruned by retention
	ColAggDeviceDays   = "agg_device_days"  // permanent (device, day) markers
	ColAggVisitors     = "agg_visitors"     // permanent per-day visitor/session counters
	ColAggDims         = "agg_dims"         // permanent per-dimension daily session counters

	// Ask and the project's memory.
	ColQuestions   = "questions"    // questions asked and the answers written (models.Question)
	ColAppVersions = "app_versions" // first sighting of each app version (models.AppVersion)
	ColTimeline    = "timeline"     // what the team did (models.TimelineEntry)
	ColKnowledge   = "knowledge"    // what the team knows (models.KnowledgeEntry)
	ColPins        = "pins"         // dashboard cards (models.Pin)
	ColSources     = "sources"      // connected outside sources (models.GitHubSource)
)

// CollectedDataCollections lists every project collection that holds
// collected data — everything ingestion and the worker ever wrote, which
// is what a project's "Delete all collected data" removes. The project's
// apps are configuration and survive it; deleting the project removes
// them too (ProjectCollections). Modules own most of these collections,
// but their names are all declared above, so this one list stays complete
// by construction; the worker test TestDeleteCollectedDataLeavesOnlyConfiguration
// checks it against a database the full pipeline has written.
var CollectedDataCollections = []string{
	ColIncomingEvents,
	ColOccurrences, ColIncMarkers,
	ColEvents, ColProperties, ColAggDaily, ColAggVersion,
	ColUsers, ColAggUser,
	ColModels, ColEntities, ColAggEntity,
	ColDevices, ColVisitorSessions, ColAggDeviceDays, ColAggVisitors, ColAggDims,
	ColQuestions, ColAppVersions,
}

// ProjectConfigCollections are the project collections that are not
// collected data: what the team made (apps and keys, the dashboard, the
// connected sources) and what it remembers (the timeline and knowledge),
// plus the collections modules register with RegisterKeptCollections.
// "Delete all collected data" keeps them; deleting the project removes
// them.
var ProjectConfigCollections = []string{ColApps, ColTimeline, ColKnowledge, ColPins, ColSources}

// ProjectCollections is every project collection: the collected data plus
// the project's configuration and memory.
var ProjectCollections = append(append([]string{}, ProjectConfigCollections...), CollectedDataCollections...)

// RegisterKeptCollections adds a module's own project collections to
// ProjectConfigCollections, for a module whose collections hold what people
// wrote rather than what clients sent (the feedback module's requests and
// votes): they are reached through Data like every other project
// collection, "Delete all collected data" keeps them, and deleting the
// project removes them. A module calls it from its package's init, so the
// lists are complete before anything reads them, and the collections exist
// only in a binary that carries the module.
func RegisterKeptCollections(names ...string) {
	for _, n := range names {
		if platformCollections[n] || isProjectCollection(n) {
			panic("store: collection " + n + " is already registered")
		}
		ProjectConfigCollections = append(ProjectConfigCollections, n)
		ProjectCollections = append(ProjectCollections, n)
	}
}

var platformCollections = map[string]bool{
	ColConfig: true, ColAccounts: true, ColOrganizations: true, ColMemberships: true,
	ColProjects: true, ColSessions: true, ColCounters: true, ColTicks: true,
	ColSignInFailures: true, ColAIUsage: true, ColAccessTokens: true,
}

func isProjectCollection(name string) bool {
	for _, c := range ProjectCollections {
		if c == name {
			return true
		}
	}
	return false
}

// Store wraps the Mongo client and database.
type Store struct {
	Client *mongo.Client
	db     *mongo.Database

	// projects caches project documents for the per-request module gate
	// and the worker — refreshed every 30 s, the staleness contract every
	// settings save works within (a save invalidates its own process's
	// entry at once).
	projects projectCache
}

// Connect establishes the MongoDB connection and ensures indexes. The
// database is the one the URI names in its path, DefaultDatabase when it
// names none.
func Connect(ctx context.Context, uri string) (*Store, error) {
	return ConnectDB(ctx, uri, "")
}

// ConnectDB is Connect against an explicit database; an empty dbName lets
// the URI choose, which is what Connect does. Tests connect to a throwaway
// database they drop after.
func ConnectDB(ctx context.Context, uri, dbName string) (*Store, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}
	if err := client.Ping(ctx, nil); err != nil {
		return nil, err
	}
	if dbName == "" {
		named, err := uriDatabase(uri)
		if err != nil {
			return nil, err
		}
		dbName = named
		if dbName == "" {
			dbName = DefaultDatabase
		}
	}
	s := &Store{Client: client, db: client.Database(dbName)}
	if err := s.ensureIndexes(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Platform returns one of the platform's own collections. It panics on a
// project collection: those are reached through Data.
func (s *Store) Platform(col string) *mongo.Collection {
	if !platformCollections[col] {
		panic("store: " + col + " is not a platform collection")
	}
	return s.db.Collection(col)
}

// AllProjects returns a project collection across every project. Only the
// files access_test.go lists may call it: each is a place that must see
// every project at once, and says why where it calls.
func (s *Store) AllProjects(col string) *mongo.Collection {
	if !isProjectCollection(col) {
		panic("store: " + col + " is not a project collection")
	}
	return s.db.Collection(col)
}

// Database is the raw database, for index creation, database-wide
// statistics and tests. access_test.go lists the files allowed to call it.
func (s *Store) Database() *mongo.Database { return s.db }

// ErrNotPlatform is returned by CheckPlatform for a database this server
// cannot open.
var ErrNotPlatform = errors.New("this database belongs to a single-project Mixdive installation; " +
	"the multi-tenant server needs an empty database (point MONGODB_URI at a new one)")

// CheckPlatform refuses a configured database written by the
// single-project server. An empty database passes: the setup form
// creates the platform.
func (s *Store) CheckPlatform(ctx context.Context) error {
	cfg, err := s.GetConfiguration(ctx)
	if err == mongo.ErrNoDocuments {
		return nil
	}
	if err != nil {
		return err
	}
	if cfg.Schema != models.PlatformSchema {
		return ErrNotPlatform
	}
	return nil
}

// SeedBuiltinEvents upserts the given built-in events into one project, so
// login and sign_up exist with proper names before their first occurrence.
// Callers pass the seeds of the project's enabled modules
// (module.Registry.SeedEvents — the store cannot import the module
// package, so the list arrives resolved). Idempotent: a key that already
// auto-registered only gains the builtin mark, keeping whatever an admin
// has edited.
func (s *Store) SeedBuiltinEvents(ctx context.Context, sc Scope, events []models.BuiltinEvent) error {
	for _, b := range events {
		_, err := s.Data(sc).C(ColEvents).UpdateByID(ctx, sc.Id(b.Key),
			bson.M{
				"$setOnInsert": bson.M{
					"key":          b.Key,
					"display_name": b.DisplayName, "description": b.Description,
					// Hidden only on insert: an admin unhiding
					// session_end must not be overridden later.
					"hidden": b.Hidden,
				},
				"$set": bson.M{"builtin": true},
			}, options.Update().SetUpsert(true))
		if err != nil {
			return err
		}
	}
	return nil
}

// DeleteProjectData deletes every document of the given collections that
// belongs to the project — the storage half of "Delete all collected data"
// (CollectedDataCollections) and of deleting a project
// (ProjectCollections). Each collection is one server-side delete through
// the project's own scope; an interrupted run is simply run again.
func (s *Store) DeleteProjectData(ctx context.Context, sc Scope, cols []string) error {
	for _, col := range cols {
		if _, err := s.Data(sc).C(col).DeleteMany(ctx, bson.M{}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ensureIndexes(ctx context.Context) error {
	type idx struct {
		col  string
		keys bson.D
		opts *options.IndexOptions
	}
	unique := options.Index().SetUnique(true)
	list := []idx{
		// What is left in the queue is claimed oldest-first across every
		// project; ids are sorted UUIDs.
		{ColIncomingEvents, bson.D{{Key: "status", Value: 1}, {Key: "_id", Value: 1}}, nil},
		// One project's received log and its processing figures.
		{ColIncomingEvents, bson.D{{Key: ProjectField, Value: 1}, {Key: "_id", Value: -1}}, nil},
		{ColIncomingEvents, bson.D{{Key: ProjectField, Value: 1}, {Key: "status", Value: 1}, {Key: "processed_at", Value: -1}}, nil},
		// Queue pruning by age, across every project.
		{ColIncomingEvents, bson.D{{Key: "status", Value: 1}, {Key: "processed_at", Value: 1}}, nil},
		// An API key names exactly one app on the whole platform.
		{ColApps, bson.D{{Key: "api_key", Value: 1}}, unique},
		{ColApps, bson.D{{Key: ProjectField, Value: 1}, {Key: "created_at", Value: 1}}, nil},
		{ColAccounts, bson.D{{Key: "email", Value: 1}}, unique},
		{ColMemberships, bson.D{{Key: "account_id", Value: 1}, {Key: "org_id", Value: 1}}, unique},
		{ColMemberships, bson.D{{Key: "org_id", Value: 1}}, nil},
		{ColProjects, bson.D{{Key: "org_id", Value: 1}, {Key: "created_at", Value: 1}}, nil},
		// Retention pruning by age, per project — the core occurrence
		// index; every other index on module-owned reads is ensured by its
		// module's Indexes hook.
		{ColOccurrences, bson.D{{Key: ProjectField, Value: 1}, {Key: "timestamp", Value: 1}}, nil},
		{ColIncMarkers, bson.D{{Key: ProjectField, Value: 1}, {Key: "applied_at", Value: 1}}, nil},
		// Sessions expire server-side via a TTL index.
		{ColSessions, bson.D{{Key: "expires_at", Value: 1}}, options.Index().SetExpireAfterSeconds(0)},
		{ColSessions, bson.D{{Key: "account_id", Value: 1}}, nil},
		// Ask: the team's recent questions, newest first.
		{ColQuestions, bson.D{{Key: ProjectField, Value: 1}, {Key: "created_at", Value: -1}}, nil},
		// The project's memory, by time and by status.
		{ColTimeline, bson.D{{Key: ProjectField, Value: 1}, {Key: "at", Value: -1}}, nil},
		{ColTimeline, bson.D{{Key: ProjectField, Value: 1}, {Key: "status", Value: 1}}, nil},
		{ColKnowledge, bson.D{{Key: ProjectField, Value: 1}, {Key: "status", Value: 1}, {Key: "updated_at", Value: -1}}, nil},
		{ColPins, bson.D{{Key: ProjectField, Value: 1}, {Key: "position", Value: 1}}, nil},
		{ColAppVersions, bson.D{{Key: ProjectField, Value: 1}, {Key: "app_id", Value: 1}}, nil},
		// A personal token is found by its hash; an account lists its own.
		{ColAccessTokens, bson.D{{Key: "hash", Value: 1}}, unique},
		{ColAccessTokens, bson.D{{Key: "account_id", Value: 1}, {Key: "project_id", Value: 1}}, nil},
		// A failed-sign-in count goes when its window ends.
		{ColSignInFailures, bson.D{{Key: "expires_at", Value: 1}}, options.Index().SetExpireAfterSeconds(0)},
	}
	for _, i := range list {
		m := mongo.IndexModel{Keys: i.keys}
		if i.opts != nil {
			m.Options = i.opts
		}
		if _, err := s.db.Collection(i.col).Indexes().CreateOne(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// IsConfigured reports whether the setup form has run: the presence of the
// configuration document switches the server from setup mode to running
// mode.
func (s *Store) IsConfigured(ctx context.Context) (bool, error) {
	err := s.Platform(ColConfig).FindOne(ctx, bson.M{"_id": models.ConfigurationId}).Err()
	if err == mongo.ErrNoDocuments {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// GetConfiguration returns the platform configuration created by setup.
func (s *Store) GetConfiguration(ctx context.Context) (*models.Configuration, error) {
	var cfg models.Configuration
	err := s.Platform(ColConfig).FindOne(ctx, bson.M{"_id": models.ConfigurationId}).Decode(&cfg)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

// MaxIncIdLen caps a data_inc idempotency id (docs/ingest-api.md) — the
// item-id cap, shared by the two record write paths.
const MaxIncIdLen = 128

// ApplyDataInc adds a record's data_inc to a document's numeric fields
// under prefix, exactly once per incId (within its project): the marker
// insert only succeeds the first time, so a queue redelivery — or a client
// retry resending the same body — moves nothing twice. An increment without
// an id is applied unguarded, as the contract warns. Incrementing a field
// that holds a non-number is a Mongo write error, failing the item visibly.
// A storage primitive (the guard-first marker pattern of the occurrence
// dedup, with the same crash window), shared by the user-analytics and
// data-models modules.
func (s *Store) ApplyDataInc(ctx context.Context, sc Scope, col, docId, prefix string, inc map[string]float64, incId string) error {
	if len(inc) == 0 {
		return nil
	}
	data := s.Data(sc)
	// The marker id is client-supplied, so it is scoped like every other
	// client-supplied id: two projects retrying the same inc_id must each
	// apply their own increment.
	markerId := ""
	if id := strings.TrimSpace(incId); id != "" && len(id) <= MaxIncIdLen {
		markerId = sc.Id(id)
		_, err := data.C(ColIncMarkers).InsertOne(ctx, bson.M{
			"_id": markerId, "applied_at": time.Now().UTC(),
		})
		if mongo.IsDuplicateKeyError(err) {
			return nil // already applied — the merge half of the item was still refreshed
		}
		if err != nil {
			return err
		}
	}
	update := bson.M{}
	for k, v := range inc {
		update[prefix+k] = v
	}
	_, err := data.C(col).UpdateByID(ctx, docId, bson.M{"$inc": update})
	if err != nil && markerId != "" {
		// The increment did not happen, so the marker must not say it did:
		// the retry would find it, skip the $inc and settle the item as
		// processed with the increment silently lost. Without it the retry
		// tries again — and a field holding a non-number keeps failing until
		// the item gives up, visibly.
		_, _ = data.C(ColIncMarkers).DeleteOne(context.WithoutCancel(ctx), bson.M{"_id": markerId})
	}
	return err
}

// ---- projects ----

// projectCache memoizes project documents for 30 s.
type projectCache struct {
	mu sync.RWMutex
	m  map[string]cachedProject
}

type cachedProject struct {
	p  *models.Project
	at time.Time
}

// Project returns a project document, from a 30 s cache. A deleted project
// (or one being deleted) is reported as mongo.ErrNoDocuments, so every
// caller treats it as gone.
func (s *Store) Project(ctx context.Context, id string) (*models.Project, error) {
	if id == "" {
		return nil, mongo.ErrNoDocuments
	}
	s.projects.mu.RLock()
	e, ok := s.projects.m[id]
	s.projects.mu.RUnlock()
	if ok && time.Since(e.at) < 30*time.Second {
		if e.p == nil {
			return nil, mongo.ErrNoDocuments
		}
		return e.p, nil
	}
	p, err := s.FindProject(ctx, id)
	if err != nil && err != mongo.ErrNoDocuments {
		return nil, err
	}
	if p != nil && p.DeletingAt != nil {
		p = nil
	}
	s.projects.mu.Lock()
	if s.projects.m == nil {
		s.projects.m = map[string]cachedProject{}
	}
	s.projects.m[id] = cachedProject{p: p, at: time.Now()}
	s.projects.mu.Unlock()
	if p == nil {
		return nil, mongo.ErrNoDocuments
	}
	return p, nil
}

// InvalidateProject drops one project from the cache, so a save applies to
// this process at once (other instances catch up within 30 s).
func (s *Store) InvalidateProject(id string) {
	s.projects.mu.Lock()
	delete(s.projects.m, id)
	s.projects.mu.Unlock()
}

// FindProject reads one project document, uncached, whatever its state.
func (s *Store) FindProject(ctx context.Context, id string) (*models.Project, error) {
	var p models.Project
	if err := s.Platform(ColProjects).FindOne(ctx, bson.M{"_id": id}).Decode(&p); err != nil {
		return nil, err
	}
	return &p, nil
}

// ModuleDisabled reports whether a feature module is disabled in a
// project, from the 30 s project cache. Errors read as nothing disabled: a
// blinking database must not 404 every module screen.
func (s *Store) ModuleDisabled(ctx context.Context, sc Scope, key string) bool {
	p, err := s.Project(ctx, sc.ProjectId)
	if err != nil {
		return false
	}
	return !p.ModuleEnabled(key)
}
