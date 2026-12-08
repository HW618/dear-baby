// Package repo provides PostgreSQL 16.2 (pgx/sqlc) and Redis 7.2 persistence.
// All family-scoped queries MUST derive family_id from authenticated JWT context
// and never trust client-supplied family_id values.
package repo
