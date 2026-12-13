// Package schema embeds the database schema files so the binary can
// apply them itself via the migrate runner.
package schema

import "embed"

//go:embed *.sql
var FS embed.FS