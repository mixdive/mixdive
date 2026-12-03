package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"golang.org/x/crypto/bcrypt"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type loginRequest struct {
	Email    string `json:"email" binding:"required"`
	Password string `json:"password" binding:"required"`
	// CaptchaToken is the Turnstile widget's answer, when the captcha is
	// on.
	CaptchaToken string `json:"captcha_token"`
}

// Login authenticates an account and issues a session cookie. Unknown
// email, wrong password, and switched-off accounts all return the same
// 401 — no account enumeration. Before the password is looked at, the
// email must be under the failed-sign-in limit and, when an owner or admin
// turned the captcha on, the captcha must pass (SignInGuard).
func Login(s *store.Store, g *SignInGuard) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req loginRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
			return
		}
		ctx := c.Request.Context()
		email := normalizeEmail(req.Email)
		if g.Blocked(c, email) {
			return
		}
		cfg, err := s.GetConfiguration(ctx)
		if err != nil && err != mongo.ErrNoDocuments {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if !g.CaptchaPasses(c, cfg, req.CaptchaToken) {
			return
		}
		var a models.Account
		err = s.Platform(store.ColAccounts).FindOne(ctx, bson.M{"email": email}).Decode(&a)
		if err != nil || !a.Active ||
			bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(req.Password)) != nil {
			g.Failed(ctx, email)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
			return
		}
		g.Cleared(ctx, email)
		if err := createSession(c, s, a.Id); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"user": AccountJSON(&a)})
	}
}
