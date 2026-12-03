package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/store"
)

// Logout ends the current session (server-side delete + cookie clear).
func Logout(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		if token, err := c.Cookie(SessionCookie); err == nil && token != "" {
			_, _ = s.Platform(store.ColSessions).DeleteOne(c.Request.Context(), bson.M{"_id": token})
		}
		SetSessionCookie(c, "", -1)
		c.Status(http.StatusNoContent)
	}
}
