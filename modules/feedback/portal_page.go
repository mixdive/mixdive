package feedback

import (
	"embed"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

//go:embed portal.html
var portalFS embed.FS

var portalTmpl = template.Must(template.New("portal.html").Funcs(template.FuncMap{
	"initial": func(name string) string {
		for _, r := range name {
			return strings.ToUpper(string(r))
		}
		return "?"
	},
	// voteArgs hands the vote button its page and its request.
	"voteArgs": func(page, entry any) map[string]any {
		return map[string]any{"Page": page, "Entry": entry}
	},
}).ParseFS(portalFS, "portal.html"))

// pageData is everything a portal page renders from. Exactly one of
// Board, Entry, Form and Gate is set: the page that renders.
type pageData struct {
	Title       string // the portal's title
	Intro       string
	Logo        string
	Base        string // the portal's path, "" on its own domain
	Home        string // the board's address: Base, or / on its own domain
	Here        string // this page's path, where signing in comes back to
	SignInHref  string
	SignInLabel string
	CanSignIn   bool
	Me          *meView
	Demo        bool
	Notice      string
	Error       string

	Board *boardView
	Entry *entryView
	Form  *formView
	Gate  *gateView
}

type meView struct {
	Name  string
	Photo string
}

type tabView struct {
	Label string
	Count int64
	Href  string
	On    bool
}

type boardView struct {
	Tabs    []tabView
	Sorts   []tabView
	Q       string
	Entries []entryView
	More    string // the next page's address, when there is one
	Empty   string
}

type entryView struct {
	Id          string
	Href        string
	VoteHref    string
	Title       string
	Body        string
	TypeLabel   string
	Status      string
	StatusLabel string
	Votes       int
	Voted       bool
	Author      string
	AuthorPhoto string
	When        string
}

type formView struct {
	Title, Body, Type string
	Types             []Option
}

type gateView struct {
	Message string
}

// newPage starts a page of the portal p.
func newPage(p *portal, here string) pageData {
	title := p.st.Title
	if title == "" {
		title = "Feedback"
	}
	label := p.st.SignInLabel
	if label == "" {
		label = "Sign in"
	}
	pd := pageData{
		Title: title, Intro: p.st.Intro, Logo: p.st.Logo, Base: p.base, Home: p.home(), Here: here,
		SignInHref: signInHref(p.base, here), SignInLabel: label,
		CanSignIn: p.st.signInReady() && !p.demo, Demo: p.demo,
	}
	if p.me != nil {
		name := p.me.Name
		if name == "" {
			name = "Signed in"
		}
		pd.Me = &meView{Name: name, Photo: p.me.Photo}
	}
	return pd
}

// renderPage writes a portal page.
func renderPage(c *gin.Context, status int, pd pageData) {
	c.Status(status)
	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := portalTmpl.ExecuteTemplate(c.Writer, "portal.html", pd); err != nil {
		log.Printf("feedback: portal page: %v", err)
	}
}

// portalNotFound is the page for an address that names no open portal,
// and for a request the portal does not have.
func portalNotFound(c *gin.Context) {
	c.Abort()
	c.Status(http.StatusNotFound)
	c.Header("Content-Type", "text/html; charset=utf-8")
	_, _ = c.Writer.WriteString(`<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">` +
		`<title>Not found</title><body style="font-family:system-ui,sans-serif;background:#f9f9f7;color:#52514e;display:grid;place-items:center;min-height:90vh;margin:0">` +
		`<p>There is no feedback board at this address.</p></body>`)
}

// gatePage asks a visitor to sign in before the board shows.
func gatePage(c *gin.Context, p *portal, here string) {
	pd := newPage(p, here)
	msg := "Sign in to see the requests and add yours."
	if !pd.CanSignIn && !p.demo {
		msg = "This board is not taking sign-ins yet."
	}
	pd.Gate = &gateView{Message: msg}
	renderPage(c, http.StatusOK, pd)
}

// dayLabel is how the portal dates a request.
func dayLabel(t time.Time, now time.Time) string {
	if t.Year() == now.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2, 2006")
}

// entryViewOf renders one request for the portal.
func entryViewOf(p *portal, e Entry, people map[string]Person, voted bool, now time.Time) entryView {
	v := entryView{
		Id: e.Id, Href: p.base + "/requests/" + url.PathEscape(e.Id), Title: e.Title, Body: e.Body,
		TypeLabel: label(Types, e.Type), Status: e.Status, StatusLabel: label(Statuses, e.Status),
		Votes: e.Votes, Voted: voted, When: dayLabel(e.CreatedAt, now),
	}
	v.VoteHref = v.Href + "/vote"
	if a, ok := people[e.AuthorId]; ok && e.AuthorId != "" {
		v.Author, v.AuthorPhoto = a.Name, a.Photo
	}
	return v
}

// boardHref is the board's address (home) with its filters.
func boardHref(home, tab, sort, q string, page int) string {
	v := url.Values{}
	if tab != "" && tab != "open" {
		v.Set("tab", tab)
	}
	if sort != "" && sort != "top" {
		v.Set("sort", sort)
	}
	if q != "" {
		v.Set("q", q)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if enc := v.Encode(); enc != "" {
		return home + "?" + enc
	}
	return home
}
