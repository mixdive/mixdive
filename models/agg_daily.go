package models

// AggDaily is a permanent daily counter bucket per event per app —
// the source for report time series and the Technology platform counts. Id is
// "<event_key>|<day>|<app_id>", day formatted "2006-01-02" in UTC.
// Deterministic ids keep at-least-once processing idempotent; the separate
// fields are authoritative because event keys are client-supplied and could
// contain the separator.
type AggDaily struct {
	Id        string   `bson:"_id"`
	ProjectId string   `bson:"project_id,omitempty"`
	EventKey  string   `bson:"event_key"`
	Day       string   `bson:"day"`
	AppId     string   `bson:"app_id"`
	Platform  Platform `bson:"platform"`
	Count     int64    `bson:"count"`
	// Sum/Duration accumulate the occurrences' measures — absent on
	// buckets whose occurrences never carried one.
	Sum      float64 `bson:"sum,omitempty"`
	Duration float64 `bson:"duration,omitempty"` // seconds
}
