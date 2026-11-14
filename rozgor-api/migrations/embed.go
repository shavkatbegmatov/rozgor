// Package migrations embeds the forward-only SQL migrations into the binary.
package migrations

import "embed"

// FS holds every NNNN_name.sql file of this directory.
//
//go:embed *.sql
var FS embed.FS
