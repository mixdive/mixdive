package models

import "time"

// Question statuses.
const (
	QuestionRunning = "running"
	QuestionDone    = "done"
	QuestionError   = "error"
)

// Question is one question asked on the Ask screen and the answer the agent
// wrote, kept so the team can open it again. It is derived from collected
// data, so "Delete all collected data" removes it, and it is project-scoped
// like everything collected.
type Question struct {
	Id          string `bson:"_id"`
	ProjectId   string `bson:"project_id,omitempty"`
	AccountId   string `bson:"account_id"`
	AccountName string `bson:"account_name"`
	Text        string `bson:"text"`
	// FollowUpOf is the question this one continues ("" for a new one);
	// the agent sees that conversation before answering.
	FollowUpOf string `bson:"follow_up_of,omitempty"`
	// Answer is restricted markdown with [[rN]] markers where the evidence
	// of result rN goes.
	Answer  string           `bson:"answer"`
	Results []QuestionResult `bson:"results"`
	Status  string           `bson:"status"`
	Error   string           `bson:"error,omitempty"`

	Provider     string    `bson:"provider"`
	Model        string    `bson:"model"`
	InputTokens  int       `bson:"input_tokens"`
	OutputTokens int       `bson:"output_tokens"`
	CostUSD      *float64  `bson:"cost_usd,omitempty"` // nil when the price is unknown
	Steps        int       `bson:"steps"`
	DurationMs   int64     `bson:"duration_ms"`
	CreatedAt    time.Time `bson:"created_at"`
}

// QuestionResult is one tool call the agent made while answering, with the
// chart drawn from its output. The model's own text never supplies a number
// on these charts.
type QuestionResult struct {
	Id    string `bson:"id"` // r1, r2, … in call order
	Tool  string `bson:"tool"`
	Input string `bson:"input"` // the JSON input the model sent
	Chart *Chart `bson:"chart,omitempty"`
	Error string `bson:"error,omitempty"`
	Ms    int64  `bson:"ms"`
}
