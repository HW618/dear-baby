package repo

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	sqlite "modernc.org/sqlite"
)

const (
	// DialectPostgres and DialectSQLite identify the active database backend.
	DialectPostgres = "postgres"
	DialectSQLite   = "sqlite"

	// sqliteTimeLayout is the fixed UTC millisecond format used for every
	// timestamp written to SQLite. A single fixed width keeps (updated_at, id)
	// cursor ordering correct.
	sqliteTimeLayout = "2006-01-02T15:04:05.000Z"
)

// SQLiteConfig is the subset of runtime settings needed to open SQLite.
type SQLiteConfig struct {
	Path          string
	BusyTimeoutMs int
	Synchronous   string
	// ReadOnly opens an existing database without creating directories,
	// switching journal mode or applying migrations. It is used by the
	// offline archive exporter so a source database is never modified. The
	// database file itself is opened with mode=ro, but SQLite may still create
	// -shm/-wal sidecar files, so the containing directory must be writable
	// (a read-only mount will fail).
	ReadOnly bool
}

type sqliteHandle struct {
	db      *sql.DB
	path    string
	purge   atomic.Bool
	adapter *sqlitePool
}

func init() {
	mustRegisterSQLiteFunctions()
}

func mustRegisterSQLiteFunctions() {
	sqlite.MustRegisterScalarFunction("gen_random_uuid", 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		return uuid.NewString(), nil
	})
	sqlite.MustRegisterScalarFunction("clock_timestamp", 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		return nowSQLite(), nil
	})
	sqlite.MustRegisterScalarFunction("now", 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		return nowSQLite(), nil
	})
	sqlite.MustRegisterScalarFunction("regexp", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		if len(args) != 2 {
			return int64(0), nil
		}
		pattern, _ := args[0].(string)
		value, _ := args[1].(string)
		re, err := compileSQLiteRegexp(pattern)
		if err != nil {
			return nil, err
		}
		if re.MatchString(value) {
			return int64(1), nil
		}
		return int64(0), nil
	})
	sqlite.MustRegisterScalarFunction("audit_purge_enabled", 0, func(_ *sqlite.FunctionContext, _ []driver.Value) (driver.Value, error) {
		if activeSQLiteHandle != nil && activeSQLiteHandle.purge.Load() {
			return int64(1), nil
		}
		return int64(0), nil
	})
}

// activeSQLiteHandle lets the registered audit_purge_enabled() function read
// the single process-wide SQLite handle. The application is documented as a
// single-instance server, so one handle is the supported shape.
var activeSQLiteHandle *sqliteHandle

func nowSQLite() string { return time.Now().UTC().Format(sqliteTimeLayout) }

// OpenSQLite opens (creating if needed) a SQLite database, applies the embedded
// SQLite migrations and returns the generic database handle. With
// cfg.ReadOnly it opens an existing database without creating, migrating or
// changing journal settings.
func OpenSQLite(ctx context.Context, cfg SQLiteConfig) (*Postgres, error) {
	path := strings.TrimSpace(cfg.Path)
	if path == "" {
		return nil, fmt.Errorf("sqlite path is required")
	}
	busy := cfg.BusyTimeoutMs
	if busy <= 0 {
		busy = 5000
	}
	var dsn string
	if cfg.ReadOnly {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("open sqlite source %s: %w", path, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("open sqlite source %s: is a directory", path)
		}
		dsn = "file:" + path +
			"?mode=ro" +
			"&_pragma=busy_timeout(" + strconv.Itoa(busy) + ")" +
			"&_pragma=foreign_keys(1)"
	} else {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, fmt.Errorf("create sqlite directory: %w", err)
			}
		}
		sync := strings.ToUpper(strings.TrimSpace(cfg.Synchronous))
		if sync == "" {
			sync = "FULL"
		}
		dsn = "file:" + path +
			"?_pragma=busy_timeout(" + strconv.Itoa(busy) + ")" +
			"&_pragma=journal_mode(WAL)" +
			"&_pragma=synchronous(" + sync + ")" +
			"&_pragma=foreign_keys(1)" +
			"&_pragma=recursive_triggers(0)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite serializes writers; one connection avoids SQLITE_BUSY between the
	// pool's own readers and writers.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	h := &sqliteHandle{db: db, path: path}
	h.adapter = &sqlitePool{db: db, handle: h}
	if !cfg.ReadOnly {
		// The process-wide handle drives audit_purge_enabled(); a read-only
		// export handle must not replace the application's writable handle.
		activeSQLiteHandle = h
		if err := applySQLiteMigrations(ctx, db); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	return &Postgres{Pool: h.adapter, dialect: DialectSQLite, sqlite: h}, nil
}

