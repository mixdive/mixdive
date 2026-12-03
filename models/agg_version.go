package models

// AggVersion is a permanent daily counter bucket per event per client app
// version — the source for the Technology screen's app versions. It only
// exists for occurrences whose ingest request carried an
// X-App-Version header. Id is "<event_key>|<day>|v|<version>" — the "v"
// segment keeps it from ever colliding with an AggDaily id.
//
// TODO: no cap bounds distinct versions per event yet.
type AggVersion struct {
	Id        string `bson:"_id"`
	ProjectId string `bson:"project_id,omitempty"`
	EventKey  string `bson:"event_key"`
	Day       string `bson:"day"`
	Version   string `bson:"version"`
	Count     int64  `bson:"count"`
}

// AggVersionId builds the storage id of a per-version bucket.
func AggVersionId(eventKey, day, version string) string {
	return eventKey + "|" + day + "|v|" + version
}
