package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Export writes a canonical archive from the source backend.
func Export(ctx context.Context, opts Options) (*Manifest, error) {
	if opts.ArchivePath == "" {
		return nil, fmt.Errorf("%w: --out is required", ErrUsage)
	}
	src, err := openDB(ctx, opts.SourceBackend, opts.SourceDSN, false)
	if err != nil {
		return nil, err
	}
	defer src.Close()

	infos, err := discover(ctx, src)
	if err != nil {
		return nil, err
	}
	present := make(map[string]bool, len(infos))
	for _, ti := range infos {
		if !tableSet[ti.Name] {
			return nil, fmt.Errorf("%w: source contains unregistered table %q; add it to the table registry before migrating", ErrArchiveInvalid, ti.Name)
		}
		present[ti.Name] = true
	}
	if src.backend == BackendSQLite && !present["sequences"] {
		return nil, fmt.Errorf("%w: source is missing table sequences", ErrArchiveInvalid)
	}
	include := includedTables(opts.DropMedia)
	var missing []string
	for name := range include {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("%w: source is missing tables %s; schema_epoch %d requires every V1.3 table", ErrArchiveInvalid, strings.Join(missing, ", "), SchemaEpoch)
	}
	tables, err := sortTables(infos, include)
	if err != nil {
		return nil, err
	}

	// SQLite has one connection per pool, so anything on src.pool must run
	// before the read transaction takes that connection.
	sourceSchemaVersion := src.pool.CurrentMigrationVersion(ctx)

	// Read every table and metadata value from one snapshot so the archive is
	// internally consistent. Discovery may use the plain pool.
	readTx, err := src.BeginRead(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = readTx.Rollback(context.Background()) }()
	// Capture the snapshot instant before scanning: all rows below are read
	// through readTx, so this is the point the export logically observes.
	snapshotAt := time.Now().UTC().Format(timeLayout)

	// Photos attached to a deleted care record cannot be re-inserted on either
	// backend: the target BEFORE INSERT validator requires the parent record to
	// be active, and there is no schema-preserving way to insert them first and
	// tombstone the parent afterwards (§5.3). Preload the deleted set from the
	// same snapshot and drop those photo rows below.
	deletedCareRecords, err := readDeletedCareRecordIDs(ctx, readTx, src.backend)
	if err != nil {
		return nil, err
	}

	w, err := createArchive(opts.ArchivePath)
	if err != nil {
		return nil, err
	}
	for _, table := range tables {
		_, err := w.writeTable(table, func(emit func(map[string]any) error) error {
			return scanRows(ctx, readTx, src.backend, table, func(row map[string]any) error {
				row, err := applyExportFixes(table.Name, row)
				if err != nil {
					return err
				}
				if opts.DropMedia {
					var keep bool
					keep, row = applyDropMedia(table.Name, row)
					if !keep {
						return nil
					}
				}
				if !keepCareRecordPhoto(table.Name, row, deletedCareRecords) {
					return nil
				}
				return emit(row)
			})
		})
		if err != nil {
			w.abort()
			return nil, fmt.Errorf("export table %s: %w", table.Name, err)
		}
	}

	seqs, err := readSequences(ctx, readTx, src.backend)
	if err != nil {
		w.abort()
		return nil, err
	}
	serverID, err := readAppMeta(ctx, readTx, "server_id")
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		w.abort()
		return nil, fmt.Errorf("read server_id: %w", err)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		serverID = ""
	}
	sqliteVersion := ""
	if src.backend == BackendSQLite {
		_ = readTx.QueryRow(ctx, `SELECT sqlite_version()`).Scan(&sqliteVersion)
	}
	sensitive, err := hasSensitiveCiphertext(ctx, readTx)
	if err != nil {
		w.abort()
		return nil, err
	}
	manifest := Manifest{
		SourceSchemaVersion:         sourceSchemaVersion,
		AppVersion:                  opts.AppVersion,
		SourceBackend:               opts.SourceBackend,
		SourceSQLiteVersion:         sqliteVersion,
		ServerID:                    serverID,
		SnapshotAt:                  snapshotAt,
		IncludesMedia:               !opts.DropMedia,
		IncludesSecretKeys:          false,
		ContainsSensitiveCiphertext: sensitive,
	}
	finalized, err := w.finish(seqs, manifest)
	if err != nil {
		w.abort()
		return nil, err
	}
	return &finalized, nil
}

