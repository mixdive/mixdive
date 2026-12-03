package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// AppJSON is the app shape for lists — the API key always masked.
func AppJSON(a *models.App) gin.H {
	return gin.H{
		"id": a.Id, "name": a.Name, "platform": a.Platform,
		"key_masked": MaskAPIKey(a.APIKey), "active": a.Active,
		"created_at": a.CreatedAt,
	}
}

// AppsList returns the apps in creation order.
func AppsList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		cur, err := Data(c, s).C(store.ColApps).Find(c.Request.Context(),
			bson.M{},
			options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var apps []models.App
		if err := cur.All(c.Request.Context(), &apps); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		out := make([]gin.H, 0, len(apps))
		for i := range apps {
			out = append(out, AppJSON(&apps[i]))
		}
		c.JSON(http.StatusOK, gin.H{"apps": out})
	}
}
