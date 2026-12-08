package feedback

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// The portal is the module's public face: the pages a company's users
// open at <server URL>/feedback/<slug>, or at the root of the portal's own
// domain (domain.go), outside the console. Its pages are rendered here
// from Go templates (portal.html), so it needs no build of its own. Every
// request finds its project from the address or the domain, checks the
// project is live and has the module on, and reaches the data only
// through that project's scope.

// portalRoutes registers the portal on the server's root.
func portalRoutes(r gin.IRouter, s *store.Store) {
	g := r.Group("/feedback/:slug", portalOpen(s))
	g.GET("", PortalBoard(s))
	g.GET("/new", PortalNew())
	g.POST("/new", PortalSubmit(s))
	g.GET("/requests/:id", PortalEntry(s))
	g.GET("/entry/:id", PortalOldEntry())
	g.POST("/requests/:id/vote", PortalVote(s))
	g.GET("/signin", PortalSignIn(s))
	g.POST("/signout", PortalSignOut(s))
}

// sessionCookie is the portal's sign-in cookie; its path is the portal's
// (/ on its own domain), so two portals on one server keep their sign-ins
// apart.
const sessionCookie = "mixdive_feedback"

// sessionTTL is how long a portal sign-in lasts.
const sessionTTL = 30 * 24 * time.Hour

// Session is one portal sign-in. Only the token's hash is stored.
type Session struct {
	Id        string    `bson:"_id"` // sha256 of the cookie's token, hex
	ProjectId string    `bson:"project_id"`
	UserId    string    `bson:"user_id"`
	CreatedAt time.Time `bson:"created_at"`
	ExpiresAt time.Time `bson:"expires_at"`
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// portal is what every portal request knows once portalOpen let it in.
type portal struct {
	st   *Settings
	sc   store.Scope
	base string  // the portal's path: /feedback/<slug>, or "" on its own domain
	me   *Person // nil until the visitor signs in
	demo bool
}

// home is the board's address: the portal's path, or / on its own domain.
func (p *portal) home() string {
	if p.base == "" {
		return "/"
	}
	return p.base
}

// onDomain reports whether the request reached the portal on its own
// domain.
func (p *portal) onDomain() bool { return p.base == "" }

const ctxPortal = "mixdive_feedback_portal"

func currentPortal(c *gin.Context) *portal {
	p, _ := c.Get(ctxPortal)
	return p.(*portal)
}

// findPortal is the portal a filter on its unique address or domain names:
// the one lookup across every project, after which everything runs in that
// project's scope. A portal that is closed, in a project that is gone or
// with the module off there, is no portal.
func findPortal(c *gin.Context, s *store.Store, filter bson.M) (*Settings, bool) {
	ctx := c.Request.Context()
	var st Settings
	err := s.AllProjects(colSettings).FindOne(ctx, filter).Decode(&st)
	if err != nil {
		if err != mongo.ErrNoDocuments {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return nil, false
		}
		portalNotFound(c)
		return nil, false
	}
	sc := store.Scope{ProjectId: st.ProjectId}
	if _, err := s.Project(ctx, sc.ProjectId); err != nil || s.ModuleDisabled(ctx, sc, Key) {
		portalNotFound(c)
		return nil, false
	}
	return &st, true
}

// portalOpen finds the portal the address names and lets the request in:
// the portal must exist and be open, its project live and the module on
// there; anything else is the portal's not-found page, so nobody learns
// which addresses exist. A portal that answers on its own domain sends
// people there instead.
func portalOpen(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		portalHeaders(c)
		slug := c.Param("slug")
		if !slugPattern.MatchString(slug) {
			portalNotFound(c)
			return
		}
		st, ok := findPortal(c, s, bson.M{"slug": slug, "on": true})
		if !ok {
			return
		}
		if st.domainLive() {
			toDomain(c, st.Domain, portalPath(slug))
			return
		}
		enterPortal(c, s, &portal{st: st, sc: store.Scope{ProjectId: st.ProjectId}, base: portalPath(slug)})
	}
}

// portalOnDomain lets a request on a portal's own domain in, by the same
// rules as portalOpen. The first request to arrive there over HTTPS marks
// the domain as answering, which moves the /feedback/<slug> address over
// to it.
func portalOnDomain(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		portalHeaders(c)
		host := module.HostName(c.Request.Host)
		st, ok := findPortal(c, s, bson.M{"domain": host})
		if !ok {
			return
		}
		sc := store.Scope{ProjectId: st.ProjectId}
		if st.DomainSeenAt == nil && handlers.RequestIsHTTPS(c) {
			now := time.Now().UTC()
			if _, err := s.Data(sc).C(colSettings).UpdateOne(c.Request.Context(),
				bson.M{"_id": sc.ProjectId, "domain": host, "domain_seen_at": bson.M{"$exists": false}},
				bson.M{"$set": bson.M{"domain_seen_at": now}}); err == nil {
				st.DomainSeenAt = &now
			}
		}
		if !st.On {
			portalNotFound(c)
			return
		}
		enterPortal(c, s, &portal{st: st, sc: sc, base: ""})
	}
}

