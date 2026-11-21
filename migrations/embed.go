// Package migrations holds the versioned, forward-only SQL schema, embedded so
// the single binary can migrate any database it is pointed at.
package migrations

import "embed"

// FS contains the NNNN_<name>.sql files applied by platform.Migrate.
//
//go:embed *.sql
var FS embed.FS
