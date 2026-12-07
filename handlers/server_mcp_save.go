package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// ServerMcpSave changes how assistants may reach /mcp; only the fields sent
// change. The organization's owners and admins.
func ServerMcpSave(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Enabled          *bool     `json:"enabled"`
			Groups           *[]string `json:"groups"`
			Proposals        *bool     `json:"proposals"`
			TokensAdminsOnly *bool     `json:"tokens_admins_only"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
			return
		}
		ctx := c.Request.Context()
		m, err := s.GetMCPSettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if req.Enabled != nil {
			m.Disabled = !*req.Enabled
		}
		if req.Groups != nil {
			on := map[string]bool{}
			for _, g := range *req.Groups {
				known := false
				for _, k := range models.ToolGroups {
					known = known || k == g
				}
				if !known {
					c.JSON(http.StatusBadRequest, gin.H{"error": "unknown tool group " + g})
					return
				}
				on[g] = true
			}
			m.DisabledGroups = nil
			for _, g := range models.ToolGroups {
				if !on[g] {
					m.DisabledGroups = append(m.DisabledGroups, g)
				}
			}
		}
		if req.Proposals != nil {
			m.ProposalsOff = !*req.Proposals
		}
		if req.TokensAdminsOnly != nil {
			m.TokensAdminsOnly = *req.TokensAdminsOnly
		}
		if err := s.SaveMCPSettings(ctx, m); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		out, err := mcpSettingsJSON(ctx, s, m, CurrentUser(c).Id)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, out)
	}
}
