package migrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/setup"
)

// PostgreSQL integration tests. They are skipped unless MIGRATION_TEST_PG_DSN
// is set and they truncate the public schema, so they must never run in
// parallel with each other.
//
// Run with:
//
//	MIGRATION_TEST_PG_DSN='postgres://postgres:postgres@127.0.0.1:55433/dearbaby_test?sslmode=disable' \
//	  go test ./internal/migrate/ -run 'TestPostgres|TestSQLiteToPostgres' -v
func TestPostgresToSQLiteRoundTrip(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()

	pg := openPostgresForTest(t, ctx, dsn)
	defer pg.Close()
	seedMigrationPostgres(t, ctx, pg)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	manifest, err := Export(ctx, Options{
		SourceBackend: BackendPostgres,
		SourceDSN:     dsn,
		ArchivePath:   archivePath,
		AppVersion:    "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.SourceBackend != BackendPostgres {
		t.Fatalf("manifest source backend = %q, want postgres", manifest.SourceBackend)
	}
	if !manifest.IncludesMedia {
		t.Fatal("manifest IncludesMedia = false, want true by default")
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

	// JSONB detail_payload and TEXT[] tags arrive as canonical JSON.
	var detail, tags string
	if err := dst.QueryRow(ctx, `SELECT detail_payload, tags FROM care_records WHERE id = $1`, liveCareRecordID).Scan(&detail, &tags); err != nil {
		t.Fatal(err)
	}
	if detail != `{"amount_ml":120}` {
		t.Fatalf("detail_payload = %s, want {\"amount_ml\":120}", detail)
	}
	if tags != `["随手记"]` {
		t.Fatalf("tags = %s, want [\"随手记\"]", tags)
	}

	// INET stays a string in SQLite.
	var ip string
	if err := dst.QueryRow(ctx, `SELECT ip_address FROM audit_logs WHERE id = $1`, auditLogID).Scan(&ip); err != nil {
		t.Fatal(err)
	}
	if ip != "203.0.113.7" {
		t.Fatalf("audit_logs.ip_address = %q, want 203.0.113.7", ip)
	}

	// The deleted care record keeps its tombstone; its photo row is dropped by
	// export (§5.3), while the storage object itself is still present.
	assertSQLiteCareTombstone(t, ctx, dst, deletedCareRecordID, deletedCareRecordDeletedAt)
	var photos int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM care_record_photos WHERE record_id = $1`, deletedCareRecordID).Scan(&photos); err != nil {
		t.Fatal(err)
	}
	if photos != 0 {
		t.Fatalf("care_record_photos of tombstone = %d, want 0", photos)
	}
	var objects int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM storage_objects WHERE id = $1`, diaperPhotoObjectID).Scan(&objects); err != nil {
		t.Fatal(err)
	}
	if objects != 1 {
		t.Fatalf("storage_objects for the tombstone photo = %d, want 1", objects)
	}

	// Album object statuses and tombstones survive the export/import.
	assertSQLiteStorageObject(t, ctx, dst, liveAlbumObjectID, "active", "")
	assertSQLiteThumbMetadata(t, ctx, dst, liveAlbumObjectID)
	assertSQLiteStorageObject(t, ctx, dst, orphanAlbumObjectID, "orphan", "")
	assertSQLiteStorageObject(t, ctx, dst, deletedAlbumObjectID, "deleted", deletedAlbumObjectDeletedAt)

	// Diary photo references an orphan object and the entry stays a tombstone.
	var diaryPhotos int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM diary_entry_photos WHERE entry_id = $1`, diaryEntryID).Scan(&diaryPhotos); err != nil {
		t.Fatal(err)
	}
	if diaryPhotos != 1 {
		t.Fatalf("diary_entry_photos = %d, want 1", diaryPhotos)
	}
	assertSQLiteStorageObject(t, ctx, dst, diaryObjectID, "orphan", "")

	// A JSON literal null in a NOT NULL jsonb column stays the JSON null.
	var setting string
	if err := dst.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = 'migration.test.json_null'`).Scan(&setting); err != nil {
		t.Fatal(err)
	}
	if setting != "null" {
		t.Fatalf("platform_settings value = %q, want the JSON text null", setting)
	}

	// Sequences never move backwards on import (§8). The seed calls nextval
	// three times, so a silent export failure (0) must not pass this check.
	archiveSeq := archiveSequence(t, archivePath, "family_code_seq")
	if archiveSeq != 3 {
		t.Fatalf("archive family_code_seq = %d, want 3", archiveSeq)
	}
	var sqliteSeq int64
	if err := dst.QueryRow(ctx, `SELECT current_value FROM sequences WHERE name = 'family_code_seq'`).Scan(&sqliteSeq); err != nil {
		t.Fatal(err)
	}
	if sqliteSeq != 3 {
		t.Fatalf("sqlite family_code_seq = %d, want 3", sqliteSeq)
	}
}

