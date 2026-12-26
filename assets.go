// Package assets embeds the built client (dist) and the static files in
// public (fonts and images), and the prerendered pages, so the server is a
// single binary.
package assets

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distEmbed embed.FS

//go:embed all:dist-private
var distPrivateEmbed embed.FS

//go:embed all:dist-watch
var distWatchEmbed embed.FS

//go:embed public
var publicEmbed embed.FS

//go:embed all:prerendered
var prerenderedEmbed embed.FS

// Prerendered returns the pages cmd/prebuild rendered and compressed at
// build time (empty in a dev build).
func Prerendered() fs.FS { return sub(prerenderedEmbed, "prerendered") }

// Dist returns the built client assets.
func Dist() fs.FS { return sub(distEmbed, "dist") }

// DistPrivate returns the editor and chat client (empty in a dev build).
func DistPrivate() fs.FS { return sub(distPrivateEmbed, "dist-private") }

// DistWatch returns the Screening Room client (empty in a dev build).
func DistWatch() fs.FS { return sub(distWatchEmbed, "dist-watch") }

// Public returns the fonts, images and licences served at the site root.
func Public() fs.FS { return sub(publicEmbed, "public") }

func sub(f embed.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		return f
	}
	return s
}
