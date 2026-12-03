// Package handlers contains one HTTP handler per file, each a constructor
// that receives its dependencies from the caller (server/server.go) and
// returns a gin.HandlerFunc.
//
// Route map (docs/ingest-api.md is the wire contract for everything under
// /ingest; an API key decides the project its traffic belongs to):
//
//	POST    /ingest/track|event|entity|batch|user   (ingest_*.go — store, 202)
//	OPTIONS /ingest/*           IngestCORS    (ingest_cors.go)
//	GET     /health, /api/health  Health      (health.go — liveness)
//	POST    /api/tick           Tick          (tick.go — the minute tick, called by the installation's scheduler)
//	GET     /ready              Ready         (ready.go — readiness: MongoDB ping)
//	GET     /api/setup/status   SetupStatus   (setup_status.go — configured, server URL, captcha site key)
//	POST    /api/setup          Setup         (setup.go — fresh install: the organization, its first project, the server URL, the first owner)
//	GET     /api/tls/allow      TLSAllow      (tls_allow.go — the reverse proxy asks before getting a certificate)
//	POST    /api/auth/login     Login         (login.go — the failed-sign-in limit, the captcha when it is on; sign_in_guard.go)
//	POST    /api/auth/logout    Logout        (logout.go)
//
// Signed in (RequireSession — require_session.go), before any project:
//
//	GET     /api/auth/me                 Me                 (me.go — the account, its organization and its projects)
//	PATCH   /api/account                 AccountUpdate      (account_update.go — own name, own password)
//	PUT     /api/account/last-project    AccountLastProject (account_last_project.go)
//
// The organization (RequireOrg — require_org.go — checks membership; 404
// otherwise), its members:
//
//	GET     /api/orgs/:orgId/members                OrgMembersList  (org_members_list.go)
//
// and its owners and admins (RequireAdmin — require_admin.go):
//
//	PATCH   /api/orgs/:orgId                        OrgUpdate       (org_update.go — rename)
//	POST    /api/orgs/:orgId/members                OrgMemberAdd    (org_member_add.go — a new account with a first password)
//	PATCH   /api/orgs/:orgId/members/:accountId     OrgMemberUpdate (org_member_update.go — role, new password)
//	DELETE  /api/orgs/:orgId/members/:accountId     OrgMemberRemove (org_member_remove.go — deletes the account)
//	POST    /api/orgs/:orgId/projects               ProjectsCreate  (projects_create.go)
//
// The server's own settings, for the organization's owners and admins
// (RequireServerAdmin — require_server_admin.go; 404 for anyone else):
//
//	GET     /api/server                  ServerGet          (server_get.go — settings, totals, disk, version, new-version check)
//	PUT     /api/server                  ServerSave         (server_save.go — server URL, update check, captcha)
//
// One project (RequireProject — project_scope.go — reads X-Project-Id and
// checks the account is a member of the project's organization; 404
// otherwise). Handlers reach the project's data only through Data(c, s):
//
//	GET     /api/project        ProjectGet    (project_get.go)
//	GET     /api/modules        ModulesList   (modules_list.go)
//
// Every analytics route is registered by its own module, each behind its
// RequireModule gate (a disabled module's routes answer 404 "module
// disabled"; ingestion is never gated):
//
//	modules/events   — GET /api/events, /events/log, /events/:key/report,
//	                   /events/:key/log, /events/:key/properties, PUT …/favorite;
//	                   admin PATCH /api/events/:key (+ /properties/:prop)
//	modules/users    — GET /api/users, /api/users/:id; admin DELETE /api/users/:id
//	modules/entities — GET /api/models, /models/:key/report,
//	                   /models/:key/entities/:id; admin PATCH /api/models/:key
//	modules/webstats — GET /api/reports/visitors|pages|technology
//
// The project's settings, for its organization's owners and admins
// (RequireAdmin):
//
//	DELETE /api/project                  ProjectDelete          (project_delete.go — name repeated)
//	GET    /api/settings/general         SettingsGeneralGet     (settings_general_get.go)
//	PUT    /api/settings/general         SettingsGeneralSave    (settings_general_save.go — name, retention)
//	PUT    /api/settings/modules         SettingsModulesSave    (settings_modules_save.go)
//	GET    /api/settings/apps            AppsList               (apps_list.go)
//	POST   /api/settings/apps            AppsCreate             (apps_create.go)
//	PATCH  /api/settings/apps/:id        AppsUpdate             (apps_update.go)
//	GET    /api/settings/apps/:id/key    AppsKey                (apps_key.go — the full key, for Show key)
//	POST   /api/settings/apps/:id/rotate AppsRotate             (apps_rotate.go)
//	GET    /api/settings/storage         StorageStats           (storage_stats.go — the project's share)
//	POST   /api/settings/data/delete     SettingsDataDelete     (settings_data_delete.go — the project's collected data, by the next tick)
//	GET    /api/queue/stats              QueueStats             (queue_stats.go)
//	GET    /api/queue/failed             QueueFailed            (queue_failed.go)
//	GET    /api/queue/log                QueueLog               (queue_log.go — the project's last 100 received items)
package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
	"golang.org/x/crypto/bcrypt"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
)

