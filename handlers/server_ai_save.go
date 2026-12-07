package handlers

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/ai"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// aiSaveRequest is a partial update: only the fields sent are written.
type aiSaveRequest struct {
	Provider        *string  `json:"provider"`
	Model           *string  `json:"model"`
	APIKey          *string  `json:"api_key"`
	BaseURL         *string  `json:"base_url"`
	MonthlyLimitUSD *float64 `json:"monthly_limit_usd"`
	PriceInput      *float64 `json:"price_input"`
	PriceOutput     *float64 `json:"price_output"`
	ClearKey        bool     `json:"clear_key"`
}

// ServerAISave updates the AI provider settings. Choosing another
// provider without naming a model takes that provider's default model, and
// drops the saved key and base URL: they belong to the provider they were
// saved for. An empty provider turns AI off. An empty api_key keeps the
// saved key (the form never shows it); clear_key removes it.
func ServerAISave(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req aiSaveRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		ctx := c.Request.Context()
		a, err := s.GetAISettings(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if a == nil {
			a = &models.AISettings{}
		}
		if msg := applyAISave(a, &req); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		if err := s.SaveAISettings(ctx, a); err != nil {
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

// applyAISave merges a request into settings and validates the result;
// it answers the problem in words, or "".
func applyAISave(a *models.AISettings, req *aiSaveRequest) string {
	if req.Provider != nil {
		p := strings.TrimSpace(*req.Provider)
		if p == "" {
			// Turning AI off: forget the provider, its model and its key;
			// the spending limit stays for the next one.
			*a = models.AISettings{MonthlyLimitUSD: a.MonthlyLimitUSD}
			return ""
		}
		info, ok := ai.Info(p)
		if !ok {
			return "unknown provider " + p
		}
		if p != a.Provider {
			// A key and an address belong to the provider they were saved
			// for: never send one provider's key to another.
			a.APIKey, a.BaseURL, a.Tested = "", "", nil
			if req.Model == nil {
				a.Model = info.DefaultModel
			}
		}
		a.Provider = p
	}
	if req.Model != nil {
		a.Model = strings.TrimSpace(*req.Model)
	}
	if req.APIKey != nil {
		if k := strings.TrimSpace(*req.APIKey); k != "" {
			a.APIKey = k
		}
	}
	if req.ClearKey {
		a.APIKey = ""
	}
	if req.BaseURL != nil {
		u := strings.TrimRight(strings.TrimSpace(*req.BaseURL), "/")
		if u != "" {
			p, err := url.Parse(u)
			if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" {
				return "the base URL must be an http(s) address"
			}
		}
		a.BaseURL = u
	}
	for _, pr := range []struct {
		v   *float64
		dst *float64
	}{{req.PriceInput, &a.PriceInput}, {req.PriceOutput, &a.PriceOutput}} {
		if pr.v != nil {
			if *pr.v < 0 || *pr.v > 10000 {
				return "a price per million tokens must be between 0 and 10,000"
			}
			*pr.dst = *pr.v
		}
	}
	if req.MonthlyLimitUSD != nil {
		if *req.MonthlyLimitUSD < 0 || *req.MonthlyLimitUSD > 1e6 {
			return "the monthly limit must be between 0 and 1,000,000"
		}
		a.MonthlyLimitUSD = *req.MonthlyLimitUSD
	}
	if a.Provider != "" && a.Model == "" {
		return "choose a model"
	}
	if info, ok := ai.Info(a.Provider); ok && info.NeedsBaseURL && a.BaseURL == "" {
		return "this provider needs a base URL"
	}
	return ""
}
