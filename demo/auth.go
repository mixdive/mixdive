package demo

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/models"
)

// sessionTTL matches production's sliding 30-day sessions.
const sessionTTL = 30 * 24 * time.Hour

// The gin context keys the demo's middleware stores its findings under.
const (
	ctxAccount  = "mixdive_demo_account"
	ctxRole     = "mixdive_demo_role"
	ctxProject  = "mixdive_demo_project"
	ctxSnapshot = "mixdive_demo_snapshot"
)

// auth is the demo's sign-in: the sample's members against its public
// password, and cookie sessions kept in memory with production's sliding
// renewal. A restart signs everyone out, which a demo can afford; an
// instance that does not know a session answers 401, and the console shows
// the sign-in form again, filled in.
type auth struct {
	src *Source
	mu  sync.Mutex
	m   map[string]*sessionEntry
}

type sessionEntry struct {
	accountId string
	expires   time.Time
}

func newAuth(src *Source) *auth {
	return &auth{src: src, m: map[string]*sessionEntry{}}
}

// member finds a member of the sample by email or by account id.
func (a *auth) member(match func(*Account) bool) *Account {
	ds := a.src.Dataset()
	for i := range ds.Accounts {
		if match(&ds.Accounts[i]) {
			return &ds.Accounts[i]
		}
	}
	return nil
}

type loginRequest struct {
	Email    string `json:"email" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// Login signs a member of the sample in. Every failure answers the same
// 401, like production; there is no failed-sign-in limit, since every
// password here is public.
func (a *auth) Login() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req loginRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
			return
		}
		email := strings.TrimSpace(req.Email)
		acc := a.member(func(m *Account) bool { return strings.EqualFold(m.Email, email) })
		if acc == nil || !acc.Active || subtle.ConstantTimeCompare([]byte(Password), []byte(req.Password)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid email or password"})
			return
		}
		token := handlers.NewToken(32)
		a.mu.Lock()
		a.m[token] = &sessionEntry{accountId: acc.Id, expires: time.Now().UTC().Add(sessionTTL)}
		a.mu.Unlock()
		handlers.SetSessionCookie(c, token, int(sessionTTL.Seconds()))
		c.JSON(http.StatusOK, gin.H{"user": handlers.AccountJSON(&acc.Account)})
	}
}

// Logout drops the session and clears the cookie.
func (a *auth) Logout() gin.HandlerFunc {
	return func(c *gin.Context) {
		if token, err := c.Cookie(handlers.SessionCookie); err == nil && token != "" {
			a.mu.Lock()
			delete(a.m, token)
			a.mu.Unlock()
		}
		handlers.SetSessionCookie(c, "", -1)
		c.Status(http.StatusNoContent)
	}
}

// RequireSession resolves the cookie to a member, renewing the session
// under half its life, as production's does.
func (a *auth) RequireSession() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(handlers.SessionCookie)
		if err != nil || token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "not signed in"})
			return
		}
		now := time.Now().UTC()
		a.mu.Lock()
		entry := a.m[token]
		if entry != nil && !entry.expires.After(now) {
			delete(a.m, token)
			entry = nil
		}
		if entry != nil && entry.expires.Sub(now) < sessionTTL/2 {
			entry.expires = now.Add(sessionTTL)
			handlers.SetSessionCookie(c, token, int(sessionTTL.Seconds()))
		}
		a.mu.Unlock()
		if entry == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "session expired"})
			return
		}
		acc := a.member(func(m *Account) bool { return m.Id == entry.accountId })
		if acc == nil || !acc.Active {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "account deactivated"})
			return
		}
		c.Set(ctxAccount, acc)
		c.Next()
	}
}

// currentMember returns the member RequireSession resolved, or nil.
func currentMember(c *gin.Context) *Account {
	if v, ok := c.Get(ctxAccount); ok {
		if a, ok := v.(*Account); ok {
			return a
		}
	}
	return nil
}

// currentRole returns the member's role on an organization or project
// route.
func currentRole(c *gin.Context) models.Role {
	if v, ok := c.Get(ctxRole); ok {
		if r, ok := v.(models.Role); ok {
			return r
		}
	}
	return ""
}

// currentProject returns the project requireProject resolved.
func currentProject(c *gin.Context) *models.Project {
	if v, ok := c.Get(ctxProject); ok {
		if p, ok := v.(*models.Project); ok {
			return p
		}
	}
	return nil
}

// snap returns the snapshot of the request's project: the sample's data
// for the store, an empty one for a project nothing was sent to.
func snap(c *gin.Context) *snapshot {
	v, _ := c.Get(ctxSnapshot)
	s, _ := v.(*snapshot)
	return s
}

// Me is the console's first call: the member, the organization with their
// role there and its projects, and where to land.
func Me(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		acc := currentMember(c)
		ds := src.Dataset()
		projects := make([]gin.H, 0, len(ds.Projects))
		for _, p := range ds.Projects {
			projects = append(projects, gin.H{"id": p.Id, "name": p.Name})
		}
		c.JSON(http.StatusOK, gin.H{
			"user": handlers.AccountJSON(&acc.Account),
			"organizations": []gin.H{{
				"id": ds.Organization.Id, "name": ds.Organization.Name, "role": acc.Role, "projects": projects,
			}},
			"last_project_id": acc.LastProjectId,
		})
	}
}

// requireOrg checks the :orgId parameter names the sample's organization;
// anything else answers 404, as production's RequireOrg does.
func requireOrg(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Param("orgId") != src.Dataset().Organization.Id {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "organization not found"})
			return
		}
		c.Set(ctxRole, currentMember(c).Role)
		c.Next()
	}
}

// requireProject resolves the project from X-Project-Id, as production's
// RequireProject does, and puts its snapshot on the request.
func requireProject(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(handlers.ProjectHeader)
		if id == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "no project chosen"})
			return
		}
		s, p, ok := src.ProjectSnapshot(id)
		if !ok {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "project not found"})
			return
		}
		c.Set(ctxSnapshot, s)
		c.Set(ctxProject, p)
		c.Set(ctxRole, currentMember(c).Role)
		c.Next()
	}
}

// requireAdmin lets owners and admins through; members get 403.
func requireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !currentRole(c).Manage() {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admins only"})
			return
		}
		c.Next()
	}
}

// requireServerAdmin lets the organization's owners and admins see
// Settings → Server; anyone else gets an unknown path's 404.
func requireServerAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !currentMember(c).Role.Manage() {
			c.Abort()
			handlers.NotFound(c)
			return
		}
		c.Next()
	}
}

// requireModule answers 404 "module disabled" for a module the project
// has switched off, as production's RequireModule does.
func requireModule(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !currentProject(c).ModuleEnabled(key) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "module disabled"})
		}
	}
}