// SessionCookie is the name of the console's session cookie.
const SessionCookie = "mixdive_session"

// sessionTTL is how long a login lasts; sessions renew while in use.
const sessionTTL = 30 * 24 * time.Hour

// ctxUser is the gin context key RequireSession stores the account under.
const ctxUser = "mixdive_account"

// NewToken returns n random bytes hex-encoded — for session tokens and API
// keys, which must be unguessable (unlike UUIDv7 document ids).
func NewToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand failure is unrecoverable
	}
	return hex.EncodeToString(b)
}

// NewAPIKey generates an app API key: "mx_" + 32 hex chars.
func NewAPIKey() string {
	return "mx_" + NewToken(16)
}

// MaskAPIKey renders a key for lists: bullets + last 4 chars. The full key
// is returned only by creation, rotation and AppsKey.
func MaskAPIKey(key string) string {
	if len(key) < 8 {
		return "mx_••••••••••"
	}
	return "mx_••••••••••" + key[len(key)-4:]
}

// CurrentUser returns the account RequireSession authenticated, or nil.
func CurrentUser(c *gin.Context) *models.Account {
	if v, ok := c.Get(ctxUser); ok {
		if u, ok := v.(*models.Account); ok {
			return u
		}
	}
	return nil
}

// NotFound answers the JSON 404 an unknown /api or /ingest path gets
// (server.SPAFallback).
func NotFound(c *gin.Context) {
	c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
}

// ---- app version ----

// maxAppVersionLen caps the X-App-Version header. Longer values are
// truncated, never rejected — a version string is telemetry, not identity.
const maxAppVersionLen = 64

// appVersion reads the optional client app version from the request.
func appVersion(c *gin.Context) string {
	v := strings.TrimSpace(c.GetHeader("X-App-Version"))
	if len(v) > maxAppVersionLen {
		v = v[:maxAppVersionLen]
	}
	return v
}

// maxCapturedHeader caps the User-Agent and Accept-Language copies stamped
// onto queue items — telemetry, truncation is fine (unlike ids).
const maxCapturedHeader = 256

// MaxBodyBytes caps the size of one ingestion request (32 KB) and is
// checked before anything is parsed, so an oversized payload costs the
// server one read and a 413. It is a compile-time limit, not a setting:
// the wire contract states one number, and a client that has to discover a
// per-installation cap cannot batch confidently.
const MaxBodyBytes int64 = 32 * 1024

