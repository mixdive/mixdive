package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/store"
)

// DemoSignIn is what the sign-in form of a server in demo mode (IS_DEMO=1)
// opens pre-filled with: the sample company's name and the demo account,
// password included — it is the demo's public one.
type DemoSignIn struct {
	Company  string `json:"company"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// SetupStatus tells the console which public screen to show before anyone
// signs in: the setup form on a fresh installation, otherwise sign-in. It
// also returns the server URL every signed-in account's integration
// snippets are built on and, when an owner or admin turned the captcha on,
// its public site key for the sign-in form. A server in demo mode (demo
// non-nil) adds the demo account, which the sign-in form opens filled in.
func SetupStatus(s *store.Store, demo *DemoSignIn) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		configured, err := s.IsConfigured(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		serverUrl, captchaKey := "", ""
		if configured {
			if cfg, err := s.GetConfiguration(ctx); err == nil {
				serverUrl = cfg.ServerUrl
				if cfg.Captcha.On() {
					captchaKey = cfg.Captcha.SiteKey
				}
			}
		}
		out := gin.H{"configured": configured, "server_url": serverUrl, "captcha_site_key": captchaKey}
		if demo != nil && configured {
			out["demo"] = demo
		}
		c.JSON(http.StatusOK, out)
	}
}
