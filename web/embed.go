package web

import "embed"

// FS embeds all HTML templates and static assets into the single simplecms binary.
//
//go:embed all:templates all:static
var FS embed.FS
