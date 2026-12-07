package demo

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/modules/entities"
)

// ModelsList serves the Data models panel and the sidebar's model entries:
// the built-in user model first with its profile count, then
// every registered model by entity count.
func ModelsList() gin.HandlerFunc {
	return func(c *gin.Context) {
		s := snap(c)
		list := make([]*modelState, len(s.modelList))
		copy(list, s.modelList)
		sort.SliceStable(list, func(i, j int) bool { return len(list[i].entities) > len(list[j].entities) })

		var userCount int64
		for _, u := range s.users {
			if !u.profile.Deleting {
				userCount++
			}
		}
		rows := make([]gin.H, 0, len(list)+1)
		rows = append(rows, gin.H{
			"key": models.UserModelKey, "name": "Users", "description": "Built-in model.",
			"builtin": true, "entities": userCount,
		})
		for _, m := range list {
			def := m.def
			rows = append(rows, entities.ModelJSON(&def, int64(len(m.entities))))
		}
		c.JSON(http.StatusOK, gin.H{"models": rows})
	}
}
