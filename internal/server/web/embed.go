// Package web contains the HTML templates and static assets embedded into
// the wobin-server binary. Run `make assets` before building so that
// app.min.css and vendor/ exist.
package web

import "embed"

// FS holds templates/ and assets/ (Tailwind output included once built).
//
//go:embed all:templates all:assets
var FS embed.FS
