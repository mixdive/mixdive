package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

type memberAddRequest struct {
	Name     string      `json:"name"`
	Email    string      `json:"email" binding:"required,email"`
	Role     models.Role `json:"role"`
	Password string      `json:"password"`
}

// OrgMemberAdd adds a person to the organization by creating their
// account with a first password, which the owner or admin passes on and
// the person changes under Account after signing in. Nobody signs up, and
// Mixdive sends no mail, so this is the only way in. Only an owner may add
// another owner.
//
// An account that already uses the email but belongs to no organization
// is added as it is, keeping its password.
func OrgMemberAdd(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req memberAddRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "a valid email address is required"})
			return
		}
		if req.Role == "" {
			req.Role = models.RoleMember
		}
		if !req.Role.Valid() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "role must be owner, admin or member"})
			return
		}
		if req.Role == models.RoleOwner && CurrentRole(c) != models.RoleOwner {
			c.JSON(http.StatusForbidden, gin.H{"error": "only an owner can add another owner"})
			return
		}
		ctx := c.Request.Context()
		var a models.Account
		err := s.Platform(store.ColAccounts).FindOne(ctx, bson.M{"email": normalizeEmail(req.Email)}).Decode(&a)
		switch {
		case errors.Is(err, mongo.ErrNoDocuments):
			name := strings.TrimSpace(req.Name)
			if name == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "a name is required"})
				return
			}
			if len(req.Password) < minPasswordLen {
				c.JSON(http.StatusBadRequest, gin.H{"error": "the first password needs at least 8 characters"})
				return
			}
			hash, err := hashPassword(req.Password)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "hashing failed"})
				return
			}
			a = models.Account{
				Id: models.NewId(), Name: name, Email: normalizeEmail(req.Email),
				PasswordHash: hash, Active: true, CreatedAt: time.Now().UTC(),
			}
			if _, err := s.Platform(store.ColAccounts).InsertOne(ctx, a); err != nil {
				if mongo.IsDuplicateKeyError(err) {
					c.JSON(http.StatusConflict, gin.H{"error": "an account with this email was just created — reload the list"})
					return
				}
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
		case err != nil:
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		m := models.Membership{
			Id: models.NewId(), AccountId: a.Id, OrgId: CurrentOrgId(c),
			Role: req.Role, CreatedAt: time.Now().UTC(),
		}
		if _, err := s.Platform(store.ColMemberships).InsertOne(ctx, m); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				c.JSON(http.StatusConflict, gin.H{"error": "this person is already a member"})
				return
			}
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{"member": gin.H{
			"account_id": a.Id, "name": a.Name, "email": a.Email, "active": a.Active,
			"role": m.Role, "you": false, "since": m.CreatedAt,
		}})
	}
}
