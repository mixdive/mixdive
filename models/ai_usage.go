package models

// AIUsage is one UTC month of the server's AI spending (platform
// collection ai_usage, _id = "2026-12"): what Ask cost on the
// organization's own provider account, counted across every project
// because one key serves them all. Moved by $inc after every answer.
type AIUsage struct {
	Id           string  `bson:"_id" json:"month"`
	Questions    int64   `bson:"questions" json:"questions"`
	USD          float64 `bson:"usd" json:"usd"`
	InputTokens  int64   `bson:"input_tokens" json:"input_tokens"`
	OutputTokens int64   `bson:"output_tokens" json:"output_tokens"`
	// Unpriced counts answers whose model has no known price, so the
	// console can say the estimate leaves them out.
	Unpriced int64 `bson:"unpriced" json:"unpriced"`
}
