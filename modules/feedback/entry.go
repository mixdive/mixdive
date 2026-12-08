package feedback

import "time"

// Entry is one request posted on the portal. Its title and details are
// the author's; the team changes only where it stands (Status) and what
// kind of request it is (Type).
type Entry struct {
	Id        string `bson:"_id"` // sorted UUID (models.NewId), or the old platform's id for an imported one
	ProjectId string `bson:"project_id"`
	Title     string `bson:"title"`
	Body      string `bson:"body,omitempty"`
	Type      string `bson:"type"`
	Status    string `bson:"status"`
	// AuthorId is the user id the company's sign-in named — the same id
	// its app sends Mixdive, so the author's analytics are one lookup
	// away. Empty once the author's data was deleted.
	AuthorId string `bson:"author_id,omitempty"`
	// Votes counts the Vote documents of the request; every vote and
	// unvote moves it with the vote it records.
	Votes     int       `bson:"votes"`
	CreatedAt time.Time `bson:"created_at"`
	UpdatedAt time.Time `bson:"updated_at"`
	// StatusAt is when the status last changed.
	StatusAt time.Time `bson:"status_at,omitempty"`
	// Imported marks a request brought over from the earlier feedback
	// platform.
	Imported bool `bson:"imported,omitempty"`
}

// Limits on what the portal's form takes.
const (
	maxTitleLen = 140
	maxBodyLen  = 5000
)

// Option is one value of a fixed list (a status or a type) with the
// label every screen shows for it.
type Option struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Open marks the statuses of requests still being considered; the
	// others are closed (done or cancelled).
	Open bool `json:"open,omitempty"`
}

// Statuses is where a request stands, in the order the screens list
// them. The list is fixed on purpose: a request is waiting, being
// looked at, coming, being built, shipped, or not happening.
var Statuses = []Option{
	{Key: "backlog", Label: "Backlog", Open: true},
	{Key: "evaluating", Label: "Evaluating", Open: true},
	{Key: "planned", Label: "Planned", Open: true},
	{Key: "in_progress", Label: "In progress", Open: true},
	{Key: "done", Label: "Done"},
	{Key: "cancelled", Label: "Cancelled"},
}

// DefaultStatus is a new request's status.
const DefaultStatus = "backlog"

// Types is what kind of request it is.
var Types = []Option{
	{Key: "feature_request", Label: "Feature request"},
	{Key: "bug", Label: "Bug"},
	{Key: "support", Label: "Question"},
	{Key: "other", Label: "Other"},
}

// DefaultType is the type the portal's form starts on.
const DefaultType = "feature_request"

func find(list []Option, key string) (Option, bool) {
	for _, o := range list {
		if o.Key == key {
			return o, true
		}
	}
	return Option{}, false
}

func label(list []Option, key string) string {
	if o, ok := find(list, key); ok {
		return o.Label
	}
	return key
}

// openStatuses lists the keys of the open statuses.
func openStatuses() []string {
	var out []string
	for _, s := range Statuses {
		if s.Open {
			out = append(out, s.Key)
		}
	}
	return out
}

// closedStatuses lists the keys of the closed statuses.
func closedStatuses() []string {
	var out []string
	for _, s := range Statuses {
		if !s.Open {
			out = append(out, s.Key)
		}
	}
	return out
}
