package models

import (
	"net/url"
	"strings"
	"time"
)

// User is identified by a client-supplied user id (typically a UUID; Mixdive
// never generates it). Predefined fields plus freeform custom data.
type User struct {
	// Id is the project-scoped user id (see UserId).
	Id string `bson:"_id"`
	// UserId is the client-supplied user id; Id is its project-scoped form
	// (store.Scope.Id), equal to it in the installation's first project.
	UserId string `bson:"user_id,omitempty"`
	// ProjectId scopes the profile (models.Project): the same client user
	// id in two projects is two people, keyed by store.Scope.Id.
	ProjectId string `bson:"project_id,omitempty"`
	Name      string `bson:"name,omitempty"`
	Username  string `bson:"username,omitempty"`
	Email     string `bson:"email,omitempty"`
	// Extended predefined profile fields: picture is the profile photo's
	// URL (see PictureURL), gender free text, birth year
	// a positive whole number. Username is free text and need not be unique:
	// the id is what tells two people apart.
	Organization string         `bson:"organization,omitempty"`
	Phone        string         `bson:"phone,omitempty"`
	Picture      string         `bson:"picture,omitempty"`
	Gender       string         `bson:"gender,omitempty"`
	BirthYear    int            `bson:"birth_year,omitempty"`
	Custom       map[string]any `bson:"custom,omitempty"` // string|number|bool|object (max 2 levels)
	FirstSeen    time.Time      `bson:"first_seen"`
	LastSeen     time.Time      `bson:"last_seen"`
	// Deleting marks an in-flight asynchronous deletion: the profile
	// document is removed last, so its absence is the verifiable
	// completion signal. Deleting users are excluded from all lists.
	Deleting bool `bson:"deleting,omitempty"`
	// DeletingAt is when the deletion was asked for — set with the flag.
	// The minute tick runs every flagged deletion, whatever the stamp says
	// (modules/users, user_delete.go).
	DeletingAt time.Time `bson:"deleting_at,omitempty"`
}

// MaxPictureLen caps a stored profile photo URL. Long enough for a signed
// CDN or bucket link, short enough that a profile stays a profile.
const MaxPictureLen = 2048

// PictureURL returns the profile photo URL to store or hand to the console:
// the trimmed value when it is an absolute http(s) address with a host and
// no credentials, else "". The console draws it as an image in every user
// list, so a relative path, a data: or javascript: URL, or anything that
// does not parse is ignored rather than stored. The worker applies it on
// write and every read applies it again, which also covers values stored
// before the rule existed.
func PictureURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > MaxPictureLen {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return s
}
