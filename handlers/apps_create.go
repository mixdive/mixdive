package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type appCreateRequest struct {
	Name     string `json:"name" binding:"required"`
	Platform string `json:"platform" binding:"required,oneof=web ios android backend other"`
}

// AppsCreate defines an app and generates its API key. The full
// key comes back in the response; lists show only its masked form, and
// AppsKey reads it back on request.
func AppsCreate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req appCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		// The app belongs to the current project, and that is what scopes
		// the traffic its key ingests — the worker reads the project off
		// the queue item, never off a request.
		a := models.App{
			Id:        models.NewId(),
			ProjectId: ProjectScope(c).ProjectId,
			Name:      req.Name, Platform: models.Platform(req.Platform),
			APIKey: NewAPIKey(), Active: true, CreatedAt: time.Now().UTC(),
		}
		if _, err := Data(c, s).C(store.ColApps).InsertOne(c.Request.Context(), a); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		resp := AppJSON(&a)
		resp["api_key"] = a.APIKey
		c.JSON(http.StatusCreated, gin.H{"app": resp})
	}
}
