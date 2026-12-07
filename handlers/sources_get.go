package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/sources"
	"github.com/mixdive/mixdive/store"
)

// SourcesGet answers Settings → Sources: the GitHub releases connection
// (its token never, only whether one is saved) and where a deploy script
// sends timeline entries. The organization's owners and admins.
func SourcesGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		g, err := sources.Get(ctx, s, ProjectScope(c))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		cfg, err := s.GetConfiguration(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"github": GitHubSourceJSON(g), "timeline_url": ingestURL(cfg.ServerUrl, "/ingest/timeline")})
	}
}

// GitHubSourceJSON is the GitHub connection as the console shows it,
// shared with the demo.
func GitHubSourceJSON(g *models.GitHubSource) gin.H {
	out := gin.H{"connected": false, "token_set": false, "token_hint": "", "repos": []models.GitHubRepo{},
		"last_sync_at": nil, "last_error": "", "imported": 0}
	if g == nil {
		return out
	}
	repos := g.Repos
	if repos == nil {
		repos = []models.GitHubRepo{}
	}
	out["connected"] = len(repos) > 0
	out["token_set"] = g.Token != ""
	if len(g.Token) > 8 {
		out["token_hint"] = "…" + g.Token[len(g.Token)-4:]
	}
	out["repos"], out["last_sync_at"], out["last_error"], out["imported"] = repos, g.LastSyncAt, g.LastError, g.Imported
	return out
}

func ingestURL(serverUrl, path string) string {
	return serverUrl + path
}
