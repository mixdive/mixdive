package feedback

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"

	"github.com/mixdive/mixdive/store"
)

// Settings is one project's portal (Settings → Feedback portal).
type Settings struct {
	Id        string `bson:"_id"` // the project id: one per project
	ProjectId string `bson:"project_id"`
	// Slug is the portal's address on the server, /feedback/<slug>.
	// Unique on the server; absent until an admin chooses one.
	Slug string `bson:"slug,omitempty"`
	// Domain is the portal's own host name (feedback.example.com), served
	// at its root; unique on the server, absent when the portal has none.
	// DomainSeenAt is when a request first reached the portal on it over
	// HTTPS, which proves the name points here and has a certificate: from
	// then on the /feedback/<slug> address forwards to it. Changing the
	// domain clears it.
	Domain       string     `bson:"domain,omitempty"`
	DomainSeenAt *time.Time `bson:"domain_seen_at,omitempty"`
	// On opens the portal. It takes a slug and a connected sign-in.
	On bool `bson:"on"`
	// Public lets anyone with the link read the board; posting and voting
	// always take a sign-in. Off, the board asks everyone to sign in.
	Public bool   `bson:"public"`
	Title  string `bson:"title,omitempty"`
	Intro  string `bson:"intro,omitempty"`
	Logo   string `bson:"logo,omitempty"`
	// SignInURL is the company app's page the portal sends people to; it
	// signs them in, then sends them back to the callback_url it was given
	// with a token in auth.custom (token.go). SignInLabel is the button.
	SignInURL   string `bson:"sign_in_url,omitempty"`
	SignInLabel string `bson:"sign_in_label,omitempty"`
	// Secret signs the tokens (HS256), shared with the company's app.
	// Answered only to the project's admins.
	Secret    string    `bson:"secret,omitempty"`
	UpdatedAt time.Time `bson:"updated_at,omitempty"`
}

// domainLive reports whether the portal is reached on its own domain.
func (s *Settings) domainLive() bool {
	return s != nil && s.Domain != "" && s.DomainSeenAt != nil
}

// signInReady reports whether people can sign in to the portal.
func (s *Settings) signInReady() bool {
	return s != nil && s.SignInURL != "" && s.Secret != ""
}

// Limits on the portal's settings.
const (
	maxSettingTextLen = 120
	maxIntroLen       = 600
	minSecretLen      = 16
)

// slugPattern is what a portal address may look like: lowercase letters,
// digits and single dashes, 2 to 40 characters, starting and ending with a
// letter or a digit.
var slugPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9]|-[a-z0-9]){1,39}$`)

// latin spells the accented letters common in project names with the
// plain letters an address takes.
var latin = strings.NewReplacer(
	"ç", "c", "ğ", "g", "ı", "i", "ö", "o", "ş", "s", "ü", "u", "ä", "a", "ß", "ss",
	"á", "a", "à", "a", "â", "a", "ã", "a", "å", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ø", "o",
	"ú", "u", "ù", "u", "û", "u", "ñ", "n", "ý", "y", "ÿ", "y",
	"\u0307", "", // the dot Turkish İ keeps when lowercased
)

// suggestSlug makes a portal address out of a project name.
func suggestSlug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range latin.Replace(strings.ToLower(name)) {
		if b.Len() >= 40 {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if !slugPattern.MatchString(out) {
		return "feedback"
	}
	return out
}

// newSecret makes a signing secret: 32 random bytes, base64url — the
// format the earlier feedback platform generated, so its apps' signers
// read it the same way.
func newSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// webURL keeps an absolute http(s) address and refuses anything else.
func webURL(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", true
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(s) > 2048 {
		return "", false
	}
	return s, true
}

// loadSettings reads a project's portal settings; a project that never
// saved any gets the zero settings, closed.
func loadSettings(ctx context.Context, s *store.Store, sc store.Scope) (*Settings, error) {
	var st Settings
	err := s.Data(sc).C(colSettings).FindOne(ctx, bson.M{"_id": sc.ProjectId}).Decode(&st)
	if err == mongo.ErrNoDocuments {
		return &Settings{Id: sc.ProjectId, ProjectId: sc.ProjectId}, nil
	}
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// portalURL is the portal's address: the server's address, then the
// portal's path.
func portalURL(serverUrl, slug string) string {
	if slug == "" {
		return ""
	}
	return strings.TrimRight(serverUrl, "/") + portalPath(slug)
}

// address is the link people use: the portal's own domain once it
// answers there, else its path on the server.
func (s *Settings) address(serverUrl string) string {
	if s.domainLive() {
		return domainURL(s.Domain)
	}
	return portalURL(serverUrl, s.Slug)
}

// domainURL is a portal domain's address.
func domainURL(domain string) string {
	if domain == "" {
		return ""
	}
	return "https://" + domain
}

// domainLabel is one label of a host name: letters, digits and inner
// dashes, at most 63 characters.
var domainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// normalizeDomain reads a portal domain as an admin typed it: a host name
// like feedback.example.com, forgiving a leading https:// and a trailing
// slash. Anything a certificate authority would not issue for (an IP
// address, a name without a dot, a port or a path) is refused.
func normalizeDomain(raw string) (string, bool) {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://")
	d = strings.TrimSuffix(strings.TrimSuffix(d, "/"), ".")
	if d == "" {
		return "", true
	}
	if len(d) > 253 || !strings.Contains(d, ".") || net.ParseIP(d) != nil {
		return "", false
	}
	labels := strings.Split(d, ".")
	for _, l := range labels {
		if !domainLabel.MatchString(l) {
			return "", false
		}
	}
	// A top-level domain is never all digits.
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return "", false
	}
	return d, true
}

// hostOf is the host of an address, lowercase.
func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// portalPath is the path the portal answers on.
func portalPath(slug string) string { return "/feedback/" + slug }
