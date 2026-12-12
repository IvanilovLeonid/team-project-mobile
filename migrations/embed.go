// Package migrations embeds SQL migration files so the API binary is
// self-contained: the image does not need a writable checkout of the schema.
package migrations

import "embed"

// FS contains every *.sql file in this directory. The migration runner sorts
// them by filename and applies each one exactly once.
//
//go:embed *.sql
var FS embed.FS
