package demo

import (
	"fmt"
	"hash/fnv"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mixdive/mixdive/models"
)

// Profile photos in a demo.
//
// A case states the photo URL its fictional company's apps sent, on a host
// under the reserved .example domain that no one can serve — the true
// fact, and what the received log shows. Rendered as is, every photo in
// every user list would fail to load and fall back to initials, so a demo
// could never show what the console does with photos. Instead the demo
// draws each photo itself: a stated URL on an .example host is handed to
// the console as this server's own /avatars/<seed>.svg, on the origin the
// request arrived on (previewBase, as the social preview does), and the
// seed — the stated file name — always draws the same person.

// avatarPrefix is where the drawn photos are served.
const avatarPrefix = "/avatars/"

// avatarSeed is what a drawn photo's file name may contain: the case's
// usernames and staff names, lowercase ASCII.
var avatarSeed = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)

// pictureURL is the photo a demo response carries for a stated picture.
func pictureURL(c *gin.Context, stated string) string {
	p := models.PictureURL(stated)
	if p == "" {
		return ""
	}
	u, err := url.Parse(p)
	if err != nil || !strings.HasSuffix(strings.ToLower(u.Hostname()), ".example") {
		return p
	}
	seed := strings.TrimSuffix(strings.Trim(u.Path, "/"), path.Ext(u.Path))
	seed = strings.ToLower(strings.ReplaceAll(seed, "/", "-"))
	if !avatarSeed.MatchString(seed) {
		return ""
	}
	return previewBase(c) + avatarPrefix + seed + ".svg"
}

// Avatar serves one drawn photo. Unknown shapes of name are a plain 404.
func Avatar() gin.HandlerFunc {
	return func(c *gin.Context) {
		seed, ok := strings.CutSuffix(c.Param("file"), ".svg")
		if !ok || !avatarSeed.MatchString(seed) {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, "image/svg+xml; charset=utf-8", []byte(drawAvatar(seed)))
	}
}

// The drawing's palettes: soft backgrounds, skin tones with the shade
// their neck takes, hair colors and shirts in the console's series colors.
var (
	avatarBackgrounds = []string{"#dbe8f8", "#f6e3c7", "#e4dcf3", "#d8efe0", "#f5dbe0", "#e2e9ec", "#efe6d2", "#d9eef0"}
	avatarSkins       = [][2]string{
		{"#f8d9c4", "#ecc4aa"}, {"#efc29f", "#dfab85"}, {"#d9a07a", "#c68b64"},
		{"#b97c54", "#a56a44"}, {"#8d5a3b", "#7a4b2f"}, {"#6b4329", "#5a3721"},
	}
	avatarHairColors = []string{"#2b2522", "#4a3226", "#6e4a2f", "#a8693c", "#d6b26e", "#9a9590"}
	avatarShirts     = []string{"#2a78d6", "#dd8f2e", "#8a67c8", "#3f8f6b", "#c4505e", "#4f5b66", "#2f6f8f"}
	avatarHair       = []string{
		// short crop
		`<path d="M20.5 25c-.5-7.5 4.5-12 11.5-12s12 4.5 11.5 12c-2.5-4-6.5-5.5-11.5-5.5s-9 1.5-11.5 5.5z"/>`,
		// side part
		`<path d="M20.5 27c-1.5-9 3.5-15 12-15 7.5 0 12 5 11 13-3-5-8-7-14-6.5-4 .5-7 3.5-9 8.5z"/>`,
		// long
		`<path d="M19 30c-1-11 4.5-17.5 13-17.5S46 19 45 30v13c-2 0-3.5-1-3.5-3V27c-2.5-4.5-6-6.5-9.5-6.5s-7 2-9.5 6.5v13c0 2-1.5 3-3.5 3z"/>`,
		// bun
		`<path d="M20.5 25c-.5-7.5 4.5-12 11.5-12s12 4.5 11.5 12c-2.5-4-6.5-5.5-11.5-5.5s-9 1.5-11.5 5.5z"/><circle cx="32" cy="11" r="4.5"/>`,
		// curls
		`<circle cx="23" cy="21" r="4"/><circle cx="27" cy="16.5" r="4.5"/><circle cx="32.5" cy="15" r="4.5"/><circle cx="38" cy="16.5" r="4.5"/><circle cx="42" cy="21" r="4"/>`,
		// buzz cut
		`<path opacity=".55" d="M21.5 24c1-6.5 5-10.5 10.5-10.5s9.5 4 10.5 10.5c-3-2.5-6.5-3.5-10.5-3.5s-7.5 1-10.5 3.5z"/>`,
	}
)

// drawAvatar draws the person a seed names: head and shoulders on a soft
// ground, every choice taken from the seed's hash.
func drawAvatar(seed string) string {
	h := fnv.New64a()
	h.Write([]byte(seed))
	v := h.Sum64()
	pick := func(n int) int {
		i := int(v % uint64(n))
		v /= uint64(n)
		return i
	}
	bg := avatarBackgrounds[pick(len(avatarBackgrounds))]
	skin := avatarSkins[pick(len(avatarSkins))]
	hairColor := avatarHairColors[pick(len(avatarHairColors))]
	shirt := avatarShirts[pick(len(avatarShirts))]
	hair := avatarHair[pick(len(avatarHair))]
	glasses := pick(4) == 0

	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="64" height="64">`)
	fmt.Fprintf(&b, `<rect width="64" height="64" fill="%s"/>`, bg)
	// The figure is drawn on a 64-unit grid and enlarged a fifth about the
	// face, so it fills the frame the way a cropped photo does.
	b.WriteString(`<g transform="translate(32 38) scale(1.2) translate(-32 -38)">`)
	fmt.Fprintf(&b, `<path d="M8 64c1-12 11-19 24-19s23 7 24 19z" fill="%s"/>`, shirt)
	fmt.Fprintf(&b, `<path d="M27 37h10v8c0 3-10 3-10 0z" fill="%s"/>`, skin[1])
	fmt.Fprintf(&b, `<ellipse cx="32" cy="27" rx="11" ry="12.5" fill="%s"/>`, skin[0])
	b.WriteString(`<circle cx="28" cy="28" r="1.2" fill="#1f1b18"/><circle cx="36" cy="28" r="1.2" fill="#1f1b18"/>`)
	b.WriteString(`<path d="M29 33.5q3 2.2 6 0" fill="none" stroke="#1f1b18" stroke-width="1.2" stroke-linecap="round"/>`)
	fmt.Fprintf(&b, `<g fill="%s">%s</g>`, hairColor, hair)
	if glasses {
		b.WriteString(`<g fill="none" stroke="#1f1b18" stroke-width="1.1"><circle cx="27.5" cy="28" r="3.3"/><circle cx="36.5" cy="28" r="3.3"/><path d="M30.8 28h2.4"/></g>`)
	}
	b.WriteString(`</g></svg>`)
	return b.String()
}
