package feedback

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/store"
)

// SettingsGet answers the project's portal settings (Settings → Feedback
// portal), the signing secret included: the panel is the project's
// admins', and they hand the secret to their app.
func SettingsGet(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		st, err := loadSettings(ctx, s, handlers.ProjectScope(c))
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		serverUrl := ""
		if cfg, err := s.GetConfiguration(ctx); err == nil {
			serverUrl = cfg.ServerUrl
		}
		c.JSON(http.StatusOK, settingsJSON(st, serverUrl, handlers.CurrentProject(c).Name))
	}
}

// settingsJSON is the panel's shape, shared with the save and the demo.
// The address the panel offers before a slug is chosen is suggested from
// the project's name. portal_url is the portal's path on the server;
// address is the link people use (the domain once it answers).
func settingsJSON(st *Settings, serverUrl, projectName string) gin.H {
	slug := st.Slug
	suggested := suggestSlug(projectName)
	if slug != "" {
		suggested = slug
	}
	title := st.Title
	if title == "" {
		title = projectName
	}
	return gin.H{
		"on":             st.On,
		"public":         st.Public,
		"slug":           slug,
		"suggested_slug": suggested,
		"portal_url":     portalURL(serverUrl, suggested),
		"server_url":     serverUrl,
		"server_host":    hostOf(serverUrl),
		"domain":         st.Domain,
		"domain_url":     domainURL(st.Domain),
		"domain_live":    st.domainLive(),
		"address":        st.address(serverUrl),
		"title":          title,
		"intro":          st.Intro,
		"logo":           st.Logo,
		"sign_in_url":    st.SignInURL,
		"sign_in_label":  st.SignInLabel,
		"secret":         st.Secret,
		"statuses":       Statuses,
		"types":          Types,
	}
}
