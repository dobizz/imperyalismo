// Package migrations embeds the goose SQL migrations, so binaries need no extra files.
//
// Files are named NNNNN_description.sql with the next free number, contain one
// change each, and are never edited after merge.
package migrations

import "embed"

// FS holds every migration file.
//
//go:embed *.sql
var FS embed.FS
