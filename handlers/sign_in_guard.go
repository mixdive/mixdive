package handlers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/captcha"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// The failed-sign-in limit: after SignInLimit wrong passwords for one
// email address within SignInWindow, that address cannot sign in until
// the window ends — the right password included. It is on everywhere and
// needs nothing configured; the captcha is the optional second layer.
const (
	SignInLimit  = 10
	SignInWindow = 15 * time.Minute
)

// SignInGuard stands between the sign-in form and the accounts: the
// captcha, when an owner or admin turned it on, and the failed-sign-in
// limit.
type SignInGuard struct {
	S       *store.Store
	Captcha *captcha.Verifier
	// Now is the clock; tests move it.
	Now func() time.Time
}

func (g *SignInGuard) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now().UTC()
}

// CaptchaPasses checks the form's captcha token when the captcha is on,
// and answers the request itself when it is not good enough. A token
// Cloudflare refuses fails; a Cloudflare that cannot be reached, or that no
// longer accepts the secret key, lets the form through and is logged:
// nobody signing in can cause either, and the failed-sign-in limit still
// stands.
func (g *SignInGuard) CaptchaPasses(c *gin.Context, cfg *models.Configuration, token string) bool {
	if cfg == nil || !cfg.Captcha.On() {
		return true
	}
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Complete the captcha, then try again.", "captcha": true})
		return false
	}
	switch err := g.Captcha.Verify(c.Request.Context(), cfg.Captcha.SecretKey, token); {
	case err == nil:
		return true
	case errors.Is(err, captcha.ErrRefused):
		c.JSON(http.StatusBadRequest, gin.H{"error": "The captcha check failed. Try it again.", "captcha": true})
		return false
	case errors.Is(err, captcha.ErrBadSecret):
		log.Printf("mixdive: captcha skipped, Cloudflare does not accept its secret key")
		return true
	default:
		log.Printf("mixdive: captcha skipped, Turnstile could not be asked: %v", err)
		return true
	}
}

// Blocked answers 429 and reports true while an email address is over the
// failed-sign-in limit.
func (g *SignInGuard) Blocked(c *gin.Context, email string) bool {
	var f models.SignInFailures
	err := g.S.Platform(store.ColSignInFailures).FindOne(c.Request.Context(), bson.M{"_id": email}).Decode(&f)
	if err != nil {
		// Nothing counted, or the database blinked: the password check
		// that follows needs the database too.
		return false
	}
	now := g.now()
	if f.Count < SignInLimit || !now.Before(f.Since.Add(SignInWindow)) {
		return false
	}
	wait := f.Since.Add(SignInWindow).Sub(now)
	minutes := int(wait.Minutes()) + 1
	c.Header("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	c.JSON(http.StatusTooManyRequests, gin.H{
		"error": fmt.Sprintf("Too many failed sign-ins for this email. Try again in %d minute%s.", minutes, plural(minutes)),
	})
	return true
}

// Failed counts a failed sign-in for an email address. A count whose
// window has ended starts again at one.
func (g *SignInGuard) Failed(ctx context.Context, email string) {
	col := g.S.Platform(store.ColSignInFailures)
	now := g.now()
	_, _ = col.DeleteOne(ctx, bson.M{"_id": email, "since": bson.M{"$lte": now.Add(-SignInWindow)}})
	_, err := col.UpdateOne(ctx, bson.M{"_id": email}, bson.M{
		"$inc":         bson.M{"count": 1},
		"$setOnInsert": bson.M{"since": now, "expires_at": now.Add(SignInWindow)},
	}, options.Update().SetUpsert(true))
	if err != nil && mongo.IsDuplicateKeyError(err) {
		// Two failures inserted at once: the other one made the document.
		_, _ = col.UpdateOne(ctx, bson.M{"_id": email}, bson.M{"$inc": bson.M{"count": 1}})
	}
}

// Cleared forgets an address's failed sign-ins after a successful one.
func (g *SignInGuard) Cleared(ctx context.Context, email string) {
	_, _ = g.S.Platform(store.ColSignInFailures).DeleteOne(ctx, bson.M{"_id": email})
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
