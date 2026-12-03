package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/store"
)

// RequireModule gates a feature module's routes on its enabled state: while
// the module is disabled its API answers 404 "module disabled" — the routes
// stay registered, so toggling applies without a restart. Reads the store's
// ~30 s cache, the same staleness contract as the worker's configuration
// cache; a settings save invalidates this process's cache immediately.
func RequireModule(s *store.Store, key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if s.ModuleDisabled(c.Request.Context(), ProjectScope(c), key) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "module disabled"})
		}
	}
}
