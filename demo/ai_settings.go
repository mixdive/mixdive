package demo

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// The AI, MCP and source settings in the demo: no provider is connected
// (the answers are prepared), no token exists and none can be made, and the
// GitHub connection is shown as the sample company set it up, with nothing
// read from GitHub.

// AIStatus says Ask runs on prepared answers here.
func AIStatus() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, handlers.AIStatusJSON(nil, false, true))
	}
}

// ServerAIGet serves Settings → AI with nothing connected.
func ServerAIGet() gin.HandlerFunc {
	return func(c *gin.Context) {
		out := handlers.AISettingsJSON(nil, models.AIUsage{Id: time.Now().UTC().Format("2006-01")})
		out["demo"] = true
		c.JSON(http.StatusOK, out)
	}
}

// ServerMcpGet serves Settings → MCP access, switched off in the demo.
func ServerMcpGet() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"enabled": false, "groups": models.ToolGroups, "all_groups": models.ToolGroups,
			"proposals": true, "tokens_admins_only": false, "url": serverUrl + "/mcp",
			"tokens": []gin.H{}, "demo": true,
		})
	}
}

// McpTokensList serves "Connect AI tools" with no token and none to make.
func McpTokensList() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"enabled": false, "may_create": false, "url": serverUrl + "/mcp", "tokens": []gin.H{},
			"groups": models.ToolGroups, "proposals": true, "demo": true,
		})
	}
}

// SourcesGet serves Settings → Sources as the sample company set it up.
func SourcesGet() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		var g *models.GitHubSource
		if s.hasSample() {
			n := int64(0)
			for _, e := range s.timeline() {
				if e.Source == models.SourceGitHub {
					n++
				}
			}
			at := s.now.Add(-37 * time.Minute)
			g = &models.GitHubSource{
				Repos: []models.GitHubRepo{
					{Repo: "acme-store/ios-app", AppId: appIOS},
					{Repo: "acme-store/android-app", AppId: appAndroid},
				},
				LastSyncAt: &at, Imported: n,
			}
		}
		c.JSON(http.StatusOK, gin.H{"github": handlers.GitHubSourceJSON(g), "timeline_url": serverUrl + "/ingest/timeline"})
	}
}
