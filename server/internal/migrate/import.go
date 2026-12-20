package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/repo"
)

const (
	defaultBatchSize   = 500
	maxBatchSize       = 1000
	orphanRestoreBatch = 200
)

// Import loads an archive into an empty target.
func Import(ctx context.Context, opts Options) (*Report, error) {
	started := time.Now()
	opts.Identity = normalizeProfile(opts.Identity, "keep")
	opts.Secrets = normalizeProfile(opts.Secrets, "keep")
	if opts.Identity != "keep" && opts.Identity != "adopt" {
		return nil, fmt.Errorf("%w: invalid --identity %q", ErrUsage, opts.Identity)
	}
	if opts.Secrets != "keep" && opts.Secrets != "strip" {
		return nil, fmt.Errorf("%w: invalid --secrets %q", ErrUsage, opts.Secrets)
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = defaultBatchSize
	}
	if opts.BatchSize > maxBatchSize {
		// SQLite's default SQLITE_MAX_VARIABLE_NUMBER is 32766; column_count ×
		// rows per statement must stay under it. The widest table has 31
		// columns, so 1000 rows = 31000 bind parameters stays below the limit.
		opts.BatchSize = maxBatchSize
	}
	report := &Report{
		TargetBackend:   opts.TargetBackend,
		Archive:         opts.ArchivePath,
		Identity:        opts.Identity,
		SecretsStripped: opts.Secrets == "strip",
		Sequences:       map[string]int64{},
	}
	ar, err := openArchive(opts.ArchivePath)
	if err != nil {
		return nil, err
	}
	defer ar.Close()
	manifest := ar.Manifest()
	report.SourceBackend = manifest.SourceBackend
	report.FormatVersion = manifest.FormatVersion
	report.SchemaEpoch = manifest.SchemaEpoch

	target, err := openDB(ctx, opts.TargetBackend, opts.TargetDSN, true)
	if err != nil {
		return nil, err
	}
	defer target.Close()
	if err := ensureEmpty(ctx, target); err != nil {
		return nil, err
	}

	infos, err := discover(ctx, target)
	if err != nil {
		return nil, err
	}
	targetByName := make(map[string]tableInfo, len(infos))
	for _, ti := range infos {
		targetByName[ti.Name] = ti
	}
	archiveByName := make(map[string]Table, len(ar.Schema().Tables))
	archiveSet := make(map[string]bool, len(ar.Schema().Tables))
	for _, t := range ar.Schema().Tables {
		archiveByName[t.Name] = t
		archiveSet[t.Name] = true
		targetTable, ok := targetByName[t.Name]
		if !ok {
			return nil, fmt.Errorf("%w: target is missing table %s", ErrTargetNotReady, t.Name)
		}
		if err := checkColumnSets(t, targetTable.Table); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTargetNotReady, err)
		}
	}
	order, err := sortTables(infos, archiveSet)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTargetNotReady, err)
	}

	if target.backend == BackendSQLite {
		if _, err := target.Exec(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
			return nil, err
		}
		defer func() {
			_, _ = target.Exec(context.Background(), `PRAGMA foreign_keys = ON`)
		}()
		// A future pool change could route this Exec to a different connection;
		// read the pragma back so foreign keys cannot silently stay enforced
		// while media tombstones are loaded.
		var enabled int
		if err := target.QueryRow(ctx, `PRAGMA foreign_keys`).Scan(&enabled); err != nil {
			return nil, err
		}
		if enabled != 0 {
			return nil, fmt.Errorf("%w: sqlite foreign_keys is still enabled after PRAGMA foreign_keys=OFF", ErrTargetNotReady)
		}
	}

	tx, err := target.pool.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.Background())
		}
	}()

	// storage_objects are written as active so media tombstones pass their
	// insert validators; the archived status/deleted_at are restored after every
	// table is loaded and before verification (§5.3/§10.4). Admin orphan cleanup
	// flips orphan -> deleted without deleting child media rows, so deleted
	// tombstones must be handled too, not just orphan ones.
	var orphanIDs []string
	var deletedObjects []archivedStorageStatus
	skipped := map[string]bool{}
	for _, tt := range order {
		at := archiveByName[tt.Name]
		if seedTables[tt.Name] && at.RowCount == 0 {
			skipped[tt.Name] = true
			report.Tables = append(report.Tables, TableReport{Name: tt.Name, Archived: 0, Skipped: true})
			continue
		}
		// app_meta is instance identity (today just server_id); --identity keep
		// deliberately leaves it to the target instance (§7.3/§10.2).
		if tt.Name == "app_meta" && opts.Identity == "keep" {
			skipped[tt.Name] = true
			report.Tables = append(report.Tables, TableReport{Name: tt.Name, Archived: at.RowCount, Skipped: true})
			continue
		}
		var transform func(map[string]any) error
		if tt.Name == "storage_objects" {
			transform = func(row map[string]any) error {
				status, _ := row["status"].(string)
				if status == "" || status == "active" {
					return nil
				}
				id, _ := row["id"].(string)
				if id == "" {
					return fmt.Errorf("storage_objects row has no id")
				}
				switch status {
				case "orphan":
					orphanIDs = append(orphanIDs, id)
				case "deleted":
					deletedObjects = append(deletedObjects, archivedStorageStatus{id: id, deletedAt: row["deleted_at"]})
					// CHECK (status='deleted') = (deleted_at IS NOT NULL) requires
					// deleted_at to be NULL while the row is temporarily active.
					row["deleted_at"] = nil
				default:
					return fmt.Errorf("storage_objects row %s has unexpected status %q", id, status)
				}
				row["status"] = "active"
				return nil
			}
		}
		imported, err := insertTable(ctx, tx, target.backend, at, targetByName[tt.Name].Table, ar, opts.BatchSize, transform)
		if err != nil {
			return nil, fmt.Errorf("import table %s: %w", tt.Name, err)
		}
		report.Tables = append(report.Tables, TableReport{Name: tt.Name, Archived: at.RowCount, Imported: imported})
	}
	if err := restoreOrphanStatus(ctx, tx, orphanIDs); err != nil {
		return nil, err
	}
	if err := restoreDeletedStatuses(ctx, tx, target.backend, deletedObjects); err != nil {
		return nil, err
	}
	for _, name := range sequenceNames {
		if value, ok := ar.Sequences()[name]; ok {
			report.Sequences[name] = value
		}
	}
	for _, name := range sequenceNames {
		if err := writeSequence(ctx, tx, target.backend, name, report.Sequences[name]); err != nil {
			return nil, err
		}
	}
	// --drop-media archives must leave no dangling media reference behind (§11).
	if !manifest.IncludesMedia {
		if err := mediaDereferenceCheck(ctx, tx, target.backend); err != nil {
			return nil, err
		}
	}
	// Verify against the archive before scrubbing secrets: --secrets strip
	// intentionally changes these rows, so it must run after the checksum
	// comparison and still inside the same transaction.
	if err := verify(ctx, tx, target.backend, ar.Schema(), skipped, report); err != nil {
		return nil, err
	}
	if err := applyProfiles(ctx, tx, opts); err != nil {
		return nil, err
	}

	if target.backend == BackendSQLite {
		if err := sqlitePostChecks(ctx, tx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	committed = true
	report.Verified = true
	report.DroppedTables = droppedTableNames(ar.Schema())
	report.DurationMS = time.Since(started).Milliseconds()

	// The import is committed from here on; a cleanup failure must not be
	// reported as "nothing imported" (§12). Return the report with the error.
	if target.backend == BackendSQLite {
		if _, err := target.Exec(ctx, `PRAGMA foreign_keys = ON`); err != nil {
			return report, fmt.Errorf("import committed but re-enabling sqlite foreign_keys failed: %w", err)
		}
	}
	if err := writeReport(opts.ReportPath, report); err != nil {
		return report, fmt.Errorf("import committed but writing report failed: %w", err)
	}
	return report, nil
}

func normalizeProfile(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func ensureEmpty(ctx context.Context, d *db) error {
	var families, admins int64
	if err := d.QueryRow(ctx, `SELECT count(*) FROM families`).Scan(&families); err != nil {
		return err
	}
	if err := d.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&admins); err != nil {
		return err
	}
	if families != 0 || admins != 0 {
		return fmt.Errorf("%w: target has families=%d admin_users=%d; v1 import requires an empty target", ErrTargetNotReady, families, admins)
	}
	return nil
}

func checkColumnSets(archive, target Table) error {
	seen := make(map[string]bool, len(target.Columns))
	for _, c := range target.Columns {
		seen[c.Name] = true
	}
	if len(seen) != len(archive.Columns) {
		return fmt.Errorf("table %s column count differs: archive=%d target=%d", archive.Name, len(archive.Columns), len(seen))
	}
	for _, c := range archive.Columns {
		if !seen[c.Name] {
			return fmt.Errorf("table %s: target is missing column %s", archive.Name, c.Name)
		}
	}
	return nil
}

func insertTable(ctx context.Context, tx repo.Tx, backend Backend, archiveTable, targetTable Table, ar *Reader, batchSize int, transform func(map[string]any) error) (int64, error) {
	targetCols := make(map[string]Column, len(targetTable.Columns))
	for _, c := range targetTable.Columns {
		targetCols[c.Name] = c
	}
	// Seed tables already contain target-generated rows. Delete them first:
	// an UPDATE would fire the updated_at trigger and break checksum
	// verification, while a plain INSERT preserves the archived timestamps.
	if seedTables[archiveTable.Name] && archiveTable.RowCount > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM `+quoteIdent(archiveTable.Name)); err != nil {
			return 0, err
		}
	}
	var imported int64
	var args []any
	batchRows := 0
	flush := func() error {
		if batchRows == 0 {
			return nil
		}
		sql := insertBatchSQL(archiveTable, batchRows)
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
		imported += int64(batchRows)
		args = args[:0]
		batchRows = 0
		return nil
	}
	err := ar.ForEachRow(archiveTable.Name, func(row map[string]any) error {
		if transform != nil {
			if err := transform(row); err != nil {
				return err
			}
		}
		for _, col := range archiveTable.Columns {
			tc, ok := targetCols[col.Name]
			if !ok {
				return fmt.Errorf("target column %s.%s missing", targetTable.Name, col.Name)
			}
			v := row[col.Name]
			// A JSON literal null in a NOT NULL json column is imported as the
			// JSON null rather than SQL NULL (§9.2). Native PG arrays
			// (KindJSONArray) are not affected.
			if v == nil && tc.Kind == KindJSON && !tc.Nullable {
				if backend == BackendPostgres {
					args = append(args, json.RawMessage("null"))
				} else {
					args = append(args, "null")
				}
				continue
			}
			arg, err := encodeValue(backend, tc.Kind, tc.udt, v)
			if err != nil {
				return fmt.Errorf("%s.%s: %w", archiveTable.Name, col.Name, err)
			}
			args = append(args, arg)
		}
		batchRows++
		if batchRows >= batchSize {
			return flush()
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if err := flush(); err != nil {
		return 0, err
	}
	return imported, nil
}

func insertBatchSQL(table Table, rows int) string {
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(quoteIdent(table.Name))
	b.WriteString(" (")
	cols := table.ColumnNames()
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(quoteIdent(c))
	}
	b.WriteString(") VALUES ")
	n := 1
	for r := 0; r < rows; r++ {
		if r > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(")
		for c := range cols {
			if c > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "$%d", n)
			n++
		}
		b.WriteString(")")
	}
	return b.String()
}

// archivedStorageStatus records a temporarily-active storage object's original
// deleted tombstone so import can restore it before verification.
type archivedStorageStatus struct {
	id        string
	deletedAt any
}

// restoreOrphanStatus flips the temporarily-active storage objects back to
// their archived orphan status in bounded batches.
func restoreOrphanStatus(ctx context.Context, tx repo.Tx, ids []string) error {
	for start := 0; start < len(ids); start += orphanRestoreBatch {
		end := start + orphanRestoreBatch
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, id := range chunk {
			placeholders[i] = fmt.Sprintf("$%d", i+1)
			args[i] = id
		}
		// id::text compares text on PostgreSQL and is stripped to a plain id
		// comparison by the SQLite shim's cast rewrite.
		sql := `UPDATE storage_objects SET status = 'orphan' WHERE id::text IN (` + strings.Join(placeholders, ", ") + `)`
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return fmt.Errorf("restore storage object orphan status: %w", err)
		}
	}
	return nil
}

// restoreDeletedStatuses flips temporarily-active storage objects back to their
// archived deleted tombstone, including the engine-encoded deleted_at value.
func restoreDeletedStatuses(ctx context.Context, tx repo.Tx, backend Backend, rows []archivedStorageStatus) error {
	for _, row := range rows {
		arg, err := encodeValue(backend, KindTimestamp, "", row.deletedAt)
		if err != nil {
			return fmt.Errorf("restore storage object %s deleted_at: %w", row.id, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE storage_objects SET status = 'deleted', deleted_at = $2 WHERE id::text = $1`, row.id, arg); err != nil {
			return fmt.Errorf("restore storage object %s deleted status: %w", row.id, err)
		}
	}
	return nil
}

