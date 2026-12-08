package feedback

import (
	"context"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// A portal can have a domain of its own (feedback.example.com): people
// reach it there at the root, and the server's console and API do not
// answer on that name. The module claims every portal domain set on the
// server (module.Hosts); the claim is asked on every request the server
// receives, so the names are kept in memory and read again at most every
// domainsTTL — and at once in the process that saved a change.

// domainsTTL is how long the list of portal domains is trusted. Another
// instance of the server picks up a saved domain within this time.
const domainsTTL = 30 * time.Second

// domains is the list of portal domains on the server.
type domains struct {
	s *store.Store

	mu         sync.Mutex
	names      map[string]bool // nil until first read
	read       time.Time
	refreshing bool
}

func newDomains(s *store.Store) *domains { return &domains{s: s} }

// serves reports whether host is a portal's domain. The first call reads
// the list while every other request waits for it; after that a stale list
// is read again by one request while the others use the one they have. A
// list that cannot be read keeps the one there was.
func (d *domains) serves(ctx context.Context, host string) bool {
	d.mu.Lock()
	if d.names == nil {
		defer d.mu.Unlock()
		names, err := d.load(ctx)
		if err != nil {
			names = map[string]bool{}
		}
		d.names, d.read = names, time.Now()
		return d.names[host]
	}
	names := d.names
	stale := time.Since(d.read) >= domainsTTL && !d.refreshing
	if stale {
		d.refreshing = true
	}
	d.mu.Unlock()
	if stale {
		fresh, err := d.load(ctx)
		d.mu.Lock()
		if err == nil {
			d.names = fresh
		}
		d.read, d.refreshing = time.Now(), false
		names = d.names
		d.mu.Unlock()
	}
	return names[host]
}

// forget makes the next request read the list again (after a save).
func (d *domains) forget() {
	d.mu.Lock()
	d.read = time.Time{}
	d.mu.Unlock()
}

// load reads every portal domain set on the server, open portals and
// closed ones alike: a closed portal's domain still answers with the
// portal's not-found page, never with the console. The server's own host
// is left out, so a server URL changed to a portal's domain later still
// reaches the console.
func (d *domains) load(ctx context.Context) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	cur, err := d.s.AllProjects(colSettings).Find(ctx, bson.M{"domain": bson.M{"$type": "string"}},
		options.Find().SetProjection(bson.M{"domain": 1}))
	var rows []Settings
	if err == nil {
		err = cur.All(ctx, &rows)
	}
	if err != nil {
		log.Printf("feedback: reading portal domains: %v", err)
		return nil, err
	}
	own := ""
	if cfg, err := d.s.GetConfiguration(ctx); err == nil {
		own = hostOf(cfg.ServerUrl)
	}
	names := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.Domain != "" && r.Domain != own {
			names[r.Domain] = true
		}
	}
	return names, nil
}

// domainRouter serves the portal on its own domain: the same pages as at
// /feedback/<slug>, at the root of the name. Every other path is the
// portal's not-found page.
func domainRouter(s *store.Store) http.Handler {
	r := gin.New()
	g := r.Group("", portalOnDomain(s))
	g.GET("/", PortalBoard(s))
	g.GET("/new", PortalNew())
	g.POST("/new", PortalSubmit(s))
	g.GET("/requests/:id", PortalEntry(s))
	g.GET("/entry/:id", PortalOldEntry())
	g.POST("/requests/:id/vote", PortalVote(s))
	g.GET("/signin", PortalSignIn(s))
	g.POST("/signout", PortalSignOut(s))
	r.NoRoute(func(c *gin.Context) {
		portalHeaders(c)
		portalNotFound(c)
	})
	return r
}

// claimDomains claims the portal domains on the server's host table.
func claimDomains(h *module.Hosts, s *store.Store, d *domains) {
	if h == nil {
		return
	}
	h.Claim(module.HostClaim{Serves: d.serves, Handler: domainRouter(s)})
}
