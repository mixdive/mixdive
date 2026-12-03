package handlers

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/platform"
)

type dataDeleteRequest struct {
	// Confirm must repeat the project name exactly — the server checks it
	// too, so a stray call cannot wipe a project.
	Confirm string `json:"confirm"`
}

// SettingsDataDelete deletes all of the current project's collected data —
// events, users, records, visitors, the received log and every report
// number — and keeps the project: its name, settings, modules and apps
// (keys keep working, so clients change nothing). The request marks the
// project; the next minute tick deletes, and the screens show the project
// empty again once it is done, with the built-in events seeded as on a new
// project.
func SettingsDataDelete(run *platform.Runner) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req dataDeleteRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		p := CurrentProject(c)
		if strings.TrimSpace(req.Confirm) != p.Name {
			c.JSON(http.StatusBadRequest, gin.H{"error": "type the project name exactly to confirm"})
			return
		}
		if err := run.PurgeData(c.Request.Context(), p.Id); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		log.Printf("mixdive: deleting the collected data of project %s (requested by %s)", p.Id, CurrentUser(c).Email)
		c.JSON(http.StatusAccepted, gin.H{"deleting": true})
	}
}
