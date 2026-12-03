package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// IngestCORS opens the ingestion endpoints to browser clients
// (docs/ingest-api.md). A wildcard origin is safe
// here and only here: ingestion authenticates by app API key, never by
// cookie, so no cross-site request can ride a console session. The
// console API stays same-origin and gets no CORS headers.
func IngestCORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		if c.Request.Method == http.MethodOptions {
			c.Header("Access-Control-Allow-Methods", "POST, OPTIONS")
			c.Header("Access-Control-Allow-Headers", "Content-Type, X-Api-Key, X-App-Version")
			c.Header("Access-Control-Max-Age", "86400")
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}
