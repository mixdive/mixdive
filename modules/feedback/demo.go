package feedback

import (
	"hash/fnv"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/module"
)

// The demo's feedback: a board for the sample online store, written and
// voted on by the sample's own customers, so a request's voters link to
// their user pages and their analytics. Generated from the sample's people
// once a day and served read-only by the same JSON and page builders as
// the real routes.

// demoSlug is the sample portal's address.
const demoSlug = "acme"

type demoRequest struct {
	title, body, typ, status string
	// pull is how much people want it: the share of the sample's
	// customers who vote for it, in thousandths.
	pull    uint32
	daysAgo int
}

var demoRequests = []demoRequest{
	{"Apple Pay and Google Pay at checkout", "Typing my card on the phone is the slowest part of buying anything. Every other shop I use has a one-tap wallet button.", "feature_request", "planned", 46, 142},
	{"Keep my cart when I switch from the app to the website", "I add things on the bus in the app and want to finish on my laptop at home, but the cart is empty there.", "feature_request", "in_progress", 41, 118},
	{"Push notifications when my order ships", "An email is easy to miss. A notification from the app when the parcel leaves and when it is out for delivery would be perfect.", "feature_request", "done", 37, 165},
	{"Gift wrapping and a gift note", "Half of what I buy here is for other people. Let me add wrapping and a short note at checkout.", "feature_request", "evaluating", 22, 96},
	{"Dark mode in the iOS app", "", "feature_request", "backlog", 19, 61},
	{"A size guide on every clothing page", "I returned two jackets last month because the sizes ran small. A size chart per product would save us both the return.", "feature_request", "planned", 28, 133},
	{"Coupon field disappears on mobile Safari", "On iPhone the coupon field closes as soon as I tap into it, so I cannot use the code from the newsletter.", "bug", "done", 12, 74},
	{"Share my wishlist with friends", "Before birthdays my family asks what I want. A link to my wishlist would answer that.", "feature_request", "backlog", 16, 52},
	{"Filter products by delivery date", "When I need something by Friday I want to see only what arrives by Friday.", "feature_request", "evaluating", 21, 88},
	{"Email me when an item is back in stock", "The sneakers I want are sold out in my size. Tell me when they are back instead of making me check every day.", "feature_request", "in_progress", 33, 104},
	{"Returns without a printer", "I do not own a printer. A QR code I can show at the parcel shop would make returns painless.", "feature_request", "planned", 24, 77},
	{"App crashes when I open an order from a notification", "Tapping the shipping notification opens the app and it closes straight away. Opening the order from the menu works.", "bug", "in_progress", 9, 23},
	{"Pay in installments", "For larger orders like the coffee machine, splitting the payment over three months would help.", "feature_request", "evaluating", 18, 69},
	{"Show the delivery cost before I enter my address", "I only learn the shipping price at the last step. Show an estimate on the product page.", "feature_request", "backlog", 15, 47},
	{"Compare two products side by side", "", "feature_request", "backlog", 9, 39},
	{"Search does not find products by brand", "Searching for the brand name returns nothing, but the brand is in the product title.", "bug", "done", 11, 125},
	{"The store in German", "Many of my friends would order here if the store were in German.", "feature_request", "evaluating", 13, 58},
	{"Recently viewed products on the home page", "", "feature_request", "done", 14, 150},
	{"Same-day delivery in the city", "", "feature_request", "evaluating", 17, 33},
	{"Reorder a past order in one tap", "I buy the same coffee and filters every month. A Buy again button on the order would save me ten minutes.", "feature_request", "planned", 23, 81},
	{"Reviews with photos", "Photos from other buyers tell me more than the description does.", "feature_request", "backlog", 12, 29},
	{"Where do I download my invoice?", "I need invoices for my company's expenses and cannot find them in my account.", "support", "done", 6, 110},
	{"Sign in with Apple", "", "feature_request", "done", 15, 170},
	{"A loyalty points program", "Points for every order, spent on discounts later.", "feature_request", "cancelled", 10, 140},
	{"The chat bubble covers the checkout button", "On small phones the help chat bubble sits right on top of the Place order button.", "bug", "done", 8, 45},
	{"Pick up my order at a store", "", "feature_request", "backlog", 10, 14},
	{"Save more than one delivery address", "I send things to my office and to my parents. Picking from saved addresses would be faster.", "feature_request", "backlog", 7, 6},
	{"The product photos do not zoom on Android", "", "bug", "backlog", 4, 3},
}

// demoSample is one day's sample: the requests, their votes and the people.
type demoSample struct {
	entries []Entry
	votes   map[string][]Vote // by request, newest first
	people  map[string]module.DemoPerson
}

