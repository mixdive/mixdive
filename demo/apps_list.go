package demo

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// AppsList serves the project's apps in creation order, keys masked.
func AppsList(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		ds := snap(c).ds
		apps := make([]models.App, len(ds.Apps))
		copy(apps, ds.Apps)
		sort.SliceStable(apps, func(i, j int) bool { return apps[i].Id < apps[j].Id })
		out := make([]gin.H, 0, len(apps))
		for i := range apps {
			out = append(out, handlers.AppJSON(&apps[i]))
		}
		c.JSON(http.StatusOK, gin.H{"apps": out})
	}
}
