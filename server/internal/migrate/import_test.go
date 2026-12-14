package migrate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	minimalFamilyID = "11111111-1111-4111-8111-111111111111"
	minimalMemberID = "33333333-3333-4333-8333-333333333333"
	minimalBabyID   = "44444444-4444-4444-8444-444444444444"
)

func TestSQLiteRoundTrip(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     src.dsn,
		ArchivePath:   archivePath,
	}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{
		TargetBackend: BackendSQLite,
		TargetDSN:     targetPath,
		ArchivePath:   archivePath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var detail, tags string
	if err := dst.QueryRow(ctx, `SELECT detail_payload, tags FROM care_records`).Scan(&detail, &tags); err != nil {
		t.Fatal(err)
	}
	if detail != `{"amount_ml":120}` || tags != `["随手记"]` {
		t.Fatalf("detail=%s tags=%s", detail, tags)
	}
	var seq int64
	if err := dst.QueryRow(ctx, `SELECT current_value FROM sequences WHERE name = 'family_code_seq'`).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	if seq != 42 {
		t.Fatalf("sequence = %d", seq)
	}
}

func TestImportRejectsNonEmptyTarget(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	_, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: src.dsn, ArchivePath: archivePath})
	if !errors.Is(err, ErrTargetNotReady) {
		t.Fatalf("err = %v, want ErrTargetNotReady", err)
	}
}

// TestImportAlbumTombstoneOrphanObject covers §5.3: a deleted album item whose
// storage object is orphan must import (temporary active rewrite) and the
// object must be restored to orphan afterwards.
func TestImportAlbumTombstoneOrphanObject(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	objID := "aaaa1111-1111-4111-8111-111111111111"
	itemID := "aaaa2222-2222-4222-8222-222222222222"
	mustExec(t, ctx, src,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status) VALUES ($1,$2,'albums/a.jpg','local','baby_album','image/jpeg',10,'active')`,
		objID, minimalFamilyID)
	mustExec(t, ctx, src,
		`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T01:02:03.456Z','2026-06')`,
		itemID, minimalFamilyID, minimalBabyID, minimalMemberID, objID)
	mustExec(t, ctx, src, `UPDATE baby_album_items SET is_deleted = 1, deleted_at = '2026-06-06T00:00:00.000Z' WHERE id = $1`, itemID)
	mustExec(t, ctx, src, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1`, objID)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var status string
	if err := dst.QueryRow(ctx, `SELECT status FROM storage_objects WHERE id = $1`, objID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "orphan" {
		t.Fatalf("storage object status = %q, want orphan", status)
	}
}

// TestImportDeletedAlbumTombstoneObject covers the admin orphan-cleanup shape:
// orphan -> deleted (with deleted_at) while the child album item survives. The
// object must be temporarily active, then restored to deleted with its original
// deleted_at.
func TestImportDeletedAlbumTombstoneObject(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	objID := "eeee1111-1111-4111-8111-111111111111"
	itemID := "eeee2222-2222-4222-8222-222222222222"
	wantDeletedAt := "2026-06-07T01:02:03.456Z"
	mustExec(t, ctx, src,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status) VALUES ($1,$2,'albums/del.jpg','local','baby_album','image/jpeg',10,'active')`,
		objID, minimalFamilyID)
	mustExec(t, ctx, src,
		`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T01:02:03.456Z','2026-06')`,
		itemID, minimalFamilyID, minimalBabyID, minimalMemberID, objID)
	mustExec(t, ctx, src, `UPDATE baby_album_items SET is_deleted = 1, deleted_at = '2026-06-06T00:00:00.000Z' WHERE id = $1`, itemID)
	mustExec(t, ctx, src, `UPDATE storage_objects SET status = 'deleted', deleted_at = $2 WHERE id = $1`, objID, wantDeletedAt)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var status, deletedAt string
	if err := dst.QueryRow(ctx, `SELECT status, deleted_at FROM storage_objects WHERE id = $1`, objID).Scan(&status, &deletedAt); err != nil {
		t.Fatal(err)
	}
	if status != "deleted" {
		t.Fatalf("storage object status = %q, want deleted", status)
	}
	if deletedAt != wantDeletedAt {
		t.Fatalf("deleted_at = %q, want %q", deletedAt, wantDeletedAt)
	}
}

