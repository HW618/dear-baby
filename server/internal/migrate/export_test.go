package migrate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportSQLiteProducesManifestAndTables(t *testing.T) {
	d, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, d)
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	manifest, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     d.dsn,
		ArchivePath:   path,
		AppVersion:    "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.SourceBackend != BackendSQLite || manifest.Tables != 40 {
		t.Fatalf("manifest = %#v", manifest)
	}
	// 7 rows from seedMinimalSQLite plus the 58 canonical rows inserted by the
	// SQLite 0002_seed migration (16 vaccine + 16 milestone + 25
	// platform_settings + 1 app_flag). Seed tables are copied, per spec §7.2.
	if manifest.Rows != 65 {
		t.Fatalf("rows = %d, want 65", manifest.Rows)
	}
	if manifest.ServerID != "srv_test" {
		t.Fatalf("server_id = %q", manifest.ServerID)
	}
	if !manifest.IncludesMedia {
		t.Fatalf("IncludesMedia = false, want true by default")
	}
	if manifest.SourceSchemaVersion == "" {
		t.Fatalf("SourceSchemaVersion is empty")
	}
	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.Sequences()["family_code_seq"] != 42 {
		t.Fatalf("sequences = %#v", r.Sequences())
	}
	var careRows int
	if err := r.ForEachRow("care_records", func(row map[string]any) error {
		careRows++
		detail, ok := row["detail_payload"].(map[string]any)
		if !ok {
			t.Fatalf("detail = %#v", row["detail_payload"])
		}
		n, ok := detail["amount_ml"].(json.Number)
		if !ok || n.String() != "120" {
			t.Fatalf("detail = %#v", row["detail_payload"])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if careRows != 1 {
		t.Fatalf("care rows = %d", careRows)
	}
}

func TestExportDropMediaScrubsReferences(t *testing.T) {
	d, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, d)
	if _, err := d.Exec(ctx, `INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes) VALUES ($1,$2,'avatars/a.jpg','local','baby_avatar','image/jpeg',10)`,
		"22222222-2222-4222-8222-222222222222", "11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `UPDATE babies SET avatar_object_id = $1`, "22222222-2222-4222-8222-222222222222"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	manifest, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     d.dsn,
		ArchivePath:   path,
		DropMedia:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.IncludesMedia {
		t.Fatalf("IncludesMedia = true, want false with DropMedia")
	}
	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.Schema().Tables) != 33 {
		t.Fatalf("tables = %d", len(r.Schema().Tables))
	}
	if err := r.ForEachRow("babies", func(row map[string]any) error {
		if row["avatar_object_id"] != nil {
			t.Fatalf("avatar = %v", row["avatar_object_id"])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.ForEachRow("growth_diary_entries", func(row map[string]any) error {
		refs, ok := row["album_refs"].([]any)
		if !ok || len(refs) != 0 {
			t.Fatalf("album_refs = %#v", row["album_refs"])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// seedMinimalSQLite inserts one row per core table and sets a sequence.
func seedMinimalSQLite(t *testing.T, ctx context.Context, d *db) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO admin_users (id, name, email, role, password_hash) VALUES ($1,'管理员','a@example.com','platform_super','hash')`,
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	exec(`INSERT INTO families (id, family_code, name, super_admin_email) VALUES ($1,'100001','测试之家','a@example.com')`,
		"11111111-1111-4111-8111-111111111111")
	exec(`INSERT INTO members (id, family_id, username, role, password_hash) VALUES ($1,$2,'妈妈','super_admin','hash')`,
		"33333333-3333-4333-8333-333333333333", "11111111-1111-4111-8111-111111111111")
	exec(`INSERT INTO babies (id, family_id, nickname, birthday, privacy_consent_at, privacy_consent_member_id) VALUES ($1,$2,'小橙子','2026-06-01','2026-06-02T03:04:05.678Z',$3)`,
		"44444444-4444-4444-8444-444444444444", "11111111-1111-4111-8111-111111111111", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'feeding','formula','2026-06-03T01:02:03.456Z','{"amount_ml":120}','["随手记"]')`,
		"55555555-5555-4555-8555-555555555555", "11111111-1111-4111-8111-111111111111",
		"44444444-4444-4444-8444-444444444444", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title, album_refs) VALUES ($1,$2,$3,$4,'wish','2026-06-04','第一次笑','["11111111-1111-4111-8111-111111111111"]')`,
		"66666666-6666-4666-8666-666666666666", "11111111-1111-4111-8111-111111111111",
		"44444444-4444-4444-8444-444444444444", "33333333-3333-4333-8333-333333333333")
	exec(`INSERT INTO app_meta (key, value) VALUES ('server_id','srv_test')`)
	if _, err := d.Exec(ctx, `UPDATE sequences SET current_value = 42 WHERE name = 'family_code_seq'`); err != nil {
		t.Fatal(err)
	}
}

func TestExportSQLiteSourceIsNotModified(t *testing.T) {
	d, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, d)

	before, err := os.ReadFile(d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	beforeMod := info.ModTime()

	path := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     d.dsn,
		ArchivePath:   path,
	}); err != nil {
		t.Fatal(err)
	}

	after, err := os.ReadFile(d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("source file bytes changed during export")
	}
	info, err = os.Stat(d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(beforeMod) {
		t.Fatalf("source mtime changed: %v -> %v", beforeMod, info.ModTime())
	}

	missing := filepath.Join(t.TempDir(), "missing.db")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     missing,
		ArchivePath:   filepath.Join(t.TempDir(), "b.tar.gz"),
	}); err == nil {
		t.Fatal("export of a missing source succeeded")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("export created the missing source: %v", err)
	}
}

func TestExportRejectsUnregisteredTable(t *testing.T) {
	d, ctx := openTestSQLite(t)
	if _, err := d.Exec(ctx, `CREATE TABLE extra_table (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	_, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     d.dsn,
		ArchivePath:   filepath.Join(t.TempDir(), "a.tar.gz"),
	})
	if !errors.Is(err, ErrArchiveInvalid) {
		t.Fatalf("err = %v, want ErrArchiveInvalid", err)
	}
}

func TestExportDropMediaDropsAndroidRelease(t *testing.T) {
	d, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, d)
	if _, err := d.Exec(ctx, `INSERT INTO app_releases (id, platform, channel, version, build_number, release_notes, file_name, size_bytes, sha256, storage_object_id, is_current) VALUES ($1,'android','stable','1.0.0',1,'','app.apk',100,$2,'77777777-7777-4777-8777-777777777777',1)`,
		"88888888-8888-4888-8888-888888888888", strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(ctx, `INSERT INTO app_releases (id, platform, channel, version, build_number, release_notes, external_url, is_current) VALUES ($1,'ios','stable','1.0.0',1,'','https://apps.apple.com/app/id1',0)`,
		"99999999-9999-4999-8999-999999999999"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     d.dsn,
		ArchivePath:   path,
		DropMedia:     true,
	}); err != nil {
		t.Fatal(err)
	}
	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var rows int
	if err := r.ForEachRow("app_releases", func(row map[string]any) error {
		rows++
		if row["storage_object_id"] != nil {
			t.Fatalf("kept release with storage object: %#v", row)
		}
		if row["platform"] != "ios" {
			t.Fatalf("unexpected kept release: %#v", row)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("app_releases rows = %d, want 1", rows)
	}
}

func TestExportReportsSensitiveCiphertext(t *testing.T) {
	t.Run("ciphertext present", func(t *testing.T) {
		d, ctx := openTestSQLite(t)
		seedMinimalSQLite(t, ctx, d)
		if _, err := d.Exec(ctx, `UPDATE admin_users SET twofa_secret_enc = 'cipher'`); err != nil {
			t.Fatal(err)
		}
		manifest, err := Export(ctx, Options{
			SourceBackend: BackendSQLite,
			SourceDSN:     d.dsn,
			ArchivePath:   filepath.Join(t.TempDir(), "a.tar.gz"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !manifest.ContainsSensitiveCiphertext {
			t.Fatalf("ContainsSensitiveCiphertext = false, want true")
		}
	})
	t.Run("no ciphertext", func(t *testing.T) {
		d, ctx := openTestSQLite(t)
		seedMinimalSQLite(t, ctx, d)
		manifest, err := Export(ctx, Options{
			SourceBackend: BackendSQLite,
			SourceDSN:     d.dsn,
			ArchivePath:   filepath.Join(t.TempDir(), "a.tar.gz"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if manifest.ContainsSensitiveCiphertext {
			t.Fatalf("ContainsSensitiveCiphertext = true, want false")
		}
	})
}

func TestDeriveTakenMonth(t *testing.T) {
	row := map[string]any{"taken_at": "2026-06-03T01:02:03.456Z"}
	got, err := deriveTakenMonth(row)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-06" {
		t.Fatalf("month = %q, want 2026-06", got)
	}
	row["taken_offset_minutes"] = int64(60)
	row["taken_at"] = "2026-06-30T23:30:00.000Z"
	got, err = deriveTakenMonth(row)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2026-07" {
		t.Fatalf("month = %q, want 2026-07", got)
	}
}
