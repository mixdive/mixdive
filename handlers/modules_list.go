package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/module"
)

// ModulesList returns every feature module with its metadata and enabled
// state — any signed-in account: the sidebar and the
// route table derive from it, not just the admin settings screen. Enabled
// state reads the configuration directly (not the gate cache), so the
// settings screen always shows the truth. chosen says whether the welcome
// screen's first selection has happened — false routes admins there.
func ModulesList(reg *module.Registry) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := CurrentProject(c)
		c.JSON(http.StatusOK, gin.H{
			"modules": ModuleRows(reg, p.DisabledModules),
			"chosen":  p.ModulesChosen,
		})
	}
}

// ModuleRows renders the registry against a disabled list — shared with the
// settings save handler, so a save responds with the same shape the list
// serves.
func ModuleRows(reg *module.Registry, disabled []string) []gin.H {
	off := map[string]bool{}
	for _, k := range disabled {
		off[k] = true
	}
	rows := make([]gin.H, 0, len(reg.All()))
	for _, m := range reg.All() {
		requires := m.Requires
		if requires == nil {
			requires = []string{} // [] on the wire, never null — the web maps over it
		}
		rows = append(rows, gin.H{
			"key":         m.Key,
			"title":       m.Title,
			"tagline":     m.Tagline,
			"description": m.Description,
			"why":         m.Why,
			"requires":    requires,
			"enabled":     !off[m.Key],
		})
	}
	return rows
}