// TestImportDeletedDiaryPhotoObject is the diary_entry_photos counterpart of the
// deleted-object restore above.
func TestImportDeletedDiaryPhotoObject(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	objID := "ffff1111-1111-4111-8111-111111111111"
	entryID := "66666666-6666-4666-8666-666666666666" // seeded growth_diary_entries
	wantDeletedAt := "2026-06-08T02:03:04.567Z"
	mustExec(t, ctx, src,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status) VALUES ($1,$2,'diary/del.jpg','local','diary_photo','image/jpeg',10,'active')`,
		objID, minimalFamilyID)
	mustExec(t, ctx, src,
		`INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order) VALUES ($1,$2,$3,0)`,
		entryID, objID, minimalFamilyID)
	mustExec(t, ctx, src, `UPDATE storage_objects SET status = 'deleted', deleted_at = $2 WHERE id = $1`, objID, wantDeletedAt)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var status, deletedAt string
	if err := dst.QueryRow(ctx, `SELECT status, deleted_at FROM storage_objects WHERE id = $1`, objID).Scan(&status, &deletedAt); err != nil {
		t.Fatal(err)
	}
	if status != "deleted" || deletedAt != wantDeletedAt {
		t.Fatalf("object = (%q, %q), want (deleted, %q)", status, deletedAt, wantDeletedAt)
	}
}

// TestImportRestoreBatching ensures the orphan restore spans more than one
// 200-row batch.
func TestImportRestoreBatching(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	const orphanCount = 201
	for i := 0; i < orphanCount; i++ {
		mustExec(t, ctx, src,
			`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status) VALUES ($1,$2,$3,'local','baby_album','image/jpeg',10,'orphan')`,
			fmt.Sprintf("0b0b0b0b-0b0b-4b0b-8b0b-%012d", i), minimalFamilyID, fmt.Sprintf("orphans/%03d.jpg", i))
	}
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var active, orphan int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM storage_objects WHERE status = 'active'`).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM storage_objects WHERE status = 'orphan'`).Scan(&orphan); err != nil {
		t.Fatal(err)
	}
	if active != 0 {
		t.Fatalf("active storage_objects = %d, want 0 (all restored)", active)
	}
	if orphan != orphanCount {
		t.Fatalf("orphan storage_objects = %d, want %d", orphan, orphanCount)
	}
}

// TestImportReportsCommittedReportFailure verifies §12: a post-commit report
// write failure returns the report and a "committed" error, leaving the rows.
func TestImportReportsCommittedReportFailure(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	reportDir := filepath.Join(t.TempDir(), "report-as-dir")
	if err := os.MkdirAll(reportDir, 0700); err != nil {
		t.Fatal(err)
	}
	report, err := Import(ctx, Options{
		TargetBackend: BackendSQLite,
		TargetDSN:     targetPath,
		ArchivePath:   archivePath,
		ReportPath:    reportDir,
	})
	if err == nil {
		t.Fatal("expected the report write to fail")
	}
	if report == nil {
		t.Fatal("report is nil although the import committed")
	}
	if !strings.Contains(err.Error(), "committed") {
		t.Fatalf("err = %v, want a committed marker", err)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var families int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM families`).Scan(&families); err != nil {
		t.Fatal(err)
	}
	if families != 1 {
		t.Fatalf("families = %d, want the committed import (1)", families)
	}
}

