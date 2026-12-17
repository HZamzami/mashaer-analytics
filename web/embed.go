// Package web embeds the static assets: the precompiled Tailwind stylesheet
// (css/app.css, built from web/styles by `just css`), fonts, images, the
// dashboard JavaScript and the vendored front-end libraries.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var staticFS embed.FS

// Static is the static/ subtree, served at /static/.
var Static, _ = fs.Sub(staticFS, "static")
