package models

// Chart is evidence the console draws next to an answer, built from a
// tool's own output (package tools) so a number on screen is never one the
// model typed. Kinds: "line" (Labels are days, one or more Series), "bar"
// (Labels are categories, one Series), "table" (Columns and Rows) and
// "number" (Value, optional Previous for a delta).
type Chart struct {
	Kind     string        `json:"kind" bson:"kind"`
	Title    string        `json:"title" bson:"title"`
	Unit     string        `json:"unit,omitempty" bson:"unit,omitempty"` // "events", "users", "sessions", "%", "USD", "s"
	Labels   []string      `json:"labels,omitempty" bson:"labels,omitempty"`
	Series   []ChartSeries `json:"series,omitempty" bson:"series,omitempty"`
	Columns  []string      `json:"columns,omitempty" bson:"columns,omitempty"`
	Rows     [][]string    `json:"rows,omitempty" bson:"rows,omitempty"`
	Value    *float64      `json:"value,omitempty" bson:"value,omitempty"`
	Previous *float64      `json:"previous,omitempty" bson:"previous,omitempty"`
	// Link is a console path the chart opens ("/events/sign_up").
	Link string `json:"link,omitempty" bson:"link,omitempty"`
}

// ChartSeries is one line or bar set.
type ChartSeries struct {
	Name   string    `json:"name" bson:"name"`
	Values []float64 `json:"values" bson:"values"`
}