// TestExportSkipsPhotoOfDeletedCareRecord covers §5.3: photo rows of a deleted
// care record are not archived, but the record tombstone is.
func TestExportSkipsPhotoOfDeletedCareRecord(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	recID := "bbbb1111-1111-4111-8111-111111111111"
	objID := "bbbb2222-2222-4222-8222-222222222222"
	mustExec(t, ctx, src,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status) VALUES ($1,$2,'diapers/b.jpg','local','diaper_photo','image/jpeg',10,'active')`,
		objID, minimalFamilyID)
	mustExec(t, ctx, src,
		`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'diaper','pee','2026-06-03T06:07:08.009Z','{"amount_ml":0}','[]')`,
		recID, minimalFamilyID, minimalBabyID, minimalMemberID)
	mustExec(t, ctx, src,
		`INSERT INTO care_record_photos (record_id, storage_object_id, family_id, sort_order) VALUES ($1,$2,$3,0)`,
		recID, objID, minimalFamilyID)
	mustExec(t, ctx, src, `UPDATE care_records SET is_deleted = 1, deleted_at = '2026-06-04T00:00:00.000Z' WHERE id = $1`, recID)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	r, err := openArchive(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	var photos int
	if err := r.ForEachRow("care_record_photos", func(row map[string]any) error {
		photos++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if photos != 0 {
		t.Fatalf("care_record_photos rows = %d, want 0 (parent is a tombstone)", photos)
	}

	found := false
	if err := r.ForEachRow("care_records", func(row map[string]any) error {
		if row["id"] != recID {
			return nil
		}
		found = true
		if v, ok := row["is_deleted"].(bool); !ok || !v {
			t.Fatalf("care record tombstone is_deleted = %#v", row["is_deleted"])
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("deleted care record tombstone is missing from the archive")
	}
}

// TestImportBatchSizeOne exercises the multi-row and seed-table insert path at
// the smallest batch size.
func TestImportBatchSizeOne(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	mustExec(t, ctx, src,
		`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'feeding','bottle','2026-06-03T05:06:07.008Z','{"amount_ml":90}','[]')`,
		"cccc1111-1111-4111-8111-111111111111", minimalFamilyID, minimalBabyID, minimalMemberID)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{
		TargetBackend: BackendSQLite,
		TargetDSN:     targetPath,
		ArchivePath:   archivePath,
		BatchSize:     1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var careRows, settings int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM care_records`).Scan(&careRows); err != nil {
		t.Fatal(err)
	}
	if careRows != 2 {
		t.Fatalf("care_records rows = %d, want 2", careRows)
	}
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM platform_settings`).Scan(&settings); err != nil {
		t.Fatal(err)
	}
	if settings != 25 {
		t.Fatalf("platform_settings rows = %d, want 25 seed rows", settings)
	}
}

// TestImportSequenceMergeAhead verifies that a target sequence already ahead of
// the archive is never rewound (§8).
func TestImportSequenceMergeAhead(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src) // family_code_seq = 42
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}

	targetPath := filepath.Join(t.TempDir(), "target.db")
	setup, err := openDB(ctx, BackendSQLite, targetPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setup.Exec(ctx, `UPDATE sequences SET current_value = 100 WHERE name = 'family_code_seq'`); err != nil {
		setup.Close()
		t.Fatal(err)
	}
	setup.Close()

	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if report.Sequences["family_code_seq"] != 42 {
		t.Fatalf("report family_code_seq = %d, want archive 42", report.Sequences["family_code_seq"])
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var value int64
	if err := dst.QueryRow(ctx, `SELECT current_value FROM sequences WHERE name = 'family_code_seq'`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != 100 {
		t.Fatalf("target family_code_seq = %d, want 100 (never rewound)", value)
	}
}

// TestImportJSONNullPlatformSetting verifies §9.2: a JSON literal null in a NOT
// NULL json column round-trips as the JSON null, not SQL NULL.
func TestImportJSONNullPlatformSetting(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	mustExec(t, ctx, src, `INSERT INTO platform_settings (key, value, description) VALUES ('test.json.null','null','')`)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var value string
	if err := dst.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = 'test.json.null'`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "null" {
		t.Fatalf("value = %q, want the JSON text null", value)
	}
}

// TestImportSecretsStripJSONNullMessaging verifies a null messaging config does
// not panic the strip profile.
func TestImportSecretsStripJSONNullMessaging(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	mustExec(t, ctx, src, `UPDATE platform_settings SET value = 'null' WHERE key = 'messaging.smtp_config'`)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{
		TargetBackend: BackendSQLite,
		TargetDSN:     targetPath,
		ArchivePath:   archivePath,
		Secrets:       "strip",
	})
	if err != nil {
		t.Fatalf("import with --secrets strip panicked or failed: %v", err)
	}
	if !report.Verified || !report.SecretsStripped {
		t.Fatalf("report = %#v", report)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var raw string
	if err := dst.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = 'messaging.smtp_config'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("stripped config is not JSON: %q: %v", raw, err)
	}
	if cfg["configured"] != false {
		t.Fatalf("configured = %#v, want false", cfg["configured"])
	}
}

