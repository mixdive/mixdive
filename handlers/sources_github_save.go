package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/sources"
	"github.com/mixdive/mixdive/store"
)

// SourcesGitHubSave maps repositories to the project's apps, and saves or
// clears the GitHub token. An empty token keeps the saved one (the form
// never shows it); clear_token removes it. The organization's owners and
// admins.
func SourcesGitHubSave(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Token      *string              `json:"token"`
			ClearToken bool                 `json:"clear_token"`
			Repos      *[]models.GitHubRepo `json:"repos"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
			return
		}
		ctx := c.Request.Context()
		sc := ProjectScope(c)
		g, err := sources.Get(ctx, s, sc)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if g == nil {
			g = &models.GitHubSource{Id: sc.Id(models.GitHubSourceKey), Repos: []models.GitHubRepo{}}
		}
		if req.Token != nil {
			if t := strings.TrimSpace(*req.Token); t != "" {
				if len(t) > 255 {
					c.JSON(http.StatusBadRequest, gin.H{"error": "that does not look like a GitHub token"})
					return
				}
				g.Token = t
			}
		}
		if req.ClearToken {
			g.Token = ""
		}
		if req.Repos != nil {
			if len(*req.Repos) > sources.MaxRepos {
				c.JSON(http.StatusBadRequest, gin.H{"error": "at most 10 repositories"})
				return
			}
			seen := map[string]bool{}
			repos := []models.GitHubRepo{}
			for _, r := range *req.Repos {
				r.Repo = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(r.Repo), "https://github.com/"), "/")
				r.AppId = strings.TrimSpace(r.AppId)
				if !sources.RepoPattern.MatchString(r.Repo) {
					c.JSON(http.StatusBadRequest, gin.H{"error": "a repository is owner/name, like acme/app"})
					return
				}
				if seen[strings.ToLower(r.Repo)] {
					continue
				}
				seen[strings.ToLower(r.Repo)] = true
				if r.AppId != "" {
					n, err := Data(c, s).C(store.ColApps).CountDocuments(ctx, bson.M{"_id": r.AppId})
					if err != nil || n == 0 {
						c.JSON(http.StatusBadRequest, gin.H{"error": "the app named for " + r.Repo + " does not exist"})
						return
					}
				}
				repos = append(repos, r)
			}
			g.Repos = repos
		}
		g.UpdatedAt = time.Now().UTC()
		if _, err := Data(c, s).C(store.ColSources).ReplaceOne(ctx, bson.M{"_id": g.Id}, g,
			options.Replace().SetUpsert(true)); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, GitHubSourceJSON(g))
	}
}
