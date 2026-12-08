package handlers

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/store"
)

// tlsAllowTTL is how long a decision is cached. A handshake for a name that
// has no certificate yet reaches this endpoint, so it must not turn into a
// database read per connection attempt.
const tlsAllowTTL = 30 * time.Second

// TLSAllow answers the reverse proxy's question "may I get a certificate for
// this name?" (compose.yaml runs Caddy with on-demand TLS pointed here). A
// name gets a yes when it is the host of the server URL from the setup
// wizard, which is what removes the proxy from the list of things a
// person configures by hand: fill in the form, open the address, the
// certificate is issued on the first request. claimed adds the names a
// module serves on its own (module.Hosts), each one set by an owner or an
// admin in the console: a feedback portal's domain.
//
// Everything else is a 403, including every name before setup has run. That
// matters: the endpoint is reachable from the proxy alone, but a certificate
// authority is not free to talk to, and an open answer here would let anyone
// pointing a DNS record at this machine spend its rate limit.
func TLSAllow(s *store.Store, claimed func(ctx context.Context, host string) bool) gin.HandlerFunc {
	var (
		mu      sync.RWMutex
		allowed string
		read    time.Time
	)
	host := func(ctx context.Context) string {
		mu.RLock()
		h, at := allowed, read
		mu.RUnlock()
		if !at.IsZero() && time.Since(at) < tlsAllowTTL {
			return h
		}
		h = ""
		if cfg, err := s.GetConfiguration(ctx); err == nil {
			h = certificateHost(cfg.ServerUrl)
		}
		mu.Lock()
		allowed, read = h, time.Now()
		mu.Unlock()
		return h
	}
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		asked := strings.ToLower(strings.TrimSpace(c.Query("domain")))
		h := host(ctx)
		// A claimed name is one an admin set in the console, so none exists
		// before setup; claimed answers from memory.
		if asked != "" && ((h != "" && asked == h) || (claimed != nil && claimed(ctx, asked))) {
			c.Status(http.StatusOK)
			return
		}
		c.Status(http.StatusForbidden)
	}
}

// certificateHost returns the host a publicly trusted certificate may be
// issued for, from the configured server URL. An http:// address means
// nobody is asking for HTTPS. Addresses no certificate authority will
// issue for — an IP, localhost, a bare name with no dot — are refused here
// rather than after a failed challenge.
func certificateHost(serverUrl string) string {
	u, err := url.Parse(serverUrl)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if h == "" || h == "localhost" || !strings.Contains(h, ".") || net.ParseIP(h) != nil {
		return ""
	}
	return h
}
