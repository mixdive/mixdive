package models

import "time"

// GitHubSourceKey is the raw id of a project's GitHub source document.
const GitHubSourceKey = "github"

// GitHubSource connects a project to GitHub releases (Settings → Sources):
// each release of a mapped repository becomes a timeline entry, its tag
// the app version and its notes what changed. Project configuration
// (collection sources). The minute tick reads the releases at most once an
// hour, and only while a repository is mapped — the only call to GitHub.
type GitHubSource struct {
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`
	// Token is a GitHub token with read access to the repositories (stored
	// as given and never returned, like the AI key); empty reads public
	// repositories only.
	Token      string       `bson:"token,omitempty"`
	Repos      []GitHubRepo `bson:"repos"`
	LastSyncAt *time.Time   `bson:"last_sync_at,omitempty"`
	LastError  string       `bson:"last_error,omitempty"`
	// Imported counts the releases taken in so far.
	Imported  int64     `bson:"imported"`
	UpdatedAt time.Time `bson:"updated_at"`
}

// GitHubRepo is one repository ("owner/name") and the app its releases
// belong to ("" for every app).
type GitHubRepo struct {
	Repo  string `bson:"repo" json:"repo"`
	AppId string `bson:"app_id,omitempty" json:"app_id"`
}
