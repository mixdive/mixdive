package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/module"
)

// ModulesList serves the modules against the project's disabled list, in
// production's shape. The wholesale project has not chosen yet, so it
// opens on the welcome screen.
func ModulesList(reg *module.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentProject(c)
		c.JSON(http.StatusOK, gin.H{
			"modules": handlers.ModuleRows(reg, p.DisabledModules),
			"chosen":  p.ModulesChosen,
		})
	}
}