func TestPostgresToPostgresRoundTrip(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()

	pg := openPostgresForTest(t, ctx, dsn)
	seedMigrationPostgres(t, ctx, pg)
	pg.Close()

	archivePath := filepath.Join(t.TempDir(), "pg-to-pg.tar.gz")
	if _, err := Export(ctx, Options{
		SourceBackend: BackendPostgres,
		SourceDSN:     dsn,
		ArchivePath:   archivePath,
	}); err != nil {
		t.Fatal(err)
	}
	// The target must be empty; reset the same instance after the export.
	resetPostgres(t, dsn)

	report, err := Import(ctx, Options{
		TargetBackend: BackendPostgres,
		TargetDSN:     dsn,
		ArchivePath:   archivePath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}
	dst := openPostgresForTest(t, ctx, dsn)
	defer dst.Close()
	var detail string
	if err := dst.Pool.QueryRow(ctx, `SELECT detail_payload->>'amount_ml' FROM care_records WHERE id = $1`, liveCareRecordID).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if detail != "120" {
		t.Fatalf("detail_payload.amount_ml = %q, want 120", detail)
	}
	assertPGThumbMetadata(t, ctx, dst, liveAlbumObjectID)
	var last int64
	var called bool
	if err := dst.Pool.QueryRow(ctx, `SELECT last_value, is_called FROM public.family_code_seq`).Scan(&last, &called); err != nil {
		t.Fatal(err)
	}
	if !called || last != 3 {
		t.Fatalf("family_code_seq = (%d, %v), want (3, true)", last, called)
	}
}

func TestSQLiteToPostgresRoundTrip(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()

	src, _ := openTestSQLite(t)
	seedMinimalSQLite(t, ctx, src)
	seedMigrationSQLiteMedia(t, ctx, src)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	manifest, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     src.dsn,
		ArchivePath:   archivePath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.SourceBackend != BackendSQLite {
		t.Fatalf("manifest source backend = %q, want sqlite", manifest.SourceBackend)
	}

	report, err := Import(ctx, Options{
		TargetBackend: BackendPostgres,
		TargetDSN:     dsn,
		ArchivePath:   archivePath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified {
		t.Fatalf("report = %#v", report)
	}

	pg := openPostgresForTest(t, ctx, dsn)
	defer pg.Close()

	// UUID primary key, JSONB detail and TEXT[] tags round-trip into PG types.
	var id, amount, tags string
	if err := pg.Pool.QueryRow(ctx, `
		SELECT id::text, detail_payload->>'amount_ml', array_to_json(tags)::text
		FROM care_records WHERE id = $1`, liveCareRecordID).Scan(&id, &amount, &tags); err != nil {
		t.Fatal(err)
	}
	if id != liveCareRecordID {
		t.Fatalf("care_records.id = %q, want %q", id, liveCareRecordID)
	}
	if amount != "120" {
		t.Fatalf("detail_payload.amount_ml = %q, want 120", amount)
	}
	if tags != `["随手记"]` {
		t.Fatalf("tags = %s, want [\"随手记\"]", tags)
	}

	// Tombstone, dropped photo row and its still-present storage object.
	assertPGCareTombstone(t, ctx, pg, deletedCareRecordID, deletedCareRecordDeletedAt)
	var photos int64
	if err := pg.Pool.QueryRow(ctx, `SELECT count(*) FROM care_record_photos WHERE record_id = $1`, deletedCareRecordID).Scan(&photos); err != nil {
		t.Fatal(err)
	}
	if photos != 0 {
		t.Fatalf("care_record_photos of tombstone = %d, want 0", photos)
	}
	var objects int64
	if err := pg.Pool.QueryRow(ctx, `SELECT count(*) FROM storage_objects WHERE id = $1`, diaperPhotoObjectID).Scan(&objects); err != nil {
		t.Fatal(err)
	}
	if objects != 1 {
		t.Fatalf("storage_objects for the tombstone photo = %d, want 1", objects)
	}

	// Album object statuses and deleted_at survive the SQLite -> PG direction.
	assertPGStorageObject(t, ctx, pg, liveAlbumObjectID, "active", "")
	assertPGThumbMetadata(t, ctx, pg, liveAlbumObjectID)
	assertPGStorageObject(t, ctx, pg, orphanAlbumObjectID, "orphan", "")
	assertPGStorageObject(t, ctx, pg, deletedAlbumObjectID, "deleted", deletedAlbumObjectDeletedAt)

	// Diary photo and its orphan object.
	var diaryPhotos int64
	if err := pg.Pool.QueryRow(ctx, `SELECT count(*) FROM diary_entry_photos WHERE entry_id = $1`, diaryEntryID).Scan(&diaryPhotos); err != nil {
		t.Fatal(err)
	}
	if diaryPhotos != 1 {
		t.Fatalf("diary_entry_photos = %d, want 1", diaryPhotos)
	}
	assertPGStorageObject(t, ctx, pg, diaryObjectID, "orphan", "")

	// JSON literal null in jsonb.
	var setting string
	if err := pg.Pool.QueryRow(ctx, `SELECT value::text FROM platform_settings WHERE key = 'migration.test.json_null'`).Scan(&setting); err != nil {
		t.Fatal(err)
	}
	if setting != "null" {
		t.Fatalf("platform_settings value = %q, want null", setting)
	}

	// Text-encoded inet becomes a native PG inet.
	var host string
	if err := pg.Pool.QueryRow(ctx, `SELECT host(ip_address) FROM audit_logs WHERE id = $1`, auditLogID).Scan(&host); err != nil {
		t.Fatal(err)
	}
	if host != "203.0.113.7" {
		t.Fatalf("audit_logs.ip_address = %q, want 203.0.113.7", host)
	}

	// The archive sequence is applied to PostgreSQL and never rewinds.
	archiveSeq := archiveSequence(t, archivePath, "family_code_seq")
	var last int64
	var called bool
	if err := pg.Pool.QueryRow(ctx, `SELECT last_value, is_called FROM family_code_seq`).Scan(&last, &called); err != nil {
		t.Fatal(err)
	}
	if !called || last < archiveSeq {
		t.Fatalf("family_code_seq = (%d, called=%v), want >= %d and called", last, called, archiveSeq)
	}
}

func TestPostgresArchiveRoundTripChecksums(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()

	pg := openPostgresForTest(t, ctx, dsn)
	defer pg.Close()
	seedMigrationPostgres(t, ctx, pg)

	archiveA := filepath.Join(t.TempDir(), "a.tar.gz")
	manifestA, err := Export(ctx, Options{
		SourceBackend: BackendPostgres,
		SourceDSN:     dsn,
		ArchivePath:   archiveA,
	})
	if err != nil {
		t.Fatal(err)
	}

	sqlitePath := filepath.Join(t.TempDir(), "mid.db")
	reportA, err := Import(ctx, Options{
		TargetBackend: BackendSQLite,
		TargetDSN:     sqlitePath,
		ArchivePath:   archiveA,
		Identity:      "adopt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reportA.Verified {
		t.Fatalf("PG -> SQLite report = %#v", reportA)
	}

	archiveB := filepath.Join(t.TempDir(), "b.tar.gz")
	manifestB, err := Export(ctx, Options{
		SourceBackend: BackendSQLite,
		SourceDSN:     sqlitePath,
		ArchivePath:   archiveB,
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifestB.Tables != manifestA.Tables {
		t.Fatalf("table count A=%d B=%d", manifestA.Tables, manifestB.Tables)
	}

	// Timestamps are already truncated to milliseconds at the archive boundary,
	// so a correct canonical view makes the two archives byte-identical per
	// table.
	hashesA := archiveTableHashes(t, archiveA)
	hashesB := archiveTableHashes(t, archiveB)
	if len(hashesA) != len(hashesB) {
		t.Fatalf("table hash count A=%d B=%d", len(hashesA), len(hashesB))
	}
	for name, a := range hashesA {
		b, ok := hashesB[name]
		if !ok {
			t.Errorf("table %s is missing from the SQLite archive", name)
			continue
		}
		if a != b {
			t.Errorf("table %s checksum differs: postgres=%s sqlite=%s", name, a, b)
		}
	}
	for name := range hashesB {
		if _, ok := hashesA[name]; !ok {
			t.Errorf("table %s is missing from the PostgreSQL archive", name)
		}
	}

	// Re-import the SQLite archive into a fresh PostgreSQL target. The schema
	// has to be reset because the original seed still occupies it.
	resetPostgres(t, dsn)
	reportB, err := Import(ctx, Options{
		TargetBackend: BackendPostgres,
		TargetDSN:     dsn,
		ArchivePath:   archiveB,
		Identity:      "adopt",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reportB.Verified {
		t.Fatalf("SQLite archive -> PG report = %#v", reportB)
	}
}

func TestPostgresDropMediaToSQLite(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()

	pg := openPostgresForTest(t, ctx, dsn)
	defer pg.Close()
	seedMigrationPostgres(t, ctx, pg)

	archivePath := filepath.Join(t.TempDir(), "a.tar.gz")
	manifest, err := Export(ctx, Options{
		SourceBackend: BackendPostgres,
		SourceDSN:     dsn,
		ArchivePath:   archivePath,
		DropMedia:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.IncludesMedia {
		t.Fatal("manifest IncludesMedia = true, want false with DropMedia")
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

	var objects int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM storage_objects`).Scan(&objects); err != nil {
		t.Fatal(err)
	}
	if objects != 0 {
		t.Fatalf("storage_objects = %d, want 0", objects)
	}

	var avatar string
	if err := dst.QueryRow(ctx, `SELECT COALESCE(avatar_object_id, '') FROM babies WHERE id = $1`, minimalBabyID).Scan(&avatar); err != nil {
		t.Fatal(err)
	}
	if avatar != "" {
		t.Fatalf("babies.avatar_object_id = %q, want NULL", avatar)
	}

	var albumRefs string
	if err := dst.QueryRow(ctx, `SELECT album_refs FROM growth_diary_entries WHERE id = $1`, diaryEntryID).Scan(&albumRefs); err != nil {
		t.Fatal(err)
	}
	if albumRefs != "[]" {
		t.Fatalf("growth_diary_entries.album_refs = %s, want []", albumRefs)
	}

	// The Android APK release row is dropped; the external iOS release stays.
	var releaseRows, releaseWithObject int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM app_releases`).Scan(&releaseRows); err != nil {
		t.Fatal(err)
	}
	if releaseRows != 1 {
		t.Fatalf("app_releases rows = %d, want only the iOS release", releaseRows)
	}
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM app_releases WHERE storage_object_id IS NOT NULL`).Scan(&releaseWithObject); err != nil {
		t.Fatal(err)
	}
	if releaseWithObject != 0 {
		t.Fatalf("app_releases.storage_object_id non-null rows = %d, want 0", releaseWithObject)
	}
}

// TestPostgresToSQLiteDropMediaRehearsal replays the cloud -> NAS records-only
// user scenario end to end: a PostgreSQL source holding encrypted admin 2FA,
// DB/storage and SMTP secrets exports with --drop-media and imports into an
// empty SQLite target under --identity keep --secrets strip (§10.2, §10.3).
func TestPostgresToSQLiteDropMediaRehearsal(t *testing.T) {
	dsn := postgresTestDSN(t)
	ctx := context.Background()

	pg := openPostgresForTest(t, ctx, dsn)
	defer pg.Close()
	seedMigrationPostgres(t, ctx, pg)

	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pg.Pool.Exec(ctx, query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	// Encrypted secrets that must not survive --secrets strip on the NAS.
	exec(`UPDATE admin_users SET twofa_enabled = TRUE, twofa_secret_enc = 'totp-ciphertext', force_twofa_setup = TRUE WHERE id = $1`, pgAdminID)
	exec(`INSERT INTO db_connection_configs (id, host, db_name, db_user, secret_ref, password_enc) VALUES ($1,'db.internal','dearbaby','dearbaby_app','env:DB_PASSWORD','db-ciphertext')`, dbConfigID)
	exec(`INSERT INTO storage_configs (id, bucket, endpoint, region, secret_ref, access_key, secret_key_enc) VALUES ($1,'dearbaby-media','https://minio.internal','cn-east-1','env:S3_SECRET_KEY','minio-access','s3-ciphertext')`, storageConfigID)
	exec(`UPDATE platform_settings SET value = $1::jsonb WHERE key = 'messaging.smtp_config'`,
		`{"host":"smtp.internal","port":465,"encryption":"ssl_tls","sender_email":"ops@example.com","sender_name":"亲亲宝贝","username":"smtp-prod","password_enc":"smtp-ciphertext","secret_ref":"vault:legacy","configured":true}`)
	exec(`UPDATE platform_settings SET value = $1::jsonb WHERE key = 'messaging.sms_config'`,
		`{"provider":"aliyun","sign_name":"亲亲宝贝","access_key_id":"sms-access","access_key_secret_enc":"sms-ciphertext","secret_ref":"vault:legacy","configured":true}`)

	archivePath := filepath.Join(t.TempDir(), "cloud-to-nas.tar.gz")
	manifest, err := Export(ctx, Options{
		SourceBackend: BackendPostgres,
		SourceDSN:     dsn,
		ArchivePath:   archivePath,
		DropMedia:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if manifest.IncludesMedia {
		t.Fatal("manifest IncludesMedia = true, want false with DropMedia")
	}

	targetPath := filepath.Join(t.TempDir(), "nas-data", "dearbaby.db")
	// A NAS target may have started once and generated its own identity; keep
	// must leave it alone rather than clearing or overwriting it.
	seedTarget, err := openDB(ctx, BackendSQLite, targetPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seedTarget.Exec(ctx, `INSERT INTO app_meta (key, value) VALUES ('server_id', 'srv_nas')`); err != nil {
		seedTarget.Close()
		t.Fatal(err)
	}
	seedTarget.Close()
	report, err := Import(ctx, Options{
		TargetBackend: BackendSQLite,
		TargetDSN:     targetPath,
		ArchivePath:   archivePath,
		Identity:      "keep",
		Secrets:       "strip",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Verified || !report.SecretsStripped {
		t.Fatalf("report = %#v", report)
	}
	if report.Identity != "keep" {
		t.Fatalf("report.Identity = %q, want keep", report.Identity)
	}
	if report.SourceBackend != BackendPostgres || report.TargetBackend != BackendSQLite {
		t.Fatalf("report backends = %s -> %s, want postgres -> sqlite", report.SourceBackend, report.TargetBackend)
	}
	for _, name := range []string{
		"storage_objects", "baby_album_items", "care_record_photos", "diary_entry_photos",
		"feedback_screenshots", "health_document_files", "upload_sessions",
	} {
		if !containsString(report.DroppedTables, name) {
			t.Errorf("report.DroppedTables = %#v, want %s", report.DroppedTables, name)
		}
	}

	dst, err := openDB(ctx, BackendSQLite, targetPath, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	// --secrets strip resets admin 2FA and the connection config ciphertexts.
	var twoFA, forceTwoFA int64
	var twoFASecret sql.NullString
	if err := dst.QueryRow(ctx, `SELECT twofa_enabled, twofa_secret_enc, force_twofa_setup FROM admin_users WHERE id = $1`, pgAdminID).Scan(&twoFA, &twoFASecret, &forceTwoFA); err != nil {
		t.Fatal(err)
	}
	if twoFA != 0 || twoFASecret.Valid || forceTwoFA != 0 {
		t.Fatalf("admin 2fa = (%d, %v, %d), want (0, NULL, 0)", twoFA, twoFASecret, forceTwoFA)
	}

	var dbPassword sql.NullString
	if err := dst.QueryRow(ctx, `SELECT password_enc FROM db_connection_configs WHERE id = $1`, dbConfigID).Scan(&dbPassword); err != nil {
		t.Fatal(err)
	}
	if dbPassword.Valid {
		t.Fatalf("db_connection_configs.password_enc = %q, want NULL", dbPassword.String)
	}

	var secretKey, accessKey sql.NullString
	if err := dst.QueryRow(ctx, `SELECT secret_key_enc, access_key FROM storage_configs WHERE id = $1`, storageConfigID).Scan(&secretKey, &accessKey); err != nil {
		t.Fatal(err)
	}
	if secretKey.Valid || accessKey.Valid {
		t.Fatalf("storage_configs secrets = (%q, %q), want (NULL, NULL)", secretKey.String, accessKey.String)
	}

	var smtpRaw string
	if err := dst.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = 'messaging.smtp_config'`).Scan(&smtpRaw); err != nil {
		t.Fatal(err)
	}
	var smtp map[string]any
	if err := json.Unmarshal([]byte(smtpRaw), &smtp); err != nil {
		t.Fatalf("messaging.smtp_config = %s: %v", smtpRaw, err)
	}
	if _, ok := smtp["password_enc"]; ok {
		t.Fatalf("messaging.smtp_config still has password_enc: %s", smtpRaw)
	}
	if configured, ok := smtp["configured"].(bool); !ok || configured {
		t.Fatalf("messaging.smtp_config configured = %v, want false: %s", smtp["configured"], smtpRaw)
	}
	if smtp["secret_ref"] != "env:SMTP_PASSWORD" {
		t.Fatalf("messaging.smtp_config secret_ref = %v, want env:SMTP_PASSWORD", smtp["secret_ref"])
	}

	var smsRaw string
	if err := dst.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = 'messaging.sms_config'`).Scan(&smsRaw); err != nil {
		t.Fatal(err)
	}
	var sms map[string]any
	if err := json.Unmarshal([]byte(smsRaw), &sms); err != nil {
		t.Fatalf("messaging.sms_config = %s: %v", smsRaw, err)
	}
	for _, key := range []string{"access_key_id", "access_key_secret_enc"} {
		if _, ok := sms[key]; ok {
			t.Fatalf("messaging.sms_config still has %s: %s", key, smsRaw)
		}
	}
	if configured, ok := sms["configured"].(bool); !ok || configured {
		t.Fatalf("messaging.sms_config configured = %v, want false: %s", sms["configured"], smsRaw)
	}
	if sms["secret_ref"] != "env:SMS_ACCESS_KEY" {
		t.Fatalf("messaging.sms_config secret_ref = %v, want env:SMS_ACCESS_KEY", sms["secret_ref"])
	}

	// --drop-media leaves no media metadata or dangling references behind.
	var objects int64
	if err := dst.QueryRow(ctx, `SELECT count(*) FROM storage_objects`).Scan(&objects); err != nil {
		t.Fatal(err)
	}
	if objects != 0 {
		t.Fatalf("storage_objects = %d, want 0", objects)
	}
	var avatar sql.NullString
	if err := dst.QueryRow(ctx, `SELECT avatar_object_id FROM babies WHERE id = $1`, minimalBabyID).Scan(&avatar); err != nil {
		t.Fatal(err)
	}
	if avatar.Valid {
		t.Fatalf("babies.avatar_object_id = %q, want NULL", avatar.String)
	}
	var albumRefs string
	if err := dst.QueryRow(ctx, `SELECT album_refs FROM growth_diary_entries WHERE id = $1`, diaryEntryID).Scan(&albumRefs); err != nil {
		t.Fatal(err)
	}
	if albumRefs != "[]" {
		t.Fatalf("growth_diary_entries.album_refs = %s, want []", albumRefs)
	}

	// --identity keep leaves the NAS-generated instance identity untouched.
	var serverID string
	if err := dst.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = 'server_id'`).Scan(&serverID); err != nil {
		t.Fatal(err)
	}
	if serverID != "srv_nas" {
		t.Fatalf("app_meta server_id = %q, want the pre-existing srv_nas", serverID)
	}
}

// postgresTestDSN returns the test DSN after resetting the schema, or skips.
func postgresTestDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("MIGRATION_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("MIGRATION_TEST_PG_DSN not set")
	}
	resetPostgres(t, dsn)
	return dsn
}

// resetPostgres drops and recreates the public schema, then reapplies every
// migration. The pool used for the drop is closed before migrations run so no
// connection is pinned to the old schema.
func resetPostgres(t *testing.T, dsn string) {
	t.Helper()
	ctx := context.Background()
	pool, err := repo.NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	if _, err := pool.Pool.Exec(ctx, `DROP SCHEMA IF EXISTS public CASCADE`); err != nil {
		pool.Close()
		t.Fatalf("drop schema public: %v", err)
	}
	if _, err := pool.Pool.Exec(ctx, `CREATE SCHEMA public`); err != nil {
		pool.Close()
		t.Fatalf("create schema public: %v", err)
	}
	pool.Close()
	if _, err := setup.RunPostgresMigrations(ctx, dsn); err != nil {
		t.Fatalf("run postgres migrations: %v", err)
	}
}

func openPostgresForTest(t *testing.T, ctx context.Context, dsn string) *repo.Postgres {
	t.Helper()
	pool, err := repo.NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	return pool
}

// seedMigrationPostgres loads a fixture that exercises JSONB, TEXT[], INET,
// care-record tombstones, media tombstones in every status and a JSON null in a
// NOT NULL jsonb column.
func seedMigrationPostgres(t *testing.T, ctx context.Context, pool *repo.Postgres) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Pool.Exec(ctx, query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	exec(`INSERT INTO admin_users (id, name, email, role, password_hash) VALUES ($1,'管理员','a@example.com','platform_super','hash')`, pgAdminID)
	exec(`INSERT INTO families (id, family_code, name, super_admin_email) VALUES ($1,'100001','测试之家','a@example.com')`, minimalFamilyID)
	exec(`INSERT INTO members (id, family_id, username, role, password_hash) VALUES ($1,$2,'妈妈','super_admin','hash')`, minimalMemberID, minimalFamilyID)

	objects := []struct {
		id      string
		key     string
		purpose string
	}{
		{avatarObjectID, "avatars/baby.jpg", "baby_avatar"},
		{diaperPhotoObjectID, "photos/diaper.jpg", "diaper_photo"},
		{liveAlbumObjectID, "albums/live.jpg", "baby_album"},
		{orphanAlbumObjectID, "albums/orphan.jpg", "baby_album"},
		{deletedAlbumObjectID, "albums/deleted.jpg", "baby_album"},
		{diaryObjectID, "diary/orphan.jpg", "diary_photo"},
	}
	for _, obj := range objects {
		exec(`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status, storage_backend) VALUES ($1,$2,$3,'local',$4,'image/jpeg',10,'active','local')`,
			obj.id, minimalFamilyID, obj.key, obj.purpose)
	}
	// V1.4 thumbnail metadata on the live album object must round-trip (§5.6).
	exec(`UPDATE storage_objects SET thumb_status = 'ready', thumb_object_key = 'albums/live.jpg.thumb.jpg', thumb_content_type = 'image/jpeg', thumb_size_bytes = 42, thumb_width = 960, thumb_height = 720, thumb_updated_at = '2026-06-06T01:02:03.456Z' WHERE id = $1`, liveAlbumObjectID)

	exec(`INSERT INTO babies (id, family_id, nickname, birthday, privacy_consent_at, privacy_consent_member_id, avatar_object_id) VALUES ($1,$2,'小橙子','2026-06-01','2026-06-02T03:04:05.678Z',$3,$4)`,
		minimalBabyID, minimalFamilyID, minimalMemberID, avatarObjectID)

	// Live record with JSONB payload and TEXT[] tags.
	exec(`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'feeding','formula','2026-06-03T01:02:03.456Z','{"amount_ml":120}'::jsonb, ARRAY['随手记'])`,
		liveCareRecordID, minimalFamilyID, minimalBabyID, minimalMemberID)

	// Diaper record: insert its photo while live, then tombstone the record.
	exec(`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'diaper','pee','2026-06-03T06:07:08.009Z','{}'::jsonb,'{}'::text[])`,
		deletedCareRecordID, minimalFamilyID, minimalBabyID, minimalMemberID)
	exec(`INSERT INTO care_record_photos (record_id, storage_object_id, family_id, sort_order) VALUES ($1,$2,$3,0)`,
		deletedCareRecordID, diaperPhotoObjectID, minimalFamilyID)
	exec(`UPDATE care_records SET is_deleted = TRUE, deleted_at = $2 WHERE id = $1`, deletedCareRecordID, deletedCareRecordDeletedAt)

	// Album: live/active, deleted/orphan and deleted/deleted with deleted_at.
	exec(`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T01:02:03.456Z','2026-06')`,
		liveAlbumItemID, minimalFamilyID, minimalBabyID, minimalMemberID, liveAlbumObjectID)
	exec(`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T02:03:04.567Z','2026-06')`,
		orphanAlbumItemID, minimalFamilyID, minimalBabyID, minimalMemberID, orphanAlbumObjectID)
	exec(`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T03:04:05.678Z','2026-06')`,
		deletedAlbumItemID, minimalFamilyID, minimalBabyID, minimalMemberID, deletedAlbumObjectID)
	exec(`UPDATE baby_album_items SET is_deleted = TRUE, deleted_at = $2 WHERE id = $1`, orphanAlbumItemID, deletedAlbumItemDeletedAt)
	exec(`UPDATE storage_objects SET status = 'orphan' WHERE id = $1`, orphanAlbumObjectID)
	exec(`UPDATE baby_album_items SET is_deleted = TRUE, deleted_at = $2 WHERE id = $1`, deletedAlbumItemID, deletedAlbumItemDeletedAt)
	exec(`UPDATE storage_objects SET status = 'deleted', deleted_at = $2 WHERE id = $1`, deletedAlbumObjectID, deletedAlbumObjectDeletedAt)

	// Diary entry tombstone whose photo references an orphan object.
	exec(`INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title, album_refs) VALUES ($1,$2,$3,$4,'wish','2026-06-04','第一次笑', ARRAY[$5]::uuid[])`,
		diaryEntryID, minimalFamilyID, minimalBabyID, minimalMemberID, liveAlbumItemID)
	exec(`INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order) VALUES ($1,$2,$3,0)`,
		diaryEntryID, diaryObjectID, minimalFamilyID)
	exec(`UPDATE growth_diary_entries SET is_deleted = TRUE, deleted_at = $2 WHERE id = $1`, diaryEntryID, diaryEntryDeletedAt)
	exec(`UPDATE storage_objects SET status = 'orphan' WHERE id = $1`, diaryObjectID)

	// INET column.
	exec(`INSERT INTO audit_logs (id, actor_type, actor_id, actor_label, module, target_label, action, risk_level, metadata, ip_address, created_at) VALUES ($1,'admin',$2,'管理员','config','平台配置','migration.test','low','{"step":8}'::jsonb,'203.0.113.7','2026-06-10T00:00:00.000Z')`,
		auditLogID, pgAdminID)

	exec(`INSERT INTO app_meta (key, value) VALUES ('server_id',$1)`, pgServerID)
	exec(`INSERT INTO platform_settings (key, value, description) VALUES ('migration.test.json_null','null'::jsonb,'JSON null round-trip')`)

	// OTA releases: the Android APK row carries a storage object and must be
	// dropped by --drop-media; the iOS external row must survive.
	exec(`INSERT INTO app_releases (id, platform, channel, version, build_number, release_notes, file_name, size_bytes, sha256, storage_object_id, is_current) VALUES ($1,'android','stable','1.0.0',1,'','app.apk',100,$2,'77777777-7777-4777-8777-777777777777',TRUE)`,
		androidReleaseID, strings.Repeat("a", 64))
	exec(`INSERT INTO app_releases (id, platform, channel, version, build_number, release_notes, external_url, is_current) VALUES ($1,'ios','stable','1.0.0',1,'','https://apps.apple.com/app/id1',FALSE)`,
		iosReleaseID)

	// is_called must be true so the archive records the true value (§8).
	for i := 0; i < 3; i++ {
		exec(`SELECT nextval('family_code_seq')`)
	}
}

// seedMigrationSQLiteMedia extends seedMinimalSQLite with the same media and
// tombstone shapes so SQLite -> PostgreSQL covers them too.
func seedMigrationSQLiteMedia(t *testing.T, ctx context.Context, d *db) {
	t.Helper()

	mustExec(t, ctx, d,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status, storage_backend) VALUES ($1,$2,'avatars/baby.jpg','local','baby_avatar','image/jpeg',10,'active','local')`,
		avatarObjectID, minimalFamilyID)
	mustExec(t, ctx, d, `UPDATE babies SET avatar_object_id = $1 WHERE id = $2`, avatarObjectID, minimalBabyID)

	// Diaper photo + tombstoned record.
	mustExec(t, ctx, d,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status, storage_backend) VALUES ($1,$2,'photos/diaper.jpg','local','diaper_photo','image/jpeg',10,'active','local')`,
		diaperPhotoObjectID, minimalFamilyID)
	mustExec(t, ctx, d,
		`INSERT INTO care_records (id, family_id, baby_id, creator_id, category, sub_type, start_time, detail_payload, tags) VALUES ($1,$2,$3,$4,'diaper','pee','2026-06-03T06:07:08.009Z','{}','[]')`,
		deletedCareRecordID, minimalFamilyID, minimalBabyID, minimalMemberID)
	mustExec(t, ctx, d,
		`INSERT INTO care_record_photos (record_id, storage_object_id, family_id, sort_order) VALUES ($1,$2,$3,0)`,
		deletedCareRecordID, diaperPhotoObjectID, minimalFamilyID)
	mustExec(t, ctx, d, `UPDATE care_records SET is_deleted = 1, deleted_at = $2 WHERE id = $1`, deletedCareRecordID, deletedCareRecordDeletedAt)

	// Album objects and items in all three states.
	for _, obj := range []struct {
		id      string
		key     string
		purpose string
	}{
		{liveAlbumObjectID, "albums/live.jpg", "baby_album"},
		{orphanAlbumObjectID, "albums/orphan.jpg", "baby_album"},
		{deletedAlbumObjectID, "albums/deleted.jpg", "baby_album"},
	} {
		mustExec(t, ctx, d,
			`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status, storage_backend) VALUES ($1,$2,$3,'local',$4,'image/jpeg',10,'active','local')`,
			obj.id, minimalFamilyID, obj.key, obj.purpose)
	}
	mustExec(t, ctx, d,
		`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T01:02:03.456Z','2026-06')`,
		liveAlbumItemID, minimalFamilyID, minimalBabyID, minimalMemberID, liveAlbumObjectID)
	mustExec(t, ctx, d,
		`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T02:03:04.567Z','2026-06')`,
		orphanAlbumItemID, minimalFamilyID, minimalBabyID, minimalMemberID, orphanAlbumObjectID)
	mustExec(t, ctx, d,
		`INSERT INTO baby_album_items (id, family_id, baby_id, uploader_id, storage_object_id, media_type, taken_at, taken_month) VALUES ($1,$2,$3,$4,$5,'image','2026-06-05T03:04:05.678Z','2026-06')`,
		deletedAlbumItemID, minimalFamilyID, minimalBabyID, minimalMemberID, deletedAlbumObjectID)
	mustExec(t, ctx, d, `UPDATE baby_album_items SET is_deleted = 1, deleted_at = $2 WHERE id = $1`, orphanAlbumItemID, deletedAlbumItemDeletedAt)
	mustExec(t, ctx, d, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1`, orphanAlbumObjectID)
	mustExec(t, ctx, d, `UPDATE baby_album_items SET is_deleted = 1, deleted_at = $2 WHERE id = $1`, deletedAlbumItemID, deletedAlbumItemDeletedAt)
	mustExec(t, ctx, d, `UPDATE storage_objects SET status = 'deleted', deleted_at = $2 WHERE id = $1`, deletedAlbumObjectID, deletedAlbumObjectDeletedAt)
	// V1.4 thumbnail metadata must round-trip SQLite -> PG as well (§5.6).
	mustExec(t, ctx, d, `UPDATE storage_objects SET thumb_status = 'ready', thumb_object_key = 'albums/live.jpg.thumb.jpg', thumb_content_type = 'image/jpeg', thumb_size_bytes = 42, thumb_width = 960, thumb_height = 720, thumb_updated_at = '2026-06-06T01:02:03.456Z' WHERE id = $1`, liveAlbumObjectID)

	// Diary tombstone with a photo on an orphan object.
	mustExec(t, ctx, d,
		`INSERT INTO storage_objects (id, family_id, object_key, bucket, purpose, content_type, size_bytes, status, storage_backend) VALUES ($1,$2,'diary/orphan.jpg','local','diary_photo','image/jpeg',10,'active','local')`,
		diaryObjectID, minimalFamilyID)
	mustExec(t, ctx, d,
		`INSERT INTO growth_diary_entries (id, family_id, baby_id, creator_id, entry_type, entry_date, title, album_refs) VALUES ($1,$2,$3,$4,'wish','2026-06-04','第一次笑',$5)`,
		diaryEntryID, minimalFamilyID, minimalBabyID, minimalMemberID, `["`+liveAlbumItemID+`"]`)
	mustExec(t, ctx, d,
		`INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order) VALUES ($1,$2,$3,0)`,
		diaryEntryID, diaryObjectID, minimalFamilyID)
	mustExec(t, ctx, d, `UPDATE growth_diary_entries SET is_deleted = 1, deleted_at = $2 WHERE id = $1`, diaryEntryID, diaryEntryDeletedAt)
	mustExec(t, ctx, d, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1`, diaryObjectID)

	mustExec(t, ctx, d,
		`INSERT INTO audit_logs (id, actor_type, actor_id, actor_label, module, target_label, action, risk_level, metadata, ip_address, created_at) VALUES ($1,'admin',$2,'管理员','config','平台配置','migration.test','low','{"step":8}','203.0.113.7','2026-06-10T00:00:00.000Z')`,
		auditLogID, pgAdminID)
	mustExec(t, ctx, d,
		`INSERT INTO platform_settings (key, value, description) VALUES ('migration.test.json_null','null','JSON null round-trip')`)
}

func assertSQLiteCareTombstone(t *testing.T, ctx context.Context, d *db, id, wantDeletedAt string) {
	t.Helper()
	var isDeleted int64
	var deletedAt string
	if err := d.QueryRow(ctx, `SELECT is_deleted, COALESCE(deleted_at,'') FROM care_records WHERE id = $1`, id).Scan(&isDeleted, &deletedAt); err != nil {
		t.Fatalf("care_records tombstone %s: %v", id, err)
	}
	if isDeleted != 1 {
		t.Fatalf("care_records %s is_deleted = %d, want 1", id, isDeleted)
	}
	if deletedAt != wantDeletedAt {
		t.Fatalf("care_records %s deleted_at = %q, want %q", id, deletedAt, wantDeletedAt)
	}
}

func assertSQLiteStorageObject(t *testing.T, ctx context.Context, d *db, id, wantStatus, wantDeletedAt string) {
	t.Helper()
	var status, deletedAt string
	if err := d.QueryRow(ctx, `SELECT status, COALESCE(deleted_at,'') FROM storage_objects WHERE id = $1`, id).Scan(&status, &deletedAt); err != nil {
		t.Fatalf("storage_objects %s: %v", id, err)
	}
	if status != wantStatus {
		t.Fatalf("storage_objects %s status = %q, want %q", id, status, wantStatus)
	}
	if deletedAt != wantDeletedAt {
		t.Fatalf("storage_objects %s deleted_at = %q, want %q", id, deletedAt, wantDeletedAt)
	}
}

func assertPGCareTombstone(t *testing.T, ctx context.Context, pg *repo.Postgres, id, wantDeletedAt string) {
	t.Helper()
	var isDeleted bool
	var deletedAt string
	if err := pg.Pool.QueryRow(ctx, `SELECT is_deleted, COALESCE(to_char(deleted_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),'') FROM care_records WHERE id = $1`, id).Scan(&isDeleted, &deletedAt); err != nil {
		t.Fatalf("care_records tombstone %s: %v", id, err)
	}
	if !isDeleted {
		t.Fatalf("care_records %s is_deleted = false, want true", id)
	}
	if deletedAt != wantDeletedAt {
		t.Fatalf("care_records %s deleted_at = %q, want %q", id, deletedAt, wantDeletedAt)
	}
}

func assertPGStorageObject(t *testing.T, ctx context.Context, pg *repo.Postgres, id, wantStatus, wantDeletedAt string) {
	t.Helper()
	var status, deletedAt string
	if err := pg.Pool.QueryRow(ctx, `SELECT status, COALESCE(to_char(deleted_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),'') FROM storage_objects WHERE id = $1`, id).Scan(&status, &deletedAt); err != nil {
		t.Fatalf("storage_objects %s: %v", id, err)
	}
	if status != wantStatus {
		t.Fatalf("storage_objects %s status = %q, want %q", id, status, wantStatus)
	}
	if deletedAt != wantDeletedAt {
		t.Fatalf("storage_objects %s deleted_at = %q, want %q", id, deletedAt, wantDeletedAt)
	}
}

// assertSQLiteThumbMetadata checks the six V1.4 thumbnail columns seeded on
// the live album object survive export/import into SQLite.
func assertSQLiteThumbMetadata(t *testing.T, ctx context.Context, d *db, id string) {
	t.Helper()
	var status, key, ct, updated string
	var size, w, h int64
	if err := d.QueryRow(ctx, `SELECT thumb_status, COALESCE(thumb_object_key,''), COALESCE(thumb_content_type,''), COALESCE(thumb_size_bytes,0), COALESCE(thumb_width,0), COALESCE(thumb_height,0), COALESCE(thumb_updated_at,'') FROM storage_objects WHERE id = $1`, id).Scan(&status, &key, &ct, &size, &w, &h, &updated); err != nil {
		t.Fatalf("thumb metadata sqlite %s: %v", id, err)
	}
	if status != "ready" || key != "albums/live.jpg.thumb.jpg" || ct != "image/jpeg" || size != 42 || w != 960 || h != 720 || updated == "" {
		t.Fatalf("thumb metadata sqlite = (%q,%q,%q,%d,%dx%d,%q), want ready seeded values", status, key, ct, size, w, h, updated)
	}
}

// assertPGThumbMetadata checks the six V1.4 thumbnail columns seeded on the
// live album object survive export/import into PostgreSQL.
func assertPGThumbMetadata(t *testing.T, ctx context.Context, pg *repo.Postgres, id string) {
	t.Helper()
	var status, key, ct, updated string
	var size int64
	var w, h int
	if err := pg.Pool.QueryRow(ctx, `SELECT thumb_status, COALESCE(thumb_object_key,''), COALESCE(thumb_content_type,''), COALESCE(thumb_size_bytes,0), COALESCE(thumb_width,0), COALESCE(thumb_height,0), COALESCE(to_char(thumb_updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),'') FROM storage_objects WHERE id = $1`, id).Scan(&status, &key, &ct, &size, &w, &h, &updated); err != nil {
		t.Fatalf("thumb metadata pg %s: %v", id, err)
	}
	if status != "ready" || key != "albums/live.jpg.thumb.jpg" || ct != "image/jpeg" || size != 42 || w != 960 || h != 720 || updated != "2026-06-06T01:02:03.456Z" {
		t.Fatalf("thumb metadata pg = (%q,%q,%q,%d,%dx%d,%q), want ready seeded values", status, key, ct, size, w, h, updated)
	}
}

func archiveSequence(t *testing.T, path, name string) int64 {
	t.Helper()
	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	value, ok := r.Sequences()[name]
	if !ok {
		t.Fatalf("archive is missing sequence %q", name)
	}
	return value
}

func archiveTableHashes(t *testing.T, path string) map[string]string {
	t.Helper()
	r, err := openArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out := make(map[string]string, len(r.Schema().Tables))
	for _, table := range r.Schema().Tables {
		out[table.Name] = table.SHA256
	}
	return out
}

const (
	pgAdminID       = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	dbConfigID      = "dbcc0000-0000-4000-8000-000000000001"
	storageConfigID = "5cc00000-0000-4000-8000-000000000001"

	avatarObjectID      = "aaaa2222-2222-4222-8222-222222222222"
	diaperPhotoObjectID = "bbbb2222-2222-4222-8222-222222222222"

	liveCareRecordID    = "55555555-5555-4555-8555-555555555555"
	deletedCareRecordID = "bbbb1111-1111-4111-8111-111111111111"

	liveAlbumObjectID    = "ca110000-0000-4000-8000-000000000001"
	liveAlbumItemID      = "ca120000-0000-4000-8000-000000000001"
	orphanAlbumObjectID  = "ca210000-0000-4000-8000-000000000002"
	orphanAlbumItemID    = "ca220000-0000-4000-8000-000000000002"
	deletedAlbumObjectID = "ca310000-0000-4000-8000-000000000003"
	deletedAlbumItemID   = "ca320000-0000-4000-8000-000000000003"

	diaryObjectID = "da110000-0000-4000-8000-000000000001"
	diaryEntryID  = "da120000-0000-4000-8000-000000000001"

	auditLogID       = "adad1111-1111-4111-8111-111111111111"
	androidReleaseID = "ea110000-0000-4000-8000-000000000001"
	iosReleaseID     = "ea120000-0000-4000-8000-000000000002"

	pgServerID = "srv_pg_migration_test"
)

const (
	deletedCareRecordDeletedAt  = "2026-06-04T00:00:00.000Z"
	deletedAlbumItemDeletedAt   = "2026-06-06T00:00:00.000Z"
	deletedAlbumObjectDeletedAt = "2026-06-07T01:02:03.456Z"
	diaryEntryDeletedAt         = "2026-06-08T02:03:04.567Z"
)
