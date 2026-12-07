package models

import "time"

// MaxPins is how many cards one project's dashboard holds.
const MaxPins = 24

// Pin is one card on a project's dashboard: an Ask evidence card kept with
// the tool and input that produced it, so the card recalculates on every
// view instead of freezing the answer's numbers. No AI is involved in
// showing it. Project configuration (collection pins): "Delete all
// collected data" keeps it.
type Pin struct {
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`
	Title     string `bson:"title"`
	Tool      string `bson:"tool"`
	Input     string `bson:"input"` // the tool's JSON input
	// QuestionId is the answer it was pinned from.
	QuestionId  string    `bson:"question_id,omitempty"`
	AccountId   string    `bson:"account_id"`
	AccountName string    `bson:"account_name"`
	Position    int       `bson:"position"`
	CreatedAt   time.Time `bson:"created_at"`
}
