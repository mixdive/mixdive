package demo

import (
	"bytes"
	_ "embed"
	"html"
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/handlers"
	"github.com/mixdive/mixdive/server"
	"github.com/mixdive/mixdive/web"
)

// Social preview for a demo installation.
//
// The console's own index.html carries nothing but the word "Mixdive" —
// the right shell for an installation a company runs for itself, and a
// blank card every time a link to it is pasted into a chat, a post or a
// directory listing. Demo mode is the one shape of Mixdive that exists to
// be shared, so it alone serves the page with a title, a description and
// a preview image, and a company's own console still advertises nobody.
//
// The absolute URLs a crawler needs are built from the request, not from
// the sample's server URL, which belongs to the fictional company: a demo
// answers for whatever host it was reached on, whether that is the public
// one or a laptop.

//go:embed preview.png
var previewImage []byte

// PreviewPath is where the preview image is served, and what the tags point at.
const PreviewPath = "/preview.png"

const (
	previewTitle = "Mixdive live demo: not a mock-up"
	previewAlt   = "Mixdive live demo: not a mock-up, click through the real thing."
)

// previewText is the description a link to the demo unfurls with.
const previewText = "A full Mixdive, filled with a sample online store's data. " +
	"Sign in with one click and see which features people use, " +
	"who your users are and where visitors come from."

// Preview serves the preview image the social tags point at. It is part of
// the binary, so a demo needs nothing hosted anywhere else to unfurl.
func Preview() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "public, max-age=86400")
		c.Data(http.StatusOK, "image/png", previewImage)
	}
}

// SPAFallback serves the console like server.SPAFallback, with the social
// tags added to the page itself. Assets go through the production handler
// untouched; only the HTML is rebuilt, and only for the page.
func SPAFallback() gin.HandlerFunc {
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	assets := server.SPAFallback()
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		// A binary built before the console: production's fallback says so.
		return assets
	}
	head, rest, ok := bytes.Cut(index, []byte("</head>"))
	if !ok {
		panic("demo: the console's index.html has no </head> to add the social tags to")
	}
	head = replaceTitle(head, previewTitle)
	text := previewText

	return func(c *gin.Context) {
		p := c.Request.URL.Path
		if !servesPage(dist, p) {
			assets(c)
			return
		}
		var b bytes.Buffer
		b.Write(head)
		b.WriteString(previewTags(previewBase(c), text))
		b.WriteString("</head>")
		b.Write(rest)
		c.Data(http.StatusOK, "text/html; charset=utf-8", b.Bytes())
	}
}

// servesPage mirrors server.SPAFallback's decision: an API or ingest path
// is a JSON 404, an existing file is the file, and everything else is the
// console's one HTML page.
func servesPage(dist fs.FS, p string) bool {
	if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/ingest/") {
		return false
	}
	if p == "/" {
		return true
	}
	_, err := fs.Stat(dist, strings.TrimPrefix(p, "/"))
	return err != nil
}

// previewBase is the origin the request arrived on, which is the origin a
// crawler just fetched: the only one whose absolute URLs are certain to
// resolve. RequestIsHTTPS reads the first proxy hop, as the session cookie does.
func previewBase(c *gin.Context) string {
	scheme := "http"
	if handlers.RequestIsHTTPS(c) {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}

// previewTags is the block added to the head. Open Graph covers the chat
// apps and the Twitter card tags cover X; both name the image absolutely,
// because a relative one is resolved by too few of them to rely on.
func previewTags(base, description string) string {
	img := html.EscapeString(base + PreviewPath)
	url := html.EscapeString(base + "/")
	title := html.EscapeString(previewTitle)
	text := html.EscapeString(description)
	return "\n" +
		`<meta name="description" content="` + text + `" />` + "\n" +
		`<meta property="og:type" content="website" />` + "\n" +
		`<meta property="og:site_name" content="Mixdive" />` + "\n" +
		`<meta property="og:title" content="` + title + `" />` + "\n" +
		`<meta property="og:description" content="` + text + `" />` + "\n" +
		`<meta property="og:url" content="` + url + `" />` + "\n" +
		`<meta property="og:image" content="` + img + `" />` + "\n" +
		`<meta property="og:image:type" content="image/png" />` + "\n" +
		`<meta property="og:image:width" content="1200" />` + "\n" +
		`<meta property="og:image:height" content="630" />` + "\n" +
		`<meta property="og:image:alt" content="` + html.EscapeString(previewAlt) + `" />` + "\n" +
		`<meta name="twitter:card" content="summary_large_image" />` + "\n" +
		`<meta name="twitter:site" content="@mixdive" />` + "\n" +
		`<meta name="twitter:title" content="` + title + `" />` + "\n" +
		`<meta name="twitter:description" content="` + text + `" />` + "\n" +
		`<meta name="twitter:image" content="` + img + `" />` + "\n" +
		`<meta name="twitter:image:alt" content="` + html.EscapeString(previewAlt) + `" />` + "\n"
}

// replaceTitle rewrites the shell's own <title>, which is what a crawler
// falls back to and what a bookmark keeps. The console sets its own title
// once it runs; this is the one a reader never gets that far to see.
func replaceTitle(head []byte, title string) []byte {
	open := bytes.Index(head, []byte("<title>"))
	if open < 0 {
		return head
	}
	end := bytes.Index(head[open:], []byte("</title>"))
	if end < 0 {
		return head
	}
	var b bytes.Buffer
	b.Write(head[:open])
	b.WriteString("<title>" + html.EscapeString(title) + "</title>")
	b.Write(head[open+end+len("</title>"):])
	return b.Bytes()
}
