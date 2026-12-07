package demo

import (
	"time"
)

// Read helpers of the visitor report screens,
// the webstats module's queries over the snapshot's derived accounting.

// distinctDeviceCount counts devices with an active-day marker in [start,
// end) — exact, like the production read over agg_device_days.
func (s *snapshot) distinctDeviceCount(start, end time.Time) int64 {
	var n int64
	for _, d := range s.devices {
		for day := range d.days {
			if dayInRange(day, start, end) {
				n++
				break
			}
		}
	}
	return n
}

// newDeviceCount counts devices first seen in [start, end).
func (s *snapshot) newDeviceCount(start, end time.Time) int64 {
	var n int64
	for _, d := range s.devices {
		if d.firstSeen.Before(start) {
			continue
		}
		if !end.IsZero() && !d.firstSeen.Before(end) {
			continue
		}
		n++
	}
	return n
}

// firstVisitorDay is the earliest day with a counted visitor, "" before
// the first — production reads the earliest agg_visitors row.
func (s *snapshot) firstVisitorDay() string {
	first := ""
	for day, vd := range s.visitorDays {
		if vd.visitors > 0 && (first == "" || day < first) {
			first = day
		}
	}
	return first
}