func applySQLiteMigrations(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL UNIQUE,
		applied_at TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}
	type migration struct {
		version    int
		name, file string
	}
	list := []migration{
		{1, "0001_init", "sqlite/0001_init.sql"},
		{2, "0002_seed", "sqlite/0002_seed.sql"},
		{3, "0003_album_taken_month_update", "sqlite/0003_album_taken_month_update.sql"},
		{4, "0004_app_releases", "sqlite/0004_app_releases.sql"},
		{5, "0005_media_thumbnails", "sqlite/0005_media_thumbnails.sql"},
		{6, "0006_v15_backup_reliability", "sqlite/0006_v15_backup_reliability.sql"},
	}
	for _, m := range list {
		var exists int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version = ?`, m.version).Scan(&exists); err != nil {
			return fmt.Errorf("read schema_migrations: %w", err)
		}
		if exists > 0 {
			continue
		}
		raw, err := migrations.SQLiteFS.ReadFile(m.file)
		if err != nil {
			return fmt.Errorf("read embedded %s: %w", m.file, err)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, stmt := range splitSQLStatements(string(raw)) {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("apply %s: %w", m.name, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name) VALUES (?, ?)`, m.version, m.name); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// splitSQLStatements splits a migration script on top-level semicolons while
// preserving trigger bodies (BEGIN ... END;) and quoted text.
func splitSQLStatements(script string) []string {
	return splitTriggerScript(script, nil)
}

