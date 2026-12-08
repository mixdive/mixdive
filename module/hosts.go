package module

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// Hosts lets a module serve whole host names of its own beside the
// server's address: the feedback module's portal on feedback.example.com.
// A request whose host a module claims goes to that module's handler
// before any route of the server's, so neither the console nor the API
// answers on such a name. The reverse proxy's certificate question
// (/api/tls/allow) asks the same table, so a claimed name gets HTTPS the
// way the server's own address does.
//
// server.New installs the table's middleware ahead of every route and
// hands the table to each module's Routes hook (RouteDeps.Hosts).
type Hosts struct {
	mu     sync.RWMutex
	claims []HostClaim
}

// HostClaim is one module's claim on host names.
type HostClaim struct {
	// Serves reports whether the module serves host (lowercase, without a
	// port). It is asked on every request the server receives, so it
	// answers from memory.
	Serves func(ctx context.Context, host string) bool
	// Handler serves a request on a host Serves claimed, whatever its path.
	Handler http.Handler
}

// Claim adds a module's claim.
func (h *Hosts) Claim(c HostClaim) {
	h.mu.Lock()
	h.claims = append(h.claims, c)
	h.mu.Unlock()
}

// claim is the claim that serves host, if any.
func (h *Hosts) claim(ctx context.Context, host string) (HostClaim, bool) {
	h.mu.RLock()
	claims := h.claims
	h.mu.RUnlock()
	if host == "" {
		return HostClaim{}, false
	}
	for _, c := range claims {
		if c.Serves(ctx, host) {
			return c, true
		}
	}
	return HostClaim{}, false
}

// Claimed reports whether a module serves host.
func (h *Hosts) Claimed(ctx context.Context, host string) bool {
	_, ok := h.claim(ctx, HostName(host))
	return ok
}

// Middleware hands a request on a claimed host to the module that claimed
// it, and lets every other request through.
func (h *Hosts) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if cl, ok := h.claim(c.Request.Context(), HostName(c.Request.Host)); ok {
			cl.Handler.ServeHTTP(c.Writer, c.Request)
			c.Abort()
		}
	}
}

// HostName is a request's host as a claim compares it: lowercase, without
// a port or a trailing dot.
func HostName(raw string) string {
	h := strings.TrimSpace(raw)
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.TrimSuffix(strings.ToLower(h), ".")
}