type demoSource struct {
	d   module.DemoDeps
	mu  sync.Mutex
	day string
	s   *demoSample
}

// sample returns today's sample, generating it once a day.
func (src *demoSource) sample() *demoSample {
	now := time.Now().UTC()
	day := now.Format("2006-01-02")
	src.mu.Lock()
	defer src.mu.Unlock()
	if src.s == nil || src.day != day {
		src.s, src.day = buildDemoSample(src.d.People(), now), day
	}
	return src.s
}

// demoHash is a stable number for a pair of strings.
func demoHash(a, b string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(a))
	h.Write([]byte{0})
	h.Write([]byte(b))
	return h.Sum32()
}

// buildDemoSample writes the board: each request by one of the customers
// who were around on the day it was posted, voted for by a share of the
// customers who use the board — more often by those seen lately — on days
// after it was posted. Every choice is a hash of the person and the request, so the
// sample reads the same on every instance and changes only as the
// sample's people do.
func buildDemoSample(people []module.DemoPerson, now time.Time) *demoSample {
	today := now.Truncate(24 * time.Hour)
	out := &demoSample{votes: map[string][]Vote{}, people: map[string]module.DemoPerson{}}
	var named []module.DemoPerson
	for _, p := range people {
		if p.Name != "" && p.Id != "" {
			named = append(named, p)
		}
	}
	sort.Slice(named, func(i, j int) bool { return named[i].Id < named[j].Id })
	for i, r := range demoRequests {
		id := "0199a1de-feed-7000-8000-" + strings.Repeat("0", 10) + string(rune('a'+i/10)) + string(rune('0'+i%10))
		created := today.AddDate(0, 0, -r.daysAgo).Add(time.Duration(demoHash(r.title, "at")%(14*3600)+8*3600) * time.Second)
		if created.After(now) {
			created = now.Add(-time.Hour)
		}
		e := Entry{
			Id: id, Title: r.title, Body: r.body, Type: r.typ, Status: r.status,
			CreatedAt: created, UpdatedAt: created,
		}
		if r.status != DefaultStatus {
			e.StatusAt = created.Add(time.Duration(demoHash(r.title, "status")%(uint32(r.daysAgo)*86400/2+3600)) * time.Second)
			if e.StatusAt.After(now) {
				e.StatusAt = now.Add(-time.Hour)
			}
			e.UpdatedAt = e.StatusAt
		}
		// The author: the customer with the lowest hash among those first
		// seen before the request.
		best := uint32(0)
		for _, p := range named {
			if p.FirstSeen.After(created) {
				continue
			}
			if h := demoHash(p.Id, r.title); e.AuthorId == "" || h < best {
				e.AuthorId, best = p.Id, h
			}
		}
		var votes []Vote
		span := now.Sub(created)
		for _, p := range named {
			if p.FirstSeen.After(now) {
				continue
			}
			// About one customer in seven takes part in the board at all,
			// and those seen lately vote more often.
			pull := r.pull * 6
			if now.Sub(p.LastSeen) <= activeDays*24*time.Hour {
				pull = pull * 3 / 2
			}
			engaged := demoHash(p.Id, "engaged")%100 < 14
			if p.Id != e.AuthorId && (!engaged || demoHash(p.Id, r.title+"vote")%1000 >= pull) {
				continue
			}
			at := created
			if p.Id != e.AuthorId && span > time.Minute {
				at = created.Add(time.Duration(demoHash(p.Id, r.title+"when")%uint32(span/time.Second)) * time.Second)
			}
			if p.FirstSeen.After(at) {
				at = p.FirstSeen
			}
			votes = append(votes, Vote{EntryId: id, UserId: p.Id, CreatedAt: at})
			out.people[p.Id] = p
		}
		if e.AuthorId != "" {
			for _, p := range named {
				if p.Id == e.AuthorId {
					out.people[p.Id] = p
				}
			}
		}
		sort.Slice(votes, func(i, j int) bool { return votes[i].CreatedAt.After(votes[j].CreatedAt) })
		e.Votes = len(votes)
		out.votes[id] = votes
		out.entries = append(out.entries, e)
	}
	return out
}