func splitTriggerScript(script string, _ []string) []string {
	// The simple pass above is not enough to know when a trigger begins, so
	// re-run with trigger tracking.
	var out []string
	var buf strings.Builder
	inTrigger := false
	i := 0
	n := len(script)
	flush := func() {
		if stmt := strings.TrimSpace(buf.String()); stmt != "" {
			out = append(out, stmt)
		}
		buf.Reset()
	}
	for i < n {
		c := script[i]
		switch c {
		case '\'', '"', '`':
			quote := c
			buf.WriteByte(c)
			i++
			for i < n {
				buf.WriteByte(script[i])
				if script[i] == quote {
					if i+1 < n && script[i+1] == quote {
						buf.WriteByte(script[i+1])
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			continue
		case '-':
			if i+1 < n && script[i+1] == '-' {
				for i < n && script[i] != '\n' {
					buf.WriteByte(script[i])
					i++
				}
				continue
			}
		case '/':
			if i+1 < n && script[i+1] == '*' {
				end := strings.Index(script[i+2:], "*/")
				if end < 0 {
					buf.WriteString(script[i:])
					i = n
					continue
				}
				buf.WriteString(script[i : i+2+end+2])
				i += 2 + end + 2
				continue
			}
		case ';':
			stmt := buf.String()
			if !inTrigger && triggerStarts(stmt) {
				inTrigger = true
			}
			if inTrigger && triggerEnds(stmt) {
				flush()
				inTrigger = false
				i++
				continue
			}
			if inTrigger {
				buf.WriteByte(c)
				i++
				continue
			}
			flush()
			i++
			continue
		}
		buf.WriteByte(c)
		i++
	}
	flush()
	return out
}

func triggerStarts(stmt string) bool {
	return strings.HasPrefix(strings.ToUpper(trimSQLLeadingComments(stmt)), "CREATE TRIGGER")
}

// trimSQLLeadingComments removes leading line comments and whitespace so a
// statement that follows a comment header is still detected.
func trimSQLLeadingComments(stmt string) string {
	s := strings.TrimSpace(stmt)
	for strings.HasPrefix(s, "--") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = strings.TrimSpace(s[idx+1:])
			continue
		}
		return ""
	}
	return s
}

func compileSQLiteRegexp(pattern string) (*regexp.Regexp, error) {
	if v, ok := sqliteRegexpMemo.load(pattern); ok {
		return v.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	sqliteRegexpMemo.store(pattern, re)
	return re, nil
}

func triggerEnds(stmt string) bool {
	s := strings.TrimSpace(stmt)
	return reTriggerEnd.MatchString(s)
}

func (p *Postgres) sqliteMetrics(ctx context.Context) (domain.DatabaseMetricsView, error) {
	var m domain.DatabaseMetricsView
	m.ActiveConnections = 1
	m.MaxConnections = 1
	m.AvgQueryMs = 1
	if p.sqlite != nil {
		if info, err := os.Stat(p.sqlite.path); err == nil {
			m.DBSizeBytes = info.Size()
		}
		var pageCount, pageSize int64
		if err := p.Pool.QueryRow(ctx, `PRAGMA page_count`).Scan(&pageCount); err == nil {
			if err := p.Pool.QueryRow(ctx, `PRAGMA page_size`).Scan(&pageSize); err == nil {
				m.DBSizeBytes = pageCount * pageSize
			}
		}
	}
	return m, nil
}

func (p *Postgres) sqliteMigrationVersion(ctx context.Context) string {
	var name string
	if err := p.Pool.QueryRow(ctx, `SELECT name FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&name); err == nil && name != "" {
		return name
	}
	return "000001_init_schema"
}

// sqlitePool adapts database/sql to the pgx-shaped QueryPool interface.
type sqlitePool struct {
	db     *sql.DB
	handle *sqliteHandle
}

func (p *sqlitePool) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	converted, err := sqliteArgs(args)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	rewritten := rewriteSQL(query)
	res, err := p.db.ExecContext(ctx, rewritten, converted...)
	if err != nil {
		return pgconn.CommandTag{}, sqliteDebugErr(err, rewritten)
	}
	n, _ := res.RowsAffected()
	return pgconn.NewCommandTag(fmt.Sprintf("OK %d", n)), nil
}

func (p *sqlitePool) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	converted, err := sqliteArgs(args)
	if err != nil {
		return nil, err
	}
	rewritten := rewriteSQL(query)
	rows, err := p.db.QueryContext(ctx, rewritten, converted...)
	if err != nil {
		return nil, sqliteDebugErr(err, rewritten)
	}
	return &sqliteRows{rows: rows}, nil
}

func (p *sqlitePool) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	converted, err := sqliteArgs(args)
	if err != nil {
		return sqliteErrRow{err: err}
	}
	rewritten := rewriteSQL(query)
	return &sqliteRow{row: p.db.QueryRowContext(ctx, rewritten, converted...), query: rewritten}
}

func (p *sqlitePool) Begin(ctx context.Context) (Tx, error) {
	return p.BeginTx(ctx, pgx.TxOptions{})
}

func (p *sqlitePool) BeginTx(ctx context.Context, _ pgx.TxOptions) (Tx, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &sqliteTx{tx: tx}, nil
}

func (p *sqlitePool) Ping(ctx context.Context) error { return p.db.PingContext(ctx) }
func (p *sqlitePool) Close()                         { _ = p.db.Close() }

type sqliteTx struct {
	tx *sql.Tx
}

func (t *sqliteTx) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	converted, err := sqliteArgs(args)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	res, err := t.tx.ExecContext(ctx, rewriteSQL(query), converted...)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	n, _ := res.RowsAffected()
	return pgconn.NewCommandTag(fmt.Sprintf("OK %d", n)), nil
}

func (t *sqliteTx) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	converted, err := sqliteArgs(args)
	if err != nil {
		return nil, err
	}
	rows, err := t.tx.QueryContext(ctx, rewriteSQL(query), converted...)
	if err != nil {
		return nil, err
	}
	return &sqliteRows{rows: rows}, nil
}

func (t *sqliteTx) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	converted, err := sqliteArgs(args)
	if err != nil {
		return sqliteErrRow{err: err}
	}
	rewritten := rewriteSQL(query)
	return &sqliteRow{row: t.tx.QueryRowContext(ctx, rewritten, converted...), query: rewritten}
}

func (t *sqliteTx) Commit(context.Context) error   { return t.tx.Commit() }
func (t *sqliteTx) Rollback(context.Context) error { return t.tx.Rollback() }

type sqliteRow struct {
	row   *sql.Row
	query string
}

func (r *sqliteRow) Scan(dest ...any) error {
	raw := make([]any, len(dest))
	for i := range raw {
		raw[i] = new(any)
	}
	if err := r.row.Scan(raw...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return pgx.ErrNoRows
		}
		return sqliteDebugErr(err, r.query)
	}
	return assignAll(dest, raw)
}

type sqliteErrRow struct{ err error }

func (r sqliteErrRow) Scan(...any) error { return r.err }

type sqliteRows struct {
	rows *sql.Rows
	done bool
}

func (r *sqliteRows) Close() {
	if !r.done {
		_ = r.rows.Close()
		r.done = true
	}
}

func (r *sqliteRows) Err() error { return r.rows.Err() }

func (r *sqliteRows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }

func (r *sqliteRows) FieldDescriptions() []pgconn.FieldDescription { return nil }

func (r *sqliteRows) Next() bool { return r.rows.Next() }

func (r *sqliteRows) Scan(dest ...any) error {
	raw := make([]any, len(dest))
	for i := range raw {
		raw[i] = new(any)
	}
	if err := r.rows.Scan(raw...); err != nil {
		return err
	}
	return assignAll(dest, raw)
}

func (r *sqliteRows) Values() ([]any, error) {
	cols, err := r.rows.Columns()
	if err != nil {
		return nil, err
	}
	dest := make([]any, len(cols))
	for i := range dest {
		dest[i] = new(any)
	}
	if err := r.rows.Scan(dest...); err != nil {
		return nil, err
	}
	out := make([]any, len(dest))
	for i := range dest {
		out[i] = *dest[i].(*any)
	}
	return out, nil
}

func (r *sqliteRows) RawValues() [][]byte { return nil }

func (r *sqliteRows) Conn() *pgx.Conn { return nil }

func (r *sqliteRows) TypeMap() *pgtype.Map { return nil }

func assignAll(dest, raw []any) error {
	if len(dest) != len(raw) {
		return fmt.Errorf("sqlite scan: %d destinations for %d columns", len(dest), len(raw))
	}
	for i := range dest {
		src := *(raw[i].(*any))
		if err := assignValue(dest[i], src); err != nil {
			return fmt.Errorf("sqlite scan column %d: %w", i+1, err)
		}
	}
	return nil
}

func assignValue(dest any, src any) error {
	if dest == nil {
		return errors.New("nil destination")
	}
	dv := reflect.ValueOf(dest)
	if dv.Kind() != reflect.Ptr || dv.IsNil() {
		return fmt.Errorf("destination %T is not a non-nil pointer", dest)
	}
	ev := dv.Elem()
	if src == nil {
		ev.Set(reflect.Zero(ev.Type()))
		return nil
	}
	if ev.Kind() == reflect.Ptr {
		nv := reflect.New(ev.Type().Elem())
		if err := assignValue(nv.Interface(), src); err != nil {
			return err
		}
		ev.Set(nv)
		return nil
	}
	switch v := src.(type) {
	case time.Time:
		if ev.Type() == reflect.TypeOf(time.Time{}) {
			ev.Set(reflect.ValueOf(v))
			return nil
		}
		if ev.Kind() == reflect.String {
			ev.SetString(v.UTC().Format(sqliteTimeLayout))
			return nil
		}
	case []byte:
		switch ev.Kind() {
		case reflect.Slice:
			if ev.Type().Elem().Kind() == reflect.Uint8 {
				ev.SetBytes(append([]byte(nil), v...))
				return nil
			}
		case reflect.String:
			ev.SetString(string(v))
			return nil
		}
		if ev.Type() == reflect.TypeOf(json.RawMessage{}) {
			ev.SetBytes(append([]byte(nil), v...))
			return nil
		}
	case string:
		if ev.Type() == reflect.TypeOf(time.Time{}) {
			t, err := parseSQLiteTime(v)
			if err != nil {
				return err
			}
			ev.Set(reflect.ValueOf(t))
			return nil
		}
		if ev.Kind() == reflect.Slice && ev.Type().Elem().Kind() == reflect.Uint8 {
			ev.SetBytes([]byte(v))
			return nil
		}
		if ev.Kind() == reflect.Slice && ev.Type().Elem().Kind() == reflect.String {
			var list []string
			if strings.TrimSpace(v) == "" || strings.TrimSpace(v) == "{}" {
				list = []string{}
			} else if strings.HasPrefix(strings.TrimSpace(v), "[") {
				if err := json.Unmarshal([]byte(v), &list); err != nil {
					return err
				}
			} else {
				// PostgreSQL array literal fallback.
				list = parsePGArrayLiteral(v)
			}
			ev.Set(reflect.ValueOf(list))
			return nil
		}
		if ev.Kind() == reflect.String {
			ev.SetString(v)
			return nil
		}
		if ev.Type() == reflect.TypeOf(json.RawMessage{}) {
			ev.SetBytes([]byte(v))
			return nil
		}
	case int64:
		if ev.Kind() == reflect.Bool {
			ev.SetBool(v != 0)
			return nil
		}
		if ev.Kind() >= reflect.Int && ev.Kind() <= reflect.Int64 {
			ev.SetInt(v)
			return nil
		}
		if ev.Kind() >= reflect.Uint && ev.Kind() <= reflect.Uint64 {
			ev.SetUint(uint64(v))
			return nil
		}
		if ev.Kind() == reflect.Float32 || ev.Kind() == reflect.Float64 {
			ev.SetFloat(float64(v))
			return nil
		}
		if ev.Kind() == reflect.String {
			ev.SetString(strconv.FormatInt(v, 10))
			return nil
		}
	case float64:
		if ev.Kind() == reflect.Float32 || ev.Kind() == reflect.Float64 {
			ev.SetFloat(v)
			return nil
		}
		if ev.Kind() >= reflect.Int && ev.Kind() <= reflect.Int64 {
			ev.SetInt(int64(v))
			return nil
		}
	case bool:
		if ev.Kind() == reflect.Bool {
			ev.SetBool(v)
			return nil
		}
		if ev.Kind() >= reflect.Int && ev.Kind() <= reflect.Int64 {
			if v {
				ev.SetInt(1)
			} else {
				ev.SetInt(0)
			}
			return nil
		}
	}
	return fmt.Errorf("cannot scan %T into %T", src, dest)
}

func parseSQLiteTime(raw string) (time.Time, error) {
	layouts := []string{
		sqliteTimeLayout,
		"2006-01-02T15:04:05.000000Z",
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse sqlite timestamp %q", raw)
}

func parsePGArrayLiteral(raw string) []string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "{") || !strings.HasSuffix(raw, "}") {
		return nil
	}
	body := strings.TrimSuffix(strings.TrimPrefix(raw, "{"), "}")
	if strings.TrimSpace(body) == "" {
		return []string{}
	}
	parts := strings.Split(body, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.Trim(strings.TrimSpace(p), `"`))
	}
	return out
}

func sqliteArgs(args []any) ([]any, error) {
	out := make([]any, len(args))
	for i, a := range args {
		v, err := sqliteArg(a)
		if err != nil {
			return nil, fmt.Errorf("sqlite arg %d: %w", i+1, err)
		}
		out[i] = v
	}
	return out, nil
}

func sqliteArg(a any) (any, error) {
	if a == nil {
		return nil, nil
	}
	switch v := a.(type) {
	case time.Time:
		return v.UTC().Format(sqliteTimeLayout), nil
	case *time.Time:
		if v == nil {
			return nil, nil
		}
		return v.UTC().Format(sqliteTimeLayout), nil
	case bool:
		if v {
			return int64(1), nil
		}
		return int64(0), nil
	case []string:
		b, err := json.Marshal(v)
		return string(b), err
	case []any:
		b, err := json.Marshal(v)
		return string(b), err
	case json.RawMessage:
		return string(v), nil
	case netip.Addr:
		return v.String(), nil
	case *string:
		if v == nil {
			return nil, nil
		}
		return *v, nil
	}
	rv := reflect.ValueOf(a)
	switch rv.Kind() {
	case reflect.String:
		return rv.String(), nil
	case reflect.Bool:
		if rv.Bool() {
			return int64(1), nil
		}
		return int64(0), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(rv.Uint()), nil
	case reflect.Float32, reflect.Float64:
		return rv.Float(), nil
	}
	if rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, nil
		}
		return sqliteArg(rv.Elem().Interface())
	}
	if rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.String {
		list := make([]string, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			list[i] = rv.Index(i).String()
		}
		b, err := json.Marshal(list)
		return string(b), err
	}
	return a, nil
}

