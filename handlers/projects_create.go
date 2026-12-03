package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/store"
)

type projectCreateRequest struct {
	Name string `json:"name"`
}

// ProjectsCreate adds a project to an organization. Owners and admins.
func ProjectsCreate(s *store.Store, reg *module.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req projectCreateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		p, err := platform.CreateProject(c.Request.Context(), s, reg, CurrentOrgId(c), req.Name)
		if err == platform.ErrName {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"project": gin.H{"id": p.Id, "name": p.Name, "org_id": p.OrgId}})
	}
}