// Trusted proxy headers geography is read from.
// Mixdive never reads the client IP and never resolves one — country and
// city arrive only if something in front of the server puts them here.
// Two names are recognized per field, first non-empty wins: the header
// Cloudflare adds by itself, and a Mixdive-specific name any other proxy
// (a Google Cloud load balancer's custom header, an nginx GeoIP map, a
// Caddy directive) can be told to set.
//
// These are trusted by definition, so the proxy must *overwrite* them
// rather than pass a client's copy through. Nothing displays country or
// city today; both are stored on the session.
const (
	headerCountryCloudflare = "CF-IPCountry"
	headerCountry           = "X-Mixdive-Country"
	headerCity              = "X-Mixdive-City"
)

// firstHeader returns the first non-empty value among the named headers,
// trimmed and truncated to max.
func firstHeader(c *gin.Context, max int, names ...string) string {
	for _, n := range names {
		if v := capHeader(c.GetHeader(n), max); v != "" {
			return v
		}
	}
	return ""
}

// capHeader trims and truncates one captured header value.
func capHeader(v string, max int) string {
	v = strings.TrimSpace(v)
	if len(v) > max {
		v = v[:max]
	}
	return v
}

// requestMeta captures the request-scoped context every ingest call stamps
// onto its queue items: cheap string copies only, nothing parsed. Geography
// comes from the trusted proxy headers above; the client IP is never read.
func requestMeta(c *gin.Context) queue.Meta {
	return queue.Meta{
		AppVersion:     appVersion(c),
		UserAgent:      capHeader(c.Request.UserAgent(), maxCapturedHeader),
		AcceptLanguage: capHeader(c.GetHeader("Accept-Language"), maxCapturedHeader),
		GeoCountry:     firstHeader(c, 8, headerCountryCloudflare, headerCountry),
		GeoCity:        firstHeader(c, 64, headerCity),
	}
}

// createSession issues a session for the account and sets the cookie.
func createSession(c *gin.Context, s *store.Store, accountId string) error {
	now := time.Now().UTC()
	sess := models.Session{
		Id:        NewToken(32),
		AccountId: accountId,
		CreatedAt: now,
		ExpiresAt: now.Add(sessionTTL),
	}
	if _, err := s.Platform(store.ColSessions).InsertOne(c.Request.Context(), sess); err != nil {
		return err
	}
	SetSessionCookie(c, sess.Id, int(sessionTTL.Seconds()))
	return nil
}

// minPasswordLen is the shortest console password accepted anywhere.
const minPasswordLen = 8

// hashPassword hashes a console password with bcrypt.
func hashPassword(pw string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(hash), err
}

// normalizeEmail is how an email is stored and matched: trimmed, lowercase.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// SetSessionCookie writes the session cookie: HttpOnly, SameSite=Lax, and
// Secure whenever the browser reached us over TLS. Self-hosted
// installations are often plain http inside a private network, so the flag
// follows the request instead of being set unconditionally.
func SetSessionCookie(c *gin.Context, value string, maxAge int) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(SessionCookie, value, maxAge, "/", "", RequestIsHTTPS(c), true)
}

// RequestIsHTTPS reports how the browser reached this request, TLS
// terminated by a proxy included. Mixdive sits behind one in most
// deployments (the bundled Caddy, Cloud Run, whatever already fronts your
// services), and there c.Request.TLS is nil on a connection the browser
// made over https — reading it alone would leave every session cookie
// without its Secure flag. A client that sets the header itself while talking plain
// http only manages to get a cookie its own browser will then refuse to
// send back.
func RequestIsHTTPS(c *gin.Context) bool {
	if c.Request.TLS != nil {
		return true
	}
	proto := c.GetHeader("X-Forwarded-Proto")
	// A chain of proxies appends: the first hop is the browser's.
	if i := strings.IndexByte(proto, ','); i >= 0 {
		proto = proto[:i]
	}
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

// AccountJSON is the account shape returned to the web app — never the
// hash.
func AccountJSON(a *models.Account) gin.H {
	return gin.H{
		"id": a.Id, "name": a.Name, "email": a.Email, "active": a.Active,
	}
}

// Data is the current request's project data: the project RequireProject
// resolved from the request and the signed-in account's membership. On a
// route without RequireProject it panics (store.Data refuses the zero
// scope), which gin's recovery turns into a 500 — never into another
// project's data.
func Data(c *gin.Context, s *store.Store) *store.ProjectData {
	return s.Data(ProjectScope(c))
}

// RangeStart returns the UTC start of a days-long range ending today,
// aligned to day boundaries (all analytics bucket by UTC day).
func RangeStart(days int) time.Time {
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -(days - 1))
}