// TestImportDropMediaRoundTrip exercises the --drop-media dereference checks.
func TestImportDropMediaRoundTrip(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	objID := "dddd1111-1111-4111-8111-111111111111"
	mustExec(t, ctx, src,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status) VALUES ($1,$2,'avatars/a.jpg','local','baby_avatar','image/jpeg',10,'active')`,
		objID, minimalFamilyID)
	mustExec(t, ctx, src, `UPDATE babies SET avatar_object_id = $1 WHERE id = $2`, objID, minimalBabyID)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath, DropMedia: true}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var objects int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM storage_objects`).Scan(&objects); err != nil {
		t.Fatal(err)
	}
	if objects != 0 {
		t.Fatalf("storage_objects = %d, want 0", objects)
	}
	var avatar string
	if err := dst.QueryRow(ctx, `SELECT COALESCE(avatar_object_id,'') FROM babies WHERE id = $1`, minimalBabyID).Scan(&avatar); err != nil {
		t.Fatal(err)
	}
	if avatar != "" {
		t.Fatalf("avatar_object_id = %q, want NULL", avatar)
	}
}

// TestOpenArchiveRejectsRowCountMismatch verifies §11.1: a data file whose
// line count disagrees with schema row_count is rejected as corrupt.
func TestOpenArchiveRejectsRowCountMismatch(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	good := filepath.Join(t.TempDir(), "good.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: good}); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "bad.tar.gz")
	repackArchive(t, good, bad, func(dir string) {
		dataPath := filepath.Join(dir, "data", "care_records.jsonl")
		raw, err := os.ReadFile(dataPath)
		if err != nil {
			t.Fatal(err)
		}
		idx := bytes.IndexByte(raw, '\n')
		if idx < 0 {
			t.Fatalf("care_records.jsonl has no complete row")
		}
		raw = append(raw, raw[:idx+1]...)
		if err := os.WriteFile(dataPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		newHash, err := fileSHA256(dataPath)
		if err != nil {
			t.Fatal(err)
		}
		schemaPath := filepath.Join(dir, "schema.json")
		var schema Schema
		if err := readJSONFile(schemaPath, &schema); err != nil {
			t.Fatal(err)
		}
		for i := range schema.Tables {
			// Keep row_count stale on purpose: that is the corruption under test.
			if schema.Tables[i].Name == "care_records" {
				schema.Tables[i].SHA256 = newHash
			}
		}
		rawSchema, err := json.MarshalIndent(schema, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(schemaPath, rawSchema, 0600); err != nil {
			t.Fatal(err)
		}
		rewriteChecksum(t, dir, "data/care_records.jsonl")
		rewriteChecksum(t, dir, "schema.json")
	})
	if _, err := openArchive(bad); !errors.Is(err, ErrArchiveInvalid) {
		t.Fatalf("openArchive err = %v, want ErrArchiveInvalid", err)
	}
}

// TestImportRejectsColumnMismatch verifies an archive whose schema declares a
// column the target lacks is rejected.
func TestImportRejectsColumnMismatch(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	good := filepath.Join(t.TempDir(), "good.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: good}); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "bad.tar.gz")
	repackArchive(t, good, bad, func(dir string) {
		schemaPath := filepath.Join(dir, "schema.json")
		var schema Schema
		if err := readJSONFile(schemaPath, &schema); err != nil {
			t.Fatal(err)
		}
		schema.Tables[0].Columns = append(schema.Tables[0].Columns, Column{Name: "zzz_extra_column", Kind: KindText, Nullable: true})
		raw, err := json.MarshalIndent(schema, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(schemaPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		rewriteChecksum(t, dir, "schema.json")
	})
	targetPath := filepath.Join(t.TempDir(), "target.db")
	_, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: bad})
	if !errors.Is(err, ErrTargetNotReady) {
		t.Fatalf("Import err = %v, want ErrTargetNotReady", err)
	}
}

// TestIdentityKeepSkipsAppMeta covers §7.3/§10.2: --identity keep leaves the
// instance identity (today app_meta.server_id) to the target.
func TestIdentityKeepSkipsAppMeta(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	seed, err := openDB(ctx, BackendSQLite, targetPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Exec(ctx, `INSERT INTO app_meta (key, value) VALUES ('server_id', 'srv_target')`); err != nil {
		seed.Close()
		t.Fatal(err)
	}
	seed.Close()
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath, Identity: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}
	if report.SourceBackend != BackendSQLite || report.TargetBackend != BackendSQLite {
		t.Fatalf("backends = %s -> %s", report.SourceBackend, report.TargetBackend)
	}
	skipped := false
	for _, tr := range report.Tables {
		if tr.Name == "app_meta" {
			skipped = tr.Skipped
			if tr.Archived != 1 {
				t.Fatalf("app_meta archived = %d, want 1", tr.Archived)
			}
		}
	}
	if !skipped {
		t.Fatalf("app_meta must be reported as skipped: %#v", report.Tables)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var value string
	if err := dst.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = 'server_id'`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "srv_target" {
		t.Fatalf("server_id = %q, want the pre-existing srv_target", value)
	}
}

// TestIdentityAdoptImportsAppMeta covers §7.3/§10.2: --identity adopt copies
// the source instance identity into the target.
func TestIdentityAdoptImportsAppMeta(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath, Identity: "adopt"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}
	if report.SourceBackend != BackendSQLite || report.TargetBackend != BackendSQLite {
		t.Fatalf("backends = %s -> %s", report.SourceBackend, report.TargetBackend)
	}
	if report.Identity != "adopt" {
		t.Fatalf("report.Identity = %q, want adopt", report.Identity)
	}
	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var value string
	if err := dst.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = 'server_id'`).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "srv_test" {
		t.Fatalf("server_id = %q, want srv_test", value)
	}
}

// TestImportActiveStorageObjectUntouched guards the §5.3 media-tombstone
// transient: an already-active object (deleted_at NULL, referenced by nothing)
// must load verbatim and never pass through the orphan/deleted restore path.
// report.Verified already compares every storage_objects column against the
// archive; the row assertions make the active shape explicit.
func TestImportActiveStorageObjectUntouched(t *testing.T) {
	src, ctx := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	objID := "acac1111-1111-4111-8111-111111111111"
	const createdAt = "2026-06-09T10:11:12.345Z"
	mustExec(t, ctx, src,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, created_at) VALUES ($1,$2,'active/untouched.jpg','local','baby_album','image/jpeg',10,$3)`,
		objID, minimalFamilyID, createdAt)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	if _, err := Export(ctx, Options{SourceBackend: BackendSQLite, SourceDSN: src.dsn, ArchivePath: archivePath}); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(t.TempDir(), "target.db")
	report, err := Import(ctx, Options{TargetBackend: BackendSQLite, TargetDSN: targetPath, ArchivePath: archivePath})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	var status, deletedAt, gotCreatedAt string
	if err := dst.QueryRow(ctx, `SELECT status, COALESCE(deleted_at,''), created_at FROM storage_objects WHERE id = $1`, objID).Scan(&status, &deletedAt, &gotCreatedAt); err != nil {
		t.Fatal(err)
	}
	if status != "active" {
		t.Fatalf("status = %q, want active", status)
	}
	if deletedAt != "" {
		t.Fatalf("deleted_at = %q, want NULL", deletedAt)
	}
	if gotCreatedAt != createdAt {
		t.Fatalf("created_at = %q, want %q (row was rewritten)", gotCreatedAt, createdAt)
	}
}

func mustExec(t *testing.T, ctx context.Context, d *db, query string, args ...any) {
	t.Helper()
	if _, err := d.Exec(ctx, query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// repackArchive extracts src, applies mutate, and writes a new tar.gz at dst.
func repackArchive(t *testing.T, src, dst string, mutate func(dir string)) {
	t.Helper()
	dir := t.TempDir()
	if err := extractTarGz(src, dir); err != nil {
		t.Fatal(err)
	}
	mutate(dir)

	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	walkErr := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		defer src.Close()
		if err := tw.WriteHeader(&tar.Header{Name: filepath.ToSlash(rel), Mode: 0600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
			return err
		}
		_, err = io.Copy(tw, src)
		return err
	})
	if walkErr != nil {
		t.Fatal(walkErr)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// rewriteChecksum recomputes one entry in checksums.sha256 after mutate changed
// a file.
func rewriteChecksum(t *testing.T, dir, name string) {
	t.Helper()
	sum, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "checksums.sha256")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	found := false
	for i, line := range lines {
		parts := strings.SplitN(line, "  ", 2)
		if len(parts) == 2 && parts[1] == name {
			lines[i] = sum + "  " + name
			found = true
		}
	}
	if !found {
		t.Fatalf("checksums.sha256 has no entry for %s", name)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}
