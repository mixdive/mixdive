package models

import "time"

// Timeline entry kinds: what the team did.
const (
	TimelineRelease      = "release"
	TimelineCampaign     = "campaign"
	TimelinePricing      = "pricing"
	TimelineIncident     = "incident"
	TimelineExperiment   = "experiment"
	TimelineAnnouncement = "announcement"
	TimelineOther        = "other"
)

// TimelineKinds lists every kind, in the order the console offers them.
var TimelineKinds = []string{TimelineRelease, TimelineCampaign, TimelinePricing, TimelineIncident,
	TimelineExperiment, TimelineAnnouncement, TimelineOther}

// Where a timeline entry came from.
const (
	SourceManual   = "manual"   // typed on the Timeline screen
	SourceAPI      = "api"      // POST /ingest/timeline (CI, deploy scripts)
	SourceGitHub   = "github"   // a GitHub release
	SourceDetected = "detected" // an app version seen for the first time
	SourceAsk      = "ask"      // proposed by Ask
	SourceMCP      = "mcp"      // proposed by an assistant over MCP
)

// Entry statuses, shared by timeline and knowledge entries.
const (
	// EntryConfirmed is memory: shown on charts and read by every answer.
	EntryConfirmed = "confirmed"
	// EntryProposed was written by the AI (Ask or MCP); it becomes memory
	// only when a member confirms it.
	EntryProposed = "proposed"
	// EntryNeedsDescription is a detected app version waiting for a
	// member to say what changed (or that it was no release).
	EntryNeedsDescription = "needs_description"
	// EntryDismissed was turned down: kept so it is never proposed or
	// detected again, shown nowhere.
	EntryDismissed = "dismissed"
)

// TimelineEntry is something the team did at a moment or over a range — a
// release, a campaign, a price change, an incident — which may explain a
// change in the numbers. Project memory (collection timeline): it belongs
// to the team, not to the customers, so "Delete all collected data" keeps
// it; deleting the project removes it.
type TimelineEntry struct {
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`
	Kind      string `bson:"kind"`
	Title     string `bson:"title"`
	// Changed is what changed, in the team's words; answers quote it when
	// they cite the entry.
	Changed string     `bson:"changed,omitempty"`
	At      time.Time  `bson:"at"`
	Until   *time.Time `bson:"until,omitempty"`
	// Apps are the ids of the apps it touched (none: all of them).
	Apps []string `bson:"apps,omitempty"`
	// AppVersion links a release to the version Mixdive sees in events.
	AppVersion string    `bson:"app_version,omitempty"`
	Link       string    `bson:"link,omitempty"`
	Source     string    `bson:"source"`
	Status     string    `bson:"status"`
	AuthorId   string    `bson:"author_id,omitempty"`
	AuthorName string    `bson:"author_name,omitempty"`
	Tags       []string  `bson:"tags,omitempty"`
	CreatedAt  time.Time `bson:"created_at"`
	UpdatedAt  time.Time `bson:"updated_at"`
}