// ClampDays normalizes the ?days= query to the ranges the UI offers.
func ClampDays(c *gin.Context) int {
	switch c.Query("days") {
	case "7":
		return 7
	case "90":
		return 90
	default:
		return 30
	}
}

// DayKey formats a timestamp as its UTC day bucket key ("2006-01-02"),
// the key format agg_daily uses.
func DayKey(t time.Time) string {
	return t.UTC().Format("2006-01-02")
}

// EscapeRegex quotes user input used inside a case-insensitive $regex.
func EscapeRegex(q string) string {
	return regexp.QuoteMeta(q)
}

// resolveApp authenticates an ingestion call by API key.
// Returns nil after writing a 401 when the key is missing, unknown,
// revoked, or belongs to a project being deleted. The returned app carries
// the project its traffic belongs to (models.Project), which the queue
// stamps onto every item it enqueues.
func resolveApp(s *store.Store, c *gin.Context) *models.App {
	key := c.GetHeader("X-Api-Key")
	if key == "" {
		key = c.Query("api_key")
	}
	if key == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing API key"})
		return nil
	}
	var app models.App
	// Across every project: an API key is unique on the whole platform,
	// and the key is what decides the project.
	err := s.AllProjects(store.ColApps).FindOne(c.Request.Context(),
		bson.M{"api_key": key, "active": true}).Decode(&app)
	if err == nil {
		_, err = s.Project(c.Request.Context(), app.ProjectId)
	}
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unknown or revoked API key"})
		return nil
	}
	return &app
}

// accept is the shared tail of every ingest endpoint: store the request's
// items in the queue and nothing else. Processing is the minute tick's, so
// receiving costs one insert however far behind processing is. It writes
// the 503 itself and returns false when storing failed.
func accept(c *gin.Context, q *queue.Queue, kind string, app *models.App, meta queue.Meta, bodies [][]byte) bool {
	if _, err := q.EnqueueBatch(c.Request.Context(), kind, app, meta, bodies); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "queue unavailable"})
		return false
	}
	return true
}

// enqueue is the shared single-item ingestion path: key check, size check,
// then accept.
func enqueue(s *store.Store, q *queue.Queue, kind string) gin.HandlerFunc {
	return func(c *gin.Context) {
		app := resolveApp(s, c)
		if app == nil {
			return
		}
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, MaxBodyBytes+1))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unreadable body"})
			return
		}
		if int64(len(body)) > MaxBodyBytes {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "payload too large"})
			return
		}
		if !accept(c, q, kind, app, requestMeta(c), [][]byte{body}) {
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"queued": true})
	}
}

// ---- shared read helpers (aggregates) ----

// DayRangeFilter is the agg_daily day filter for [start, end); zero end
// means no upper bound. Day keys ("2006-01-02") compare lexicographically.
func DayRangeFilter(start, end time.Time) bson.M {
	f := bson.M{"$gte": DayKey(start)}
	if !end.IsZero() {
		f["$lt"] = DayKey(end)
	}
	return f
}

