package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/store"
)

// Ready returns a readiness endpoint: 200 only when MongoDB answers a ping,
// 503 otherwise. Liveness (/health) says the process runs; readiness says it
// can actually serve — the difference a load balancer or Cloud Run probe
// cares about while the database restarts.
func Ready(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := s.Client.Ping(ctx, nil); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"ready": false, "error": "mongodb unreachable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ready": true})
	}
}
