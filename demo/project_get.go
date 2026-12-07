package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
)

// ProjectGet serves the current project in production's shape.
func ProjectGet(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		org := src.Dataset().Organization
		c.JSON(http.StatusOK, gin.H{"project": handlers.ProjectJSON(currentProject(c), &org, currentRole(c))})
	}
}
