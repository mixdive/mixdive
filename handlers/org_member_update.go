package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type memberUpdateRequest struct {
	Role     *models.Role `json:"role"`
	Password *string      `json:"password"`
}

// OrgMemberUpdate changes a member's role, or sets a new password for them
// — the way back in after a forgotten password, since Mixdive sends no
// mail. A new password signs the person out everywhere. Owners and admins;
// making someone an owner, or changing an owner, takes an owner; the
// organization always keeps at least one owner; and your own password is
// changed under Account, where the current one is asked.
func OrgMemberUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req memberUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil || (req.Role == nil && req.Password == nil) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to save"})
			return
		}
		if req.Role != nil && !req.Role.Valid() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "role must be owner, admin or member"})
			return
		}
		ctx := c.Request.Context()
		m, ok := memberFor(c, s)
		if !ok {
			return
		}
		ownerOnly := m.Role == models.RoleOwner || (req.Role != nil && *req.Role == models.RoleOwner)
		if ownerOnly && CurrentRole(c) != models.RoleOwner {
			c.JSON(http.StatusForbidden, gin.H{"error": "only an owner can change an owner, or make someone one"})
			return
		}
		var hash string
		if req.Password != nil {
			if m.AccountId == CurrentUser(c).Id {
				c.JSON(http.StatusBadRequest, gin.H{"error": "change your own password under Account"})
				return
			}
			if len(*req.Password) < minPasswordLen {
				c.JSON(http.StatusBadRequest, gin.H{"error": "the new password needs at least 8 characters"})
				return
			}
			var err error
			if hash, err = hashPassword(*req.Password); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "hashing failed"})
				return
			}
		}
		if req.Role != nil && m.Role == models.RoleOwner && *req.Role != models.RoleOwner {
			if last, err := lastOwner(ctx, s, m.OrgId); err != nil || last {
				c.JSON(http.StatusConflict, gin.H{"error": "the organization needs at least one owner — make someone else owner first"})
				return
			}
		}
		role := m.Role
		if req.Role != nil {
			role = *req.Role
			if _, err := s.Platform(store.ColMemberships).UpdateByID(ctx, m.Id, bson.M{"$set": bson.M{"role": role}}); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
		}
		if hash != "" {
			if _, err := s.Platform(store.ColAccounts).UpdateByID(ctx, m.AccountId,
				bson.M{"$set": bson.M{"password_hash": hash}}); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			// Whoever held the old password, or a session opened with it,
			// is out.
			if _, err := s.Platform(store.ColSessions).DeleteMany(ctx, bson.M{"account_id": m.AccountId}); err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
		}
		c.JSON(http.StatusOK, gin.H{"account_id": m.AccountId, "role": role})
	}
}

// memberFor loads the membership the :accountId route parameter names in
// the current organization, answering 404 itself when there is none.
func memberFor(c *gin.Context, s *store.Store) (*models.Membership, bool) {
	var m models.Membership
	err := s.Platform(store.ColMemberships).FindOne(c.Request.Context(),
		bson.M{"org_id": CurrentOrgId(c), "account_id": c.Param("accountId")}).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		c.JSON(http.StatusNotFound, gin.H{"error": "member not found"})
		return nil, false
	}
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
		return nil, false
	}
	return &m, true
}

// lastOwner reports whether the organization has exactly one owner.
func lastOwner(ctx context.Context, s *store.Store, orgId string) (bool, error) {
	n, err := s.Platform(store.ColMemberships).CountDocuments(ctx, bson.M{"org_id": orgId, "role": models.RoleOwner})
	return n <= 1, err
}