// demoRoutes serves the module's read routes in demo mode, from the
// sample; everything that would change something is refused by the
// demo's read-only guard before it gets here.
func demoRoutes(d module.DemoDeps) {
	src := &demoSource{d: d}
	d.Authed.GET("/feedback", d.Gate, src.list())
	d.Authed.GET("/feedback/:id", d.Gate, src.get())
	d.Admin.GET("/settings/feedback", d.Gate, src.settings())
	g := d.Public.Group("/feedback/:slug", src.portal())
	g.GET("", src.board())
	g.GET("/new", func(c *gin.Context) { gatePage(c, currentPortal(c), herePath(c.Request.URL)) })
	g.GET("/requests/:id", src.entry())
	g.GET("/entry/:id", PortalOldEntry())
	g.GET("/signin", func(c *gin.Context) { gatePage(c, currentPortal(c), currentPortal(c).base) })
}

// entriesOf is the sample's requests for the project a request names:
// the sample company's project has them, the others have none.
func (src *demoSource) entriesOf(c *gin.Context) (*demoSample, bool) {
	s := src.sample()
	return s, src.d.ProjectId(c) == src.d.SampleProject
}

// demoPeopleJSON is the sample's people as the console shows them.
func (src *demoSource) demoPeopleJSON(c *gin.Context, s *demoSample, ids []string) map[string]personJSON {
	out := map[string]personJSON{}
	for _, id := range ids {
		p, ok := s.people[id]
		if !ok {
			out[id] = personJSON{Id: id, Name: id}
			continue
		}
		fs, ls := p.FirstSeen, p.LastSeen
		out[id] = personJSON{Id: id, Name: p.Name, Photo: src.d.Photo(c, p.Picture), Profile: true, FirstSeen: &fs, LastSeen: &ls}
	}
	return out
}

func (src *demoSource) list() gin.HandlerFunc {
	return func(c *gin.Context) {
		var q entriesQuery
		_ = c.ShouldBindQuery(&q)
		if q.Page < 1 {
			q.Page = 1
		}
		s, ok := src.entriesOf(c)
		var all []Entry
		if ok {
			all = s.entries
		}
		var matched []Entry
		for _, e := range all {
			if demoMatches(e, q.Status, q.Type, q.Q) {
				matched = append(matched, e)
			}
		}
		demoSort(matched, q.Sort)
		start := (q.Page - 1) * listPageSize
		page := []Entry{}
		if start < len(matched) {
			page = matched[start:min(len(matched), start+listPageSize)]
		}
		var ids []string
		for _, e := range page {
			ids = append(ids, e.AuthorId)
		}
		people := src.demoPeopleJSON(c, s, ids)
		rows := make([]gin.H, 0, len(page))
		for _, e := range page {
			rows = append(rows, entryJSON(e, people))
		}
		now := time.Now().UTC()
		byStatus := map[string]int64{}
		for _, st := range Statuses {
			byStatus[st.Key] = 0
		}
		var open, closed, votes, openVotes, newCount int64
		participants := map[string]bool{}
		for _, e := range all {
			byStatus[e.Status]++
			votes += int64(e.Votes)
			if o, _ := find(Statuses, e.Status); o.Open {
				open++
				openVotes += int64(e.Votes)
			} else {
				closed++
			}
			if now.Sub(e.CreatedAt) <= 30*24*time.Hour {
				newCount++
			}
			participants[e.AuthorId] = true
			for _, v := range s.votes[e.Id] {
				participants[v.UserId] = true
			}
		}
		delete(participants, "")
		active := 0
		for id := range participants {
			if p, ok := s.people[id]; ok && now.Sub(p.LastSeen) <= activeDays*24*time.Hour {
				active++
			}
		}
		portal := gin.H{"on": false, "url": ""}
		if ok {
			portal = gin.H{"on": true, "url": portalURL(src.d.ServerUrl, demoSlug)}
		}
		c.JSON(http.StatusOK, gin.H{
			"summary": gin.H{
				"open": open, "closed": closed, "total": open + closed, "votes": votes, "open_votes": openVotes,
				"new_30d": newCount, "by_status": byStatus, "people": len(participants), "active_people": active,
			},
			"entries": rows, "matches": len(matched), "page": q.Page, "page_size": listPageSize,
			"statuses": Statuses, "types": Types, "portal": portal,
		})
	}
}

func (src *demoSource) get() gin.HandlerFunc {
	return func(c *gin.Context) {
		s, ok := src.entriesOf(c)
		if ok {
			for _, e := range s.entries {
				if e.Id != c.Param("id") {
					continue
				}
				votes := s.votes[e.Id]
				if len(votes) > maxVoters {
					votes = votes[:maxVoters]
				}
				ids := []string{e.AuthorId}
				for _, v := range votes {
					ids = append(ids, v.UserId)
				}
				c.JSON(http.StatusOK, entryDetailJSON(e, votes, src.demoPeopleJSON(c, s, ids),
					portalURL(src.d.ServerUrl, demoSlug), time.Now().UTC()))
				return
			}
		}
		handlers.NotFound(c)
	}
}

