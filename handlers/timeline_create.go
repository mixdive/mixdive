package handlers

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"

	"github.com/mixdive/mixdive/models"
	"github.com/mixdive/mixdive/store"
	"github.com/mixdive/mixdive/tools"
)

// timelineFields are what a member writes on an entry; every field is a
// pointer so PATCH changes only what it names.
type timelineFields struct {
	Kind       *string   `json:"kind"`
	Title      *string   `json:"title"`
	Changed    *string   `json:"changed"`
	Day        *string   `json:"day"`
	Until      *string   `json:"until"`
	Apps       *[]string `json:"apps"`
	AppVersion *string   `json:"app_version"`
	Link       *string   `json:"link"`
}

// TimelineCreate adds an entry typed on the Timeline screen: memory at
// once, shown on every chart from its day. Any member of the project.
func TimelineCreate(s *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req timelineFields
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
			return
		}
		now := time.Now().UTC()
		acct := CurrentUser(c)
		e := models.TimelineEntry{
			Id: models.NewId(), Kind: models.TimelineRelease, At: now.Truncate(24 * time.Hour),
			Source: models.SourceManual, Status: models.EntryConfirmed,
			AuthorId: acct.Id, AuthorName: acct.Name, CreatedAt: now, UpdatedAt: now,
		}
		if msg := applyTimelineFields(c.Request.Context(), Data(c, s), &e, &req); msg != "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": msg})
			return
		}
		if e.Title == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "say what happened"})
			return
		}
		if _, err := Data(c, s).C(store.ColTimeline).InsertOne(c.Request.Context(), e); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		c.JSON(http.StatusCreated, TimelineEntryJSON(&e))
	}
}

// applyTimelineFields validates and merges what a member sent; it answers
// the problem in words, or "".
func applyTimelineFields(ctx context.Context, d *store.ProjectData, e *models.TimelineEntry, f *timelineFields) string {
	if f.Kind != nil {
		k := strings.TrimSpace(*f.Kind)
		ok := false
		for _, v := range models.TimelineKinds {
			ok = ok || v == k
		}
		if !ok {
			return "kind is one of " + strings.Join(models.TimelineKinds, ", ")
		}
		e.Kind = k
	}
	if f.Title != nil {
		e.Title = strings.TrimSpace(*f.Title)
		if e.Title == "" || utf8.RuneCountInString(e.Title) > tools.MaxEntryTitle {
			return "say what happened, in at most 140 characters"
		}
	}
	if f.Changed != nil {
		e.Changed = strings.TrimSpace(*f.Changed)
		if utf8.RuneCountInString(e.Changed) > tools.MaxEntryText {
			return "what changed is at most 2,000 characters"
		}
	}
	if f.Day != nil {
		d, err := time.Parse("2006-01-02", strings.TrimSpace(*f.Day))
		if err != nil {
			return "the day is YYYY-MM-DD"
		}
		// A time of day already on the entry (a detected version's first
		// sighting) is kept when only the day is sent again unchanged.
		if e.At.UTC().Format("2006-01-02") != d.Format("2006-01-02") {
			e.At = d
		}
	}
	if f.Until != nil {
		u := strings.TrimSpace(*f.Until)
		if u == "" {
			e.Until = nil
		} else {
			d, err := time.Parse("2006-01-02", u)
			if err != nil || d.Before(e.At.UTC().Truncate(24*time.Hour)) {
				return "the end day is YYYY-MM-DD, on or after the entry's day"
			}
			e.Until = &d
		}
	}
	if f.Apps != nil {
		apps := []string{}
		for _, id := range *f.Apps {
			if id = strings.TrimSpace(id); id != "" {
				apps = append(apps, id)
			}
		}
		if len(apps) > 0 {
			n, err := d.C(store.ColApps).CountDocuments(ctx, bson.M{"_id": bson.M{"$in": apps}})
			if err != nil || int(n) != len(apps) {
				return "an app of this project is named that does not exist"
			}
		}
		e.Apps = apps
	}
	if f.AppVersion != nil {
		v := strings.TrimSpace(*f.AppVersion)
		if len(v) > 64 {
			return "the app version is at most 64 characters"
		}
		e.AppVersion = v
	}
	if f.Link != nil {
		l := strings.TrimSpace(*f.Link)
		if l != "" {
			u, err := url.Parse(l)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(l) > 512 {
				return "the link is an http(s) address"
			}
		}
		e.Link = l
	}
	return ""
}