var (
	reSQLiteCast      = regexp.MustCompile(`(?is)::\s*(?:double precision|timestamp with time zone|timestamp without time zone|character varying(?:\s*\(\s*\d+\s*\))?|character(?:\s*\(\s*\d+\s*\))?|numeric(?:\s*\([^)]*\))?|[a-z_][a-z0-9_]*(?:\s*\[\s*\])?)`)
	reSQLiteForUpdate = regexp.MustCompile(`(?is)\s+FOR\s+UPDATE(?:\s+OF\s+[a-z0-9_.,\s]+)?`)
	reSQLiteParamAny  = regexp.MustCompile(`(?is)(\$\d+)\s*=\s*ANY\s*\(\s*(\$\d+)\s*\)`)
	reSQLiteParamCol  = regexp.MustCompile(`(?is)(\$\d+)\s*=\s*ANY\s*\(\s*([a-z_][a-z0-9_.]*)\s*\)`)
	reSQLiteColParam  = regexp.MustCompile(`(?is)([a-z_][a-z0-9_.]*)\s*=\s*ANY\s*\(\s*(\$\d+)\s*\)`)
	reSQLiteArrowText = regexp.MustCompile(`([a-z_][a-z0-9_.]*)\s*->>\s*'([a-z0-9_]+)'`)
	reSQLiteHashText  = regexp.MustCompile(`([a-z_][a-z0-9_.]*)\s*#>>\s*'\{\}'`)
	// Top-level JSON boolean containment is the only @> shape the repositories
	// use outside Postgres arrays; SQLite has no jsonb_ops GIN equivalent.
	reSQLiteJSONBContainsTrue = regexp.MustCompile(`(?is)([a-z_][a-z0-9_.]*)\s*@>\s*'\{"([a-z0-9_]+)"\s*:\s*true\}'(?:::jsonb)?`)
	reSQLiteILIKE             = regexp.MustCompile(`(?i)\bILIKE\b`)

	reSQLiteClockPlusInterval  = regexp.MustCompile(`(?i)clock_timestamp\(\)\s*\+\s*interval\s*'(\d+)\s+([a-z]+)'`)
	reSQLiteClockMinusInterval = regexp.MustCompile(`(?i)clock_timestamp\(\)\s*-\s*interval\s*'(\d+)\s+([a-z]+)'`)
	reSQLiteClockPlusMake      = regexp.MustCompile(`(?i)clock_timestamp\(\)\s*\+\s*make_interval\(\s*([a-z]+)\s*=>\s*(\$\d+)\s*\)`)
	reSQLiteClockMinusMake     = regexp.MustCompile(`(?i)clock_timestamp\(\)\s*-\s*make_interval\(\s*([a-z]+)\s*=>\s*(\$\d+)\s*\)`)
	reSQLiteMaxPlusMake        = regexp.MustCompile(`(?i)MAX\(([^()]*)\)\s*\+\s*make_interval\(\s*([a-z]+)\s*=>\s*(\$\d+)\s*\)`)
	reSQLiteColPlusInterval    = regexp.MustCompile(`(?i)([a-z_][a-z0-9_.]*)\s*\+\s*interval\s*'(\d+)\s+([a-z]+)'`)
	reSQLiteClockMinusSeconds  = regexp.MustCompile(`(?i)clock_timestamp\(\)\s*-\s*\(\s*(\$\d+)\s*\*\s*interval\s*'1 second'\s*\)`)
	reSQLiteArrayUnnest        = regexp.MustCompile(`(?is)ARRAY\(SELECT x FROM unnest\(([a-z_][a-z0-9_.]*)\) AS x WHERE NOT x = ANY\((\$\d+)\)\)`)
	reSQLiteArrayRemove        = regexp.MustCompile(`(?is)array_remove\(([a-z_][a-z0-9_.]*)\s*,\s*(\$\d+)\)`)
	reSQLiteContainsArray      = regexp.MustCompile(`(?is)([a-z_][a-z0-9_.]*)\s*@>\s*ARRAY\[\s*(\$\d+)\s*\]`)
	reSQLiteContainsArrayCol   = regexp.MustCompile(`(?is)([a-z_][a-z0-9_.]*)\s*@>\s*ARRAY\[\s*([a-z_][a-z0-9_.]*)\s*\]`)
	reSQLiteParamMinusInterval = regexp.MustCompile(`(?is)\(\s*(\$\d+)\s*-\s*INTERVAL\s*'(\d+)\s+([a-z]+)'\s*\)`)
	reSQLiteExtractEpoch       = regexp.MustCompile(`(?is)EXTRACT\s*\(\s*EPOCH\s+FROM\s*\(\s*([a-z_][a-z0-9_.]*)\s*-\s*([a-z_][a-z0-9_.]*)\s*\)\s*\)`)
	reSQLiteOverlapArray       = regexp.MustCompile(`(?is)([a-z_][a-z0-9_.]*)\s*&&\s*(\$\d+)`)
	reSQLiteHost               = regexp.MustCompile(`(?i)\bhost\(([a-z_][a-z0-9_.]*)\)`)
	reSQLiteToCharLocalDate    = regexp.MustCompile(`(?i)to_char\(\s*\(\s*([a-z_][a-z0-9_.]*)\s+AT TIME ZONE\s+'Asia/Shanghai'\s*\)\s*,\s*'YYYY-MM-DD'\s*\)`)
	reSQLiteArrayAgg           = regexp.MustCompile(`(?i)\barray_agg\(`)
	reSQLiteJSONBSet           = regexp.MustCompile(`(?is)jsonb_set\(\s*([a-z_][a-z0-9_.]*)\s*,\s*'\{([a-z0-9_]+)\}'\s*,\s*([^()]*)\)`)
)

