package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
)

// AppsKey serves one app with its full key, as Show key reads it. A read,
// so the demo answers it: the sample's keys are made up, and the demo
// refuses ingest anyway.
func AppsKey(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, a := range snap(c).ds.Apps {
			if a.Id == c.Param("id") {
				resp := handlers.AppJSON(&a)
				resp["api_key"] = a.APIKey
				c.JSON(http.StatusOK, gin.H{"app": resp})
				return
			}
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "app not found"})
	}
}