func (src *demoSource) settings() gin.HandlerFunc {
	return func(c *gin.Context) {
		st := &Settings{}
		name := "Acme Wholesale"
		if src.d.ProjectId(c) == src.d.SampleProject {
			st = demoSettings()
			name = st.Title
		}
		c.JSON(http.StatusOK, settingsJSON(st, src.d.ServerUrl, name))
	}
}

// demoSettings is the sample store's portal.
func demoSettings() *Settings {
	return &Settings{
		Slug: demoSlug, On: true, Public: true, Title: "Acme Store",
		Intro:     "Tell us what would make shopping with us better, and vote for the ideas you want most. We read every request.",
		SignInURL: "https://www.acme-ecommerce.example/account/feedback-sign-in", SignInLabel: "Sign in with your Acme account",
		Secret: "demo-secret-the-demo-never-signs-anyone-in",
	}
}

// portal lets a request into the sample portal, as portalOpen does on a
// real server — signed out, always: the demo signs nobody in.
func (src *demoSource) portal() gin.HandlerFunc {
	return func(c *gin.Context) {
		portalHeaders(c)
		if c.Param("slug") != demoSlug {
			portalNotFound(c)
			return
		}
		c.Set(ctxPortal, &portal{st: demoSettings(), base: portalPath(demoSlug), demo: true})
		c.Next()
	}
}

func (src *demoSource) portalPeople(c *gin.Context, s *demoSample) map[string]Person {
	out := map[string]Person{}
	for id, p := range s.people {
		out[id] = Person{UserId: id, Name: p.Name, Photo: src.d.Photo(c, p.Picture)}
	}
	return out
}

func (src *demoSource) board() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		s := src.sample()
		tab, sortKey, q := c.Query("tab"), c.Query("sort"), strings.TrimSpace(c.Query("q"))
		page := pageParam(c.Query("page"))
		status := "open"
		switch tab {
		case "done":
			status = "done"
		case "all":
			status = "all"
		}
		counts := map[string]int64{}
		var matched []Entry
		for _, e := range s.entries {
			for _, t := range boardTabs {
				if demoMatches(e, t.key, "", q) {
					counts[t.key]++
				}
			}
			if demoMatches(e, status, "", q) {
				matched = append(matched, e)
			}
		}
		if sortKey == "new" {
			demoSort(matched, "new")
		} else {
			demoSort(matched, "votes")
		}
		start := (page - 1) * boardPageSize
		var shown []Entry
		if start < len(matched) {
			shown = matched[start:min(len(matched), start+boardPageSize)]
		}
		pd := newPage(p, herePath(c.Request.URL))
		pd.Board = boardOf(p, shown, src.portalPeople(c, s), nil, counts, tab, sortKey, q, page,
			start+boardPageSize < len(matched), time.Now().UTC())
		renderPage(c, http.StatusOK, pd)
	}
}

func (src *demoSource) entry() gin.HandlerFunc {
	return func(c *gin.Context) {
		p := currentPortal(c)
		s := src.sample()
		for _, e := range s.entries {
			if e.Id == c.Param("id") {
				pd := newPage(p, herePath(c.Request.URL))
				v := entryViewOf(p, e, src.portalPeople(c, s), false, time.Now().UTC())
				pd.Entry = &v
				renderPage(c, http.StatusOK, pd)
				return
			}
		}
		portalNotFound(c)
	}
}

// demoMatches is entryFilter for the sample in memory.
func demoMatches(e Entry, status, typ, q string) bool {
	switch status {
	case "", "open":
		if o, _ := find(Statuses, e.Status); !o.Open {
			return false
		}
	case "closed":
		if o, _ := find(Statuses, e.Status); o.Open {
			return false
		}
	case "all":
	default:
		if e.Status != status {
			return false
		}
	}
	if typ != "" && e.Type != typ {
		return false
	}
	if q = strings.TrimSpace(q); q != "" && !strings.Contains(strings.ToLower(e.Title), strings.ToLower(q)) {
		return false
	}
	return true
}

// demoSort is entrySort for the sample in memory.
func demoSort(es []Entry, by string) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		switch by {
		case "new":
			return a.CreatedAt.After(b.CreatedAt)
		case "updated":
			return a.UpdatedAt.After(b.UpdatedAt)
		}
		if a.Votes != b.Votes {
			return a.Votes > b.Votes
		}
		return a.CreatedAt.After(b.CreatedAt)
	})
}
