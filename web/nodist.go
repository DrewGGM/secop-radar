//go:build !ui

// Package web holds the compiled interface. Build it with
// `pnpm --dir web build` and compile the binary with `-tags ui` to embed
// web/dist; without the tag the binary still compiles, Dist is nil and the
// service answers / with a page saying the interface was not built.
package web

import "io/fs"

// Dist returns nil: this binary was compiled without the interface.
func Dist() fs.FS { return nil }
