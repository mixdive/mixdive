package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/store"
)

// generalSaveRequest is a partial update: every field is optional and only
// the ones sent are written. Settings → General saves the project name;
// Settings → Storage saves the retention window (retention belongs beside
// the storage figures it governs). Pointers keep "not sent" apart from an
// empty value.
type generalSaveRequest struct {
	ProjectName   *string `json:"project_name"`
	RetentionDays *int    `json:"retention_days"`
}

// SettingsGeneralSave updates the current project's name and/or raw-event
// retention. The worker reads retention on each pruning pass, so a new
// window applies without a restart.
func SettingsGeneralSave(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req generalSaveRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		set := bson.M{}
		if req.ProjectName != nil {
			name, err := platform.CleanName(*req.ProjectName)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "project name is required (up to 80 characters)"})
				return
			}
			set["name"] = name
		}
		if req.RetentionDays != nil {
			if *req.RetentionDays < 1 || *req.RetentionDays > 3650 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "retention must be between 1 and 3650 days"})
				return
			}
			set["retention_days"] = *req.RetentionDays
		}
		if len(set) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to save"})
			return
		}
		ctx := c.Request.Context()
		p := CurrentProject(c)
		if _, err := s.Platform(store.ColProjects).UpdateByID(ctx, p.Id, bson.M{"$set": set}); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		s.InvalidateProject(p.Id)
		fresh, err := s.FindProject(ctx, p.Id)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		serverUrl := ""
		if cfg, err := s.GetConfiguration(ctx); err == nil {
			serverUrl = cfg.ServerUrl
		}
		c.JSON(http.StatusOK, GeneralJSON(fresh, serverUrl))
	}
}
