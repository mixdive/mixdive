// Request-context derivation: the module turns
// the cheap header copies captured at enqueue — User-Agent, Accept-Language,
// the trusted geo headers — plus the client's context object into the
// session-scoped dimensions. Nothing here talks to the network and nothing
// reads a data file: geography exists exactly when the operator's proxy
// says so, and the client IP is never captured at all.
package webstats

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	ua "github.com/mileusna/useragent"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/module"
)

// contextPayload is the reserved client context object. Unknown keys
// are ignored by construction — this is the whole schema.
type contextPayload struct {
	Resolution  string  `json:"resolution,omitempty"`
	Density     float64 `json:"density,omitempty"`
	Language    string  `json:"language,omitempty"`
	Referrer    string  `json:"referrer,omitempty"`
	UtmSource   string  `json:"utm_source,omitempty"`
	UtmMedium   string  `json:"utm_medium,omitempty"`
	UtmCampaign string  `json:"utm_campaign,omitempty"`
}

// visitorCtx is everything the visitor pipeline needs for one item: the
// resolved identities plus the session-scoped dimensions.
type visitorCtx struct {
	deviceId  string
	sessionId string

	os, osVersion           string
	browser, browserVersion string
	deviceType              string
	resolution              string
	density                 float64
	language, country, city string
	referrerDomain          string
	utmSource, utmMedium    string
	utmCampaign             string
}

// maxVisitorIdLen caps device and session ids. Oversized ids are
// ignored, never truncated — a truncated identity could collide.
const maxVisitorIdLen = 64

// techDims is the User-Agent-derived slice of the dimensions, memoized per
// queue item (one parse serves every item of a track envelope).
type techDims struct {
	os, osVersion, browser, browserVersion, deviceType string
}

// resolutionRe validates the context's "WxH" resolution string.
var resolutionRe = regexp.MustCompile(`^\d{1,5}x\d{1,5}$`)

// countryRe validates a two-letter country code from the trusted geo
// header. Cloudflare's "XX" (unknown) and "T1" (Tor) are rejected by shape
// or by the explicit exclusion.
var countryRe = regexp.MustCompile(`^[A-Z]{2}$`)

// resolveVisitor merges the item-level collection fields with the queue
// item's envelope-level stamps (item wins) and derives the
// dimensions. Returns a zero-device ctx when no device id was sent, which
// switches the whole visitor pipeline off for this item.
func (h *hooks) resolveVisitor(ec *module.EventContext) visitorCtx {
	item := ec.Item
	vc := visitorCtx{
		deviceId:  visitorId(ec.DeviceId, item.DeviceId),
		sessionId: visitorId(ec.SessionId, item.SessionId),
	}
	if vc.deviceId == "" {
		return visitorCtx{} // a session without a device is ignored
	}

	tech := h.deriveTech(item)
	vc.os, vc.osVersion = tech.os, tech.osVersion
	vc.browser, vc.browserVersion = tech.browser, tech.browserVersion
	vc.deviceType = tech.deviceType

	if c := strings.ToUpper(strings.TrimSpace(item.GeoCountry)); countryRe.MatchString(c) && c != "XX" {
		vc.country = c
	}
	vc.city = capValue(item.GeoCity, 64)

	// Item-level context overrides the envelope's; both are optional.
	raw := item.Context
	if len(ec.Context) > 0 {
		raw = ec.Context
	}
	var cp contextPayload
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &cp) // malformed context degrades to empty, never fails the item
	}
	if r := strings.TrimSpace(cp.Resolution); resolutionRe.MatchString(r) {
		vc.resolution = r
	}
	if cp.Density > 0 && cp.Density <= 16 {
		vc.density = cp.Density
	}
	vc.language = capValue(cp.Language, 16)
	if vc.language == "" {
		vc.language = firstLanguage(item.AcceptLanguage)
	}
	vc.referrerDomain = referrerDomain(cp.Referrer)
	vc.utmSource = capValue(cp.UtmSource, 128)
	vc.utmMedium = capValue(cp.UtmMedium, 128)
	vc.utmCampaign = capValue(cp.UtmCampaign, 128)
	return vc
}

// visitorId picks the item-level id over the envelope's, dropping oversized
// values entirely.
func visitorId(itemLevel, envelope string) string {
	for _, candidate := range []string{itemLevel, envelope} {
		candidate = strings.TrimSpace(candidate)
		if candidate != "" && len(candidate) <= maxVisitorIdLen {
			return candidate
		}
	}
	return ""
}

// deriveTech parses the captured User-Agent, memoized per queue item. The
// one slot is shared by every request processing at once, so it is locked
// and only ever a speed-up: an item whose entry another request replaced is
// simply parsed again. The app's platform is per queue item too (one API
// key per request), so the memo stays exact.
func (h *hooks) deriveTech(item *models.QueueItem) techDims {
	h.memoMu.Lock()
	if h.techMemoId == item.Id && item.Id != "" {
		t := h.techMemo
		h.memoMu.Unlock()
		return t
	}
	h.memoMu.Unlock()
	t := parseTech(item.UserAgent, item.Platform)
	h.memoMu.Lock()
	h.techMemoId, h.techMemo = item.Id, t
	h.memoMu.Unlock()
	return t
}

