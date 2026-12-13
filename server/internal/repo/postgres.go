package repo

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Postgres is the process-wide database handle. Despite the historical name it
// serves either PostgreSQL (pgx pool) or SQLite (database/sql adapter); the
// dialect is reported by Dialect.
type Postgres struct {
	Pool    QueryPool
	raw     *pgxpool.Pool
	dialect string
	lockMu  sync.Mutex
	sqlite  *sqliteHandle
}

// NewPostgres opens and verifies a PostgreSQL 16 connection pool.
func NewPostgres(ctx context.Context, databaseURL string) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.MaxConns = 30
	cfg.MinConns = 4
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return &Postgres{Pool: pgxAdapter{pool: pool}, raw: pool, dialect: DialectPostgres}, nil
}

// Dialect identifies the active database backend: "postgres" or "sqlite".
func (p *Postgres) Dialect() string { return p.dialect }

// IsSQLite reports whether the SQLite backend is active.
func (p *Postgres) IsSQLite() bool { return p != nil && p.dialect == DialectSQLite }

// Close releases the underlying pool.
func (p *Postgres) Close() {
	if p == nil {
		return
	}
	if p.raw != nil {
		p.raw.Close()
		return
	}
	if p.Pool != nil {
		p.Pool.Close()
	}
}

// Ping checks PostgreSQL health and returns latency in milliseconds.
func (p *Postgres) Ping(ctx context.Context) (int, error) {
	start := time.Now()
	var one int
	err := p.Pool.QueryRow(ctx, `SELECT 1`).Scan(&one)
	return int(time.Since(start).Milliseconds()), err
}

// QueryDBMetrics returns runtime connection/size metrics for GET /api/v1/admin/database.
func (p *Postgres) QueryDBMetrics(ctx context.Context) (domain.DatabaseMetricsView, error) {
	var m domain.DatabaseMetricsView
	if p.dialect == DialectSQLite {
		return p.sqliteMetrics(ctx)
	}
	start := time.Now()
	err := p.Pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*)::int FROM pg_stat_activity WHERE datname = current_database()),
			(SELECT setting::int FROM pg_settings WHERE name = 'max_connections'),
			pg_database_size(current_database())
	`).Scan(&m.ActiveConnections, &m.MaxConnections, &m.DBSizeBytes)
	m.AvgQueryMs = int(time.Since(start).Milliseconds())
	if m.AvgQueryMs == 0 {
		m.AvgQueryMs = 1
	}
	m.SlowQueries24h = 0
	return m, err
}

// CurrentMigrationVersion reports the highest detected migration baseline.
func (p *Postgres) CurrentMigrationVersion(ctx context.Context) string {
	if p.dialect == DialectSQLite {
		return p.sqliteMigrationVersion(ctx)
	}
	// V1.3 deployments record the applied version directly.
	var recorded string
	if err := p.Pool.QueryRow(ctx, `SELECT name FROM schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&recorded); err == nil && recorded != "" {
		return recorded
	}
	var has012 bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'baby_album_items' AND column_name = 'title')`).Scan(&has012)
	if has012 {
		return "000012_album_diary_fields"
	}
	var has011 bool
	_ = p.Pool.QueryRow(ctx, `SELECT to_regclass('public.health_documents') IS NOT NULL`).Scan(&has011)
	if has011 {
		return "000011_health_photos_and_archive"
	}
	// 000010 is a guarded data migration: it rewrites the seed copy only while the
	// rows still hold the old default. Treat its baseline as reached once neither
	// old default remains (whether rewritten by the migration or curated by ops).
	var has010 bool
	_ = p.Pool.QueryRow(ctx, `
		SELECT NOT EXISTS (
			SELECT 1 FROM platform_settings
			WHERE key = 'site.hero_subtitle' AND value = to_jsonb($1::text)
		) AND NOT EXISTS (
			SELECT 1 FROM vaccine_catalog
			WHERE code = 'rotavirus' AND note = $2
		)`,
		"为家人设计的极简私密育儿记录：喂奶、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。",
		"口服疫苗，注意与喂奶间隔",
	).Scan(&has010)
	if has010 {
		return "000010_feeding_terminology"
	}
	var has009 bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'admin_users' AND column_name = 'must_change_password')`).Scan(&has009)
	if has009 {
		return "000009_admin_account_lifecycle"
	}
	var has008 bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_settings WHERE key = 'site.admin_path')`).Scan(&has008)
	if has008 {
		return "000008_custom_family_code_and_site_settings"
	}
	var has007 bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'storage_configs' AND column_name = 'secret_key_enc')`).Scan(&has007)
	if has007 {
		return "000007_admin_console_enhancements"
	}
	var hasAlbum bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'baby_album_items')`).Scan(&hasAlbum)
	if hasAlbum {
		return "000006_v11_growth_voice_m2_m3"
	}
	var hasSeq bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_class WHERE relkind = 'S' AND relname = 'family_code_seq')`).Scan(&hasSeq)
	if hasSeq {
		return "000005_runtime_sequences"
	}
	var hasFS bool
	_ = p.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'feedback_screenshots')`).Scan(&hasFS)
	if hasFS {
		return "000004_storage_audit_hardening"
	}
	return "000001_init_schema"
}

// MarkAbandonedMediaUploadsOrphan flags media uploads that were never bound to
// a record. Consumer flows create the object row with an empty ref_entity_id and
// fill it in when the record is saved, so a media row that is still unbound
// after the grace period will never be bound. Marking it orphan lets the
// existing admin orphan cleanup reclaim the stored file.
func (p *Postgres) MarkAbandonedMediaUploadsOrphan(ctx context.Context, grace time.Duration) (int64, error) {
	if grace <= 0 {
		grace = 24 * time.Hour
	}
	purposes := []string{
		domain.StoragePurposeDiaperPhoto,
		domain.StoragePurposeHealthPhoto,
		domain.StoragePurposeDiaryPhoto,
		domain.StoragePurposeBabyAlbum,
		domain.StoragePurposeHealthDocument,
		domain.StoragePurposeFeedbackScreenshot,
	}
	ct, err := p.Pool.Exec(ctx, `
		UPDATE storage_objects
		SET status = 'orphan'
		WHERE status = 'active'
		  AND ref_entity_id IS NULL
		  AND purpose = ANY($1)
		  AND created_at <= clock_timestamp() - ($2::double precision * interval '1 second')
	`, purposes, grace.Seconds())
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// PgError helpers.
func IsUniqueViolation(err error) (string, bool) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pgErr.ConstraintName, true
	}
	return "", false
}

func IsForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func IsCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514"
}

func IsInvalidTextRep(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

func IsNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

// WithAdvisoryLock runs fn while holding a session-level PostgreSQL advisory
// lock. It returns locked=false when another instance already holds the lock.
func (p *Postgres) WithAdvisoryLock(ctx context.Context, key int64, fn func(context.Context) error) (bool, error) {
	if p.dialect != DialectPostgres {
		// SQLite is single-instance with serialized writes; an in-process lock
		// provides the same mutual exclusion.
		p.lockMu.Lock()
		defer p.lockMu.Unlock()
		return true, fn(ctx)
	}
	conn, err := p.raw.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()

	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked); err != nil {
		return false, err
	}
	if !locked {
		return false, nil
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key)
	}()
	return true, fn(ctx)
}