// applyExportFixes canonicalizes rows whose stored value depends on the engine.
func applyExportFixes(table string, row map[string]any) (map[string]any, error) {
	if table != "baby_album_items" {
		return row, nil
	}
	// Only a row that actually carries a NULL taken_month needs derivation.
	v, ok := row["taken_month"]
	if !ok || v != nil {
		return row, nil
	}
	takenAt, ok := row["taken_at"]
	if !ok || takenAt == nil {
		return row, nil
	}
	month, err := deriveTakenMonth(row)
	if err != nil {
		return nil, fmt.Errorf("baby_album_items.taken_month: %w", err)
	}
	row["taken_month"] = month
	return row, nil
}

func deriveTakenMonth(row map[string]any) (string, error) {
	ts, err := toTime(row["taken_at"])
	if err != nil {
		return "", err
	}
	var offset int64
	switch v := row["taken_offset_minutes"].(type) {
	case int64:
		offset = v
	case float64:
		offset = int64(v)
	case json.Number:
		offset, _ = v.Int64()
	}
	return ts.Add(time.Duration(offset) * time.Minute).UTC().Format("2006-01"), nil
}

func applyDropMedia(table string, row map[string]any) (bool, map[string]any) {
	switch table {
	case "babies":
		if _, ok := row["avatar_object_id"]; ok {
			row["avatar_object_id"] = nil
		}
	case "growth_diary_entries":
		if _, ok := row["album_refs"]; ok {
			row["album_refs"] = []any{}
		}
	case "app_releases":
		if row["storage_object_id"] != nil {
			return false, nil
		}
	}
	return true, row
}

// readDeletedCareRecordIDs returns the canonical lowercase IDs of soft-deleted
// care records in the export snapshot.
func readDeletedCareRecordIDs(ctx context.Context, q rowQuerier, backend Backend) (map[string]bool, error) {
	predicate := "is_deleted = 1"
	selectID := "id"
	if backend == BackendPostgres {
		predicate = "is_deleted = TRUE"
		selectID = "id::text"
	}
	rows, err := q.Query(ctx, `SELECT `+selectID+` FROM care_records WHERE `+predicate)
	if err != nil {
		return nil, fmt.Errorf("read deleted care records: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[strings.ToLower(id)] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// keepCareRecordPhoto reports whether a source row should be archived. Photo
// rows whose parent care record is a tombstone are excluded (§5.3).
func keepCareRecordPhoto(table string, row map[string]any, deleted map[string]bool) bool {
	if table != "care_record_photos" || len(deleted) == 0 {
		return true
	}
	id, _ := row["record_id"].(string)
	if id == "" {
		return true
	}
	return !deleted[strings.ToLower(id)]
}

func readAppMeta(ctx context.Context, q rowReader, key string) (string, error) {
	var value string
	err := q.QueryRow(ctx, `SELECT value FROM app_meta WHERE key = $1`, key).Scan(&value)
	return value, err
}

func hasSensitiveCiphertext(ctx context.Context, q rowReader) (bool, error) {
	var n int64
	err := q.QueryRow(ctx, `
		SELECT CASE WHEN EXISTS (SELECT 1 FROM admin_users WHERE twofa_secret_enc IS NOT NULL AND twofa_secret_enc <> '')
		             OR EXISTS (SELECT 1 FROM db_connection_configs WHERE password_enc IS NOT NULL AND password_enc <> '')
		             OR EXISTS (SELECT 1 FROM storage_configs WHERE (secret_key_enc IS NOT NULL AND secret_key_enc <> '') OR (access_key IS NOT NULL AND access_key <> ''))
		            THEN 1 ELSE 0 END`).Scan(&n)
	if err != nil {
		return false, err
	}
	if n != 0 {
		return true, nil
	}
	rows, err := q.Query(ctx, `SELECT CAST(value AS TEXT) FROM platform_settings WHERE key IN ('messaging.smtp_config', 'messaging.sms_config')`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		var cfg map[string]any
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			continue
		}
		for _, key := range []string{"password_enc", "access_key_secret_enc"} {
			if s, ok := cfg[key].(string); ok && strings.TrimSpace(s) != "" {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}
