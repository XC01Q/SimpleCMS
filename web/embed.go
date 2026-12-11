package web

import "embed"

// FS embeds all HTML templates and static assets into the single simplecms binary.
//
//go:embed all:templates all:static all:locales
var FS embed.FS
