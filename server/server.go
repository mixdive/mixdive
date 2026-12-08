// Package server assembles the Gin router: API routes, ingestion routes,
// and the embedded React web application (single binary).
//
// Handlers live one-per-file in the handlers package; each is a constructor
// receiving its dependencies here and returning a gin.HandlerFunc.
package server

import (
	"context"
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/captcha"
	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/mcp"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/queue"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/update"
	"github.com/mixdive/mixdive/web"
	"github.com/mixdive/mixdive/worker"
)

// Options replace parts of the server for tests.
type Options struct {
	// Captcha replaces the Turnstile verifier.
	Captcha *captcha.Verifier
}

// New builds the HTTP handler — the whole server: there is no other
// process. reg is the feature-module registry: every module registers its
// own routes through it, each gated per request on its enabled state.
// Ingestion is never gated by modules — a disabled module's fields are
// accepted and ignored, so clients never break.
func New(s *store.Store, q *queue.Queue, reg *module.Registry, opts Options) *gin.Engine {
	// One release checker per process, owned here because nothing outside
	// the HTTP surface uses it: a check runs when Settings → Server is
	// opened and never on a schedule of its own.
	chk := update.New(s)
	// The requests mark deletions of projects and of collected data; the
	// minute tick finishes them.
	run := &platform.Runner{S: s, Reg: reg, Q: q}
	// The minute tick processes everything the ingest requests store.
	w := worker.New(s, q, reg)
	// The sign-in form's guard: the failed-sign-in limit, and the captcha
	// once an owner or admin turns it on.
	guard := &handlers.SignInGuard{S: s, Captcha: opts.Captcha}
	if guard.Captcha == nil {
		guard.Captcha = captcha.New()
	}
	// Ask writes at most this many answers at once in one process; more
	// are told to try again in a moment.
	askSlots := handlers.NewAskSlots(4)
	tick := func(ctx context.Context) (bool, error) {
		rep, err := w.Tick(ctx)
		return rep.Ran, err
	}
	r := gin.New()
	// Route on the raw path, then unescape the params: event keys, model
	// keys and entity ids are free-form client-supplied strings, and one
	// containing a slash would otherwise be decoded before routing and match
	// nothing (every row must reach its screen).
	r.UseRawPath = true
	r.UnescapePathValues = true
	// Host names a module serves on its own (a feedback portal on
	// feedback.example.com) go to that module before any route below, so
	// nothing of the console or the API answers on them.
	hosts := &module.Hosts{}
	r.Use(gin.Logger(), gin.Recovery(), hosts.Middleware())

	// Liveness and readiness at the root, for Cloud Run probes and compose
	// healthchecks: /health says the process runs, /ready says MongoDB
	// answers. Registered explicitly so the SPA fallback never swallows them.
	r.GET("/health", handlers.Health())
	r.GET("/ready", handlers.Ready(s))

	// Ingestion (API-key auth — docs/ingest-api.md): store, 202. The minute
	// tick processes what was stored.
	ingest := r.Group("/ingest", handlers.IngestCORS())
	{
		ingest.POST("/track", handlers.IngestTrack(s, q))
		ingest.POST("/event", handlers.IngestEvent(s, q))
		ingest.POST("/entity", handlers.IngestEntity(s, q))
		ingest.POST("/batch", handlers.IngestBatch(s, q))
		ingest.POST("/user", handlers.IngestUser(s, q))
		// A deploy script's or CI pipeline's timeline entry (backend keys).
		ingest.POST("/timeline", handlers.IngestTimeline(s, q))
		// Preflight for browser SDKs — IngestCORS answers and aborts.
		ingest.OPTIONS("/*any", func(*gin.Context) {})
	}

	// The Model Context Protocol for assistants (Claude Code, Claude
	// Desktop, Cursor), signed in with a personal access token: the same
	// tools as Ask, on this server's data.
	mcpSrv := mcp.New(s, reg)
	r.POST("/mcp", mcpSrv.Handle())
	r.GET("/mcp", mcp.MethodNotAllowed())
	r.DELETE("/mcp", mcp.MethodNotAllowed())

	// Public API: health, the minute tick, setup and sign-in.
	api := r.Group("/api")
	{
		api.GET("/health", handlers.Health())
		// Called once a minute by the installation's scheduler; public, and
		// harmless to call more often (handlers.Tick).
		api.POST("/tick", handlers.Tick(tick))
		api.GET("/setup/status", handlers.SetupStatus(s))
		// The reverse proxy asks here before obtaining a certificate for a
		// host name (compose.yaml's on-demand TLS), so HTTPS follows the
		// server URL from the setup form, and the names modules claim, with
		// nothing else to configure.
		api.GET("/tls/allow", handlers.TLSAllow(s, hosts.Claimed))
		api.POST("/setup", handlers.Setup(s, reg))
		api.POST("/auth/login", handlers.Login(s, guard))
		api.POST("/auth/logout", handlers.Logout(s))
	}

	// Signed in, before any project: the account, its organization and its
	// projects.
	session := api.Group("", handlers.RequireSession(s))
	{
		session.GET("/auth/me", handlers.Me(s))
		session.PATCH("/account", handlers.AccountUpdate(s))
		session.PUT("/account/last-project", handlers.AccountLastProject(s))
	}

	// The organization, for its members (RequireOrg checks membership).
	org := session.Group("/orgs/:orgId", handlers.RequireOrg(s))
	{
		org.GET("/members", handlers.OrgMembersList(s))
	}
	// Its owners and admins: the organization's name, its people and its
	// projects. Nobody signs up; this is where accounts come from.
	orgAdmin := org.Group("", handlers.RequireAdmin())
	{
		orgAdmin.PATCH("", handlers.OrgUpdate(s))
		orgAdmin.POST("/members", handlers.OrgMemberAdd(s))
		orgAdmin.PATCH("/members/:accountId", handlers.OrgMemberUpdate(s))
		orgAdmin.DELETE("/members/:accountId", handlers.OrgMemberRemove(s))
		orgAdmin.POST("/projects", handlers.ProjectsCreate(s, reg))
	}

	// The server's own settings (Settings → Server): the organization's
	// owners and admins. Everyone else gets the 404 an unknown path gets.
	srv := session.Group("/server", handlers.RequireServerAdmin(s))
	{
		srv.GET("", handlers.ServerGet(s, chk))
		srv.PUT("", handlers.ServerSave(s, guard))
		// The AI provider every project asks through, and how assistants
		// may reach /mcp.
		srv.GET("/ai", handlers.ServerAIGet(s))
		srv.PUT("/ai", handlers.ServerAISave(s))
		srv.POST("/ai/test", handlers.ServerAITest(s))
		srv.GET("/mcp", handlers.ServerMcpGet(s))
		srv.PUT("/mcp", handlers.ServerMcpSave(s))
		srv.DELETE("/mcp/tokens/:id", handlers.ServerMcpTokenDelete(s))
	}

	// One project, for the members of its organization. RequireProject
	// resolves the project from the request (X-Project-Id), checks the
	// account's membership and puts the project on the request, so every
	// handler below reaches only that project's data. Every analytics
	// screen's routes are registered by its own module further down.
	authed := session.Group("", handlers.RequireProject(s))
	{
		authed.GET("/project", handlers.ProjectGet(s))
		// The enabled-modules list drives the sidebar and route table.
		authed.GET("/modules", handlers.ModulesList(reg))

		// Ask: questions answered by the agent with this server's tools,
		// through the provider the organization connected.
		authed.GET("/ai/status", handlers.AIStatus(s))
		authed.GET("/home", handlers.Home(s))
		authed.POST("/ask", handlers.Ask(s, reg, askSlots))
		authed.GET("/questions", handlers.QuestionsList(s))
		authed.GET("/questions/:id", handlers.QuestionGet(s))
		authed.DELETE("/questions/:id", handlers.QuestionDelete(s))
		// The project's memory: what the team did and what it knows.
		// Every member writes it; the AI only proposes.
		authed.GET("/timeline", handlers.TimelineList(s))
		authed.POST("/timeline", handlers.TimelineCreate(s))
		authed.PATCH("/timeline/:id", handlers.TimelineUpdate(s))
		authed.DELETE("/timeline/:id", handlers.TimelineDelete(s))
		authed.GET("/knowledge", handlers.KnowledgeList(s))
		authed.POST("/knowledge", handlers.KnowledgeCreate(s))
		authed.PATCH("/knowledge/:id", handlers.KnowledgeUpdate(s))
		authed.DELETE("/knowledge/:id", handlers.KnowledgeDelete(s))
		// The dashboard: pinned evidence cards, re-run on every view.
		authed.GET("/dashboard", handlers.Dashboard(s, reg))
		authed.POST("/pins", handlers.PinCreate(s, reg))
		authed.PUT("/pins/order", handlers.PinsOrder(s))
		authed.DELETE("/pins/:id", handlers.PinDelete(s))
		// The signed-in account's own tokens for /mcp.
		authed.GET("/mcp/tokens", handlers.McpTokensList(s))
		authed.POST("/mcp/tokens", handlers.McpTokenCreate(s))
		authed.DELETE("/mcp/tokens/:id", handlers.McpTokenDelete(s))
	}

	// The project's settings: the organization's owners and admins only.
	admin := authed.Group("", handlers.RequireAdmin())
	{
		admin.DELETE("/project", handlers.ProjectDelete(run))
		admin.GET("/settings/general", handlers.SettingsGeneralGet(s))
		admin.PUT("/settings/general", handlers.SettingsGeneralSave(s))
		admin.PUT("/settings/modules", handlers.SettingsModulesSave(reg, s))
		admin.GET("/settings/apps", handlers.AppsList(s))
		admin.POST("/settings/apps", handlers.AppsCreate(s))
		admin.PATCH("/settings/apps/:id", handlers.AppsUpdate(s))
		admin.GET("/settings/apps/:id/key", handlers.AppsKey(s))
		admin.POST("/settings/apps/:id/rotate", handlers.AppsRotate(s))
		admin.GET("/settings/storage", handlers.StorageStats(s))
		admin.POST("/settings/data/delete", handlers.SettingsDataDelete(run))
		admin.GET("/queue/stats", handlers.QueueStats(q))
		admin.GET("/queue/failed", handlers.QueueFailed(s))
		admin.GET("/queue/log", handlers.QueueLog(s))
		// Connected sources: GitHub releases onto the timeline.
		admin.GET("/settings/sources", handlers.SourcesGet(s))
		admin.PUT("/settings/sources/github", handlers.SourcesGitHubSave(s))
		admin.POST("/settings/sources/github/sync", handlers.SourcesGitHubSync(s))
		admin.DELETE("/settings/sources/github", handlers.SourcesGitHubDelete(s))
	}

	// Every module registers its own routes, each behind its
	// gate: a disabled module's routes answer 404 "module disabled"
	// without a restart.
	for _, m := range reg.All() {
		if m.Routes == nil {
			continue
		}
		m.Routes(module.RouteDeps{
			Authed: authed, Admin: admin, Public: r, Hosts: hosts,
			Gate:  handlers.RequireModule(s, m.Key),
			Store: s, Reg: reg,
		})
	}

	// Embedded web application (React + Vite, served from the binary).
	r.NoRoute(SPAFallback())

	return r
}

// SPAFallback serves the embedded web application (React + Vite) for every
// route nothing else claimed: the asset if it exists, otherwise index.html —
// unknown /api and /ingest paths stay JSON 404s.
func SPAFallback() gin.HandlerFunc {
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(dist))
	// A binary built before the console (`cd web && npm run build`) embeds
	// only web/dist/.gitkeep; say so instead of listing an empty directory.
	_, built := fs.Stat(dist, "index.html")
	return func(c *gin.Context) {
		p := c.Request.URL.Path
		if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/ingest/") {
			handlers.NotFound(c)
			return
		}
		if built != nil {
			c.String(http.StatusServiceUnavailable,
				"This Mixdive binary was built without its console. Run `npm run build` in web/, then build the server again.\n")
			return
		}
		// SPA fallback: serve the asset if it exists, otherwise index.html.
		if _, err := fs.Stat(dist, strings.TrimPrefix(p, "/")); err != nil && p != "/" {
			c.Request.URL.Path = "/"
		}
		fileServer.ServeHTTP(c.Writer, c.Request)
	}
}
