package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// McpTokensList answers "Connect AI tools": the signed-in account's own
// tokens for this project (never a token itself), the address assistants
// connect to, and whether this account may make tokens. Any member.
func McpTokensList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		m, err := s.GetMCPSettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		cfg, err := s.GetConfiguration(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		cur, err := s.Platform(store.ColAccessTokens).Find(ctx,
			bson.M{"account_id": CurrentUser(c).Id, "project_id": CurrentProject(c).Id},
			options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var list []models.AccessToken
		if err := cur.All(ctx, &list); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"enabled": !m.Disabled, "may_create": mayCreateToken(c, m),
			"url": McpURL(cfg.ServerUrl), "tokens": AccessTokensJSON(list, nil),
			"groups": enabledGroups(m), "proposals": !m.ProposalsOff,
		})
	}
}

// McpURL is the address assistants reach /mcp at.
func McpURL(serverUrl string) string {
	if serverUrl == "" {
		return "/mcp"
	}
	return serverUrl + "/mcp"
}

func mayCreateToken(c *gin.Context, m *models.MCPSettings) bool {
	return !m.Disabled && (!m.TokensAdminsOnly || CurrentRole(c).Manage())
}

func enabledGroups(m *models.MCPSettings) []string {
	out := []string{}
	for _, g := range models.ToolGroups {
		if m.GroupEnabled(g) {
			out = append(out, g)
		}
	}
	return out
}

// AccessTokensJSON lists tokens without their secret; names resolves
// account and project ids for the admin list (nil leaves them out).
func AccessTokensJSON(list []models.AccessToken, names map[string]string) []gin.H {
	out := make([]gin.H, 0, len(list))
	for _, t := range list {
		row := gin.H{"id": t.Id, "name": t.Name, "hint": t.Hint, "created_at": t.CreatedAt, "last_used_at": t.LastUsedAt}
		if names != nil {
			row["account_name"], row["project_name"] = names[t.AccountId], names[t.ProjectId]
		}
		out = append(out, row)
	}
	return out
}
