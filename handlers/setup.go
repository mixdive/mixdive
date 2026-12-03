package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/store"
)

type setupRequest struct {
	// Organization names the company or team the server belongs to, and
	// Project its first project.
	Organization string `json:"organization"`
	Project      string `json:"project"`
	// ServerUrl is the address clients reach the server at — the base of
	// every SDK and web-tag configuration. The form pre-fills it with the
	// browser's origin.
	ServerUrl string `json:"server_url"`
	Name      string `json:"name" binding:"required"`
	Email     string `json:"email" binding:"required,email"`
	Password  string `json:"password" binding:"required,min=8"`
}

// Setup prepares a fresh installation: it writes the server's
// configuration, creates the organization with its first project, and
// creates the first account as the organization's owner, signed in. It
// refuses to run twice: once configured, the endpoint is gone for good,
// and everybody after the first owner is added under Settings → Members.
// Answers the first project, which the console opens next.
func Setup(s *store.Store, reg *module.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		configured, err := s.IsConfigured(ctx)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		if configured {
			c.JSON(http.StatusForbidden, gin.H{"error": "already configured"})
			return
		}
		var req setupRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		serverUrl, err := ServerUrl(req.ServerUrl)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if _, err := platform.CleanName(req.Organization); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "the organization's name is required (up to 80 characters)"})
			return
		}
		if _, err := platform.CleanName(req.Project); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "the first project's name is required (up to 80 characters)"})
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "your name is required"})
			return
		}
		hash, err := hashPassword(req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "hashing failed"})
			return
		}
		now := time.Now().UTC()
		// The configuration goes in first: its fixed _id makes a second,
		// concurrent setup fail here instead of creating a second
		// organization.
		configuration := models.Configuration{
			Id: models.ConfigurationId, Schema: models.PlatformSchema,
			ServerUrl: serverUrl, CreatedAt: now,
		}
		if _, err := s.Platform(store.ColConfig).InsertOne(ctx, configuration); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				c.JSON(http.StatusForbidden, gin.H{"error": "already configured"})
				return
			}
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not save configuration"})
			return
		}
		owner := models.Account{
			Id: models.NewId(), Name: name, Email: normalizeEmail(req.Email),
			PasswordHash: hash, Active: true, CreatedAt: now,
		}
		if _, err := s.Platform(store.ColAccounts).InsertOne(ctx, owner); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not create your account"})
			return
		}
		_, p, err := platform.CreateOrganization(ctx, s, reg, owner.Id, req.Organization, req.Project)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not create the organization"})
			return
		}
		if err := createSession(c, s, owner.Id); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not create session"})
			return
		}
		c.JSON(http.StatusCreated, gin.H{
			"user":    AccountJSON(&owner),
			"project": gin.H{"id": p.Id, "name": p.Name, "org_id": p.OrgId},
		})
	}
}
