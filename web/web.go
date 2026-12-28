// Package web bundles the static pages of the web UI into the binary, so
// JamCapture serves them whatever its working directory (systemd unit,
// launcher, `go install`ed binary…).
package web

import "embed"

// Static holds the pages and shared assets (jc.css, theme.js, page scripts, icon) under static/.
//
//go:embed static/*.html static/*.css static/*.js static/icon.svg static/icon.png
var Static embed.FS

// Icon is the icon of JamCapture for the tray, a PNG made from static/icon.svg.
//
//go:embed static/icon.png
var Icon []byte
