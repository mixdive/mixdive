package feedback

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// maxPostsPerHour is how many requests one person may post in an hour.
const maxPostsPerHour = 10

// PortalSubmit posts a new request for the signed-in person, with their
// own vote on it, and opens its page.
func PortalSubmit(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		if p.me == nil {
			c.Redirect(http.StatusSeeOther, signInHref(p.base, p.base+"/new"))
			return
		}
		f := formView{
			Title: strings.TrimSpace(c.PostForm("title")),
			Body:  strings.TrimSpace(strings.ReplaceAll(c.PostForm("body"), "\r\n", "\n")),
			Type:  c.PostForm("type"), Types: Types,
		}
		if _, ok := find(Types, f.Type); !ok {
			f.Type = DefaultType
		}
		again := func(msg string) {
			pd := newPage(p, p.base+"/new")
			pd.Error = msg
			pd.Form = &f
			renderPage(c, http.StatusBadRequest, pd)
		}
		switch {
		case f.Title == "":
			again("Give your request a title.")
			return
		case len([]rune(f.Title)) > maxTitleLen:
			again("The title is too long: keep it under 140 characters.")
			return
		case len([]rune(f.Body)) > maxBodyLen:
			again("The details are too long: keep them under 5,000 characters.")
			return
		}
		ctx := c.Request.Context()
		d := s.Data(p.sc)
		now := time.Now().UTC()
		recent, err := d.C(colEntries).CountDocuments(ctx, bson.M{"author_id": p.me.UserId, "created_at": bson.M{"$gte": now.Add(-time.Hour)}})
		if err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		if recent >= maxPostsPerHour {
			again("You have posted a lot in the last hour. Try again a little later.")
			return
		}
		e := Entry{
			Id: models.NewId(), ProjectId: p.sc.ProjectId, Title: f.Title, Body: f.Body, Type: f.Type,
			Status: DefaultStatus, AuthorId: p.me.UserId, Votes: 1, CreatedAt: now, UpdatedAt: now,
		}
		if _, err := d.C(colEntries).InsertOne(ctx, e); err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		if _, err := d.C(colVotes).InsertOne(ctx, Vote{
			Id: p.sc.Id(voteKey(e.Id, p.me.UserId)), ProjectId: p.sc.ProjectId,
			EntryId: e.Id, UserId: p.me.UserId, CreatedAt: now,
		}); err != nil {
			// The request is posted; its author's vote is not. Count what
			// the votes say.
			_, _ = d.C(colEntries).UpdateByID(ctx, e.Id, bson.M{"$set": bson.M{"votes": 0}})
		}
		c.Redirect(http.StatusSeeOther, p.base+"/requests/"+url.PathEscape(e.Id)+"?posted=1")
	}
}
