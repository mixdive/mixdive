package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// ProjectGet returns the current project as the console's shell needs it:
// its name, its organization and the signed-in account's role there (which
// decides whether Settings shows), and whether its collected data is being
// deleted right now.
func ProjectGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := CurrentProject(c)
		var org models.Organization
		_ = s.Platform(store.ColOrganizations).FindOne(c.Request.Context(), bson.M{"_id": p.OrgId}).Decode(&org)
		c.JSON(http.StatusOK, gin.H{"project": ProjectJSON(p, &org, CurrentRole(c))})
	}
}

// ProjectJSON is the current project's shape.
func ProjectJSON(p *models.Project, org *models.Organization, role models.Role) gin.H {
	return gin.H{
		"id": p.Id, "name": p.Name,
		"org_id": p.OrgId, "org_name": org.Name,
		"role": role, "purging": p.PurgingAt != nil,
	}
}
