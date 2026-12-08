package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/mcp"
	"github.com/mixdive/mixdive/module"
)

// Server builds demo mode's HTTP handler: production's route map
// (server.New), every read served from the sample's snapshot, every write
// refused (ReadOnly), and the same embedded console. reg is the module
// registry built without a store: the demo reads only its metadata.
func Server(reg *module.Registry, src *Source) *gin.Engine {
	r := gin.New()
	r.UseRawPath = true
	r.UnescapePathValues = true
	r.Use(gin.Logger(), gin.Recovery(), ReadOnly())

	r.GET("/health", handlers.Health())
	r.GET("/ready", Ready())

	// Ingestion is a write, so ReadOnly refuses it; the preflight still
	// answers, so a tag pointed here fails visibly, not silently.
	r.Group("/ingest", handlers.IngestCORS()).OPTIONS("/*any", func(*gin.Context) {})

	auth := newAuth(src)
	api := r.Group("/api")
	{
		api.GET("/health", handlers.Health())
		api.GET("/setup/status", SetupStatus(src))
		// The server URL belongs to the fictional company: the proxy may
		// never ask a certificate authority for it.
		api.GET("/tls/allow", func(c *gin.Context) { c.Status(http.StatusForbidden) })
		api.POST("/auth/login", auth.Login())
		api.POST("/auth/logout", auth.Logout())
	}

	session := api.Group("", auth.RequireSession())
	session.GET("/auth/me", Me(src))
	session.Group("/orgs/:orgId", requireOrg(src)).GET("/members", OrgMembersList(src))
	srv := session.Group("/server", requireServerAdmin())
	srv.GET("", ServerGet(src))
	srv.GET("/ai", ServerAIGet())
	srv.GET("/mcp", ServerMcpGet())

	authed := session.Group("", requireProject(src))
	authed.GET("/project", ProjectGet(src))
	authed.GET("/modules", ModulesList(reg))
	// Ask on prepared answers, and the sample company's memory and
	// dashboard.
	authed.GET("/ai/status", AIStatus())
	authed.GET("/home", Home())
	authed.POST("/ask", Ask())
	authed.GET("/questions", QuestionsList())
	authed.GET("/questions/:id", QuestionGet())
	authed.GET("/timeline", TimelineList())
	authed.GET("/knowledge", KnowledgeList())
	authed.GET("/dashboard", Dashboard())
	authed.GET("/mcp/tokens", McpTokensList())

	admin := authed.Group("", requireAdmin())
	{
		admin.GET("/settings/general", SettingsGeneralGet(src))
		admin.GET("/settings/apps", AppsList(src))
		admin.GET("/settings/apps/:id/key", AppsKey(src))
		admin.GET("/settings/storage", StorageStats())
		admin.GET("/queue/stats", QueueStats())
		admin.GET("/queue/failed", QueueFailed())
		admin.GET("/queue/log", QueueLog())
		admin.GET("/settings/sources", SourcesGet())
	}

	ev := requireModule(module.KeyEvents)
	authed.GET("/events", ev, EventsList())
	authed.GET("/events/log", ev, EventsLog())
	authed.GET("/events/:key/report", ev, EventReport())
	authed.GET("/events/:key/log", ev, EventLog())
	authed.GET("/events/:key/properties", ev, EventProperties())

	us := requireModule(module.KeyUsers)
	authed.GET("/users", us, UsersList())
	authed.GET("/users/:id", us, UserDetail())

	en := requireModule(module.KeyEntities)
	authed.GET("/models", en, ModelsList())
	authed.GET("/models/:key/report", en, ModelReport())
	authed.GET("/models/:key/entities/:id", en, EntityDetail())

	web := requireModule(module.KeyWeb)
	authed.GET("/reports/visitors", web, VisitorsReport())
	authed.GET("/reports/pages", web, PagesReport())
	authed.GET("/reports/technology", web, TechnologyReport())

	// A module that brings its own sample serves it here, beside the
	// sample company's people.
	for _, m := range reg.All() {
		if m.Demo == nil {
			continue
		}
		m.Demo(module.DemoDeps{
			Authed: authed, Admin: admin, Public: r,
			Gate:          requireModule(m.Key),
			ProjectId:     func(c *gin.Context) string { return currentProject(c).Id },
			SampleProject: storeProjectId,
			People:        func() []module.DemoPerson { return src.people() },
			Photo:         pictureURL,
			ServerUrl:     src.Dataset().ServerUrl,
		})
	}

	// The sample users' drawn photos, and the title, description and image
	// a link to the demo unfurls with.
	r.GET(avatarPrefix+":file", Avatar())
	r.GET(PreviewPath, Preview())
	r.HEAD(PreviewPath, Preview()) // some crawlers check the image before fetching it
	// No assistant reaches a demo over MCP: POST is refused as a write, GET
	// answers as on a real server.
	r.GET("/mcp", mcp.MethodNotAllowed())
	r.NoRoute(SPAFallback())
	return r
}

// Ready is the demo's readiness probe: there is no database to wait for,
// so a running demo is ready.
func Ready() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ready": true, "demo": true})
	}
}
