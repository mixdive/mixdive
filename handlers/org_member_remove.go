package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// OrgMemberRemove takes a person out of the organization and deletes their
// account: on a server with one organization, an account outside it could
// do nothing. Their sessions end at once. Owners and admins; removing an
// owner takes an owner; nobody removes themselves, so the organization
// always keeps an owner.
func OrgMemberRemove(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		m, ok := memberFor(c, s)
		if !ok {
			return
		}
		if m.AccountId == CurrentUser(c).Id {
			c.JSON(http.StatusBadRequest, gin.H{"error": "you cannot remove yourself — another owner or admin can"})
			return
		}
		if m.Role == models.RoleOwner && CurrentRole(c) != models.RoleOwner {
			c.JSON(http.StatusForbidden, gin.H{"error": "only an owner can remove an owner"})
			return
		}
		// Sessions first, so the person is signed out even if a later step
		// fails; the account goes last, so a retry still finds what is left.
		for _, step := range []struct {
			col    string
			filter bson.M
		}{
			{store.ColSessions, bson.M{"account_id": m.AccountId}},
			{store.ColMemberships, bson.M{"account_id": m.AccountId}},
			{store.ColAccounts, bson.M{"_id": m.AccountId}},
		} {
			if _, err := s.Platform(step.col).DeleteMany(ctx, step.filter); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
		}
		c.Status(http.StatusNoContent)
	}
}