// sqliteMemoLimit bounds each memo so dynamically built SQL or patterns cannot
// grow memory without limit; past the cap results are computed but not stored.
const sqliteMemoLimit = 1024

type boundedMemo struct {
	entries sync.Map
	size    atomic.Int64
}

func (m *boundedMemo) load(key string) (any, bool) {
	return m.entries.Load(key)
}

func (m *boundedMemo) store(key string, value any) {
	if m.size.Load() >= sqliteMemoLimit {
		return
	}
	if _, loaded := m.entries.LoadOrStore(key, value); !loaded {
		m.size.Add(1)
	}
}

var (
	rewriteSQLMemo   boundedMemo
	sqliteRegexpMemo boundedMemo
	reTriggerEnd     = regexp.MustCompile(`(?is)\bEND\s*$`)
)

// rewriteSQL translates the small PostgreSQL dialect surface used by the
// repositories into SQLite. Repository SQL is a fixed set of literals, so the
// translation is memoized.
func rewriteSQL(query string) string {
	if v, ok := rewriteSQLMemo.load(query); ok {
		return v.(string)
	}
	q := translateSQL(query)
	rewriteSQLMemo.store(query, q)
	return q
}

// translateSQL is deliberately narrow and documented; services never branch on
// the dialect.
func translateSQL(query string) string {
	q := reSQLiteForUpdate.ReplaceAllString(query, "")
	q = reSQLiteJSONBContainsTrue.ReplaceAllString(q, `json_extract($1, '$.$2') = 1`)
	q = reSQLiteCast.ReplaceAllString(q, "")
	q = reSQLiteArrayUnnest.ReplaceAllString(q, `COALESCE((SELECT json_group_array(value) FROM json_each($1) WHERE value NOT IN (SELECT value FROM json_each($2))), '[]')`)
	q = reSQLiteArrayRemove.ReplaceAllString(q, `COALESCE((SELECT json_group_array(value) FROM json_each($1) WHERE value <> $2), '[]')`)
	q = reSQLiteContainsArray.ReplaceAllString(q, `EXISTS (SELECT 1 FROM json_each($1) WHERE value = $2)`)
	q = reSQLiteContainsArrayCol.ReplaceAllString(q, `EXISTS (SELECT 1 FROM json_each($1) WHERE value = $2)`)
	q = reSQLiteParamMinusInterval.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ', $1, '-$2 $3')`)
	q = reSQLiteExtractEpoch.ReplaceAllString(q, `((julianday($1) - julianday($2)) * 86400.0)`)
	q = reSQLiteOverlapArray.ReplaceAllString(q, `EXISTS (SELECT 1 FROM json_each($1) WHERE value IN (SELECT value FROM json_each($2)))`)
	q = reSQLiteParamAny.ReplaceAllString(q, `$1 IN (SELECT value FROM json_each($2))`)
	q = reSQLiteParamCol.ReplaceAllString(q, `EXISTS (SELECT 1 FROM json_each($2) WHERE json_each.value = $1)`)
	q = reSQLiteColParam.ReplaceAllString(q, `$1 IN (SELECT value FROM json_each($2))`)
	q = reSQLiteArrowText.ReplaceAllString(q, `json_extract($1, '$.$2')`)
	q = reSQLiteHashText.ReplaceAllString(q, `json_extract($1, '$')`)
	q = reSQLiteILIKE.ReplaceAllString(q, "LIKE")
	q = strings.ReplaceAll(q, "GREATEST(", "MAX(")
	q = strings.ReplaceAll(q, "LEAST(", "MIN(")
	q = reSQLiteClockPlusInterval.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ','now','+$1 $2')`)
	q = reSQLiteClockMinusInterval.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ','now','-$1 $2')`)
	q = reSQLiteClockPlusMake.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ','now','+'||$2||' $1')`)
	q = reSQLiteClockMinusMake.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ','now','-'||$2||' $1')`)
	q = reSQLiteMaxPlusMake.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ', MAX($1), '+'||$3||' $2')`)
	q = reSQLiteColPlusInterval.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ', $1, '+$2 $3')`)
	q = reSQLiteClockMinusSeconds.ReplaceAllString(q, `strftime('%Y-%m-%dT%H:%M:%fZ','now','-'||$1||' seconds')`)
	q = reSQLiteHost.ReplaceAllString(q, `$1`)
	q = reSQLiteToCharLocalDate.ReplaceAllString(q, `strftime('%Y-%m-%d', $1, '+8 hours')`)
	q = reSQLiteArrayAgg.ReplaceAllString(q, "json_group_array(")
	q = reSQLiteJSONBSet.ReplaceAllString(q, `json_set($1, '$.$2', $3)`)
	return q
}

