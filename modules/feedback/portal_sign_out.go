package feedback

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// PortalSignOut ends the visitor's portal sign-in.
func PortalSignOut(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		if token, err := c.Cookie(sessionCookie); err == nil && token != "" {
			_, _ = s.Data(p.sc).C(colSessions).DeleteOne(c.Request.Context(), bson.M{"_id": tokenHash(token)})
		}
		http.SetCookie(c.Writer, &http.Cookie{
			Name: sessionCookie, Value: "", Path: p.home(), MaxAge: -1, HttpOnly: true,
			Secure: handlers.RequestIsHTTPS(c), SameSite: http.SameSiteLaxMode,
		})
		c.Redirect(http.StatusSeeOther, p.home())
	}
}
