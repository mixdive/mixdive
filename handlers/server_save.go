package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/captcha"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// serverSettingsRequest is a partial update of the server's settings.
type serverSettingsRequest struct {
	ServerUrl   *string `json:"server_url"`
	UpdateCheck *bool   `json:"update_check"`
	// The captcha: a site key and a secret key with a token the widget
	// produced under that site key turn it on (the token proves the pair
	// works before anyone depends on it); an empty site key turns it off.
	CaptchaSiteKey   *string `json:"captcha_site_key"`
	CaptchaSecretKey *string `json:"captcha_secret_key"`
	CaptchaToken     string  `json:"captcha_token"`
}

// ServerSave changes the server's settings: the server URL every
// integration snippet uses (and the bundled proxy takes its certificate
// for), the release check and the sign-in captcha.
func ServerSave(s *store.Store, g *SignInGuard) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req serverSettingsRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		ctx := c.Request.Context()
		set, unset := bson.M{}, bson.M{}
		if req.ServerUrl != nil {
			u, err := ServerUrl(*req.ServerUrl)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			set["server_url"] = u
		}
		if req.UpdateCheck != nil {
			set["update_check_disabled"] = !*req.UpdateCheck
		}
		if req.CaptchaSiteKey != nil {
			site := strings.TrimSpace(*req.CaptchaSiteKey)
			if site == "" {
				unset["captcha"] = ""
			} else {
				if req.CaptchaSecretKey == nil || strings.TrimSpace(*req.CaptchaSecretKey) == "" {
					c.JSON(http.StatusBadRequest, gin.H{"error": "the captcha needs its secret key too"})
					return
				}
				key := strings.TrimSpace(*req.CaptchaSecretKey)
				switch err := g.Captcha.Verify(ctx, key, req.CaptchaToken); {
				case err == nil:
				case errors.Is(err, captcha.ErrBadSecret):
					c.JSON(http.StatusBadRequest, gin.H{"error": "Cloudflare does not accept this secret key. Copy it again from the Turnstile widget's settings."})
					return
				case errors.Is(err, captcha.ErrRefused):
					c.JSON(http.StatusBadRequest, gin.H{"error": "The test captcha did not pass with these keys. Check that the site key and the secret key belong to the same widget, and that the widget allows this host name."})
					return
				default:
					c.JSON(http.StatusBadGateway, gin.H{"error": "Could not reach Cloudflare to test the keys: " + err.Error()})
					return
				}
				set["captcha"] = models.CaptchaSettings{SiteKey: site, SecretKey: key}
			}
		}
		if len(set) == 0 && len(unset) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to save"})
			return
		}
		update := bson.M{}
		if len(set) > 0 {
			update["$set"] = set
		}
		if len(unset) > 0 {
			update["$unset"] = unset
		}
		if _, err := s.Platform(store.ColConfig).UpdateByID(ctx, models.ConfigurationId, update); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		cfg, err := s.GetConfiguration(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"settings": ServerSettingsJSON(cfg)})
	}
}
