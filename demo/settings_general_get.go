package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
)

// SettingsGeneralGet serves the project's name and retention window with
// the server URL, in production's shape.
func SettingsGeneralGet(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, handlers.GeneralJSON(currentProject(c), src.Dataset().ServerUrl))
	}
}