// mediaDereferenceCheck asserts that a --drop-media import left no dangling
// media references (§11.5).
func mediaDereferenceCheck(ctx context.Context, tx repo.Tx, backend Backend) error {
	albumViolation := `cardinality(album_refs) <> 0`
	if backend == BackendSQLite {
		albumViolation = `json_array_length(album_refs) <> 0`
	}
	checks := []struct {
		name string
		sql  string
	}{
		{"storage_objects", `SELECT count(*) FROM storage_objects`},
		{"babies.avatar_object_id", `SELECT count(*) FROM babies WHERE avatar_object_id IS NOT NULL`},
		{"app_releases.storage_object_id", `SELECT count(*) FROM app_releases WHERE storage_object_id IS NOT NULL`},
		{"growth_diary_entries.album_refs", `SELECT count(*) FROM growth_diary_entries WHERE ` + albumViolation},
	}
	for _, c := range checks {
		var n int64
		if err := tx.QueryRow(ctx, c.sql).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("%w: --drop-media import left %d row(s) in %s", ErrVerifyFailed, n, c.name)
		}
	}
	return nil
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func verify(ctx context.Context, tx repo.Tx, backend Backend, schema Schema, skipped map[string]bool, report *Report) error {
	index := map[string]int{}
	for i, tr := range report.Tables {
		index[tr.Name] = i
	}
	for _, table := range schema.Tables {
		if skipped[table.Name] {
			continue
		}
		var count int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+quoteIdent(table.Name)).Scan(&count); err != nil {
			return err
		}
		if count != table.RowCount {
			return fmt.Errorf("%w: %s has %d rows, archive has %d", ErrVerifyFailed, table.Name, count, table.RowCount)
		}
		h := sha256.New()
		enc := json.NewEncoder(h)
		if err := scanRows(ctx, tx, backend, table, func(row map[string]any) error {
			return enc.Encode(row)
		}); err != nil {
			return err
		}
		got := hex.EncodeToString(h.Sum(nil))
		if got != table.SHA256 {
			return fmt.Errorf("%w: %s checksum %s, archive %s", ErrVerifyFailed, table.Name, got, table.SHA256)
		}
		if i, ok := index[table.Name]; ok {
			report.Tables[i].Verified = true
		}
	}
	return nil
}

func droppedTableNames(schema Schema) []string {
	included := map[string]bool{}
	for _, t := range schema.Tables {
		included[t.Name] = true
	}
	var out []string
	for name := range dropMediaTables {
		if !included[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func sqlitePostChecks(ctx context.Context, d repo.Tx) error {
	var status string
	if err := d.QueryRow(ctx, `PRAGMA integrity_check`).Scan(&status); err != nil {
		return err
	}
	if status != "ok" {
		return fmt.Errorf("%w: sqlite integrity_check = %q", ErrVerifyFailed, status)
	}
	rows, err := d.Query(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return fmt.Errorf("%w: sqlite foreign_key_check reported a violation", ErrVerifyFailed)
	}
	return rows.Err()
}
