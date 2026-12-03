package webstats

// AggVisitors is the permanent per-day visitor accounting row, keyed
// by the day itself. Visitors counts devices seen that day (first marker of
// the day — AggDeviceDay); NewVisitors counts devices whose very first item
// fell that day (the device document's own insert is the at-most-once
// signal); Sessions counts sessions created that day. Returning is always
// derived at read (visitors − new_visitors), never stored — a derived
// number cannot drift.
type AggVisitors struct {
	Id          string `bson:"_id"` // the scoped day, "2006-01-02" UTC
	ProjectId   string `bson:"project_id,omitempty"`
	Day         string `bson:"day"`
	Visitors    int64  `bson:"visitors,omitempty"`
	NewVisitors int64  `bson:"new_visitors,omitempty"`
	Sessions    int64  `bson:"sessions,omitempty"`
}
