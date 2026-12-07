package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/config"
	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// ServerGet serves Settings → Server in production's shape: the sample's
// server URL, no captcha, its totals, the running build, no disk figures
// (there is no database to report them) and the new-version check off: a
// demo makes no outbound call.
func ServerGet(src *Source) gin.HandlerFunc {
	build := config.BuildInfo()
	return func(c *gin.Context) {
		ds := src.Dataset()
		cfg := &models.Configuration{ServerUrl: ds.ServerUrl, UpdateCheckDisabled: true}
		c.JSON(http.StatusOK, gin.H{
			"settings":   handlers.ServerSettingsJSON(cfg),
			"totals":     gin.H{"members": len(ds.Accounts), "projects": len(ds.Projects)},
			"disk":       gin.H{"db_bytes": 0, "fs_used_bytes": 0, "fs_total_bytes": 0},
			"deployment": handlers.DeploymentJSON(build),
			"update":     handlers.UpdateJSON(false, models.UpdateState{}, build.Version),
		})
	}
}
