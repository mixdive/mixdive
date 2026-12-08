package feedback

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/store"
)

// boardPageSize is how many requests one page of the board shows.
const boardPageSize = 30

// boardTabs are the board's status tabs: what is still open (the
// default), what shipped, and everything.
var boardTabs = []struct{ key, label string }{{"open", "Open"}, {"done", "Done"}, {"all", "All"}}

// boardSorts are the board's orders: most votes first (the default), or
// newest first.
var boardSorts = []struct{ key, label string }{{"top", "Top"}, {"new", "New"}}

// boardStatus is the status filter of a board tab.
func boardStatus(tab string) bson.M {
	switch tab {
	case "done":
		return bson.M{"status": "done"}
	case "all":
		return bson.M{}
	}
	return bson.M{"status": bson.M{"$in": openStatuses()}}
}

// PortalBoard is the portal's home: the requests, with their votes.
func PortalBoard(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		here := herePath(c.Request.URL)
		if !p.st.Public && p.me == nil {
			gatePage(c, p, here)
			return
		}
		tab, sort, q := c.Query("tab"), c.Query("sort"), strings.TrimSpace(c.Query("q"))
		page := pageParam(c.Query("page"))
		ctx := c.Request.Context()
		d := s.Data(p.sc)

		filter := boardStatus(tab)
		if q != "" {
			filter = mergeFilter(filter, entryFilter("all", "", q))
		}
		order := bson.D{{Key: "votes", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}
		if sort == "new" {
			order = bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}
		}
		cur, err := d.C(colEntries).Find(ctx, filter, options.Find().SetSort(order).
			SetSkip(int64((page-1)*boardPageSize)).SetLimit(boardPageSize+1))
		if err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		var entries []Entry
		if err := cur.All(ctx, &entries); err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		more := len(entries) > boardPageSize
		if more {
			entries = entries[:boardPageSize]
		}
		counts := map[string]int64{}
		for _, t := range boardTabs {
			f := boardStatus(t.key)
			if q != "" {
				f = mergeFilter(f, entryFilter("all", "", q))
			}
			n, err := d.C(colEntries).CountDocuments(ctx, f)
			if err != nil {
				c.AbortWithStatus(http.StatusServiceUnavailable)
				return
			}
			counts[t.key] = n
		}
		people, voted, err := boardContext(ctx, d, p, entries)
		if err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}

		pd := newPage(p, here)
		if c.Query("signin") == "failed" {
			pd.Error = "Signing in did not work: the link was not valid or has expired. Try again."
		}
		pd.Board = boardOf(p, entries, people, voted, counts, tab, sort, q, page, more, time.Now().UTC())
		renderPage(c, http.StatusOK, pd)
	}
}

// boardOf lays the board out, shared with the demo.
func boardOf(p *portal, entries []Entry, people map[string]Person, voted map[string]bool, counts map[string]int64, tab, sort, q string, page int, more bool, now time.Time) *boardView {
	if tab != "done" && tab != "all" {
		tab = "open"
	}
	if sort != "new" {
		sort = "top"
	}
	b := &boardView{Q: q}
	for _, t := range boardTabs {
		b.Tabs = append(b.Tabs, tabView{Label: t.label, Count: counts[t.key], Href: boardHref(p.home(), t.key, sort, q, 1), On: t.key == tab})
	}
	for _, o := range boardSorts {
		b.Sorts = append(b.Sorts, tabView{Label: o.label, Href: boardHref(p.home(), tab, o.key, q, 1), On: o.key == sort})
	}
	for _, e := range entries {
		b.Entries = append(b.Entries, entryViewOf(p, e, people, voted[e.Id], now))
	}
	if more {
		b.More = boardHref(p.home(), tab, sort, q, page+1)
	}
	switch {
	case q != "":
		b.Empty = "No request matches your search."
	case tab == "done":
		b.Empty = "Nothing has shipped from this board yet."
	default:
		b.Empty = "No requests yet. Be the first to post one."
	}
	return b
}

// boardContext loads the authors of the listed requests and which of
// them the signed-in person voted for.
func boardContext(ctx context.Context, d *store.ProjectData, p *portal, entries []Entry) (map[string]Person, map[string]bool, error) {
	people := map[string]Person{}
	voted := map[string]bool{}
	var authorIds, voteIds []string
	for _, e := range entries {
		if e.AuthorId != "" {
			authorIds = append(authorIds, p.sc.Id(e.AuthorId))
		}
		if p.me != nil {
			voteIds = append(voteIds, p.sc.Id(voteKey(e.Id, p.me.UserId)))
		}
	}
	if len(authorIds) > 0 {
		cur, err := d.C(colPeople).Find(ctx, bson.M{"_id": bson.M{"$in": authorIds}})
		if err != nil {
			return nil, nil, err
		}
		var ps []Person
		if err := cur.All(ctx, &ps); err != nil {
			return nil, nil, err
		}
		for _, ps := range ps {
			people[ps.UserId] = ps
		}
	}
	if len(voteIds) > 0 {
		cur, err := d.C(colVotes).Find(ctx, bson.M{"_id": bson.M{"$in": voteIds}}, options.Find().SetProjection(bson.M{"entry_id": 1}))
		if err != nil {
			return nil, nil, err
		}
		var vs []Vote
		if err := cur.All(ctx, &vs); err != nil {
			return nil, nil, err
		}
		for _, v := range vs {
			voted[v.EntryId] = true
		}
	}
	return people, voted, nil
}

// mergeFilter adds b's conditions to a.
func mergeFilter(a, b bson.M) bson.M {
	out := bson.M{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
