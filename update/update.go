// Package update tells an installation whether a newer Mixdive has been
// released. It is the one outbound HTTP call Mixdive makes on its own, and
// it is built so that describing it out loud stays honest:
//
//   - It sends nothing about this installation. A plain GET of one static
//     file — no query string, no identifier, no version, no counts. The
//     User-Agent is the bare word "Mixdive", which says no more than
//     fetching the URL already says.
//   - It never runs on a schedule of its own. There is no ticker and nothing
//     at startup: a check runs only when an owner or admin opens Settings →
//     Server, which renders the answer, and the cached one has gone stale —
//     so an installation where nobody looks never calls out at all.
//   - An admin can switch it off (Configuration.UpdateCheckDisabled), and
//     then the server makes no outbound request whatsoever.
//   - A server with no egress is not degraded. The failure is cached like a
//     success, shown as "couldn't check", and retried at most hourly.
//
// The feed is FeedURL, the version.json published beside the install
// instructions on the documentation site. It is deliberately not
// configurable through the environment — the environment surface is two
// variables — so tests inject a URL through NewWith instead.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// FeedURL is the published release feed: the same static-asset host that
// serves the Compose file the install instructions tell people to download,
// so this adds no infrastructure and no new name to trust.
const FeedURL = "https://docs.mixdive.com/version.json"

const (
	// freshFor is how long a successful check is believed. Releases are
	// occasional; a day-old answer is a current answer.
	freshFor = 24 * time.Hour
	// retryAfter spaces out checks after a failure, so a server with no
	// egress attempts this at most once an hour however often its admin
	// reloads the page.
	retryAfter = time.Hour
	// fetchTimeout bounds the one blocking call. The page loads once per
	// visit and the feed is an edge-cached static file; a network that is
	// simply not there costs this much, once an hour.
	fetchTimeout = 2500 * time.Millisecond
	// maxFeedBytes caps what is read from the feed. The document is a
	// handful of fields — anything larger is not the document.
	maxFeedBytes = 4 << 10
	// maxNotesLen caps the release-notes URL the console renders as a link.
	maxNotesLen = 512
)

// Checker reads the release feed and caches the answer on the Configuration
// document. One per process, created by server.New.
type Checker struct {
	s      *store.Store
	url    string
	client *http.Client
	// mu serializes checks, so two requests opening the page at the same
	// moment make one fetch between them: the second waits, then reads the
	// answer the first stored.
	mu sync.Mutex
}

// New returns a Checker reading the published feed.
func New(s *store.Store) *Checker {
	return NewWith(s, FeedURL, &http.Client{Timeout: fetchTimeout})
}

// NewWith returns a Checker reading url through client — the seam the tests
// use to point at an httptest server instead of the internet.
func NewWith(s *store.Store, url string, client *http.Client) *Checker {
	return &Checker{s: s, url: url, client: client}
}

// feed is the published document. Unknown fields are ignored, so a later
// release can add one without breaking an older installation.
type feed struct {
	Version  string `json:"version"`
	Released string `json:"released"`
	Notes    string `json:"notes"`
}

// State returns what to show about updates, refreshing the cached answer
// first when it has gone stale. cfg is the configuration the caller already
// loaded; a nil cfg — or one with the check switched off — answers the zero
// state without touching the network.
//
// Errors never surface as errors: a check that could not run is part of the
// state it returns, and the console renders it as such.
func (c *Checker) State(ctx context.Context, cfg *models.Configuration) models.UpdateState {
	if cfg == nil || cfg.UpdateCheckDisabled {
		return models.UpdateState{}
	}
	cur := cached(cfg)
	if !stale(cur) {
		return cur
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refreshLocked(ctx, cur)
}

// cached reads the last stored answer off a configuration document.
func cached(cfg *models.Configuration) models.UpdateState {
	if cfg.Update == nil {
		return models.UpdateState{}
	}
	return *cfg.Update
}

// refreshLocked fetches the feed and stores what it said. The caller holds
// mu, so only one fetch is ever in flight; cur is what that caller read, kept
// as the fallback for a check that fails.
func (c *Checker) refreshLocked(ctx context.Context, cur models.UpdateState) models.UpdateState {
	// Another caller may have refreshed it while this one waited for the
	// lock; re-read rather than fetch again.
	if fresh, err := c.s.GetConfiguration(ctx); err == nil {
		if fresh.UpdateCheckDisabled {
			return models.UpdateState{}
		}
		if fresh.Update != nil && !stale(*fresh.Update) {
			return *fresh.Update
		}
	}

	// The fetch outlives the request it was triggered by: an admin who
	// navigates away mid-check should not leave the cache unwritten and the
	// next visit repeating the call.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchTimeout)
	defer cancel()

	next := models.UpdateState{CheckedAt: time.Now().UTC()}
	f, err := c.fetch(fctx)
	if err != nil {
		next.Error = err.Error()
		// Keep what was last known good, so a working server that loses its
		// egress still shows the version it learned about before.
		next.Latest, next.Released, next.Notes = cur.Latest, cur.Released, cur.Notes
	} else {
		next.Latest, next.Released, next.Notes = f.Version, f.Released, f.Notes
	}
	c.save(fctx, next)
	return next
}

// stale reports whether a cached answer should be checked again: never
// checked, a day since a success, an hour since a failure.
func stale(st models.UpdateState) bool {
	if st.CheckedAt.IsZero() {
		return true
	}
	window := freshFor
	if st.Error != "" {
		window = retryAfter
	}
	return time.Since(st.CheckedAt) >= window
}

// fetch reads and validates the feed.
func (c *Checker) fetch(ctx context.Context) (feed, error) {
	var f feed
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return f, err
	}
	req.Header.Set("Accept", "application/json")
	// Deliberately no version and no installation id: this is the whole of
	// what an installation tells us about itself.
	req.Header.Set("User-Agent", "Mixdive")
	resp, err := c.client.Do(req)
	if err != nil {
		return f, fmt.Errorf("could not reach %s", hostOf(c.url))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return f, fmt.Errorf("%s answered %d", hostOf(c.url), resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes))
	if err != nil {
		return f, fmt.Errorf("could not read the release feed")
	}
	if err := json.Unmarshal(body, &f); err != nil {
		return f, fmt.Errorf("the release feed is not readable")
	}
	f.Version = strings.TrimSpace(f.Version)
	if !models.ValidVersion(f.Version) {
		return f, fmt.Errorf("the release feed named no version")
	}
	f.Notes = safeNotes(f.Notes)
	f.Released = strings.TrimSpace(f.Released)
	return f, nil
}

// save writes the answer to the configuration document. A failed write is
// not worth failing the page over — the check simply runs again next time.
func (c *Checker) save(ctx context.Context, st models.UpdateState) {
	_, _ = c.s.Platform(store.ColConfig).UpdateByID(ctx, models.ConfigurationId,
		bson.M{"$set": bson.M{"update": st}})
}

// safeNotes keeps a release-notes link only when it is an https URL of a
// sane length — the console renders it as a link, and a link is the one
// thing in the feed a reader is invited to click.
func safeNotes(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxNotesLen {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return s
}

// hostOf names the feed's host for an error message, falling back to the
// whole URL when it does not parse.
func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}
