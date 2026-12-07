package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/ai"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// AIStatus tells the console whether Ask can answer: which provider and
// model the organization connected, and whether assistants may use /mcp.
// Any member of the project; never the key.
func AIStatus(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		a, err := s.GetAISettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		m, err := s.GetMCPSettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, AIStatusJSON(a, !m.Disabled, false))
	}
}

// AIStatusJSON is the status shape, shared with the demo.
func AIStatusJSON(a *models.AISettings, mcp, demo bool) gin.H {
	out := gin.H{"configured": AIConfigured(a), "provider": "", "provider_label": "", "model": "",
		"mcp": mcp, "demo": demo}
	if a != nil {
		out["provider"], out["model"] = a.Provider, a.Model
		if info, ok := ai.Info(a.Provider); ok {
			out["provider_label"] = info.Label
		}
	}
	return out
}

// AIConfigured reports whether the settings name a provider and model, and
// a key or an address when the provider needs one.
func AIConfigured(a *models.AISettings) bool {
	if a == nil || a.Provider == "" || a.Model == "" {
		return false
	}
	info, ok := ai.Info(a.Provider)
	if !ok {
		return false
	}
	if info.NeedsKey && a.APIKey == "" {
		return false
	}
	if info.NeedsBaseURL && a.BaseURL == "" {
		return false
	}
	return true
}

// AISettingsOf turns stored settings into the provider client's.
func AISettingsOf(a *models.AISettings) ai.Settings {
	return ai.Settings{Provider: a.Provider, Model: a.Model, APIKey: a.APIKey, BaseURL: a.BaseURL}
}

// AICost prices one request: the listed price when the model has one,
// else the price an admin entered for it under Settings → AI.
func AICost(a *models.AISettings) func(model string, u ai.Usage) (float64, bool) {
	return func(model string, u ai.Usage) (float64, bool) {
		if usd, ok := ai.Cost(model, u); ok {
			return usd, true
		}
		if a == nil || (a.PriceInput <= 0 && a.PriceOutput <= 0) {
			return 0, false
		}
		return (float64(u.InputTokens+u.CacheReadTokens)*a.PriceInput + float64(u.OutputTokens)*a.PriceOutput) / 1e6, true
	}
}

// ToolEnv is what the tools run against for one project: its data, scoped,
// the enabled modules, the retention window, and who they run for. Ask, the
// dashboard and /mcp all build their environment here, so a tool computes
// the same number on every surface.
func ToolEnv(s *store.Store, p *models.Project, actor tools.Actor, source string, proposals bool) tools.Env {
	sc := store.Scope{ProjectId: p.Id}
	return tools.Env{
		Data: s.Data(sc), Scope: sc, Project: p, Now: time.Now().UTC(),
		RetentionDays: p.Retention(), Enabled: p.ModuleEnabled,
		Actor: actor, Source: source, Proposals: proposals,
	}
}

// OfferedTools are the tools a project's enabled modules offer.
func OfferedTools(reg *module.Registry, p *models.Project) []tools.Tool {
	return tools.Offered(append(tools.Core(), reg.Tools()...), p.ModuleEnabled)
}

// confirmedKnowledgeText is the project's confirmed knowledge as the system
// prompt carries it; "" when there is none or it cannot be read (an answer
// without it is still an answer).
func confirmedKnowledgeText(ctx context.Context, s *store.Store, p *models.Project) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	entries, err := tools.ConfirmedKnowledge(ctx, s.Data(store.Scope{ProjectId: p.Id}), time.Now().UTC())
	if err != nil {
		return ""
	}
	return tools.KnowledgeText(entries, 12*1024)
}

// errToolFailed stands in for a tool that panicked.
var errToolFailed = errors.New("the tool failed unexpectedly")

// coreTools are the tools no module owns.
func coreTools() []tools.Tool { return tools.Core() }
