package config

// Version is Mixdive's version: the one place in the repository the number
// is written down, and what Settings → Server and GET /health report as the
// version of the running installation. Bump it here when a version is cut —
// nothing derives it from a git tag, a file or an environment variable.
//
// It says nothing about which build a binary is. That is Commit, stamped at
// build time and reported beside the version (config/build.go).
//
// The release history is in CHANGELOG.md.
const Version = "0.3.0"
