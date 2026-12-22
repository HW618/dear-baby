package repo

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestRewriteSQLJSONBContainsTrue(t *testing.T) {
	db, err := OpenSQLite(context.Background(), SQLiteConfig{Path: filepath.Join(t.TempDir(), "probe.db")})
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.Pool.Exec(ctx, `CREATE TEMP TABLE payload_probe (id TEXT, detail_payload TEXT)`); err != nil {
		t.Fatal(err)
	}
	for id, payload := range map[string]string{
		"first-try": `{"is_first_try": true}`,
		"repeated":  `{"is_first_try": false}`,
		"legacy":    `{}`,
	} {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO payload_probe (id, detail_payload) VALUES ($1, $2)`, id, payload); err != nil {
			t.Fatal(err)
		}
	}
	query := rewriteSQL(`SELECT id FROM payload_probe WHERE detail_payload @> '{"is_first_try": true}'::jsonb`)
	rows, err := db.Pool.Query(ctx, query)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "first-try" {
		t.Fatalf("matched ids = %v, want [first-try]", ids)
	}
}

func TestRewriteSQLMemoMatchesTranslation(t *testing.T) {
	q := `SELECT id FROM babies WHERE family_id = $1::uuid AND $2 = ANY(tags) FOR UPDATE`
	want := translateSQL(q)
	for i := 0; i < 3; i++ {
		if got := rewriteSQL(q); got != want {
			t.Fatalf("call %d: got %q want %q", i, got, want)
		}
	}
}

func TestBoundedMemoStopsStoringAtLimit(t *testing.T) {
	var m boundedMemo
	for i := 0; i < sqliteMemoLimit+10; i++ {
		m.store(strings.Repeat("k", i+1), i)
	}
	if got := m.size.Load(); got != sqliteMemoLimit {
		t.Fatalf("size = %d, want %d", got, sqliteMemoLimit)
	}
	if _, ok := m.load(strings.Repeat("k", sqliteMemoLimit+1)); ok {
		t.Fatal("entry past the limit was stored")
	}
}

func BenchmarkRewriteSQL(b *testing.B) {
	q := `SELECT id, family_id, detail_payload::text FROM care_records WHERE family_id = $1::uuid AND detail_payload @> '{"is_backfill": true}'::jsonb AND occurred_at > clock_timestamp() - interval '5 minutes' FOR UPDATE`
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = rewriteSQL(q)
	}
}

func TestOpenSQLiteAppliesSchemaAndSeeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dearbaby.db")
	db, err := OpenSQLite(context.Background(), SQLiteConfig{Path: path})
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer db.Close()
	if db.Dialect() != DialectSQLite {
		t.Fatalf("dialect = %q", db.Dialect())
	}
	ctx := context.Background()
	var tables int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name IN ('families','members','babies','care_records','baby_album_items','upload_sessions','ephemeral_kv','app_releases')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 8 {
		t.Fatalf("core tables = %d, want 8", tables)
	}
	var vaccines, milestones, settings int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM vaccine_catalog`).Scan(&vaccines); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM milestone_catalog`).Scan(&milestones); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM platform_settings`).Scan(&settings); err != nil {
		t.Fatal(err)
	}
	if vaccines != 16 || milestones != 16 || settings == 0 {
		t.Fatalf("seed counts = vaccines:%d milestones:%d settings:%d", vaccines, milestones, settings)
	}
	if got := db.CurrentMigrationVersion(ctx); got != "0006_v15_backup_reliability" {
		t.Fatalf("migration version = %q", got)
	}
	var objects int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE name IN ('uq_app_releases_version','uq_app_releases_current','idx_app_releases_list','trg_app_releases_updated_at')`).Scan(&objects); err != nil {
		t.Fatal(err)
	}
	if objects != 4 {
		t.Fatalf("app_releases schema objects = %d, want 4", objects)
	}
	sha := strings.Repeat("a", 64)
	if _, err := db.Pool.Exec(ctx, `INSERT INTO app_releases (platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, is_current) VALUES ('android', '1.3.1', 4, 'a.apk', 10, $1, 'k1', TRUE)`, sha); err != nil {
		t.Fatalf("insert first current release: %v", err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO app_releases (platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, is_current) VALUES ('android', '1.3.2', 5, 'b.apk', 10, $1, 'k2', TRUE)`, sha); err == nil {
		t.Fatal("second current release for the same platform/channel was accepted")
	}
}
