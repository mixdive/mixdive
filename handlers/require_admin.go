package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// RequireAdmin gates everything that changes a project or an organization:
// only owners and admins of the organization pass; members get 403. Mount
// after RequireProject or RequireOrg, which put the role on the request.
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !CurrentRole(c).Manage() {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admins only"})
			return
		}
		c.Next()
	}
}
