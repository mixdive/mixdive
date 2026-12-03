package models

import (
	"strconv"
	"strings"
	"time"
)

// UpdateState is the cached result of the last update check: what the
// release feed said, when it was read, and why it
// could not be read when it could not. It lives on the Configuration
// document — it is configuration, not collected data, so "Delete all
// collected data" keeps it.
//
// Nothing here describes this installation. The check fetches one static
// file and stores what it answered; see the update package for why that
// matters.
type UpdateState struct {
	// CheckedAt is when the feed was last read, successfully or not. Zero
	// means never — a fresh installation until somebody first signs in to
	// the console.
	CheckedAt time.Time `bson:"checked_at,omitempty"`
	// Latest is the newest released version the feed named, empty when the
	// last check failed before it could say.
	Latest string `bson:"latest,omitempty"`
	// Released is the release date as the feed gave it (YYYY-MM-DD), shown
	// beside the version. Empty when unknown.
	Released string `bson:"released,omitempty"`
	// Notes links the release notes for Latest — always an https URL, and
	// rejected by the checker when it is not.
	Notes string `bson:"notes,omitempty"`
	// Error records why the last check failed, in words an operator can act
	// on, and is empty after a successful one. A server with no egress
	// lives here permanently and is not otherwise degraded.
	Error string `bson:"error,omitempty"`
}

// Available reports whether Latest is newer than the running version, which
// is what turns the Settings → Storage card from "up to date" into an
// upgrade notice. A version either side that does not parse answers false:
// the console never nags on a number it did not understand.
func (u UpdateState) Available(running string) bool {
	return CompareVersions(u.Latest, running) > 0
}

// ValidVersion reports whether s is a version this build understands — the
// check the update feed's answer is validated by before it is stored, so an
// unreadable number never reaches the console.
func ValidVersion(s string) bool {
	_, ok := parseVersion(s)
	return ok
}

// CompareVersions orders two Mixdive versions — the config.Version shape:
// dot-separated numbers, optionally with a leading "v" ("0.1.1", "v0.2",
// "1.0.0"). It answers -1, 0 or 1, and 0 for anything it cannot parse, so
// an unreadable version compares equal to everything and moves nothing.
//
// Missing parts count as zero, which is what makes "0.2" newer than "0.1.1"
// and equal to "0.2.0".
func CompareVersions(a, b string) int {
	pa, oka := parseVersion(a)
	pb, okb := parseVersion(b)
	if !oka || !okb {
		return 0
	}
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// parseVersion reads a version into its numeric parts. Every part must be
// digits and nothing else: a pre-release like "0.2.0-rc1" deliberately does
// not parse, so publishing one to the feed never prompts an installation to
// upgrade to it.
func parseVersion(s string) ([]int, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return nil, false
	}
	parts := strings.Split(s, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		// Digits and nothing else — strconv.Atoi would accept a signed
		// "+1" and a version part is never signed.
		if p == "" || strings.TrimLeft(p, "0123456789") != "" {
			return nil, false
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}
