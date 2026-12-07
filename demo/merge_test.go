package demo

import (
	"testing"
	"time"

	"github.com/mixdive/mixdive/models"
)

// TestMergeIdentities holds the engine's merge to the worker's rules: an
// identified item with a device claims that device's earlier anonymous
// items, never its end beacons, never another person's history, and
// nothing from an identify after the cutoff.
func TestMergeIdentities(t *testing.T) {
	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return day.Add(time.Duration(h) * time.Hour) }
	occ := func(id, key, device, user string, h int) models.Occurrence {
		o := models.Occurrence{Id: id, EventKey: key, DeviceId: device, UserId: user, Timestamp: at(h)}
		if user != "" {
			o.Users = []models.OccurrenceUser{{Id: user, Role: models.RoleActor}}
		}
		return o
	}
	ds := &Dataset{Occurrences: []models.Occurrence{
		occ("a1", models.BuiltinPageView, "d1", "", 1),   // claimed by ann
		occ("a2", models.BuiltinSessionEnd, "d1", "", 2), // a beacon: stays anonymous
		occ("a3", models.BuiltinSignUp, "d1", "ann", 3),  // the identify
		occ("a4", models.BuiltinPageView, "d1", "", 4),   // after the link: anonymous until the next identify
		occ("a5", models.BuiltinLogin, "d1", "bob", 5),   // a second person on the same browser claims it
		occ("a6", models.BuiltinPageView, "d2", "", 6),   // another device, never identified
		occ("a7", models.BuiltinPageView, "d3", "", 7),   // identified only after the cutoff
		occ("a8", models.BuiltinSignUp, "d3", "cat", 30),
		occ("a9", "purchase", "", "", 8), // no device at all
	}}
	mergeIdentities(ds, day.AddDate(0, 0, 1))

	want := map[string]string{"a1": "ann", "a2": "", "a3": "ann", "a4": "bob", "a5": "bob", "a6": "", "a7": "", "a8": "cat", "a9": ""}
	for _, o := range ds.Occurrences {
		if o.UserId != want[o.Id] {
			t.Errorf("%s: user %q, want %q", o.Id, o.UserId, want[o.Id])
		}
	}
	// A claimed occurrence relates its user in the default role, as the
	// worker's sweep writes it.
	for _, o := range ds.Occurrences {
		if o.Id == "a1" && (len(o.Users) != 1 || o.Users[0].Id != "ann" || o.Users[0].Role != "") {
			t.Errorf("a1 relates %v, want ann in the default role", o.Users)
		}
	}
}
