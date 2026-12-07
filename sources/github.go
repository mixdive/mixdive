// Package sources reads the outside sources a project connected under
// Settings → Sources into its memory. Today that is GitHub releases: each
// release of a mapped repository becomes a timeline entry, its tag the app
// version and its notes what changed.
//
// The read runs in the minute tick, at most once an hour per project, and
// only while a repository is mapped; it is the only call to GitHub the
// server makes, and nothing about the installation is sent with it.
package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
)

// GitHubAPI is GitHub's REST API; tests point it at a stand-in.
var GitHubAPI = "https://api.github.com"

// Limits of the GitHub read.
const (
	// SyncEvery is how often the tick reads a project's releases.
	SyncEvery = time.Hour
	// MaxRepos is how many repositories one project maps.
	MaxRepos = 10
	// releasesPerRead is the newest releases each read takes in.
	releasesPerRead = 30
	requestTimeout  = 10 * time.Second
)

// RepoPattern is what a repository name looks like: owner/name.
var RepoPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]{1,100}$`)

// release is the part of GitHub's release object the timeline uses.
type release struct {
	Id          int64     `json:"id"`
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
}

// Get reads a project's GitHub source; nil when none is connected.
func Get(ctx context.Context, s *store.Store, sc store.Scope) (*models.GitHubSource, error) {
	var g models.GitHubSource
	err := s.Data(sc).C(store.ColSources).FindOne(ctx, bson.M{"_id": sc.Id(models.GitHubSourceKey)}).Decode(&g)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// Sync reads every mapped repository's newest releases into the timeline
// and records the outcome on the source. It answers how many releases it
// read and the first failure, if any.
func Sync(ctx context.Context, s *store.Store, sc store.Scope, g *models.GitHubSource, hc *http.Client) (int, error) {
	if hc == nil {
		hc = &http.Client{Timeout: requestTimeout}
	}
	read := 0
	var firstErr error
	for _, r := range g.Repos {
		n, err := syncRepo(ctx, s, sc, g.Token, r, hc)
		read += n
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", r.Repo, err)
		}
	}
	// Imported counts every release on the timeline, however many reads
	// brought them in.
	imported, _ := s.Data(sc).C(store.ColTimeline).CountDocuments(ctx, bson.M{"source": models.SourceGitHub})
	set := bson.M{"last_sync_at": time.Now().UTC(), "imported": imported}
	update := bson.M{"$set": set}
	if firstErr != nil {
		set["last_error"] = firstErr.Error()
	} else {
		update["$unset"] = bson.M{"last_error": ""}
	}
	if _, err := s.Data(sc).C(store.ColSources).UpdateOne(ctx, bson.M{"_id": sc.Id(models.GitHubSourceKey)}, update); err != nil && firstErr == nil {
		firstErr = err
	}
	return read, firstErr
}

func syncRepo(ctx context.Context, s *store.Store, sc store.Scope, token string, r models.GitHubRepo, hc *http.Client) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		fmt.Sprintf("%s/repos/%s/releases?per_page=%d", strings.TrimRight(GitHubAPI, "/"), r.Repo, releasesPerRead), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Mixdive")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, errors.New("GitHub could not be reached")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, errors.New("GitHub's answer could not be read")
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return 0, errors.New("GitHub answered 404: the repository does not exist, or the token cannot see it")
	case resp.StatusCode == http.StatusUnauthorized:
		return 0, errors.New("GitHub refused the token")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return 0, errors.New("GitHub is rate limiting these requests; add a token, or wait an hour")
	case resp.StatusCode != http.StatusOK:
		return 0, fmt.Errorf("GitHub answered %d", resp.StatusCode)
	}
	var releases []release
	if err := json.Unmarshal(body, &releases); err != nil {
		return 0, errors.New("GitHub's answer was not a release list")
	}
	col := s.Data(sc).C(store.ColTimeline)
	now := time.Now().UTC()
	n := 0
	for _, rel := range releases {
		if rel.Draft || rel.PublishedAt.IsZero() {
			continue
		}
		title := strings.TrimSpace(rel.Name)
		if title == "" {
			title = rel.TagName
		}
		if rel.Prerelease {
			title += " (pre-release)"
		}
		title = clip(title, 140)
		var apps bson.A
		if r.AppId != "" {
			apps = bson.A{r.AppId}
		}
		// $setOnInsert only: a member's edit, or a dismissal, survives
		// every later read.
		_, err := col.UpdateOne(ctx,
			bson.M{"_id": sc.Id(fmt.Sprintf("github|%s|%d", strings.ToLower(r.Repo), rel.Id))},
			bson.M{"$setOnInsert": bson.M{
				"kind": models.TimelineRelease, "title": title, "changed": clip(strings.TrimSpace(rel.Body), 2000),
				"at": rel.PublishedAt.UTC(), "apps": apps, "app_version": strings.TrimPrefix(rel.TagName, "v"),
				"link": rel.HTMLURL, "source": models.SourceGitHub, "status": models.EntryConfirmed,
				"author_name": "GitHub", "created_at": now, "updated_at": now,
			}}, options.Update().SetUpsert(true))
		if err != nil {
			return n, err
		}
		if err := s.SettleDetectedVersion(ctx, sc, r.AppId, strings.TrimPrefix(rel.TagName, "v")); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// SyncDue reads the releases of every project whose GitHub source was last
// read more than SyncEvery ago, until ctx's deadline. Called by the minute
// tick; a project whose read fails records the failure and is tried again
// an hour later.
func SyncDue(ctx context.Context, s *store.Store, hc *http.Client) {
	cur, err := s.AllProjects(store.ColSources).Find(ctx, bson.M{
		"repos.0": bson.M{"$exists": true},
		"$or": bson.A{
			bson.M{"last_sync_at": bson.M{"$exists": false}},
			bson.M{"last_sync_at": bson.M{"$lt": time.Now().Add(-SyncEvery)}},
		},
	}, options.Find().SetLimit(20))
	if err != nil {
		return
	}
	var due []models.GitHubSource
	if err := cur.All(ctx, &due); err != nil {
		return
	}
	for i := range due {
		if ctx.Err() != nil {
			return
		}
		g := &due[i]
		p, err := s.Project(ctx, g.ProjectId)
		if err != nil || p.DeletingAt != nil {
			continue
		}
		_, _ = Sync(ctx, s, store.Scope{ProjectId: g.ProjectId}, g, hc)
	}
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
