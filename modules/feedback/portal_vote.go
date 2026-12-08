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

// PortalVote gives the signed-in person's vote to a request, or takes it
// back when they had voted, then returns to the page they were on. The
// vote's id names the person and the request, so a double click or a
// second tab can never count twice: the count moves only with the vote
// document that was actually added or removed.
func PortalVote(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		entryId := c.Param("id")
		back := p.base + "/requests/" + url.PathEscape(entryId)
		if raw := c.PostForm("return"); raw != "" {
			back = returnPath(p.base, raw)
		}
		if p.me == nil {
			c.Redirect(http.StatusSeeOther, signInHref(p.base, back))
			return
		}
		ctx := c.Request.Context()
		d := s.Data(p.sc)
		if n, err := d.C(colEntries).CountDocuments(ctx, bson.M{"_id": entryId}); err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		} else if n == 0 {
			portalNotFound(c)
			return
		}
		voteId := p.sc.Id(voteKey(entryId, p.me.UserId))
		res, err := d.C(colVotes).DeleteOne(ctx, bson.M{"_id": voteId})
		if err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		delta := -1
		if res.DeletedCount == 0 {
			_, err := d.C(colVotes).InsertOne(ctx, Vote{
				Id: voteId, ProjectId: p.sc.ProjectId, EntryId: entryId, UserId: p.me.UserId, CreatedAt: time.Now().UTC(),
			})
			if mongo.IsDuplicateKeyError(err) {
				// Another tab voted in between: that vote counted already.
				c.Redirect(http.StatusSeeOther, back)
				return
			}
			if err != nil {
				c.AbortWithStatus(http.StatusServiceUnavailable)
				return
			}
			delta = 1
		}
		if _, err := d.C(colEntries).UpdateByID(ctx, entryId, bson.M{"$inc": bson.M{"votes": delta}}); err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		c.Redirect(http.StatusSeeOther, back)
	}
}
