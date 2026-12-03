package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/config"
	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/update"
)

// ServerGet is Settings → Server: the server's own settings, how many
// projects and members it holds, the database's footprint and the disk
// under it, what this server is, and whether a newer version is out (read
// with chk.State, which refreshes a stale answer while an owner or admin
// is looking — the only time the check runs).
func ServerGet(s *store.Store, chk *update.Checker) gin.HandlerFunc {
	build := config.BuildInfo()
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		cfg, err := s.GetConfiguration(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		members, _ := s.Platform(store.ColAccounts).CountDocuments(ctx, bson.M{})
		projects, _ := s.Platform(store.ColProjects).CountDocuments(ctx, bson.M{"deleting_at": bson.M{"$exists": false}})
		dbBytes, fsUsed, fsTotal := dbStats(ctx, s)
		c.JSON(http.StatusOK, gin.H{
			"settings": ServerSettingsJSON(cfg),
			"totals":   gin.H{"members": members, "projects": projects},
			// Whole-database footprint and the filesystem it lives on;
			// zeros mean the server didn't report them (restricted user,
			// hosted database tier).
			"disk":       gin.H{"db_bytes": dbBytes, "fs_used_bytes": fsUsed, "fs_total_bytes": fsTotal},
			"deployment": DeploymentJSON(build),
			"update":     UpdateJSON(!cfg.UpdateCheckDisabled, chk.State(ctx, cfg), build.Version),
		})
	}
}

// ServerSettingsJSON is the server-settings shape, shared by the read and
// the write. Stored negatives are answered positively — a setting a person
// reads should not be a double negative — and the captcha's secret key is
// never answered at all.
func ServerSettingsJSON(cfg *models.Configuration) gin.H {
	out := gin.H{
		"server_url":       cfg.ServerUrl,
		"update_check":     !cfg.UpdateCheckDisabled,
		"captcha_on":       cfg.Captcha.On(),
		"captcha_site_key": "",
	}
	if cfg.Captcha.On() {
		out["captcha_site_key"] = cfg.Captcha.SiteKey
	}
	return out
}
