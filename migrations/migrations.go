// Package migrations embeds the SQL migrations, so tests (and any future migrate
// command) apply exactly the files the migrate CLI applies.
package migrations

import "embed"

// FS holds every NNNN_name.up.sql / .down.sql file of this folder.
//
//go:embed *.sql
var FS embed.FS
