package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// RequireServerAdmin gates the server's own settings (Settings → Server):
// only the organization's owners and admins pass. Anyone else gets the 404
// an unknown path gets. Mount after RequireSession.
func RequireServerAdmin(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := CurrentUser(c)
		if u == nil {
			c.Abort()
			NotFound(c)
			return
		}
		n, err := s.Platform(store.ColMemberships).CountDocuments(c.Request.Context(), bson.M{
			"account_id": u.Id,
			"role":       bson.M{"$in": []models.Role{models.RoleOwner, models.RoleAdmin}},
		})
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if n == 0 {
			c.Abort()
			NotFound(c)
			return
		}
		c.Next()
	}
}
