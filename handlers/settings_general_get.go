package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// SettingsGeneralGet returns the current project's general settings: its
// name and retention window, plus the server URL (read-only here — it is
// changed under Settings → Server), which every integration snippet uses.
func SettingsGeneralGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		serverUrl := ""
		if cfg, err := s.GetConfiguration(c.Request.Context()); err == nil {
			serverUrl = cfg.ServerUrl
		}
		c.JSON(http.StatusOK, GeneralJSON(CurrentProject(c), serverUrl))
	}
}

// GeneralJSON is the general-settings shape, shared by the read and the
// write.
func GeneralJSON(p *models.Project, serverUrl string) gin.H {
	return gin.H{
		"project_name":   p.Name,
		"retention_days": p.Retention(),
		"server_url":     serverUrl,
	}
}