// parseTech maps a User-Agent string onto the technology dimensions.
// Versions are majored to bound agg_dims cardinality: OS keeps
// major.minor ("iOS 17.5"), browsers keep the major only ("Chrome 126").
//
// Native apps: a mobile app talking to the HTTP API sends its HTTP
// library's user agent — "okhttp/4.12.0", "Dart/3.2 (dart:io)",
// "Acme/123 CFNetwork/1494.0.7 Darwin/23.4.0" — which names no OS and no
// device, and whose first product token the parser reports as a browser.
// So a browser is only taken from a browser's user agent, and the app's
// platform — from its API key, never the payload — supplies the OS and the
// device type the user agent left out.
func parseTech(userAgent string, platform models.Platform) techDims {
	var t techDims
	if strings.TrimSpace(userAgent) != "" {
		a := ua.Parse(userAgent)
		t.os = strings.TrimSpace(a.OS)
		if t.os != "" {
			if v := majorVersion(a.OSVersion, 2); v != "" {
				t.osVersion = t.os + " " + v
			}
		}
		if browserAgent(userAgent) {
			t.browser = strings.TrimSpace(a.Name)
			if t.browser != "" {
				if v := majorVersion(a.Version, 1); v != "" {
					t.browserVersion = t.browser + " " + v
				}
			}
		}
		switch {
		case a.Bot:
			t.deviceType = "bot"
		case a.Tablet:
			t.deviceType = "tablet"
		case a.Mobile:
			t.deviceType = "mobile"
		case a.Desktop:
			t.deviceType = "desktop"
		default:
			t.deviceType = "other"
		}
	}
	// A bot is described by its own user agent alone, whichever key it
	// came in with.
	if native := nativeOS[platform]; native != "" && t.deviceType != "bot" {
		if t.os == "" {
			t.os = native
			if v := majorVersion(nativeVersion(native, userAgent), 2); v != "" {
				t.osVersion = native + " " + v
			}
		}
		// A phone or tablet app runs on a mobile device unless its user
		// agent said tablet; a bare HTTP library cannot tell
		// which, and mobile is the category a phone-or-tablet app belongs
		// to.
		if t.deviceType == "" || t.deviceType == "other" {
			t.deviceType = "mobile"
		}
	}
	return t
}

// nativeOS is the operating system an app platform implies.
var nativeOS = map[models.Platform]string{
	models.PlatformIOS:     "iOS",
	models.PlatformAndroid: "Android",
}

// browserAgent tells a browser's user agent from an HTTP library's or an
// app's own: every browser and every in-app web view begins "Mozilla/",
// and legacy Opera began "Opera/". Anything else — okhttp, Dart,
// Go-http-client, curl, an app naming itself — is not a browser, whatever
// the parser calls its first product token.
func browserAgent(userAgent string) bool {
	userAgent = strings.TrimSpace(userAgent)
	return strings.HasPrefix(userAgent, "Mozilla/") || strings.HasPrefix(userAgent, "Opera/")
}

// nativeVersionRe finds an explicit "iOS 17.5.1" or "Android/14" in a
// native app's user agent (Alamofire and many app-built user agents
// carry one); underscores read as dots, as in "OS 17_5".
var nativeVersionRe = regexp.MustCompile(`(?i)\b(iOS|Android)[ /](\d+(?:[._]\d+)*)`)

// nativeVersion returns the version the user agent states for the given
// native OS, "" when it states none.
func nativeVersion(osName, userAgent string) string {
	for _, m := range nativeVersionRe.FindAllStringSubmatch(userAgent, -1) {
		if strings.EqualFold(m[1], osName) {
			return strings.ReplaceAll(m[2], "_", ".")
		}
	}
	return ""
}

// majorVersion keeps the first n dot-segments of a version string.
func majorVersion(v string, n int) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	parts := strings.Split(v, ".")
	if len(parts) > n {
		parts = parts[:n]
	}
	return capValue(strings.Join(parts, "."), 32)
}

// firstLanguage extracts the highest-preference tag from an Accept-Language
// header ("en-US,en;q=0.9" → "en-US").
func firstLanguage(header string) string {
	first, _, _ := strings.Cut(header, ",")
	first, _, _ = strings.Cut(first, ";")
	return capValue(first, 16)
}

// referrerDomain reduces the session's landing referrer to its host:
// the dimension is where visitors come from, not which page they came from.
func referrerDomain(referrer string) string {
	referrer = strings.TrimSpace(referrer)
	if referrer == "" || len(referrer) > 512 {
		return ""
	}
	u, err := url.Parse(referrer)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return capValue(strings.ToLower(u.Hostname()), 128)
}

// capValue trims a dimension value and drops it entirely past the cap —
// a truncated dimension value would split one bucket into two.
func capValue(v string, max int) string {
	v = strings.TrimSpace(v)
	if v == "" || len(v) > max {
		return ""
	}
	return v
}
