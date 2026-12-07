package models

import "time"

// Knowledge kinds: what the team knows.
const (
	KnowledgeDefinition = "definition"
	KnowledgeGoal       = "goal"
	KnowledgeDecision   = "decision"
	KnowledgeFinding    = "finding"
	KnowledgeFact       = "fact"
	KnowledgePreference = "preference"
)

// KnowledgeKinds lists every kind, in the order the console offers them.
var KnowledgeKinds = []string{KnowledgeDefinition, KnowledgeGoal, KnowledgeDecision,
	KnowledgeFinding, KnowledgeFact, KnowledgePreference}

// KnowledgeEntry is something the team has defined, decided or learned —
// "an active workspace is one where three members viewed a report this
// week", "report revenue in EUR". Confirmed entries go into every answer.
// The AI may propose an entry (EntryProposed); only a member confirms it,
// so a confident mistake, or an instruction hidden in a customer's data,
// never becomes company truth. Project memory (collection knowledge):
// "Delete all collected data" keeps it.
type KnowledgeEntry struct {
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`
	Kind      string `bson:"kind"`
	Title     string `bson:"title"`
	Body      string `bson:"body"`
	Status    string `bson:"status"`
	Source    string `bson:"source"`
	// ValidUntil retires the entry after that day: it stops shaping
	// answers.
	ValidUntil *time.Time `bson:"valid_until,omitempty"`
	// QuestionId is the answer a finding was saved from, its evidence.
	QuestionId      string     `bson:"question_id,omitempty"`
	AuthorId        string     `bson:"author_id,omitempty"`
	AuthorName      string     `bson:"author_name,omitempty"`
	ConfirmedById   string     `bson:"confirmed_by_id,omitempty"`
	ConfirmedByName string     `bson:"confirmed_by_name,omitempty"`
	ConfirmedAt     *time.Time `bson:"confirmed_at,omitempty"`
	CreatedAt       time.Time  `bson:"created_at"`
	UpdatedAt       time.Time  `bson:"updated_at"`
}

// Retired reports whether the entry's end date has passed.
func (k *KnowledgeEntry) Retired(now time.Time) bool {
	return k.ValidUntil != nil && !now.Before(k.ValidUntil.AddDate(0, 0, 1))
}
