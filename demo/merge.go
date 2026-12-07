package demo

import (
	"time"

	"github.com/mixdive/mixdive/models"
)

// mergeIdentities applies the identity merge
// to a generated dataset, the way the webstats worker hook applies it to
// MongoDB. A case states what arrived: anonymous page views and the
// identified item that finally named the person. The merge is the worker's
// doing, so the engine performs it here and a case never states it.
//
// The rules are the worker's. Any occurrence carrying both a device and a
// main actor links the device to that user and claims the device's earlier
// anonymous occurrences for them, except the session_end beacons, which
// are telemetry and stay anonymous. A claim only sets a user where none is
// set, so a device that later links to someone else never touches the
// first person's history, and anonymous browsing after a link stays
// anonymous until the next identified item claims it. A claimed occurrence
// relates its user in the default role, exactly as the sweep writes it;
// counters, first-seen bounds and the user screens then follow from the
// occurrences as they always do.
//
// Occurrences must already be in timestamp order, the order the worker
// would have processed them in. Only identified items timestamped before
// cutoff claim anything. The dataset is generated once per UTC day and
// shared by every snapshot cut that day, so a merge caused by a sign-up
// later today cannot be applied in place without showing the visitor as
// that person before they signed up. Those claims land when the next day's
// dataset is generated. The visitor session documents also gain the user
// in production; no demo screen reads a session's user, so they are left
// as stated.
func mergeIdentities(ds *Dataset, cutoff time.Time) {
	pending := map[string][]int{}
	for i := range ds.Occurrences {
		o := &ds.Occurrences[i]
		if o.DeviceId == "" {
			continue
		}
		if o.UserId == "" {
			if o.EventKey != models.BuiltinSessionEnd {
				pending[o.DeviceId] = append(pending[o.DeviceId], i)
			}
			continue
		}
		if !o.Timestamp.Before(cutoff) {
			continue
		}
		for _, j := range pending[o.DeviceId] {
			c := &ds.Occurrences[j]
			c.UserId = o.UserId
			c.Users = []models.OccurrenceUser{{Id: o.UserId}}
		}
		delete(pending, o.DeviceId)
	}
}
