package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/store"
)

// SetupStatus tells the console which public screen to show before anyone
// signs in: the setup form on a fresh installation, otherwise sign-in. It
// also returns the server URL every signed-in account's integration
// snippets are built on and, when an owner or admin turned the captcha on,
// its public site key for the sign-in form.
func SetupStatus(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		configured, err := s.IsConfigured(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		serverUrl, captchaKey := "", ""
		if configured {
			if cfg, err := s.GetConfiguration(c.Request.Context()); err == nil {
				serverUrl = cfg.ServerUrl
				if cfg.Captcha.On() {
					captchaKey = cfg.Captcha.SiteKey
				}
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"configured": configured, "server_url": serverUrl, "captcha_site_key": captchaKey,
		})
	}
}
