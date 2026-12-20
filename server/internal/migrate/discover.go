package migrate

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/setup"
	"github.com/jackc/pgx/v5"
)

// db wraps a repo backend with the three query methods the migrator needs.
type db struct {
	backend Backend
	dsn     string
	pool    *repo.Postgres
}

func (d *db) Exec(ctx context.Context, sql string, args ...any) (int64, error) {
	tag, err := d.pool.Pool.Exec(ctx, sql, args...)
	return tag.RowsAffected(), err
}

func (d *db) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return d.pool.Pool.Query(ctx, sql, args...)
}

func (d *db) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return d.pool.Pool.QueryRow(ctx, sql, args...)
}

func (d *db) Close() { d.pool.Close() }

// rowQuerier is satisfied by both repo.QueryPool and repo.Tx, so verification
// can read through the import transaction.
type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// rowReader is satisfied by *db and repo.Tx; export reads every table and its
// metadata through one snapshot transaction.
type rowReader interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var _ rowQuerier = (*db)(nil)
var _ rowQuerier = repo.Tx(nil)
var _ rowReader = (*db)(nil)
var _ rowReader = repo.Tx(nil)

// BeginRead starts a read-only snapshot for export.
func (d *db) BeginRead(ctx context.Context) (repo.Tx, error) {
	if d.backend == BackendPostgres {
		return d.pool.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	}
	return d.pool.Pool.Begin(ctx)
}

func discover(ctx context.Context, d *db) ([]tableInfo, error) {
	if d.backend == BackendSQLite {
		return discoverSQLite(ctx, d)
	}
	return discoverPostgres(ctx, d)
}

