// Package web embeds the built React application into the Go binary,
// so one process serves UI, API and ingestion.
//
// `npm run build` in this directory writes to web/dist; the committed
// web/dist/.gitkeep keeps `go build` working before the first web build,
// and everything the build writes there is ignored by git.
package web

import "embed"

// Dist holds the built web application.
//
//go:embed all:dist
var Dist embed.FS
