//go:build ui

package web

import (
	"embed"
	"io/fs"
)

// all: keeps files whose names start with "_" or ".", which the bundler may
// give to a chunk.
//
//go:embed all:dist
var dist embed.FS

// Dist returns the files of web/dist, rooted so that index.html is at the top.
func Dist() fs.FS {
	// fs.Sub fails only for an invalid path name, and "dist" is valid.
	sub, _ := fs.Sub(dist, "dist")
	return sub
}
