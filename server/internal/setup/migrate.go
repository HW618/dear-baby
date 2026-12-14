package setup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/migrations"
	"github.com/jackc/pgx/v5"
)

type migrationFile struct {
	version  int
	name     string
	sql      string
	checksum string
}

// RunPostgresMigrations applies the embedded PostgreSQL migrations to an empty
// or already-initialised database and returns the resulting version name.
//
// Existing V1.2 databases do not have schema_migrations. They are baselined by
// structural probes (000001..000014) instead of replaying old DDL, matching the
// upgrade rule in API-SPEC §10.7.2.
func RunPostgresMigrations(ctx context.Context, dsn string) (string, error) {
	files, err := loadMigrationFiles()
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("no embedded migrations found")
	}

	connCfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return "", fmt.Errorf("parse postgres dsn: %w", err)
	}
	// Migration files contain multiple statements and their own transaction
	// control, which requires the simple query protocol.
	connCfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, connCfg)
	if err != nil {
		return "", fmt.Errorf("connect postgres: %w", err)
	}
	defer conn.Close(context.Background())

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INT          PRIMARY KEY,
			name       VARCHAR(120) NOT NULL,
			checksum   CHAR(64)     NOT NULL,
			applied_at TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
		)`); err != nil {
		return "", fmt.Errorf("create schema_migrations: %w", err)
	}

	applied, err := appliedVersions(ctx, conn)
	if err != nil {
		return "", err
	}
	if len(applied) == 0 {
		baseline, probeErr := detectBaseline(ctx, conn)
		if probeErr != nil {
			return "", probeErr
		}
		for _, file := range files {
			if file.version > baseline {
				break
			}
			if err := recordMigration(ctx, conn, file); err != nil {
				return "", err
			}
			applied[file.version] = struct{}{}
		}
	}

	last := "000001_init_schema"
	for _, file := range files {
		if _, ok := applied[file.version]; ok {
			last = file.name
			continue
		}
		if _, err := conn.Exec(ctx, file.sql); err != nil {
			return "", fmt.Errorf("apply migration %s: %w", file.name, err)
		}
		if err := recordMigration(ctx, conn, file); err != nil {
			return "", err
		}
		last = file.name
	}
	return last, nil
}

func loadMigrationFiles() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrations.UpFS, ".")
	if err != nil {
		return nil, err
	}
	out := make([]migrationFile, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".up.sql") {
			continue
		}
		version, err := parseMigrationVersion(name)
		if err != nil {
			return nil, err
		}
		raw, err := fs.ReadFile(migrations.UpFS, name)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		out = append(out, migrationFile{
			version:  version,
			name:     strings.TrimSuffix(name, ".up.sql"),
			sql:      string(raw),
			checksum: hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

func parseMigrationVersion(name string) (int, error) {
	idx := strings.Index(name, "_")
	if idx <= 0 {
		return 0, fmt.Errorf("invalid migration filename %q", name)
	}
	n, err := strconv.Atoi(name[:idx])
	if err != nil {
		return 0, fmt.Errorf("invalid migration filename %q: %w", name, err)
	}
	return n, nil
}

func appliedVersions(ctx context.Context, conn *pgx.Conn) (map[int]struct{}, error) {
	rows, err := conn.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("query schema_migrations: %w", err)
	}
	defer rows.Close()
	applied := map[int]struct{}{}
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		applied[version] = struct{}{}
	}
	return applied, rows.Err()
}

func recordMigration(ctx context.Context, conn *pgx.Conn, file migrationFile) error {
	_, err := conn.Exec(ctx,
		`INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)
		 ON CONFLICT (version) DO NOTHING`,
		file.version, file.name, file.checksum)
	return err
}

// detectBaseline returns the highest V1.2 migration whose structural
// fingerprint exists. It never replays old migrations.
func detectBaseline(ctx context.Context, conn *pgx.Conn) (int, error) {
	type probe struct {
		version int
		query   string
	}
	probes := []probe{
		{14, `SELECT EXISTS (
			SELECT 1 FROM pg_constraint
			WHERE conname = 'diary_entry_photos_sort_order_check'
			  AND pg_get_constraintdef(oid) LIKE '%sort_order <= 3%')`},
		{13, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'idx_care_records_family_dedup')`},
		{12, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'baby_album_items' AND column_name = 'title')`},
		{11, `SELECT to_regclass('public.health_documents') IS NOT NULL`},
		{10, `SELECT NOT EXISTS (
			SELECT 1 FROM platform_settings
			WHERE key = 'site.hero_subtitle'
			  AND value = to_jsonb('为家人设计的极简私密育儿记录：喂奶、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。'::text)
		) AND NOT EXISTS (
			SELECT 1 FROM vaccine_catalog
			WHERE code = 'rotavirus' AND note = '口服疫苗，注意与喂奶间隔'
		)`},
		{9, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'admin_users' AND column_name = 'must_change_password')`},
		{8, `SELECT EXISTS (SELECT 1 FROM platform_settings WHERE key = 'site.admin_path')`},
		{7, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'storage_configs' AND column_name = 'secret_key_enc')`},
		{6, `SELECT to_regclass('public.baby_album_items') IS NOT NULL`},
		{5, `SELECT EXISTS (SELECT 1 FROM pg_class WHERE relkind = 'S' AND relname = 'family_code_seq')`},
		{4, `SELECT to_regclass('public.feedback_screenshots') IS NOT NULL`},
		{3, `SELECT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_families_disabled_at')`},
		{2, `SELECT EXISTS (SELECT 1 FROM platform_settings LIMIT 1)`},
		{1, `SELECT to_regclass('public.families') IS NOT NULL`},
	}
	for _, p := range probes {
		var ok bool
		if err := conn.QueryRow(ctx, p.query).Scan(&ok); err != nil {
			// A probe can reference objects created by a later migration; a
			// missing relation simply means the version is not reached.
			continue
		}
		if ok {
			return p.version, nil
		}
	}
	return 0, nil
}

// MigrationVersionLabel returns a human-readable version string for logs.
func MigrationVersionLabel(name string) string {
	if strings.TrimSpace(name) == "" {
		return "000000_unknown"
	}
	return name
}

// UpsertAppMeta writes a key/value pair into app_meta.
func UpsertAppMeta(ctx context.Context, conn *pgx.Conn, key, value string) error {
	_, err := conn.Exec(ctx, `
		INSERT INTO app_meta (key, value, updated_at) VALUES ($1, $2, clock_timestamp())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = clock_timestamp()`,
		key, value)
	return err
}

// ReadAppMeta reads one app_meta value.
func ReadAppMeta(ctx context.Context, conn *pgx.Conn, key string) (string, bool, error) {
	var value string
	err := conn.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = $1`, key).Scan(&value)
	if err == pgx.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// WaitForDatabase pings until the deadline so setup can be used while a
// database container is still starting.
func WaitForDatabase(ctx context.Context, dsn string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		connCfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			return err
		}
		connCfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
		conn, err := pgx.ConnectConfig(ctx, connCfg)
		if err == nil {
			err = conn.Ping(ctx)
			_ = conn.Close(context.Background())
			if err == nil {
				return nil
			}
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("database not reachable within %s", timeout)
	}
	return lastErr
}