// toDomain sends a request on the /feedback/<slug> address to the same
// page on the portal's domain, query (a sign-in token included) and all.
// A form posted to the old address lands on the board: its post cannot
// follow, the domain's origin check would refuse it.
func toDomain(c *gin.Context, domain, base string) {
	c.Abort()
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.Redirect(http.StatusSeeOther, domainURL(domain)+"/")
		return
	}
	rest := strings.TrimPrefix(c.Request.URL.Path, base)
	if rest == "" {
		rest = "/"
	}
	target := domainURL(domain) + rest
	if q := c.Request.URL.RawQuery; q != "" {
		target += "?" + q
	}
	c.Redirect(http.StatusFound, target)
}

// enterPortal lets a request into a portal it found: a sign-in token
// arriving from the company's app (auth.custom) is exchanged for a session
// first and taken out of the address, a form posted from another site is
// refused, and a sign-in cookie names the visitor.
func enterPortal(c *gin.Context, s *store.Store, p *portal) {
	c.Set(ctxPortal, p)
	if c.Request.Method != http.MethodGet && !sameOrigin(c) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	if token := c.Query("auth.custom"); token != "" && c.Request.Method == http.MethodGet {
		exchangeToken(c, s, p, token)
		c.Abort()
		return
	}
	if cookie, err := c.Cookie(sessionCookie); err == nil && cookie != "" {
		p.me = sessionPerson(c.Request.Context(), s, p.sc, cookie)
	}
	c.Next()
}

// portalHeaders keeps the portal's pages private to their visitor: never
// cached, and no address of theirs sent along to another site.
func portalHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "same-origin")
	c.Header("X-Content-Type-Options", "nosniff")
}

// sameOrigin refuses a form posted from another site. The cookie is
// SameSite=Lax already; this is the second lock, for browsers that send an
// Origin header (every current one does on a POST).
func sameOrigin(c *gin.Context) bool {
	origin := c.GetHeader("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && strings.EqualFold(u.Host, c.Request.Host)
}

// exchangeToken signs the visitor in with the token the company's app
// sent back, then sends them to the same page without it.
func exchangeToken(c *gin.Context, s *store.Store, p *portal, token string) {
	q := c.Request.URL.Query()
	q.Del("auth.custom")
	q.Del("signin")
	now := time.Now().UTC()
	person, err := verifyToken(token, p.st.Secret, now)
	if err == nil {
		err = startSession(c, s, p, person, now)
	}
	if err != nil {
		q.Set("signin", "failed")
	}
	target := c.Request.URL.Path
	if enc := q.Encode(); enc != "" {
		target += "?" + enc
	}
	c.Redirect(http.StatusSeeOther, target)
}

// startSession records the person and sets the portal's cookie.
func startSession(c *gin.Context, s *store.Store, p *portal, person signIn, now time.Time) error {
	ctx := c.Request.Context()
	d := s.Data(p.sc)
	if err := upsertPerson(ctx, d, p.sc, person, now); err != nil {
		return err
	}
	token := handlers.NewToken(32)
	if _, err := d.C(colSessions).InsertOne(ctx, Session{
		Id: tokenHash(token), ProjectId: p.sc.ProjectId, UserId: person.UserId,
		CreatedAt: now, ExpiresAt: now.Add(sessionTTL),
	}); err != nil {
		return err
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: sessionCookie, Value: token, Path: p.home(),
		MaxAge: int(sessionTTL / time.Second), HttpOnly: true,
		Secure: handlers.RequestIsHTTPS(c), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// sessionPerson is the person a portal cookie signs in, or nil.
func sessionPerson(ctx context.Context, s *store.Store, sc store.Scope, token string) *Person {
	d := s.Data(sc)
	var sess Session
	if err := d.C(colSessions).FindOne(ctx, bson.M{"_id": tokenHash(token)}).Decode(&sess); err != nil {
		return nil
	}
	if time.Now().After(sess.ExpiresAt) {
		return nil
	}
	var person Person
	if err := d.C(colPeople).FindOne(ctx, bson.M{"_id": sc.Id(sess.UserId)}).Decode(&person); err != nil {
		return nil
	}
	return &person
}

// returnPath keeps a return address inside the portal (base is its
// path, "" on its own domain), or falls back to the board.
func returnPath(base, raw string) string {
	home := base
	if home == "" {
		home = "/"
	}
	if strings.ContainsAny(raw, "\\\r\n") || strings.Contains(raw, "//") {
		return home
	}
	if raw == home || strings.HasPrefix(raw, base+"/") || (base != "" && strings.HasPrefix(raw, base+"?")) {
		return raw
	}
	return home
}

// herePath is the page's address to come back to, without the one-time
// notices (posted, signin) and a sign-in token.
func herePath(u *url.URL) string {
	q := u.Query()
	q.Del("posted")
	q.Del("signin")
	q.Del("auth.custom")
	if enc := q.Encode(); enc != "" {
		return u.Path + "?" + enc
	}
	return u.Path
}

// signInHref is the portal's sign-in link, coming back to path.
func signInHref(base, path string) string {
	return base + "/signin?return=" + url.QueryEscape(path)
}
