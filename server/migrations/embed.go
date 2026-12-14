// Package migrations embeds the PostgreSQL and SQLite DDL used by the first-run
// setup wizard and the SQLite adapter. Embedding keeps the single-binary
// deployment path working without mounting migration files.
package migrations

import "embed"

// UpFS contains every *.up.sql migration in version order.
//
//go:embed *.up.sql
var UpFS embed.FS

// SQLiteFS contains the SQLite schema and seed scripts applied by the SQLite
// adapter on first open.
//
//go:embed sqlite/*.sql
var SQLiteFS embed.FS
