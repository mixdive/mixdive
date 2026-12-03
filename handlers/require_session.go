package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// RequireSession is the middleware in front of every console route: it
// resolves the session cookie to an active account and stores it on the
// context for CurrentUser. 401 otherwise. Ingestion endpoints never use
// this — they authenticate by app API key.
func RequireSession(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(SessionCookie)
		if err != nil || token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "not signed in"})
			return
		}
		ctx := c.Request.Context()
		now := time.Now().UTC()
		var sess models.Session
		err = s.Platform(store.ColSessions).FindOne(ctx,
			bson.M{"_id": token, "expires_at": bson.M{"$gt": now}}).Decode(&sess)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "session expired"})
			return
		}
		var a models.Account
		err = s.Platform(store.ColAccounts).FindOne(ctx,
			bson.M{"_id": sess.AccountId, "active": true}).Decode(&a)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "account deactivated"})
			return
		}
		// Sliding renewal: extend the session when under half its TTL left,
		// so active people never get signed out mid-use.
		if sess.ExpiresAt.Sub(now) < sessionTTL/2 {
			_, _ = s.Platform(store.ColSessions).UpdateByID(ctx, sess.Id,
				bson.M{"$set": bson.M{"expires_at": now.Add(sessionTTL)}})
			SetSessionCookie(c, token, int(sessionTTL.Seconds()))
		}
		c.Set(ctxUser, &a)
		c.Next()
	}
}
