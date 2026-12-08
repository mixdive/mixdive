package feedback

import (
	"net/http"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/store"
)

// PortalEntry is one request's page on the portal.
func PortalEntry(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		here := herePath(c.Request.URL)
		if !p.st.Public && p.me == nil {
			gatePage(c, p, here)
			return
		}
		ctx := c.Request.Context()
		d := s.Data(p.sc)
		var e Entry
		err := d.C(colEntries).FindOne(ctx, bson.M{"_id": c.Param("id")}).Decode(&e)
		if err == mongo.ErrNoDocuments {
			portalNotFound(c)
			return
		}
		if err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		people, voted, err := boardContext(ctx, d, p, []Entry{e})
		if err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		pd := newPage(p, here)
		switch c.Query("posted") {
		case "1":
			pd.Notice = "Your request is posted. Others can now vote for it."
		}
		if c.Query("signin") == "failed" {
			pd.Error = "Signing in did not work: the link was not valid or has expired. Try again."
		}
		v := entryViewOf(p, e, people, voted[e.Id], time.Now().UTC())
		pd.Entry = &v
		renderPage(c, http.StatusOK, pd)
	}
}

// PortalOldEntry keeps links to a request on the earlier feedback platform
// (/entry/<id>) working: imported requests kept their ids.
func PortalOldEntry() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		c.Redirect(http.StatusMovedPermanently, p.base+"/requests/"+url.PathEscape(c.Param("id")))
	}
}
