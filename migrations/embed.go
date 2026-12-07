// Package migrations embeds the SQL migrations so the migrate binary is a
// single self-contained artifact.
package migrations

import "embed"

// FS contains the goose migration files at the package root.
//
//go:embed *.sql
var FS embed.FS
