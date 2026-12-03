package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

type modulesSaveRequest struct {
	// Disabled is the full disabled list — the request replaces it, like
	// the processing setting. A pointer so "clear everything" ([]) is
	// distinguishable from a request that forgot the field.
	Disabled *[]string `json:"disabled" binding:"required"`
}

// SettingsModulesSave updates the disabled-modules list (the welcome
// screen's selection and Settings → Modules share this one write path).
// Validates keys and dependencies (disabling event
// analytics while web analytics stays on is a 400 naming the dependency),
// seeds the newly enabled modules' built-in events, and invalidates this
// process's gate cache so the change applies immediately (other instances
// catch up within the 30 s window, like the processing setting).
//
// The very first save — the welcome screen's choice — additionally flips
// modules_chosen so the welcome screen never returns. It creates no apps:
// apps are the admin's to create under Settings → Apps.
func SettingsModulesSave(reg *module.Registry, s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req modulesSaveRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		disabled := *req.Disabled
		if err := reg.ValidateDisabled(disabled); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		ctx := c.Request.Context()
		p := CurrentProject(c)
		if _, err := s.Platform(store.ColProjects).UpdateByID(ctx,
			p.Id, bson.M{"$set": bson.M{
				"disabled_modules": disabled,
				"modules_chosen":   true,
			}}); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		s.InvalidateProject(p.Id)
		// A module enabled after setup gets its built-in events now —
		// idempotent, so re-seeding the already-enabled ones is free.
		if err := s.SeedBuiltinEvents(ctx, ProjectScope(c), reg.SeedEvents(disabled)); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"modules": ModuleRows(reg, disabled), "chosen": true})
	}
}
