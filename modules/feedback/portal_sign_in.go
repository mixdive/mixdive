package feedback

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// PortalSignIn sends the visitor to the company's sign-in page with the
// address to come back to (callback_url); the company's app sends them
// back there with a token in auth.custom, which the portal exchanges for
// a session. The address is the portal's own domain when the visitor is
// on it (a name an admin set, matched against the request), else the
// server's own address (Settings → Server), never what a request claims
// its host is. The address never carries a query string: apps written for
// the earlier feedback platform append "?auth.custom=" to it as it is.
func PortalSignIn(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		back := returnPath(p.base, c.Query("return"))
		if !p.st.signInReady() || p.demo {
			gatePage(c, p, back)
			return
		}
		if i := strings.IndexByte(back, '?'); i >= 0 {
			back = back[:i]
		}
		origin := ""
		switch {
		case p.onDomain():
			origin = "http://" + p.st.Domain
			if handlers.RequestIsHTTPS(c) {
				origin = domainURL(p.st.Domain)
			}
		default:
			if cfg, err := s.GetConfiguration(c.Request.Context()); err == nil {
				origin = strings.TrimRight(cfg.ServerUrl, "/")
			}
			if origin == "" {
				scheme := "http"
				if c.Request.TLS != nil {
					scheme = "https"
				}
				origin = scheme + "://" + c.Request.Host
			}
		}
		sep := "?"
		if strings.Contains(p.st.SignInURL, "?") {
			sep = "&"
		}
		c.Redirect(http.StatusSeeOther, p.st.SignInURL+sep+"callback_url="+url.QueryEscape(origin+back))
	}
}
