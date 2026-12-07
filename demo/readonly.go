package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// ReadOnlyMessage is the answer to a change the demo refuses; the console
// shows it as a notice (it recognizes the "demo" marker in the body).
const ReadOnlyMessage = "This is a demo: it is read-only, so changes are not saved."

// signInRoutes are the writes a demo takes: signing in and out, which
// change nothing anyone sees, and asking a question, which streams a
// prepared answer and stores nothing (Ask refuses any other question with
// the demo's own 403).
var signInRoutes = map[string]bool{
	"/api/auth/login":  true,
	"/api/auth/logout": true,
	"/api/ask":         true,
}

// ReadOnly refuses every request that would change something, a console
// write and an ingest request alike, with 403 and "demo": true, before any
// routing decides what it is: a write route production adds later is
// refused here without a change. Reads and preflights go through.
func ReadOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		if c.Request.Method == http.MethodPost && signInRoutes[c.Request.URL.Path] {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": ReadOnlyMessage, "demo": true})
	}
}