// SumByEvent sums agg_daily counts per event key over [start, end).
// keys nil means all events; otherwise an $in filter.
func SumByEvent(c *gin.Context, s *store.Store, start, end time.Time, keys []string) (map[string]int64, error) {
	match := bson.M{"day": DayRangeFilter(start, end)}
	if keys != nil {
		match["event_key"] = bson.M{"$in": keys}
	}
	cur, err := Data(c, s).C(store.ColAggDaily).Aggregate(c.Request.Context(), []bson.M{
		{"$match": match},
		{"$group": bson.M{"_id": "$event_key", "v": bson.M{"$sum": "$count"}}},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Id string `bson:"_id"`
		V  int64  `bson:"v"`
	}
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, r := range rows {
		out[r.Id] = r.V
	}
	return out, nil
}

// SeriesByDay returns a zero-filled per-day series over the last `days`
// days from agg_daily, optionally filtered to the given event keys.
func SeriesByDay(c *gin.Context, s *store.Store, days int, keys []string) ([]gin.H, error) {
	start := RangeStart(days)
	match := bson.M{"day": DayRangeFilter(start, time.Time{})}
	if keys != nil {
		match["event_key"] = bson.M{"$in": keys}
	}
	cur, err := Data(c, s).C(store.ColAggDaily).Aggregate(c.Request.Context(), []bson.M{
		{"$match": match},
		{"$group": bson.M{"_id": "$day", "v": bson.M{"$sum": "$count"}}},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Id string `bson:"_id"`
		V  int64  `bson:"v"`
	}
	if err := cur.All(c.Request.Context(), &rows); err != nil {
		return nil, err
	}
	byDay := make(map[string]int64, len(rows))
	for _, r := range rows {
		byDay[r.Id] = r.V
	}
	series := make([]gin.H, 0, days)
	for i := 0; i < days; i++ {
		d := start.AddDate(0, 0, i)
		series = append(series, gin.H{"date": DayKey(d), "v": byDay[DayKey(d)]})
	}
	return series, nil
}

// UserDisplayNames resolves raw user ids to what a user list shows of them:
// name, username and profile photo (read through models.PictureURL).
// Missing profiles simply stay absent.
func UserDisplayNames(c *gin.Context, s *store.Store, ids []string) map[string]models.User {
	out := make(map[string]models.User, len(ids))
	if len(ids) == 0 {
		return out
	}
	cur, err := Data(c, s).C(store.ColUsers).Find(c.Request.Context(),
		bson.M{"_id": bson.M{"$in": ProjectScope(c).Ids(ids)}},
		options.Find().SetProjection(bson.M{"user_id": 1, "name": 1, "username": 1, "picture": 1}))
	if err != nil {
		return out
	}
	var us []models.User
	if cur.All(c.Request.Context(), &us) != nil {
		return out
	}
	for i := range us {
		out[us[i].UserId] = us[i]
	}
	return out
}

// EventDisplayNames resolves raw event keys to their panel display names,
// falling back to the raw key for anything not registered.
func EventDisplayNames(c *gin.Context, s *store.Store, keys []string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = k
	}
	if len(keys) == 0 {
		return out
	}
	cur, err := Data(c, s).C(store.ColEvents).Find(c.Request.Context(),
		bson.M{"_id": bson.M{"$in": ProjectScope(c).Ids(keys)}},
		options.Find().SetProjection(bson.M{"key": 1, "display_name": 1}))
	if err != nil {
		return out
	}
	var evs []models.Event
	if cur.All(c.Request.Context(), &evs) != nil {
		return out
	}
	for i := range evs {
		if evs[i].DisplayName != "" {
			out[evs[i].Key] = evs[i].DisplayName
		}
	}
	return out
}

// ModelDisplayNames resolves model keys to display names, falling back to
// the key itself — EventDisplayNames' twin for data models. A nil keys
// slice resolves every registered model, which is what a model picker
// needs.
func ModelDisplayNames(c *gin.Context, s *store.Store, keys []string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = k
	}
	filter := bson.M{}
	if keys != nil {
		if len(keys) == 0 {
			return out
		}
		filter = bson.M{"_id": bson.M{"$in": ProjectScope(c).Ids(keys)}}
	}
	cur, err := Data(c, s).C(store.ColModels).Find(c.Request.Context(), filter,
		options.Find().SetProjection(bson.M{"key": 1, "display_name": 1}))
	if err != nil {
		return out
	}
	var ms []models.EntityModel
	if cur.All(c.Request.Context(), &ms) != nil {
		return out
	}
	for i := range ms {
		name := ms[i].DisplayName
		if name == "" {
			name = ms[i].Key
		}
		out[ms[i].Key] = name
	}
	return out
}

