package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/store"
)

// ctxOrg is the context key RequireOrg stores the organization id under.
const ctxOrg = "mixdive_org"

// RequireOrg resolves the :orgId route parameter and checks the signed-in
// account is a member of that organization, which must not be being
// deleted. Anything else answers 404, like RequireProject. Mount after
// RequireSession.
func RequireOrg(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		u := CurrentUser(c)
		if u == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "not signed in"})
			return
		}
		m, err := platform.Membership(c.Request.Context(), s, u.Id, c.Param("orgId"))
		if errors.Is(err, mongo.ErrNoDocuments) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "organization not found"})
			return
		}
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.Set(ctxOrg, m.OrgId)
		c.Set(ctxRole, m.Role)
		c.Next()
	}
}

// CurrentOrgId returns the organization RequireOrg resolved, "" outside it.
func CurrentOrgId(c *gin.Context) string {
	return c.GetString(ctxOrg)
}