func discoverSQLite(ctx context.Context, d *db) ([]tableInfo, error) {
	rows, err := d.Query(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	infos := make([]tableInfo, 0, len(names))
	for _, name := range names {
		cols, pk, err := sqliteColumns(ctx, d, name)
		if err != nil {
			return nil, fmt.Errorf("table %s: %w", name, err)
		}
		refs, err := sqliteRefs(ctx, d, name)
		if err != nil {
			return nil, fmt.Errorf("table %s fks: %w", name, err)
		}
		infos = append(infos, tableInfo{
			Table: Table{Name: name, PrimaryKey: pk, Columns: cols},
			Refs:  refs,
		})
	}
	return infos, nil
}

func sqliteColumns(ctx context.Context, d *db, table string) ([]Column, []string, error) {
	rows, err := d.Query(ctx, `PRAGMA table_info(`+quoteIdent(table)+`)`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	type pkCol struct {
		pos  int
		name string
	}
	var cols []Column
	var pks []pkCol
	for rows.Next() {
		var cid int
		var name, declType string
		var notNull int
		// The default value is scanned into string, not any: the SQLite shim's
		// assignValue cannot scan non-NULL driver values into *any.
		var dflt string
		var pk int
		if err := rows.Scan(&cid, &name, &declType, &notNull, &dflt, &pk); err != nil {
			return nil, nil, err
		}
		cols = append(cols, Column{
			Name:     name,
			Kind:     sqliteKind(table, name, declType),
			Nullable: notNull == 0,
		})
		if pk > 0 {
			pks = append(pks, pkCol{pos: pk, name: name})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	sort.Slice(pks, func(i, j int) bool { return pks[i].pos < pks[j].pos })
	pkNames := make([]string, len(pks))
	for i, p := range pks {
		pkNames[i] = p.name
	}
	return cols, pkNames, nil
}

func sqliteKind(table, column, declType string) ColumnKind {
	if boolColumns[table][column] {
		return KindBool
	}
	if kind, ok := kindOverrides[table][column]; ok {
		return kind
	}
	if kind, ok := jsonColumns[table][column]; ok {
		return kind
	}
	if column == "id" || strings.HasSuffix(column, "_id") {
		return KindUUID
	}
	t := strings.ToUpper(declType)
	switch {
	case strings.Contains(t, "TIMESTAMP"), strings.Contains(t, "DATETIME"):
		return KindTimestamp
	case strings.Contains(t, "DATE"):
		return KindDate
	case strings.Contains(t, "BOOL"):
		return KindBool
	case strings.Contains(t, "INT"):
		return KindInt
	case strings.Contains(t, "REAL"), strings.Contains(t, "FLOA"), strings.Contains(t, "DOUB"), strings.Contains(t, "NUMERIC"):
		return KindFloat
	case strings.Contains(t, "BLOB"):
		return KindBytes
	default:
		return KindText
	}
}

func sqliteRefs(ctx context.Context, d *db, table string) ([]string, error) {
	rows, err := d.Query(ctx, `PRAGMA foreign_key_list(`+quoteIdent(table)+`)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	var refs []string
	for rows.Next() {
		var id, seq int
		var refTable, from, to, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &seq, &refTable, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			return nil, err
		}
		if !seen[refTable] {
			seen[refTable] = true
			refs = append(refs, refTable)
		}
	}
	return refs, rows.Err()
}

func discoverPostgres(ctx context.Context, d *db) ([]tableInfo, error) {
	rows, err := d.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		ORDER BY table_name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	pks, err := postgresPrimaryKeys(ctx, d)
	if err != nil {
		return nil, err
	}
	fks, err := postgresRefs(ctx, d)
	if err != nil {
		return nil, err
	}
	infos := make([]tableInfo, 0, len(names))
	for _, name := range names {
		cols, err := postgresColumns(ctx, d, name)
		if err != nil {
			return nil, fmt.Errorf("table %s: %w", name, err)
		}
		infos = append(infos, tableInfo{
			Table: Table{Name: name, PrimaryKey: pks[name], Columns: cols},
			Refs:  fks[name],
		})
	}
	return infos, nil
}

func postgresColumns(ctx context.Context, d *db, table string) ([]Column, error) {
	rows, err := d.Query(ctx, `
		SELECT column_name, data_type, udt_name, is_nullable
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1
		ORDER BY ordinal_position`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []Column
	for rows.Next() {
		var name, dataType, udt, nullable string
		if err := rows.Scan(&name, &dataType, &udt, &nullable); err != nil {
			return nil, err
		}
		cols = append(cols, Column{
			Name:     name,
			Kind:     postgresKind(dataType, udt),
			Nullable: nullable == "YES",
			udt:      udt,
		})
	}
	return cols, rows.Err()
}

func postgresKind(dataType, udt string) ColumnKind {
	switch udt {
	case "jsonb", "json":
		return KindJSON
	case "uuid":
		return KindUUID
	case "timestamptz", "timestamp":
		return KindTimestamp
	case "date":
		return KindDate
	case "bool":
		return KindBool
	case "int2", "int4", "int8":
		return KindInt
	case "numeric", "float4", "float8":
		return KindFloat
	case "inet":
		return KindInet
	case "bytea":
		return KindBytes
	}
	if strings.HasPrefix(udt, "_") || strings.HasSuffix(udt, "[]") || dataType == "ARRAY" {
		return KindJSONArray
	}
	return KindString
}

func postgresPrimaryKeys(ctx context.Context, d *db) (map[string][]string, error) {
	rows, err := d.Query(ctx, `
		SELECT tc.table_name, kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON tc.constraint_name = kcu.constraint_name
		 AND tc.table_name = kcu.table_name
		 AND tc.table_schema = kcu.table_schema
		WHERE tc.table_schema = 'public' AND tc.constraint_type = 'PRIMARY KEY'
		ORDER BY tc.table_name, kcu.ordinal_position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var table, col string
		if err := rows.Scan(&table, &col); err != nil {
			return nil, err
		}
		out[table] = append(out[table], col)
	}
	return out, rows.Err()
}

func postgresRefs(ctx context.Context, d *db) (map[string][]string, error) {
	rows, err := d.Query(ctx, `
		SELECT c.relname, r.relname
		FROM pg_constraint con
		JOIN pg_class c ON c.oid = con.conrelid
		JOIN pg_class r ON r.oid = con.confrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_namespace rn ON rn.oid = r.relnamespace
		WHERE con.contype = 'f' AND n.nspname = 'public' AND rn.nspname = 'public'
		ORDER BY c.relname, r.relname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var table, ref string
		if err := rows.Scan(&table, &ref); err != nil {
			return nil, err
		}
		out[table] = append(out[table], ref)
	}
	return out, rows.Err()
}

// openDB opens a backend. forImport applies the target engine's migrations.
func openDB(ctx context.Context, backend Backend, dsn string, forImport bool) (*db, error) {
	switch backend {
	case BackendSQLite:
		pool, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: dsn, ReadOnly: !forImport})
		if err != nil {
			return nil, err
		}
		return &db{backend: BackendSQLite, dsn: dsn, pool: pool}, nil
	case BackendPostgres:
		if forImport {
			if _, err := setup.RunPostgresMigrations(ctx, dsn); err != nil {
				return nil, err
			}
		}
		pool, err := repo.NewPostgres(ctx, dsn)
		if err != nil {
			return nil, err
		}
		return &db{backend: BackendPostgres, dsn: dsn, pool: pool}, nil
	default:
		return nil, fmt.Errorf("%w: unknown backend %q", ErrUsage, backend)
	}
}
