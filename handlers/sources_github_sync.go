package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/sources"
	"github.com/mixdive/mixdive/store"
)

// SourcesGitHubSync reads the mapped repositories' releases now, instead
// of waiting for the hourly read, and answers what happened. The
// organization's owners and admins.
func SourcesGitHubSync(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 40*time.Second)
		defer cancel()
		sc := ProjectScope(c)
		g, err := sources.Get(ctx, s, sc)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if g == nil || len(g.Repos) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "map a repository first"})
			return
		}
		read, syncErr := sources.Sync(ctx, s, sc, g, nil)
		g, err = sources.Get(ctx, s, sc)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		msg := ""
		if syncErr != nil {
			msg = syncErr.Error()
		}
		c.JSON(http.StatusOK, gin.H{"read": read, "error": msg, "github": GitHubSourceJSON(g)})
	}
}
