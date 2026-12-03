package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/platform"
	"github.com/mixdive/mixdive/store"
)

// ProjectHeader names the project a console request is about. The console
// sends it on every call it makes inside a project.
const ProjectHeader = "X-Project-Id"

// Context keys RequireProject stores its findings under.
const (
	ctxScope   = "mixdive_project_scope"
	ctxProject = "mixdive_project"
	ctxRole    = "mixdive_role"
)

// RequireProject resolves the project a request is about and checks that
// the signed-in account may open it: the project must exist and not be
// being deleted, and the account must be a member of the project's
// organization. Anything else answers 404 — the same answer as a project
// that does not exist, so a project id says nothing about whose it is.
// Mount after RequireSession.
//
// This is the one place a console request gets its project; handlers read
// it as ProjectScope(c) and reach its data through Data(c, s).
func RequireProject(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(ProjectHeader)
		if id == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "no project chosen"})
			return
		}
		u := CurrentUser(c)
		if u == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "not signed in"})
			return
		}
		ctx := c.Request.Context()
		p, err := s.Project(ctx, id)
		if errors.Is(err, mongo.ErrNoDocuments) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "project not found"})
			return
		}
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		m, err := platform.Membership(ctx, s, u.Id, p.OrgId)
		if errors.Is(err, mongo.ErrNoDocuments) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "project not found"})
			return
		}
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.Set(ctxScope, store.Scope{ProjectId: p.Id})
		c.Set(ctxProject, p)
		c.Set(ctxRole, m.Role)
		c.Next()
	}
}

// ProjectScope returns the project scope of the current request. Outside
// RequireProject it is the zero Scope, which store.Data refuses.
func ProjectScope(c *gin.Context) store.Scope {
	if v, ok := c.Get(ctxScope); ok {
		if sc, ok := v.(store.Scope); ok {
			return sc
		}
	}
	return store.Scope{}
}

// CurrentProject returns the project RequireProject resolved, or nil.
func CurrentProject(c *gin.Context) *models.Project {
	if v, ok := c.Get(ctxProject); ok {
		if p, ok := v.(*models.Project); ok {
			return p
		}
	}
	return nil
}

// CurrentRole returns the signed-in account's role in the organization of
// the current project or organization route, "" outside one.
func CurrentRole(c *gin.Context) models.Role {
	if v, ok := c.Get(ctxRole); ok {
		if r, ok := v.(models.Role); ok {
			return r
		}
	}
	return ""
}
