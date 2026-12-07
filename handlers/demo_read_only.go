package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// DemoReadOnlyMessage is the answer to a change a demo refuses; the
// console shows it as a notice.
const DemoReadOnlyMessage = "This is a demo: it is read-only, so changes are not saved."

// demoWrites are the requests a demo still takes although they write:
// signing in and out, which change nothing anyone sees, and the minute
// tick, through which the demo itself sends the sample's traffic.
var demoWrites = map[string]bool{
	http.MethodPost + " /api/auth/login":  true,
	http.MethodPost + " /api/auth/logout": true,
	http.MethodPost + " /api/tick":        true,
}

// DemoReadOnly keeps a demo's data exactly as the demo wrote it. Every
// request that would change something, a console write or an ingest
// request alike, answers 403 with "demo": true before any handler runs.
// Reads, preflights and paths no route matches go through untouched, so
// every screen is still served by the production handlers.
func DemoReadOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		route := c.FullPath()
		if route == "" || demoWrites[c.Request.Method+" "+route] {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": DemoReadOnlyMessage, "demo": true})
	}
}
