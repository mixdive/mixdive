package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/store"
)

type lastProjectRequest struct {
	ProjectId string `json:"project_id" binding:"required"`
}

// AccountLastProject records the project the console opened, so the next
// sign-in lands there. Only a project the account can open is recorded.
func AccountLastProject(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req lastProjectRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		ctx := c.Request.Context()
		a := CurrentUser(c)
		p, err := s.Project(ctx, req.ProjectId)
		if err == nil {
			_, err = platform.Membership(ctx, s, a.Id, p.OrgId)
		}
		if errors.Is(err, mongo.ErrNoDocuments) {
			c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if _, err := s.Platform(store.ColAccounts).UpdateByID(ctx, a.Id,
			bson.M{"$set": bson.M{"last_project_id": p.Id}}); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.Status(http.StatusNoContent)
	}
}
