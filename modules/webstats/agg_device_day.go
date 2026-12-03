package webstats

// AggDeviceDay is one permanent (device, day) marker. Written pure $setOnInsert:
// the upsert's UpsertedCount is the exactly-once signal "this device was
// first seen today", which is what keeps the agg_visitors counters exact
// under at-least-once redelivery.
type AggDeviceDay struct {
	Id        string `bson:"_id"` // scoped AggDeviceDayId(…)
	ProjectId string `bson:"project_id,omitempty"`
	DeviceId  string `bson:"device_id"`
	Day       string `bson:"day"` // "2006-01-02" UTC
}

// AggDeviceDayId builds the storage id of a device-day marker.
func AggDeviceDayId(deviceId, day string) string {
	return deviceId + "|" + day
}
