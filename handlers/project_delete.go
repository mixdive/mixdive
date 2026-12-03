package handlers

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/platform"
)

// confirmRequest repeats the name of what is about to be deleted, so a
// stray call cannot do it.
type confirmRequest struct {
	Confirm string `json:"confirm"`
}

// ProjectDelete deletes the current project with its apps and all of its
// data. Owners and admins, and the body repeats the project's name. The
// project disappears and its keys stop working at once; the data is
// removed by the next minute tick.
func ProjectDelete(run *platform.Runner) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req confirmRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		p := CurrentProject(c)
		if strings.TrimSpace(req.Confirm) != p.Name {
			c.JSON(http.StatusBadRequest, gin.H{"error": "type the project name exactly to confirm"})
			return
		}
		if err := run.DeleteProject(c.Request.Context(), p.Id); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		log.Printf("mixdive: project %s deleted by %s", p.Id, CurrentUser(c).Email)
		c.JSON(http.StatusOK, gin.H{"deleted": true})
	}
}
