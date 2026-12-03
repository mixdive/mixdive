package handlers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"golang.org/x/crypto/bcrypt"

	"github.com/mixdive/mixdive/store"
)

type accountUpdateRequest struct {
	Name            *string `json:"name"`
	Password        *string `json:"password"`
	CurrentPassword string  `json:"current_password"`
}

// AccountUpdate changes the signed-in account's own name or password. A new
// password needs the current one: a session left open on a shared
// computer must not be enough to take the account over.
func AccountUpdate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req accountUpdateRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		a := CurrentUser(c)
		set := bson.M{}
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if name == "" {
				c.JSON(http.StatusBadRequest, gin.H{"error": "your name is required"})
				return
			}
			set["name"] = name
		}
		if req.Password != nil {
			if len(*req.Password) < minPasswordLen {
				c.JSON(http.StatusBadRequest, gin.H{"error": "the new password needs at least 8 characters"})
				return
			}
			if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(req.CurrentPassword)) != nil {
				c.JSON(http.StatusForbidden, gin.H{"error": "the current password is not right"})
				return
			}
			hash, err := hashPassword(*req.Password)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "hashing failed"})
				return
			}
			set["password_hash"] = hash
		}
		if len(set) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to save"})
			return
		}
		ctx := c.Request.Context()
		if _, err := s.Platform(store.ColAccounts).UpdateByID(ctx, a.Id, bson.M{"$set": set}); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if v, ok := set["name"].(string); ok {
			a.Name = v
		}
		c.JSON(http.StatusOK, gin.H{"user": AccountJSON(a)})
	}
}
