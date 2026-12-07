package demo

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// SetupStatus answers what production's does for a set-up server without a
// captcha, plus a "demo" block: the console marks itself read-only and opens
// the sign-in form filled in with the demo account and its password, so
// signing in is one click.
func SetupStatus(src *Source) gin.HandlerFunc {
	return func(c *gin.Context) {
		ds := src.Dataset()
		c.JSON(http.StatusOK, gin.H{
			"configured":       true,
			"server_url":       ds.ServerUrl,
			"captcha_site_key": "",
			"demo":             gin.H{"company": ds.Organization.Name, "email": DemoEmail, "password": Password},
		})
	}
}
