package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// AppsKey returns one app with its full API key, for the "Show key" action
// of Settings → Apps. Without it an admin who had not copied a key could
// only rotate it, which breaks every client already sending with it. Ingest
// keys are not secrets in the password sense (the web tag puts one in every
// page it runs on), so an admin may read them back; rotation stays the
// answer to a leaked key. Admin-only, like everything under settings.
func AppsKey(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var a models.App
		err := Data(c, s).C(store.ColApps).FindOne(c.Request.Context(),
			bson.M{"_id": c.Param("id")}).Decode(&a)
		if errors.Is(err, mongo.ErrNoDocuments) {
			c.JSON(http.StatusNotFound, gin.H{"error": "app not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		resp := AppJSON(&a)
		resp["api_key"] = a.APIKey
		c.JSON(http.StatusOK, gin.H{"app": resp})
	}
}
