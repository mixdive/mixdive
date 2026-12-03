package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/config"
)

// Health returns a liveness endpoint for compose healthchecks and Cloud Run
// probes — served at /health (and the /api/health alias). It says
// only that the process runs, which version it is and which build of that
// version; /ready (handlers.Ready) checks MongoDB.
func Health() gin.HandlerFunc {
	build := config.BuildInfo()
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"ok":      true,
			"time":    time.Now().UTC(),
			"version": build.Version,
			"build":   build.Ref(),
		})
	}
}
