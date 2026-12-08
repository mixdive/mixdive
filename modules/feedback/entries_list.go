package feedback

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/module"
	"github.com/mixdive/mixdive/store"
)

// listPageSize is how many requests one page of the console's list holds.
const listPageSize = 50

// entriesQuery is the console list's filters: status is open (the
// default), closed, all or one status's key; sort is votes (the default),
// new or updated; q finds text in titles.
type entriesQuery struct {
	Status string `form:"status"`
	Type   string `form:"type"`
	Sort   string `form:"sort"`
	Q      string `form:"q"`
	Page   int    `form:"page"`
}

// entryFilter turns the list's status, type and text filters into a query.
func entryFilter(status, typ, q string) bson.M {
	f := bson.M{}
	switch status {
	case "", "open":
		f["status"] = bson.M{"$in": openStatuses()}
	case "closed":
		f["status"] = bson.M{"$in": closedStatuses()}
	case "all":
	default:
		f["status"] = status
	}
	if typ != "" {
		f["type"] = typ
	}
	if q = strings.TrimSpace(q); q != "" {
		f["title"] = bson.M{"$regex": regexp.QuoteMeta(q), "$options": "i"}
	}
	return f
}

// entrySort is the order of a list.
func entrySort(sort string) bson.D {
	switch sort {
	case "new":
		return bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}
	case "updated":
		return bson.D{{Key: "updated_at", Value: -1}, {Key: "_id", Value: -1}}
	}
	return bson.D{{Key: "votes", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}
}

// entryJSON is a request as the console lists it.
func entryJSON(e Entry, people map[string]personJSON) gin.H {
	row := gin.H{
		"id": e.Id, "title": e.Title, "type": e.Type, "status": e.Status, "votes": e.Votes,
		"created_at": e.CreatedAt, "updated_at": e.UpdatedAt, "author": nil,
	}
	if p, ok := people[e.AuthorId]; ok && e.AuthorId != "" {
		row["author"] = p
	}
	if !e.StatusAt.IsZero() {
		row["status_at"] = e.StatusAt
	}
	return row
}

// EntriesList answers the console's Feedback screen: the summary tiles,
// one page of requests with their authors, and the portal's address.
func EntriesList(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var q entriesQuery
		_ = c.ShouldBindQuery(&q)
		if q.Page < 1 {
			q.Page = 1
		}
		ctx := c.Request.Context()
		d := handlers.Data(c, s)
		fail := func() { c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"}) }

		filter := entryFilter(q.Status, q.Type, q.Q)
		matches, err := d.C(colEntries).CountDocuments(ctx, filter)
		if err != nil {
			fail()
			return
		}
		cur, err := d.C(colEntries).Find(ctx, filter, options.Find().
			SetSort(entrySort(q.Sort)).
			SetSkip(int64((q.Page-1)*listPageSize)).SetLimit(listPageSize).
			SetProjection(bson.M{"body": 0}))
		if err != nil {
			fail()
			return
		}
		var entries []Entry
		if err := cur.All(ctx, &entries); err != nil {
			fail()
			return
		}
		summary, err := listSummary(c, s)
		if err != nil {
			fail()
			return
		}
		ids := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.AuthorId != "" {
				ids = append(ids, e.AuthorId)
			}
		}
		people := peopleJSON(c, s, ids)
		rows := make([]gin.H, 0, len(entries))
		for _, e := range entries {
			rows = append(rows, entryJSON(e, people))
		}
		st, err := loadSettings(ctx, s, handlers.ProjectScope(c))
		if err != nil {
			fail()
			return
		}
		serverUrl := ""
		if cfg, err := s.GetConfiguration(ctx); err == nil {
			serverUrl = cfg.ServerUrl
		}
		c.JSON(http.StatusOK, gin.H{
			"summary": summary, "entries": rows, "matches": matches,
			"page": q.Page, "page_size": listPageSize,
			"statuses": Statuses, "types": Types,
			"portal": gin.H{"on": st.On, "url": st.address(serverUrl)},
		})
	}
}

// listSummary counts the project's requests by status, their votes, the
// people who posted or voted and — with user analytics on — how many of
// them were seen in the product lately.
func listSummary(c *gin.Context, s *store.Store) (gin.H, error) {
	ctx := c.Request.Context()
	d := handlers.Data(c, s)
	cur, err := d.C(colEntries).Aggregate(ctx, bson.A{
		bson.M{"$group": bson.M{"_id": "$status", "n": bson.M{"$sum": 1}, "votes": bson.M{"$sum": "$votes"}}},
	})
	if err != nil {
		return nil, err
	}
	var groups []struct {
		Status string `bson:"_id"`
		N      int64  `bson:"n"`
		Votes  int64  `bson:"votes"`
	}
	if err := cur.All(ctx, &groups); err != nil {
		return nil, err
	}
	byStatus := map[string]int64{}
	for _, st := range Statuses {
		byStatus[st.Key] = 0
	}
	var open, closed, votes, openVotes int64
	for _, g := range groups {
		byStatus[g.Status] += g.N
		votes += g.Votes
		if o, ok := find(Statuses, g.Status); ok && !o.Open {
			closed += g.N
		} else {
			open += g.N
			openVotes += g.Votes
		}
	}
	now := time.Now().UTC()
	newCount, err := d.C(colEntries).CountDocuments(ctx, bson.M{"created_at": bson.M{"$gte": now.AddDate(0, 0, -30)}})
	if err != nil {
		return nil, err
	}
	people, err := participants(c, s)
	if err != nil {
		return nil, err
	}
	out := gin.H{
		"open": open, "closed": closed, "total": open + closed, "votes": votes, "open_votes": openVotes,
		"new_30d": newCount, "by_status": byStatus, "people": len(people), "active_people": nil,
	}
	// active_people stays null while user analytics is off: then nobody
	// is known to be active or not.
	if p := handlers.CurrentProject(c); p == nil || p.ModuleEnabled(module.KeyUsers) {
		var active int64
		if len(people) > 0 {
			sc := handlers.ProjectScope(c)
			active, err = d.C(store.ColUsers).CountDocuments(ctx, bson.M{
				"_id": bson.M{"$in": sc.Ids(people)}, "deleting": bson.M{"$ne": true},
				"last_seen": bson.M{"$gte": now.AddDate(0, 0, -activeDays)},
			})
			if err != nil {
				return nil, err
			}
		}
		out["active_people"] = active
	}
	return out, nil
}

// maxParticipants bounds the people the summary looks up at once.
const maxParticipants = 20000

// participants is everyone who posted or voted, by user id.
func participants(c *gin.Context, s *store.Store) ([]string, error) {
	ctx := c.Request.Context()
	d := handlers.Data(c, s)
	seen := map[string]bool{}
	var out []string
	for _, src := range []struct{ col, field string }{{colVotes, "user_id"}, {colEntries, "author_id"}} {
		vals, err := d.C(src.col).Distinct(ctx, src.field, bson.M{})
		if err != nil {
			return nil, err
		}
		for _, v := range vals {
			id, ok := v.(string)
			if !ok || id == "" || seen[id] || len(out) >= maxParticipants {
				continue
			}
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// pageParam reads a positive page number.
func pageParam(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	return n
}
