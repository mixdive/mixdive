package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// SourcesGitHubDelete disconnects GitHub: the token and the repositories
// go, and no further read happens. Releases already on the timeline stay
// there. The organization's owners and admins.
func SourcesGitHubDelete(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		sc := ProjectScope(c)
		if _, err := Data(c, s).C(store.ColSources).DeleteOne(c.Request.Context(),
			bson.M{"_id": sc.Id(models.GitHubSourceKey)}); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, GitHubSourceJSON(nil))
	}
}