// EntityMeta is what a relation row shows about a record it names: a human
// label when the record's data has one, and when the record was last
// active.
type EntityMeta struct {
	Label    string
	LastSeen time.Time
}

// EntityLabel picks a record's human label from its merged data: the
// "name" field, else "title" — the two keys that say what a thing is
// called. Empty when neither is a non-empty string; screens then show the
// id alone.
func EntityLabel(data map[string]any) string {
	for _, k := range []string{"name", "title"} {
		if v, ok := data[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// EntityMetas resolves records to their label and last activity, keyed by
// models.EntityId(model, id). A record missing from the result does not
// exist (references always materialize, so that is rare: a document
// removed by hand).
func EntityMetas(c *gin.Context, s *store.Store, refs []models.ModelRef) map[string]EntityMeta {
	out := make(map[string]EntityMeta, len(refs))
	if len(refs) == 0 {
		return out
	}
	sc := ProjectScope(c)
	ids := make([]string, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, sc.Id(models.EntityId(r.Model, r.Id)))
	}
	cur, err := Data(c, s).C(store.ColEntities).Find(c.Request.Context(),
		bson.M{"_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{
			"model_key": 1, "entity_id": 1, "last_seen": 1, "data.name": 1, "data.title": 1,
		}))
	if err != nil {
		return out
	}
	var ents []models.Entity
	if cur.All(c.Request.Context(), &ents) != nil {
		return out
	}
	for i := range ents {
		out[models.EntityId(ents[i].ModelKey, ents[i].EntityId)] = EntityMeta{
			Label: EntityLabel(ents[i].Data), LastSeen: ents[i].LastSeen,
		}
	}
	return out
}

// AppDisplayNames resolves app ids to names, naming revoked-and-removed apps
// so a breakdown never renders a bare id.
func AppDisplayNames(c *gin.Context, s *store.Store, ids []string) map[string]string {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		out[id] = "deleted app"
	}
	if len(ids) == 0 {
		return out
	}
	cur, err := Data(c, s).C(store.ColApps).Find(c.Request.Context(),
		bson.M{"_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{"name": 1}))
	if err != nil {
		return out
	}
	var apps []models.App
	if cur.All(c.Request.Context(), &apps) != nil {
		return out
	}
	for _, a := range apps {
		out[a.Id] = a.Name
	}
	return out
}

// EntityRowJSON is the entity shape shared by the model screen's table, the
// entity detail header and the user detail's related records — a
// cross-module read shape, which is why it lives in the shared HTTP layer.
func EntityRowJSON(e *models.Entity) gin.H {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	users := make([]gin.H, 0, len(e.Users))
	for _, u := range e.Users {
		users = append(users, gin.H{"id": u.Id, "role": models.ActorRole(u.Role)})
	}
	return gin.H{
		"id": e.EntityId, "model": e.ModelKey, "data": data, "users": users,
		"occurrences": e.Occurrences, "first_seen": e.FirstSeen, "last_seen": e.LastSeen,
	}
}

// maxServerUrlLen bounds the configured server URL — an address, not a
// document.
const maxServerUrlLen = 512

// ServerUrl normalizes the address clients reach the platform at
// (Configuration.ServerUrl — asked by the setup form, edited under
// Settings → Server): trimmed, http or https only, a host, optionally a
// path prefix, no query or fragment, no trailing slash — so every snippet
// built on it can append "/ingest/…" verbatim.
func ServerUrl(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("server URL is required")
	}
	if len(raw) > maxServerUrlLen {
		return "", errors.New("server URL is too long")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("server URL is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("server URL must start with http:// or https://")
	}
	if u.Host == "" || u.User != nil {
		return "", errors.New("server URL must name a host, without credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", errors.New("server URL must not carry a query or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = ""
	return u.String(), nil
}
