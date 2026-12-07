package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/ai"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// ServerAITest sends one tiny request to the provider with the form's
// unsaved values (falling back to the saved ones, so a saved key works
// without being typed again) and says whether it answered.
func ServerAITest(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req aiSaveRequest
		if c.Request.ContentLength != 0 {
			if err := c.ShouldBindJSON(&req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
		}
		saved, err := s.GetAISettings(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		a := models.AISettings{}
		if saved != nil {
			a = *saved
		}
		req.MonthlyLimitUSD, req.ClearKey = nil, false
		if msg := applyAISave(&a, &req); msg != "" {
			c.JSON(http.StatusOK, gin.H{"ok": false, "model": a.Model, "ms": 0, "error": msg})
			return
		}
		out := testAI(c.Request.Context(), a)
		// The outcome is kept when it tested what is saved, so the panel
		// can say when the connection last worked.
		if saved != nil && saved.Provider == a.Provider && saved.Model == a.Model &&
			saved.APIKey == a.APIKey && saved.BaseURL == a.BaseURL {
			ok, _ := out["ok"].(bool)
			ms, _ := out["ms"].(int64)
			msg, _ := out["error"].(string)
			saved.Tested = &models.AITest{At: time.Now().UTC(), Ok: ok, Ms: ms, Error: msg}
			_ = s.SaveAISettings(c.Request.Context(), saved)
		}
		c.JSON(http.StatusOK, out)
	}
}

func testAI(ctx context.Context, a models.AISettings) gin.H {
	out := gin.H{"ok": false, "model": a.Model, "ms": 0, "error": ""}
	if !AIConfigured(&a) {
		out["error"] = "choose a provider and a model, and enter the API key"
		return out
	}
	p, err := ai.New(AISettingsOf(&a), nil)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	start := time.Now()
	resp, err := p.Complete(ctx, ai.Request{
		Messages:  []ai.Message{{Role: ai.RoleUser, Text: "Reply with the single word OK."}},
		MaxTokens: 2000,
	}, nil)
	out["ms"] = time.Since(start).Milliseconds()
	if err != nil {
		var apiErr *ai.APIError
		if errors.As(err, &apiErr) {
			out["error"] = apiErr.Error()
		} else if ctx.Err() != nil {
			out["error"] = "the provider did not answer within 45 seconds"
		} else {
			out["error"] = err.Error()
		}
		return out
	}
	if resp.Model != "" {
		out["model"] = resp.Model
	}
	if strings.TrimSpace(resp.Message.Text) == "" && resp.StopReason != ai.StopEnd {
		out["error"] = "the provider answered without text (" + resp.StopReason + ")"
		return out
	}
	out["ok"] = true
	return out
}
