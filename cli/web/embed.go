// Package web holds the templates and static assets of the browser UI.
// Generated files (*_templ.go, assets/app.css) are committed: run `just web`.
package web

import (
	"embed"
	"io/fs"
)

//go:embed assets
var assets embed.FS

// Assets returns the static files served under /assets/.
func Assets() fs.FS {
	sub, err := fs.Sub(assets, "assets")
	if err != nil {
		panic(err) // the directory is fixed at build time
	}
	return sub
}
