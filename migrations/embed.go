// Package migrations provides the embedded SQL migration files. The Go file
// lives alongside the .sql files so go:embed can resolve them; the
// golang-migrate CLI ignores .go files when scanning the directory.
package migrations

import "embed"

// FS holds the up/down SQL files for the schema migrations.
//
//go:embed *.sql
var FS embed.FS