// SQLiteBackup copies the database using VACUUM INTO into target.
func (p *Postgres) SQLiteBackup(ctx context.Context, target string) error {
	if p.sqlite == nil {
		return errors.New("sqlite handle is not open")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	_ = os.Remove(target)
	_, err := p.Pool.Exec(ctx, `VACUUM INTO `+sqlQuote(target))
	return err
}

// SQLiteIntegrityCheck runs PRAGMA integrity_check or quick_check.
func (p *Postgres) SQLiteIntegrityCheck(ctx context.Context, full bool) (string, error) {
	pragma := `PRAGMA quick_check`
	if full {
		pragma = `PRAGMA integrity_check`
	}
	var result string
	if err := p.Pool.QueryRow(ctx, pragma).Scan(&result); err != nil {
		return "", err
	}
	return result, nil
}

// SetAuditPurgeEnabled toggles the SQLite append-only bypass for retention.
func (p *Postgres) SetAuditPurgeEnabled(enabled bool) {
	if p != nil && p.sqlite != nil {
		p.sqlite.purge.Store(enabled)
	}
}

func sqlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// sqliteDebugErr adds the rewritten statement when DEARBABY_DEBUG_SQL is set.
func sqliteDebugErr(err error, query string) error {
	if os.Getenv("DEARBABY_DEBUG_SQL") == "" {
		return err
	}
	q := strings.Join(strings.Fields(query), " ")
	if len(q) > 600 {
		q = q[:600] + "..."
	}
	return fmt.Errorf("%w [sql: %s]", err, q)
}
