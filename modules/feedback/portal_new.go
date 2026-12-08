package feedback

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// PortalNew is the form for a new request; signing in comes first.
func PortalNew() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		here := herePath(c.Request.URL)
		if p.me == nil {
			gatePage(c, p, here)
			return
		}
		pd := newPage(p, here)
		pd.Form = &formView{Type: DefaultType, Types: Types}
		renderPage(c, http.StatusOK, pd)
	}
}
