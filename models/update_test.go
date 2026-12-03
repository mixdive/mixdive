package models

import "testing"

// Version ordering is what decides whether an installation is told to
// upgrade, so the edges matter: a shorter version against a longer one,
// a leading "v", and anything that is not a plain number at all.
func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.1", "0.1.1", 0},
		{"0.2", "0.1.1", 1},
		{"0.1.1", "0.2", -1},
		{"0.2", "0.2.0", 0},   // missing parts are zero
		{"0.2.1", "0.2", 1},   // and a present one outranks them
		{"1.0", "0.99.99", 1}, // parts compare as numbers, not strings
		{"0.10", "0.9", 1},
		{"v0.2", "0.1", 1}, // a leading v is accepted either side
		{"0.2", "v0.2", 0},
		// Anything unparseable compares equal to everything, so it can
		// never be read as newer and can never prompt an upgrade.
		{"0.2.0-rc1", "0.1", 0},
		{"latest", "0.1", 0},
		{"", "0.1", 0},
		{"0.2", "", 0},
		{"0..2", "0.1", 0},
		{"+1.0", "0.1", 0},
		{"-1.0", "0.1", 0},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestValidVersion(t *testing.T) {
	for _, v := range []string{"0.1", "0.1.1", "v1.0.0", "12", "0.0.0"} {
		if !ValidVersion(v) {
			t.Errorf("ValidVersion(%q) = false, want true", v)
		}
	}
	// Surrounding whitespace is tolerated on purpose — a sloppily published
	// feed value should still be readable.
	if !ValidVersion(" 1.0 ") {
		t.Error(`ValidVersion(" 1.0 ") = false, want true`)
	}
	for _, v := range []string{"", "v", "0.2.0-rc1", "latest", "0..1", "1.x", "1 0"} {
		if ValidVersion(v) {
			t.Errorf("ValidVersion(%q) = true, want false", v)
		}
	}
}

// Available is what the console's upgrade chip is decided by.
func TestUpdateStateAvailable(t *testing.T) {
	if !(UpdateState{Latest: "0.2"}).Available("0.1.1") {
		t.Error("0.2 over 0.1.1 should be available")
	}
	if (UpdateState{Latest: "0.1.1"}).Available("0.1.1") {
		t.Error("the running version is not an update")
	}
	// A build ahead of the feed — a release cut before the feed moved, or a
	// local build — must never be told to downgrade.
	if (UpdateState{Latest: "0.1.1"}).Available("0.2") {
		t.Error("an older feed version is not an update")
	}
	// A check that never ran, or one that failed before it could say.
	if (UpdateState{}).Available("0.1.1") {
		t.Error("an empty state is not an update")
	}
}
