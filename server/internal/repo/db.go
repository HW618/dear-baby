package repo

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tx is the transaction surface used by repositories. *pgx.Tx satisfies it
// directly; the SQLite adapter implements the same methods over database/sql.
type Tx interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// QueryPool is the connection surface used by repositories. It mirrors the
// pgx pool methods so existing SQL call sites stay unchanged while a second
// database backend is plugged in underneath.
type QueryPool interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (Tx, error)
	BeginTx(ctx context.Context, txOptions pgx.TxOptions) (Tx, error)
	Ping(ctx context.Context) error
	Close()
}

// pgxAdapter exposes *pgxpool.Pool through QueryPool. pgxpool returns pgx.Tx
// from Begin/BeginTx, which is not assignable to the narrower Tx interface in a
// method signature, so the adapter converts it.
type pgxAdapter struct {
	pool *pgxpool.Pool
}

func (a pgxAdapter) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return a.pool.Exec(ctx, sql, args...)
}

func (a pgxAdapter) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return a.pool.Query(ctx, sql, args...)
}

func (a pgxAdapter) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return a.pool.QueryRow(ctx, sql, args...)
}

func (a pgxAdapter) Begin(ctx context.Context) (Tx, error) {
	return a.pool.Begin(ctx)
}

func (a pgxAdapter) BeginTx(ctx context.Context, opts pgx.TxOptions) (Tx, error) {
	return a.pool.BeginTx(ctx, opts)
}

func (a pgxAdapter) Ping(ctx context.Context) error { return a.pool.Ping(ctx) }
func (a pgxAdapter) Close()                         { a.pool.Close() }

var _ QueryPool = pgxAdapter{}
