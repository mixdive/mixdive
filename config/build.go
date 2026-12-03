package config

import (
	"runtime/debug"
	"strings"
	"time"
)

// Commit is the revision this binary was built from, injected at build time
// through
//
//	-ldflags "-X github.com/mixdive/mixdive/config.Commit=<commit sha>"
//
// (the Dockerfile's COMMIT build argument — the release workflow passes the
// SHA it built). Empty when not injected: BuildInfo then falls back to the
// VCS stamp Go embeds when building inside a git checkout, and reports
// "dev" when there is no checkout either (the image build has no .git in
// its context).
var Commit string

// Build describes the running binary — shown under Settings → Server and on
// /health, so whoever runs a server can tell what it runs: the product
// Version, and the build that version was cut from.
type Build struct {
	// Version is the product version, always config.Version.
	Version string `json:"version"`
	// Commit is the full VCS revision when known, empty otherwise.
	Commit string `json:"commit"`
	// CommittedAt is the commit's time when stamped, zero otherwise.
	CommittedAt time.Time `json:"committed_at"`
	// Modified reports a build from a checkout with uncommitted changes.
	Modified bool `json:"modified"`
}

// Ref is the short build reference shown beside the version: the first 12
// characters of the commit, suffixed "-dirty" when the checkout carried
// uncommitted changes, and "dev" when no revision is known at all. A Commit
// that is not a plain revision is shown as given — someone who injects
// something like "a1b2c3d4e5f6-dirty" from a local build means all of it.
func (b Build) Ref() string {
	if b.Commit == "" {
		return "dev"
	}
	ref := b.Commit
	if len(ref) > 12 && isHex(ref) {
		ref = ref[:12]
	}
	if b.Modified && !strings.HasSuffix(ref, "-dirty") {
		ref += "-dirty"
	}
	return ref
}

// isHex reports whether s is a hexadecimal revision and nothing else.
func isHex(s string) bool {
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// BuildInfo resolves what this binary is: the product version, plus the
// revision it was built from — the injected Commit wins, then Go's VCS stamp
// (go build inside a git checkout).
func BuildInfo() Build {
	b := Build{Version: Version, Commit: Commit}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				if b.Commit == "" {
					b.Commit = s.Value
				}
			case "vcs.time":
				if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
					b.CommittedAt = t.UTC()
				}
			case "vcs.modified":
				b.Modified = s.Value == "true"
			}
		}
	}
	return b
}
