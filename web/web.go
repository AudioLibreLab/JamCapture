// Package web bundles the static pages of the web UI into the binary, so
// JamCapture serves them whatever its working directory (systemd unit,
// launcher, `go install`ed binary…).
package web

import "embed"

// Static holds the pages and shared assets (jc.css, theme.js, page scripts) under static/.
//
//go:embed static/*.html static/*.css static/*.js
var Static embed.FS
