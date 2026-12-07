package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/ai"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// ServerAIGet answers Settings → AI: the provider, the model, whether a
// key is saved (its last four characters, never the key), the limit and
// prices, this month's spending, and the provider catalogue. The
// organization's owners and admins.
func ServerAIGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		a, err := s.GetAISettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		u, err := s.AIUsageOf(ctx, store.MonthKey(time.Now()))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, AISettingsJSON(a, u))
	}
}

// AISettingsJSON is the Settings → AI shape, shared with the save handler
// and the demo.
func AISettingsJSON(a *models.AISettings, u models.AIUsage) gin.H {
	providers := make([]gin.H, 0, len(ai.Providers))
	for _, p := range ai.Providers {
		list := p.Models
		if list == nil {
			list = []string{}
		}
		providers = append(providers, gin.H{
			"key": p.Key, "label": p.Label, "default_model": p.DefaultModel, "models": list,
			"needs_key": p.NeedsKey, "needs_base_url": p.NeedsBaseURL, "default_base_url": p.DefaultBaseURL,
		})
	}
	now := time.Now().UTC()
	next := store.MonthStart(now).AddDate(0, 1, 0)
	out := gin.H{
		"configured": AIConfigured(a),
		"provider":   "", "model": "", "base_url": "", "key_set": false, "key_hint": "",
		"monthly_limit_usd": 0.0, "price_input": 0.0, "price_output": 0.0, "price_listed": false,
		"tested":    nil,
		"usage":     gin.H{"month": u.Id, "questions": u.Questions, "usd": u.USD, "unpriced": u.Unpriced, "resets_on": next.Format("2006-01-02")},
		"providers": providers,
	}
	if a != nil {
		out["provider"], out["model"], out["base_url"] = a.Provider, a.Model, a.BaseURL
		out["key_set"], out["key_hint"] = a.APIKey != "", a.KeyHint()
		out["monthly_limit_usd"] = a.MonthlyLimitUSD
		out["price_input"], out["price_output"] = a.PriceInput, a.PriceOutput
		_, listed := ai.Cost(a.Model, ai.Usage{})
		out["price_listed"] = listed
		if a.Tested != nil {
			out["tested"] = gin.H{"at": a.Tested.At, "ok": a.Tested.Ok, "ms": a.Tested.Ms, "error": a.Tested.Error}
		}
	}
	return out
}
