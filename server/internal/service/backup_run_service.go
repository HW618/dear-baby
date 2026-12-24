package service

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

// activeRunTracker remembers job IDs currently owned by this process so the
// interrupted-job recovery pass can distinguish a live job from a row left
// behind by a crash or restart.
type activeRunTracker struct {
	mu  sync.Mutex
	ids map[string]struct{}
}

func (t *activeRunTracker) add(id string) {
	if id == "" {
		return
	}
	t.mu.Lock()
	if t.ids == nil {
		t.ids = map[string]struct{}{}
	}
	t.ids[id] = struct{}{}
	t.mu.Unlock()
}

func (t *activeRunTracker) remove(id string) {
	t.mu.Lock()
	delete(t.ids, id)
	t.mu.Unlock()
}

func (t *activeRunTracker) has(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.ids[id]
	return ok
}

const (
	interruptedJobMessage     = "服务重启或异常退出，任务已中断"
	backupJobCreateLockKey    = int64(7_260_091_102)
	backupExportCreateLockKey = int64(7_260_091_101)
)

// RecoverInterruptedBackupJobs marks persisted running jobs that are not owned
// by this process as failed. It is called once at startup and on every
// maintenance tick, so a crash cannot leave a stale row blocking future
// backups, media syncs or exports forever.
func (s *AdminService) RecoverInterruptedBackupJobs(ctx context.Context) {
	s.recoverInterruptedBackupJobs(ctx)
}

func (s *AdminService) recoverInterruptedBackupJobs(ctx context.Context) {
	now := time.Now().UTC()
	recover := func(query string, tracker *activeRunTracker, update string) {
		rows, err := s.pg.Pool.Query(ctx, query)
		if err != nil {
			return
		}
		ids := []string{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err == nil && !tracker.has(id) {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			_, _ = s.pg.Pool.Exec(ctx, update, id, interruptedJobMessage, now)
		}
	}
	recover(`SELECT CAST(id AS TEXT) FROM backup_jobs WHERE status = 'running'`,
		&s.activeBackupJobs,
		`UPDATE backup_jobs SET status='failed', error_message=$2, completed_at=$3
		 WHERE id=$1 AND status='running'`)
	recover(`SELECT CAST(id AS TEXT) FROM backup_media_runs WHERE status = 'running'`,
		&s.activeMediaRuns,
		`UPDATE backup_media_runs SET status='failed', error_message=$2, completed_at=$3
		 WHERE id=$1 AND status='running'`)
	recover(`SELECT CAST(id AS TEXT) FROM backup_export_jobs WHERE status IN ('queued','running')`,
		&s.activeExportJobs,
		`UPDATE backup_export_jobs SET status='failed', error_message=$2, completed_at=$3
		 WHERE id=$1 AND status IN ('queued','running')`)
}

var shanghaiLocation = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Local
	}
	return loc
}()

func archiveTimestamp(t time.Time) string {
	return t.In(shanghaiLocation).Format("20060102-150405")
}

// dumpDatabaseToFile produces a consistent database dump file (SQLite online
// backup or pg_dump stream) inside dir. The caller removes the file.
func (s *AdminService) dumpDatabaseToFile(ctx context.Context, backend, dir string) (string, string, error) {
	switch backend {
	case "sqlite":
		dump := filepath.Join(dir, "database.db")
		if err := s.pg.SQLiteBackup(ctx, dump); err != nil {
			return "", "", fmt.Errorf("sqlite backup failed: %w", err)
		}
		return dump, "database.db", nil
	case "postgres":
		dump := filepath.Join(dir, "database.sql")
		fh, err := os.OpenFile(dump, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return "", "", err
		}
		cmd := exec.CommandContext(ctx, "pg_dump", "--no-owner", "--no-privileges")
		cmd.Env = append(os.Environ(),
			"PGHOST="+s.cfg.PostgresHost,
			fmt.Sprintf("PGPORT=%d", s.cfg.PostgresPort),
			"PGDATABASE="+s.cfg.PostgresDB,
			"PGUSER="+s.cfg.PostgresUser,
			"PGPASSWORD="+s.cfg.PostgresPassword,
		)
		cmd.Stdout = fh
		runErr := cmd.Run()
		_ = fh.Close()
		if runErr != nil {
			return "", "", fmt.Errorf("pg_dump failed: %w", runErr)
		}
		return dump, "database.sql", nil
	default:
		return "", "", fmt.Errorf("unsupported database backend %q", backend)
	}
}

// buildEncryptedDBConfigArchive builds the inner tar.gz (database dump +
// full config.json + manifest, plus the S3 object manifest when applicable)
// in a temp file and encrypts it into a V1.5 container temp file. The caller
// owns removal of the returned .enc temp file.
func (s *AdminService) buildEncryptedDBConfigArchive(ctx context.Context, derivedKey []byte, keyID string) (string, error) {
	dataDir := s.cfg.DataDir
	if strings.TrimSpace(dataDir) == "" {
		dataDir = os.TempDir()
	}
	workDir, err := os.MkdirTemp(dataDir, "backup-stage-*")
	if err != nil {
		workDir, err = os.MkdirTemp("", "backup-stage-*")
		if err != nil {
			return "", err
		}
	}
	defer os.RemoveAll(workDir)

	databaseBackend := nonEmptyString(s.cfg.DatabaseBackend, "postgres")
	storageBackend := nonEmptyString(s.cfg.StorageBackend, "s3")
	dumpPath, dumpName, err := s.dumpDatabaseToFile(ctx, databaseBackend, workDir)
	if err != nil {
		return "", err
	}
	plainPath := filepath.Join(workDir, "db-config.tar.gz")
	fh, err := os.OpenFile(plainPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	gz := gzip.NewWriter(fh)
	tw := tar.NewWriter(gz)
	cleanupOnErr := func(err error) (string, error) {
		_ = tw.Close()
		_ = gz.Close()
		_ = fh.Close()
		return "", err
	}
	if err := addTarFile(tw, dumpPath, dumpName); err != nil {
		return cleanupOnErr(err)
	}
	// Full server configuration (V1.5 §4.2): the archive is encrypted, so
	// including config.json and sensitive settings is required for restore.
	configBytes, err := s.effectiveConfigJSON()
	if err != nil {
		return cleanupOnErr(err)
	}
	if err := addTarBytes(tw, "config.json", configBytes); err != nil {
		return cleanupOnErr(err)
	}
	manifest := map[string]any{
		"schema_version":   2,
		"server_id":        s.serverID(),
		"created_at":       time.Now().UTC().Format(time.RFC3339),
		"database_backend": databaseBackend,
		"storage_backend":  storageBackend,
		"includes_secrets": true,
		"key_id":           keyID,
	}
	rawManifest, _ := json.MarshalIndent(manifest, "", "  ")
	if err := addTarBytes(tw, "manifest.json", rawManifest); err != nil {
		return cleanupOnErr(err)
	}
	if storageBackend == "s3" {
		objects, err := s.listActiveStorageObjectMeta(ctx)
		if err != nil {
			return cleanupOnErr(err)
		}
		rawObjects, _ := json.MarshalIndent(objects, "", "  ")
		if err := addTarBytes(tw, "object-manifest.json", rawObjects); err != nil {
			return cleanupOnErr(err)
		}
	}
	if err := tw.Close(); err != nil {
		return cleanupOnErr(err)
	}
	if err := gz.Close(); err != nil {
		return cleanupOnErr(err)
	}
	if err := fh.Sync(); err != nil {
		return cleanupOnErr(err)
	}
	_ = fh.Close()

	// The encrypted artifact lives outside workDir so the deferred cleanup
	// of plaintext staging cannot delete it; the caller removes it.
	encFH, err := os.CreateTemp("", "dearbaby-db-config-*.tar.gz.enc")
	if err != nil {
		return "", err
	}
	encPath := encFH.Name()
	plainFH, err := os.Open(plainPath)
	if err != nil {
		_ = encFH.Close()
		_ = os.Remove(encPath)
		return "", err
	}
	header := backupContainerHeader{
		Version:   1,
		KeyID:     keyID,
		ServerID:  s.serverID(),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	encErr := writeEncryptedContainer(encFH, plainFH, derivedKey, header)
	_ = plainFH.Close()
	if encErr != nil {
		_ = encFH.Close()
		_ = os.Remove(encPath)
		return "", encErr
	}
	if err := encFH.Close(); err != nil {
		_ = os.Remove(encPath)
		return "", err
	}
	return encPath, nil
}

func (s *AdminService) effectiveConfigJSON() ([]byte, error) {
	if s.cfg.ConfigPath != "" {
		if raw, err := os.ReadFile(s.cfg.ConfigPath); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	if s.runtime != nil {
		return json.MarshalIndent(s.runtime, "", "  ")
	}
	return []byte("{}\n"), nil
}

type storageObjectMeta struct {
	ID           string  `json:"id"`
	Purpose      string  `json:"purpose"`
	Bucket       string  `json:"bucket"`
	ObjectKey    string  `json:"object_key"`
	SizeBytes    int64   `json:"size_bytes"`
	ContentHash  *string `json:"content_hash"`
	ArchiveMonth string  `json:"archive_month"`
	Status       string  `json:"status"`
}

func (s *AdminService) listActiveStorageObjectMeta(ctx context.Context) ([]storageObjectMeta, error) {
	rows, err := s.pg.Pool.Query(ctx, `
		SELECT id, purpose, bucket, object_key, size_bytes, content_hash, COALESCE(archive_month,''), status
		FROM storage_objects WHERE status = 'active' ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []storageObjectMeta{}
	for rows.Next() {
		var m storageObjectMeta
		if err := rows.Scan(&m.ID, &m.Purpose, &m.Bucket, &m.ObjectKey, &m.SizeBytes, &m.ContentHash, &m.ArchiveMonth, &m.Status); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// webDAVClientFor builds a destination client with decrypted credentials.
func (s *AdminService) webDAVClientFor(row backupConfigRow) (*webDAVClient, error) {
	password, err := s.decryptSetting(row.WebDAVPasswordEnc, webDAVPasswordAAD)
	if err != nil {
		return nil, err
	}
	return newWebDAVClient(row.WebDAVURL, row.WebDAVUsername, password, row.WebDAVSkipTLS)
}

// writeArchiveToDestination publishes encPath as filename under the
// configured db-config path, atomically (temp name + rename/MOVE). It
// returns the stored reference (local absolute path or WebDAV sub-path).
func (s *AdminService) writeArchiveToDestination(ctx context.Context, row backupConfigRow, client *webDAVClient, encPath, filename string) (string, int64, error) {
	info, err := os.Stat(encPath)
	if err != nil {
		return "", 0, err
	}
	if row.DestinationType == domain.BackupDestinationWebDAV {
		if client == nil {
			client, err = s.webDAVClientFor(row)
			if err != nil {
				return "", 0, err
			}
		}
		if err := client.MkdirAll(ctx, row.DBConfigPath); err != nil {
			return "", 0, err
		}
		tmpSub := path.Join(row.DBConfigPath, "."+filename+".tmp")
		finalSub := path.Join(row.DBConfigPath, filename)
		fh, err := os.Open(encPath)
		if err != nil {
			return "", 0, err
		}
		defer fh.Close()
		if err := client.Put(ctx, tmpSub, fh, info.Size()); err != nil {
			return "", 0, err
		}
		if err := client.Move(ctx, tmpSub, finalSub); err != nil {
			return "", 0, err
		}
		return finalSub, info.Size(), nil
	}
	if err := os.MkdirAll(row.DBConfigPath, 0o700); err != nil {
		return "", 0, err
	}
	finalPath := filepath.Join(row.DBConfigPath, filename)
	tmpPath := filepath.Join(row.DBConfigPath, "."+filename+".tmp")
	if err := copyFile(encPath, tmpPath); err != nil {
		return "", 0, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	return finalPath, info.Size(), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// deleteBackupArchiveRef removes an archive object from its destination.
func (s *AdminService) deleteBackupArchiveRef(ctx context.Context, destinationType, ref string) error {
	if destinationType == domain.BackupDestinationWebDAV {
		row, err := s.loadBackupConfig(ctx)
		if err != nil {
			return err
		}
		client, err := s.webDAVClientFor(row)
		if err != nil {
			return err
		}
		return client.Delete(ctx, ref)
	}
	if err := os.Remove(ref); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// createBackupInternal executes one V1.5 backup: encrypted db-config archive
// first, then (local storage + includeMedia) incremental media sync. Archive
// success with media failures yields status "partial".
func (s *AdminService) createBackupInternal(ctx context.Context, actor *domain.AdminPrincipal, includeMedia bool, trigger string) (BackupJob, error) {
	s.recoverInterruptedBackupJobs(ctx)
	databaseBackend := nonEmptyString(s.cfg.DatabaseBackend, "postgres")
	storageBackend := nonEmptyString(s.cfg.StorageBackend, "s3")
	if databaseBackend == "postgres" {
		if _, err := exec.LookPath("pg_dump"); err != nil {
			return BackupJob{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable,
				"宿主机缺少 pg_dump，无法创建 PostgreSQL 备份", map[string]any{"backend": "database", "missing_tool": "pg_dump"})
		}
	}
	derivedKey, keyID, _, configured, err := s.loadBackupKey(ctx)
	if err != nil {
		return BackupJob{}, err
	}
	if !configured {
		return BackupJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupKeyNotConfigured, "尚未设置备份加密密钥，请先在备份与恢复页设置密钥")
	}
	row, err := s.loadBackupConfig(ctx)
	if err != nil {
		return BackupJob{}, err
	}
	if ready, reason := backupDestinationReady(row); !ready {
		return BackupJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupDestinationNotReady, "备份目的地未就绪："+reason)
	}
	now := time.Now().UTC()
	job := BackupJob{
		ID: uuid.NewString(), DatabaseBackend: databaseBackend, StorageBackend: storageBackend,
		IncludesSecrets: true, Status: "running", StartedAt: now,
	}
	if trigger == "scheduled" {
		job.BackupType = "full"
	} else {
		job.BackupType = "manual"
	}
	job.IncludeMedia = includeMedia && storageBackend == "local"
	filename := "db-config-" + archiveTimestamp(now) + ".tar.gz.enc"
	job.ArchiveFilename = &filename
	job.KeyID = &keyID
	job.DestinationType = &row.DestinationType
	var client *webDAVClient
	if row.DestinationType == domain.BackupDestinationWebDAV {
		client, err = s.webDAVClientFor(row)
		if err != nil {
			return BackupJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupDestinationNotReady, "WebDAV 目的地凭据不可用")
		}
		job.ArchivePath = path.Join(row.DBConfigPath, filename)
	} else {
		job.ArchivePath = filepath.Join(row.DBConfigPath, filename)
	}
	var createdBy *string
	if actor != nil && strings.TrimSpace(actor.AdminID) != "" {
		createdBy = &actor.AdminID
	}
	s.activeBackupJobs.add(job.ID)
	defer s.activeBackupJobs.remove(job.ID)
	locked, lockErr := s.pg.WithAdvisoryLock(ctx, backupJobCreateLockKey, func(lockCtx context.Context) error {
		var running int
		if err := s.pg.Pool.QueryRow(lockCtx, `SELECT count(*)::int FROM backup_jobs WHERE status = 'running'`).Scan(&running); err != nil {
			return err
		}
		if running > 0 {
			return domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupInProgress, "已有备份任务正在运行")
		}
		_, err := s.pg.Pool.Exec(lockCtx, `
			INSERT INTO backup_jobs (id, backup_type, database_backend, storage_backend, include_media,
				archive_path, archive_filename, key_id, destination_type, status, created_by, started_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'running',$10,$11)
		`, job.ID, job.BackupType, job.DatabaseBackend, job.StorageBackend, job.IncludeMedia,
			job.ArchivePath, job.ArchiveFilename, job.KeyID, job.DestinationType, createdBy, job.StartedAt)
		return err
	})
	if lockErr != nil {
		return BackupJob{}, lockErr
	}
	if !locked {
		return BackupJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupInProgress, "已有备份任务正在运行")
	}

	started := time.Now()
	encPath, buildErr := s.buildEncryptedDBConfigArchive(ctx, derivedKey, keyID)
	if buildErr == nil {
		defer os.Remove(encPath)
		if sum, herr := fileSHA(encPath); herr == nil {
			job.ManifestSHA256 = sum
		}
		_, size, werr := s.writeArchiveToDestination(ctx, row, client, encPath, filename)
		if werr != nil {
			buildErr = werr
		} else {
			job.SizeBytes = size
		}
	}
	duration := int(time.Since(started).Milliseconds())
	finished := time.Now().UTC()
	job.DurationMs = duration
	job.CompletedAt = &finished

	var archiveErr error
	status := "success"
	if buildErr != nil {
		archiveErr = buildErr
		status = "failed"
		msg := sanitizeBackupError(buildErr)
		job.ErrorMessage = &msg
	}
	// Media incremental sync (local only) runs after the archive commits.
	if archiveErr == nil && job.IncludeMedia {
		run, merr := s.runMediaSyncInternal(ctx, trigger, createdBy, nil)
		if merr != nil {
			status = "partial"
			msg := "媒体同步失败：" + sanitizeBackupError(merr)
			job.ErrorMessage = &msg
		} else {
			job.MediaAdded = run.AddedCount
			job.MediaChanged = run.ChangedCount
			job.MediaSkipped = run.SkippedCount
			job.MediaFailed = run.FailedCount
			if run.FailedCount > 0 {
				status = "partial"
			}
		}
	}
	job.Status = status
	_, _ = s.pg.Pool.Exec(ctx, `
		UPDATE backup_jobs SET status=$2, error_message=$3, size_bytes=$4, duration_ms=$5,
			completed_at=$6, media_added=$7, media_changed=$8, media_skipped=$9, media_failed=$10,
			manifest_sha256 = NULLIF($11,'')
		WHERE id=$1
	`, job.ID, job.Status, job.ErrorMessage, job.SizeBytes, job.DurationMs, job.CompletedAt,
		job.MediaAdded, job.MediaChanged, job.MediaSkipped, job.MediaFailed, job.ManifestSHA256)
	if status == "success" || status == "partial" {
		s.pruneBackupArchives(ctx, row.RetentionKeep)
	} else {
		s.notifyBackupFailure(ctx, "backup-job:"+job.ID, "备份失败", "数据库与配置备份生成失败，请在备份与恢复页查看详情。")
	}
	if status == "partial" {
		s.notifyBackupFailure(ctx, "backup-job:"+job.ID, "备份部分失败", "数据库与配置归档已生成，但媒体同步存在失败文件，请查看失败清单并重试。")
	}
	return job, archiveErr
}

// pruneBackupArchives enforces retention: keep the newest N archives plus
// the first archive of each remaining month; delete the rest (file + row).
func (s *AdminService) pruneBackupArchives(ctx context.Context, keep int) {
	if keep < 1 {
		keep = 14
	}
	rows, err := s.pg.Pool.Query(ctx, `
		SELECT id, archive_path, COALESCE(destination_type,''), to_char(started_at,'YYYY-MM')
		FROM backup_jobs WHERE status IN ('success','partial') ORDER BY started_at DESC
	`)
	if err != nil {
		// SQLite has no to_char; fall back to truncating the ISO timestamp.
		rows, err = s.pg.Pool.Query(ctx, `
			SELECT id, archive_path, COALESCE(destination_type,''), substr(started_at,1,7)
			FROM backup_jobs WHERE status IN ('success','partial') ORDER BY started_at DESC
		`)
		if err != nil {
			return
		}
	}
	type item struct{ id, archivePath, destType, month string }
	items := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.archivePath, &it.destType, &it.month); err == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	keptMonths := map[string]bool{}
	for i, it := range items {
		keepIt := i < keep
		if !keepIt && !keptMonths[it.month] {
			keepIt = true
		}
		if i < keep {
			keptMonths[it.month] = true
		}
		if keepIt {
			continue
		}
		_ = s.deleteBackupArchiveRef(ctx, it.destType, it.archivePath)
		_, _ = s.pg.Pool.Exec(ctx, `DELETE FROM backup_jobs WHERE id = $1`, it.id)
	}
}

// --- V1.5 media incremental sync ----------------------------------------------

// BackupMediaFailure mirrors components.schemas.BackupMediaFailure.
type BackupMediaFailure struct {
	RelativePath string `json:"relative_path"`
	StatusCode   *int   `json:"status_code"`
	Message      string `json:"message"`
}

// BackupMediaRun mirrors components.schemas.BackupMediaRun.
type BackupMediaRun struct {
	ID            string               `json:"id"`
	Status        string               `json:"status"`
	TriggerType   string               `json:"trigger_type"`
	AddedCount    int                  `json:"added_count"`
	ChangedCount  int                  `json:"changed_count"`
	SkippedCount  int                  `json:"skipped_count"`
	FailedCount   int                  `json:"failed_count"`
	UploadedBytes int64                `json:"uploaded_bytes"`
	ErrorMessage  *string              `json:"error_message"`
	Failures      []BackupMediaFailure `json:"failures,omitempty"`
	StartedAt     time.Time            `json:"started_at"`
	CompletedAt   *time.Time           `json:"completed_at"`
}

// BackupMediaSyncStatus mirrors components.schemas.BackupMediaSyncStatus.
type BackupMediaSyncStatus struct {
	StorageBackend     string          `json:"storage_backend"`
	MediaSyncAvailable bool            `json:"media_sync_available"`
	UnavailableReason  *string         `json:"unavailable_reason"`
	LatestRun          *BackupMediaRun `json:"latest_run"`
}

func (s *AdminService) storageBackend() string {
	return nonEmptyString(s.cfg.StorageBackend, "s3")
}

func (s *AdminService) mediaRoot() string {
	if strings.TrimSpace(s.cfg.LocalStorageRoot) != "" {
		return s.cfg.LocalStorageRoot
	}
	return filepath.Join(s.cfg.DataDir, "media")
}

// TriggerMediaSync starts an asynchronous incremental media sync. S3 mode is
// explicitly unavailable (§4.2): the app server never relays S3 objects.
func (s *AdminService) TriggerMediaSync(ctx context.Context, p domain.AdminPrincipal) (BackupMediaRun, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupRun) {
		return BackupMediaRun{}, domain.ErrForbidden("仅平台超管或运维可执行媒体同步")
	}
	s.recoverInterruptedBackupJobs(ctx)
	if s.storageBackend() == "s3" {
		return BackupMediaRun{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeMediaSyncS3Unavailable, "当前对象存储为 S3，媒体本体不经由应用服务器中转同步，请依赖 S3 版本/生命周期或外部备份")
	}
	// Media sync copies plaintext originals; it does not need the archive
	// encryption key (only database/config archives do).
	row, _ := s.loadBackupConfig(ctx)
	if ready, reason := backupDestinationReady(row); !ready {
		return BackupMediaRun{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupDestinationNotReady, "备份目的地未就绪："+reason)
	}
	var running int
	_ = s.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM backup_media_runs WHERE status = 'running'`).Scan(&running)
	if running > 0 {
		return BackupMediaRun{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeMediaSyncInProgress, "已有媒体同步正在运行")
	}
	runID := uuid.NewString()
	actor := p.AdminID
	s.activeMediaRuns.add(runID)
	if _, err := s.pg.Pool.Exec(ctx, `
		INSERT INTO backup_media_runs (id, status, trigger_type, created_by, started_at)
		VALUES ($1,'running','manual',$2,$3)
	`, runID, actor, time.Now().UTC()); err != nil {
		s.activeMediaRuns.remove(runID)
		return BackupMediaRun{}, err
	}
	go func() {
		defer s.activeMediaRuns.remove(runID)
		_, _ = s.runMediaSyncExisting(context.Background(), runID, nil)
	}()
	return BackupMediaRun{ID: runID, Status: "running", TriggerType: "manual", StartedAt: time.Now().UTC()}, nil
}

// RetryMediaSyncFailed re-runs only the files that failed in the latest run.
func (s *AdminService) RetryMediaSyncFailed(ctx context.Context, p domain.AdminPrincipal) (BackupMediaRun, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupRun) {
		return BackupMediaRun{}, domain.ErrForbidden("仅平台超管或运维可执行媒体同步")
	}
	s.recoverInterruptedBackupJobs(ctx)
	if s.storageBackend() == "s3" {
		return BackupMediaRun{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeMediaSyncS3Unavailable, "当前对象存储为 S3，媒体同步不可用")
	}
	latest, err := s.latestMediaRun(ctx, true)
	if err != nil || latest == nil || len(latest.Failures) == 0 {
		return BackupMediaRun{}, domain.ErrConflict(domain.ErrCodeConflict, "最近一次媒体同步没有失败文件")
	}
	only := map[string]bool{}
	for _, f := range latest.Failures {
		only[f.RelativePath] = true
	}
	var running int
	_ = s.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM backup_media_runs WHERE status = 'running'`).Scan(&running)
	if running > 0 {
		return BackupMediaRun{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeMediaSyncInProgress, "已有媒体同步正在运行")
	}
	runID := uuid.NewString()
	s.activeMediaRuns.add(runID)
	if _, err := s.pg.Pool.Exec(ctx, `
		INSERT INTO backup_media_runs (id, status, trigger_type, created_by, started_at)
		VALUES ($1,'running','retry_failed',$2,$3)
	`, runID, p.AdminID, time.Now().UTC()); err != nil {
		s.activeMediaRuns.remove(runID)
		return BackupMediaRun{}, err
	}
	go func() {
		defer s.activeMediaRuns.remove(runID)
		_, _ = s.runMediaSyncExisting(context.Background(), runID, only)
	}()
	return BackupMediaRun{ID: runID, Status: "running", TriggerType: "retry_failed", StartedAt: time.Now().UTC()}, nil
}

// GetMediaSyncStatus returns storage mode plus the latest run and failures.
func (s *AdminService) GetMediaSyncStatus(ctx context.Context, p domain.AdminPrincipal) (BackupMediaSyncStatus, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupArchiveRead) {
		return BackupMediaSyncStatus{}, domain.ErrForbidden("仅平台超管或运维可查看媒体同步状态")
	}
	out := BackupMediaSyncStatus{StorageBackend: s.storageBackend()}
	if out.StorageBackend == "s3" {
		out.MediaSyncAvailable = false
		reason := "当前对象存储为 S3 兼容后端：仅备份数据库、配置与对象元数据清单，媒体本体依赖 S3 侧版本/生命周期或外部备份。"
		out.UnavailableReason = &reason
	} else {
		out.MediaSyncAvailable = true
	}
	latest, _ := s.latestMediaRun(ctx, true)
	if latest != nil {
		out.LatestRun = latest
	}
	return out, nil
}

func (s *AdminService) latestMediaRun(ctx context.Context, withFailures bool) (*BackupMediaRun, error) {
	var run BackupMediaRun
	var errMsg *string
	var completed *time.Time
	err := s.pg.Pool.QueryRow(ctx, `
		SELECT id, status, trigger_type, added_count, changed_count, skipped_count,
		       failed_count, uploaded_bytes, error_message, started_at, completed_at
		FROM backup_media_runs ORDER BY started_at DESC LIMIT 1
	`).Scan(&run.ID, &run.Status, &run.TriggerType, &run.AddedCount, &run.ChangedCount,
		&run.SkippedCount, &run.FailedCount, &run.UploadedBytes, &errMsg, &run.StartedAt, &completed)
	if err != nil {
		return nil, err
	}
	run.ErrorMessage = errMsg
	run.CompletedAt = completed
	if withFailures {
		rows, err := s.pg.Pool.Query(ctx, `
			SELECT relative_path, status_code, message FROM backup_media_failures
			WHERE run_id = $1 ORDER BY relative_path LIMIT 100
		`, run.ID)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var f BackupMediaFailure
				if err := rows.Scan(&f.RelativePath, &f.StatusCode, &f.Message); err == nil {
					run.Failures = append(run.Failures, f)
				}
			}
		}
	}
	return &run, nil
}

// runMediaSyncInternal creates and executes a run synchronously (used inside
// a manual/scheduled backup). trigger is manual|scheduled.
func (s *AdminService) runMediaSyncInternal(ctx context.Context, trigger string, actorID *string, onlyPaths map[string]bool) (BackupMediaRun, error) {
	var running int
	_ = s.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM backup_media_runs WHERE status = 'running'`).Scan(&running)
	if running > 0 {
		return BackupMediaRun{}, fmt.Errorf("media sync already running")
	}
	runID := uuid.NewString()
	if trigger != "manual" && trigger != "scheduled" && trigger != "retry_failed" {
		trigger = "manual"
	}
	s.activeMediaRuns.add(runID)
	if _, err := s.pg.Pool.Exec(ctx, `
		INSERT INTO backup_media_runs (id, status, trigger_type, created_by, started_at)
		VALUES ($1,'running',$2,$3,$4)
	`, runID, trigger, actorID, time.Now().UTC()); err != nil {
		s.activeMediaRuns.remove(runID)
		return BackupMediaRun{}, err
	}
	defer s.activeMediaRuns.remove(runID)
	return s.runMediaSyncExisting(ctx, runID, onlyPaths)
}

func (s *AdminService) runMediaSyncExisting(ctx context.Context, runID string, onlyPaths map[string]bool) (BackupMediaRun, error) {
	run := BackupMediaRun{ID: runID, Status: "running", StartedAt: time.Now().UTC()}
	row, _ := s.loadBackupConfig(ctx)
	var client *webDAVClient
	if row.DestinationType == domain.BackupDestinationWebDAV {
		var err error
		client, err = s.webDAVClientFor(row)
		if err != nil {
			s.finishMediaRun(ctx, runID, "failed", run, "WebDAV 目的地凭据不可用")
			run.Status = "failed"
			return run, err
		}
	}
	files, err := collectMediaSyncFiles(s.mediaRoot(), row.SyncThumbnails)
	if err != nil {
		s.finishMediaRun(ctx, runID, "failed", run, sanitizeBackupError(err))
		run.Status = "failed"
		return run, err
	}
	if onlyPaths != nil {
		filtered := files[:0]
		for _, f := range files {
			if onlyPaths[f] {
				filtered = append(filtered, f)
			}
		}
		files = filtered
	}
	manifest, _ := s.loadMediaManifest(ctx)
	for _, rel := range files {
		if ctx.Err() != nil {
			break
		}
		full := filepath.Join(s.mediaRoot(), filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil {
			s.recordMediaFailure(ctx, runID, &run, rel, err)
			continue
		}
		entry, known := manifest[rel]
		if known && entry.size == info.Size() && entry.mtime == info.ModTime().Unix() {
			run.SkippedCount++
			continue
		}
		hash, err := hashFileSHA256(full)
		if err != nil {
			s.recordMediaFailure(ctx, runID, &run, rel, err)
			continue
		}
		if known && entry.sha256 == hash {
			run.SkippedCount++
			_ = s.upsertMediaManifest(ctx, rel, info.Size(), info.ModTime().Unix(), hash)
			continue
		}
		if err := s.uploadMediaFile(ctx, row, client, full, rel); err != nil {
			s.recordMediaFailure(ctx, runID, &run, rel, err)
			continue
		}
		_ = s.upsertMediaManifest(ctx, rel, info.Size(), info.ModTime().Unix(), hash)
		if known {
			run.ChangedCount++
		} else {
			run.AddedCount++
		}
		run.UploadedBytes += info.Size()
	}
	status := "success"
	if run.FailedCount > 0 {
		if run.AddedCount+run.ChangedCount > 0 {
			status = "partial"
		} else {
			status = "failed"
		}
	}
	s.finishMediaRun(ctx, runID, status, run, "")
	run.Status = status
	now := time.Now().UTC()
	run.CompletedAt = &now
	if status != "success" {
		s.notifyBackupFailure(ctx, "media-run:"+runID, "媒体同步失败", fmt.Sprintf("本次媒体增量同步有 %d 个文件失败，请在备份与恢复页查看失败清单并仅重试失败项。", run.FailedCount))
	}
	return run, nil
}

func (s *AdminService) finishMediaRun(ctx context.Context, runID, status string, run BackupMediaRun, errMsg string) {
	var msg *string
	if errMsg != "" {
		msg = &errMsg
	}
	_, _ = s.pg.Pool.Exec(ctx, `
		UPDATE backup_media_runs SET status=$2, added_count=$3, changed_count=$4,
			skipped_count=$5, failed_count=$6, uploaded_bytes=$7, error_message=$8, completed_at=$9
		WHERE id=$1
	`, runID, status, run.AddedCount, run.ChangedCount, run.SkippedCount, run.FailedCount, run.UploadedBytes, msg, time.Now().UTC())
}

func (s *AdminService) recordMediaFailure(ctx context.Context, runID string, run *BackupMediaRun, rel string, err error) {
	run.FailedCount++
	var code *int
	if we, ok := err.(*webDAVError); ok {
		c := we.StatusCode
		code = &c
	}
	msg := sanitizeBackupError(err)
	run.Failures = append(run.Failures, BackupMediaFailure{RelativePath: rel, StatusCode: code, Message: msg})
	_, _ = s.pg.Pool.Exec(ctx, `
		INSERT INTO backup_media_failures (id, run_id, relative_path, status_code, message)
		VALUES ($1,$2,$3,$4,$5)
	`, uuid.NewString(), runID, rel, code, msg)
}

type mediaManifestEntry struct {
	size   int64
	mtime  int64
	sha256 string
}

func (s *AdminService) loadMediaManifest(ctx context.Context) (map[string]mediaManifestEntry, error) {
	rows, err := s.pg.Pool.Query(ctx, `SELECT relative_path, size_bytes, mtime_unix, sha256 FROM backup_media_manifest`)
	if err != nil {
		return map[string]mediaManifestEntry{}, err
	}
	defer rows.Close()
	out := map[string]mediaManifestEntry{}
	for rows.Next() {
		var rel string
		var e mediaManifestEntry
		if err := rows.Scan(&rel, &e.size, &e.mtime, &e.sha256); err == nil {
			out[rel] = e
		}
	}
	return out, rows.Err()
}

func (s *AdminService) upsertMediaManifest(ctx context.Context, rel string, size, mtime int64, sha string) error {
	_, err := s.pg.Pool.Exec(ctx, `
		INSERT INTO backup_media_manifest (relative_path, size_bytes, mtime_unix, sha256, synced_at)
		VALUES ($1,$2,$3,$4,CURRENT_TIMESTAMP)
		ON CONFLICT (relative_path) DO UPDATE SET
			size_bytes = EXCLUDED.size_bytes, mtime_unix = EXCLUDED.mtime_unix,
			sha256 = EXCLUDED.sha256, synced_at = CURRENT_TIMESTAMP
	`, rel, size, mtime, sha)
	return err
}

func collectMediaSyncFiles(root string, syncThumbs bool) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	addWalk := func(base string) error {
		return filepath.Walk(base, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				if strings.HasPrefix(info.Name(), ".") && p != base {
					return filepath.SkipDir
				}
				return nil
			}
			if !info.Mode().IsRegular() || strings.HasPrefix(info.Name(), ".") {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if !seen[rel] {
				seen[rel] = true
				out = append(out, rel)
			}
			return nil
		})
	}
	roots := []string{"originals"}
	if syncThumbs {
		roots = append(roots, "thumbnails")
	}
	for _, r := range roots {
		base := filepath.Join(root, r)
		if _, err := os.Stat(base); err == nil {
			if err := addWalk(base); err != nil {
				return nil, err
			}
		}
	}
	// Legacy layout: everything else directly under the media root (the
	// pre-V1.5 families/... keys) is treated as originals.
	entries, err := os.ReadDir(root)
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if name == "originals" || name == "thumbnails" || strings.HasPrefix(name, ".") {
				continue
			}
			if err := addWalk(filepath.Join(root, name)); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (s *AdminService) uploadMediaFile(ctx context.Context, row backupConfigRow, client *webDAVClient, fullPath, rel string) error {
	if row.DestinationType == domain.BackupDestinationWebDAV {
		if client == nil {
			var err error
			client, err = s.webDAVClientFor(row)
			if err != nil {
				return err
			}
		}
		destDir := path.Join(row.MediaPath, path.Dir(rel))
		if err := client.MkdirAll(ctx, destDir); err != nil {
			return err
		}
		info, err := os.Stat(fullPath)
		if err != nil {
			return err
		}
		fh, err := os.Open(fullPath)
		if err != nil {
			return err
		}
		defer fh.Close()
		tmpSub := path.Join(row.MediaPath, rel+".tmp-"+uuid.NewString()[:8])
		finalSub := path.Join(row.MediaPath, rel)
		if err := client.Put(ctx, tmpSub, fh, info.Size()); err != nil {
			return err
		}
		return client.Move(ctx, tmpSub, finalSub)
	}
	dest := filepath.Join(row.MediaPath, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	tmp := dest + ".tmp-" + uuid.NewString()[:8]
	if err := copyFile(fullPath, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func hashFileSHA256(p string) (string, error) {
	fh, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// --- V1.5 full-archive export ---------------------------------------------------

// BackupExportJob mirrors components.schemas.BackupExportJob.
type BackupExportJob struct {
	ID             string     `json:"id"`
	Status         string     `json:"status"`
	OutputLocation string     `json:"output_location"`
	OutputPath     string     `json:"output_path"`
	KeyID          *string    `json:"key_id"`
	TotalObjects   int        `json:"total_objects"`
	DoneObjects    int        `json:"done_objects"`
	BytesWritten   int64      `json:"bytes_written"`
	SHA256         *string    `json:"-"`
	ErrorMessage   *string    `json:"error_message"`
	ExpiresAt      *time.Time `json:"expires_at"`
	StartedAt      time.Time  `json:"started_at"`
	CompletedAt    *time.Time `json:"completed_at"`
}

// BackupExportListResponse mirrors the list schema.
type BackupExportListResponse struct {
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Items    []BackupExportJob `json:"items"`
}

var exportCancels = struct {
	sync.Mutex
	m map[string]context.CancelFunc
}{m: map[string]context.CancelFunc{}}

const exportHostRetention = 72 * time.Hour

type exportObject struct {
	id          string
	purpose     string
	bucket      string
	objectKey   string
	sizeBytes   int64
	refEntityID *string
	takenMonth  *string
	createdAt   time.Time
}

// CreateBackupExport pre-checks disk space, inserts a queued job and starts
// async generation.
func (s *AdminService) CreateBackupExport(ctx context.Context, p domain.AdminPrincipal, outputLocation, clientIP string) (BackupExportJob, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupExportRun) {
		return BackupExportJob{}, domain.ErrForbidden("仅平台超管或运维可创建完整导出")
	}
	s.recoverInterruptedBackupJobs(ctx)
	if outputLocation != "host" && outputLocation != "destination" {
		return BackupExportJob{}, domain.ErrValidation("output_location 仅支持 host / destination")
	}
	derivedKey, keyID, _, configured, _ := s.loadBackupKey(ctx)
	if !configured {
		return BackupExportJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupKeyNotConfigured, "尚未设置备份加密密钥")
	}
	row, _ := s.loadBackupConfig(ctx)
	if outputLocation == "destination" {
		if ready, reason := backupDestinationReady(row); !ready {
			return BackupExportJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupDestinationNotReady, "备份目的地未就绪："+reason)
		}
	}
	needed, available, err := s.estimateExportSpace(ctx, outputLocation, row)
	if err != nil {
		return BackupExportJob{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "导出磁盘预检失败")
	}
	if available >= 0 && needed > available {
		return BackupExportJob{}, domain.NewAppError(http.StatusBadRequest, domain.ErrCodeExportDiskInsufficient,
			fmt.Sprintf("目标位置可用空间不足：需要约 %d 字节，可用 %d 字节", needed, available),
			map[string]any{"needed_bytes": needed, "available_bytes": available})
	}
	job := BackupExportJob{
		ID: uuid.NewString(), Status: "queued", OutputLocation: outputLocation,
		KeyID: &keyID, StartedAt: time.Now().UTC(),
	}
	s.activeExportJobs.add(job.ID)
	locked, lockErr := s.pg.WithAdvisoryLock(ctx, backupExportCreateLockKey, func(lockCtx context.Context) error {
		var active int
		if err := s.pg.Pool.QueryRow(lockCtx,
			`SELECT count(*)::int FROM backup_export_jobs WHERE status IN ('queued','running')`).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			return domain.NewAppError(http.StatusConflict, domain.ErrCodeExportInProgress, "已有完整导出正在运行")
		}
		_, err := s.pg.Pool.Exec(lockCtx, `
			INSERT INTO backup_export_jobs (id, status, output_location, key_id, created_by, started_at)
			VALUES ($1,'queued',$2,$3,$4,$5)
		`, job.ID, outputLocation, keyID, p.AdminID, job.StartedAt)
		return err
	})
	if lockErr != nil {
		s.activeExportJobs.remove(job.ID)
		return BackupExportJob{}, lockErr
	}
	if !locked {
		s.activeExportJobs.remove(job.ID)
		return BackupExportJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeExportInProgress, "已有完整导出正在运行")
	}
	reason := "创建完整归档导出"
	s.RecordConfigAudit(ctx, p, "创建完整导出", &reason, clientIP, map[string]any{
		"export_id": job.ID, "output_location": outputLocation, "key_id": keyID,
	})
	jobID := job.ID
	go func() {
		defer s.activeExportJobs.remove(jobID)
		runCtx, cancel := context.WithCancel(context.Background())
		exportCancels.Lock()
		exportCancels.m[jobID] = cancel
		exportCancels.Unlock()
		defer cancel()
		defer func() {
			exportCancels.Lock()
			delete(exportCancels.m, jobID)
			exportCancels.Unlock()
		}()
		_, _ = s.runBackupExport(runCtx, jobID, outputLocation, derivedKey, keyID, row)
	}()
	job.Status = "queued"
	return job, nil
}

func (s *AdminService) estimateExportSpace(ctx context.Context, outputLocation string, row backupConfigRow) (needed, available int64, err error) {
	var objectsBytes int64
	_ = s.pg.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(size_bytes),0) FROM storage_objects WHERE status='active'`).Scan(&objectsBytes)
	dbBytes := int64(64 << 20)
	if s.cfg.DatabaseBackend == "sqlite" && s.runtime != nil {
		if info, serr := os.Stat(s.runtime.Database.SQLite.Path); serr == nil {
			dbBytes = info.Size()
		}
	} else if s.cfg.DatabaseBackend == "postgres" {
		var sz int64
		if qerr := s.pg.Pool.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&sz); qerr == nil && sz > 0 {
			dbBytes = sz
		}
	}
	needed = (objectsBytes + dbBytes + (10 << 20)) * 11 / 10
	if outputLocation == "host" {
		free, ferr := freeSpaceBytes(s.exportsDirParent())
		if ferr != nil {
			return 0, 0, ferr
		}
		return needed, free, nil
	}
	if row.DestinationType == domain.BackupDestinationLocalMount {
		free, ferr := freeSpaceBytes(row.DBConfigPath)
		if ferr != nil {
			return needed, 0, nil
		}
		return needed, free, nil
	}
	return needed, -1, nil // WebDAV remote capacity unknown: no local precheck
}

func (s *AdminService) exportsDirParent() string {
	base := s.cfg.DataDir
	if strings.TrimSpace(base) == "" {
		base = "."
	}
	return base
}

func freeSpaceBytes(dir string) (int64, error) {
	path := dir
	for {
		if _, err := os.Stat(path); err == nil {
			break
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return int64(stat.Bavail) * int64(stat.Bsize), nil
}

func (s *AdminService) listExportObjects(ctx context.Context) ([]exportObject, error) {
	rows, err := s.pg.Pool.Query(ctx, `
		SELECT so.id, so.purpose, so.bucket, so.object_key, so.size_bytes,
		       so.ref_entity_id,
		       (SELECT bai.taken_month FROM baby_album_items bai WHERE bai.id = so.ref_entity_id),
		       so.created_at
		FROM storage_objects so
		WHERE so.status = 'active'
		ORDER BY so.created_at ASC, so.id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []exportObject{}
	for rows.Next() {
		var o exportObject
		if err := rows.Scan(&o.id, &o.purpose, &o.bucket, &o.objectKey, &o.sizeBytes, &o.refEntityID, &o.takenMonth, &o.createdAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func exportGroup(purpose string) string {
	switch purpose {
	case "baby_album":
		return "album"
	case "diary_photo":
		return "diary"
	case "health_photo", "health_document":
		return "health"
	case "diaper_photo":
		return "care"
	default:
		return "other"
	}
}

func exportMonth(o exportObject) string {
	if o.takenMonth != nil && len(*o.takenMonth) == 7 {
		return *o.takenMonth
	}
	if o.createdAt.Year() >= 1970 && !o.createdAt.IsZero() {
		return o.createdAt.In(shanghaiLocation).Format("2006-01")
	}
	return ""
}

func (s *AdminService) runBackupExport(ctx context.Context, jobID, outputLocation string, derivedKey []byte, keyID string, cfgRow backupConfigRow) (BackupExportJob, error) {
	job := BackupExportJob{ID: jobID, StartedAt: time.Now().UTC()}
	fail := func(err error) (BackupExportJob, error) {
		status := "failed"
		if ctx.Err() != nil {
			status = "cancelled"
		}
		msg := sanitizeBackupError(err)
		// Use a fresh context: the run context may already be cancelled.
		_, _ = s.pg.Pool.Exec(context.Background(), `
			UPDATE backup_export_jobs SET status=$2, error_message=$3, completed_at=$4 WHERE id=$1
		`, jobID, status, msg, time.Now().UTC())
		job.Status = status
		job.ErrorMessage = &msg
		return job, err
	}
	startTag, startErr := s.pg.Pool.Exec(ctx, `
		UPDATE backup_export_jobs SET status='running', started_at=$2
		WHERE id=$1 AND status='queued'
	`, jobID, time.Now().UTC())
	if startErr != nil {
		return fail(fmt.Errorf("start export job: %w", startErr))
	}
	if startTag.RowsAffected() == 0 {
		// The queued job was cancelled (or otherwise transitioned) before it
		// started; never revive it.
		current, lerr := s.loadExportJob(context.Background(), jobID)
		if lerr != nil {
			return job, fmt.Errorf("export job %s is no longer queued", jobID)
		}
		return current, nil
	}

	objects, err := s.listExportObjects(ctx)
	if err != nil {
		return fail(err)
	}
	job.TotalObjects = len(objects)
	_, _ = s.pg.Pool.Exec(ctx, `UPDATE backup_export_jobs SET total_objects=$2 WHERE id=$1`, jobID, len(objects))

	innerEnc, err := s.buildEncryptedDBConfigArchive(ctx, derivedKey, keyID)
	if err != nil {
		return fail(err)
	}
	defer os.Remove(innerEnc)

	if err := os.MkdirAll(s.exportsDir(), 0o700); err != nil {
		return fail(err)
	}
	staging := filepath.Join(s.exportsDir(), ".export-"+jobID+".tar.gz.tmp")
	defer os.Remove(staging)
	fh, err := os.OpenFile(staging, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fail(err)
	}
	hasher := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(fh, hasher))
	tw := tar.NewWriter(gz)
	abort := func(err error) (BackupExportJob, error) {
		_ = tw.Close()
		_ = gz.Close()
		_ = fh.Close()
		return fail(err)
	}

	readme := fmt.Sprintf("亲亲宝贝完整归档导出\n导出时间：%s\nKeyID：%s\n\nmedia/ 按拍摄或记录年月组织且不加密；encrypted/ 中的数据库、配置与对象关系清单已加密，离线恢复时按归档头 KeyID 提示输入对应密钥。校验和见 checksums.sha256。\n", time.Now().In(shanghaiLocation).Format("2006-01-02 15:04"), keyID)
	if err := addTarBytes(tw, "README.txt", []byte(readme)); err != nil {
		return abort(err)
	}

	type catalogEntry struct {
		StorageObjectID string `json:"storage_object_id"`
		Purpose         string `json:"purpose"`
		ArchiveMonth    string `json:"archive_month,omitempty"`
		RecordMonth     string `json:"record_month,omitempty"`
		ExportPath      string `json:"export_path"`
		SizeBytes       int64  `json:"size_bytes"`
		SHA256          string `json:"sha256"`
	}
	catalog := []catalogEntry{}
	var checksums strings.Builder
	done := 0
	var written int64
	for _, o := range objects {
		if ctx.Err() != nil {
			return abort(ctx.Err())
		}
		month := exportMonth(o)
		group := exportGroup(o.purpose)
		filename := path.Base(filepath.ToSlash(o.objectKey))
		var exportRel string
		if month == "" {
			exportRel = path.Join("media", "undated", group, filename)
		} else {
			parts := strings.Split(month, "-")
			exportRel = path.Join("media", parts[0], parts[1], group, filename)
		}
		rc, err := s.storage.OpenObjectRange(ctx, o.bucket, o.objectKey, 0, -1)
		if err != nil {
			return abort(fmt.Errorf("read object %s: %w", o.id, err))
		}
		hdr := &tar.Header{Name: exportRel, Mode: 0o600, Size: o.sizeBytes, ModTime: o.createdAt}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = rc.Close()
			return abort(err)
		}
		h := sha256.New()
		n, copyErr := io.Copy(io.MultiWriter(tw, h), rc)
		_ = rc.Close()
		if copyErr != nil {
			return abort(copyErr)
		}
		sum := hex.EncodeToString(h.Sum(nil))
		checksums.WriteString(sum + "  " + exportRel + "\n")
		catalog = append(catalog, catalogEntry{
			StorageObjectID: o.id, Purpose: o.purpose, RecordMonth: month,
			ExportPath: exportRel, SizeBytes: n, SHA256: sum,
		})
		done++
		written += n
		_, _ = s.pg.Pool.Exec(ctx, `
			UPDATE backup_export_jobs SET done_objects=$2, bytes_written=$3 WHERE id=$1
		`, jobID, done, written)
	}

	if err := addTarFile(tw, innerEnc, "encrypted/database-and-config.tar.gz.enc"); err != nil {
		return abort(err)
	}
	catalogRaw, _ := json.MarshalIndent(catalog, "", "  ")
	catalogEnc, err := sealCatalogBytes(catalogRaw, derivedKey, backupContainerHeader{
		Version: 1, KeyID: keyID, ServerID: s.serverID(),
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return abort(err)
	}
	if err := addTarBytes(tw, "encrypted/catalog.enc", catalogEnc); err != nil {
		return abort(err)
	}
	if err := addTarBytes(tw, "checksums.sha256", []byte(checksums.String())); err != nil {
		return abort(err)
	}
	if err := tw.Close(); err != nil {
		return abort(err)
	}
	if err := gz.Close(); err != nil {
		return abort(err)
	}
	if err := fh.Sync(); err != nil {
		return abort(err)
	}
	_ = fh.Close()
	outerSHA := hex.EncodeToString(hasher.Sum(nil))
	stagingSize := int64(0)
	if info, serr := os.Stat(staging); serr == nil {
		stagingSize = info.Size()
	}

	filename := "dear-baby-export-" + archiveTimestamp(time.Now()) + ".tar.gz"
	var outputRef string
	var expires *time.Time
	if outputLocation == "host" {
		finalPath := filepath.Join(s.exportsDir(), filename)
		if err := os.Rename(staging, finalPath); err != nil {
			// Cross-device staging is impossible here (same dir tree), but
			// fall back to copy for safety.
			if cerr := copyFile(staging, finalPath); cerr != nil {
				return fail(cerr)
			}
		}
		outputRef = finalPath
		exp := time.Now().UTC().Add(exportHostRetention)
		expires = &exp
	} else if cfgRow.DestinationType == domain.BackupDestinationWebDAV {
		client, err := s.webDAVClientFor(cfgRow)
		if err != nil {
			return fail(err)
		}
		exportsSub := path.Join(cfgRow.DBConfigPath, "exports")
		if err := client.MkdirAll(ctx, exportsSub); err != nil {
			return fail(err)
		}
		info, _ := os.Stat(staging)
		inFH, err := os.Open(staging)
		if err != nil {
			return fail(err)
		}
		tmpSub := path.Join(exportsSub, "."+filename+".tmp")
		putErr := client.Put(ctx, tmpSub, inFH, info.Size())
		_ = inFH.Close()
		if putErr != nil {
			return fail(putErr)
		}
		finalSub := path.Join(exportsSub, filename)
		if err := client.Move(ctx, tmpSub, finalSub); err != nil {
			return fail(err)
		}
		outputRef = finalSub
	} else {
		destDir := filepath.Join(cfgRow.DBConfigPath, "exports")
		if err := os.MkdirAll(destDir, 0o700); err != nil {
			return fail(err)
		}
		finalPath := filepath.Join(destDir, filename)
		tmpPath := filepath.Join(destDir, "."+filename+".tmp")
		if err := copyFile(staging, tmpPath); err != nil {
			return fail(err)
		}
		if err := os.Rename(tmpPath, finalPath); err != nil {
			_ = os.Remove(tmpPath)
			return fail(err)
		}
		outputRef = finalPath
	}

	job.Status = "success"
	job.OutputLocation = outputLocation
	job.OutputPath = outputRef
	job.TotalObjects = len(objects)
	job.DoneObjects = done
	job.BytesWritten = stagingSize
	completed := time.Now().UTC()
	job.CompletedAt = &completed
	job.ExpiresAt = expires
	sha := outerSHA
	job.SHA256 = &sha
	keyIDPtr := keyID
	job.KeyID = &keyIDPtr
	_, _ = s.pg.Pool.Exec(ctx, `
		UPDATE backup_export_jobs SET status='success', output_path=$2, key_id=$3,
			total_objects=$4, done_objects=$5, bytes_written=$6, sha256=$7,
			expires_at=$8, completed_at=$9
		WHERE id=$1
	`, jobID, outputRef, keyID, job.TotalObjects, job.DoneObjects, job.BytesWritten, outerSHA, expires, completed)
	return job, nil
}

func (s *AdminService) scanExportJob(row interface {
	Scan(dest ...any) error
}) (BackupExportJob, error) {
	var job BackupExportJob
	var keyID, sha *string
	var expires, completed *time.Time
	var errMsg *string
	if err := row.Scan(&job.ID, &job.Status, &job.OutputLocation, &job.OutputPath, &keyID,
		&job.TotalObjects, &job.DoneObjects, &job.BytesWritten, &sha, &errMsg, &expires,
		&job.StartedAt, &completed); err != nil {
		return job, err
	}
	job.KeyID = keyID
	job.SHA256 = sha
	job.ErrorMessage = errMsg
	job.ExpiresAt = expires
	job.CompletedAt = completed
	return job, nil
}

const exportJobColumns = `id, status, output_location, output_path, key_id,
	total_objects, done_objects, bytes_written, sha256, error_message,
	expires_at, started_at, completed_at`

func (s *AdminService) loadExportJob(ctx context.Context, exportID string) (BackupExportJob, error) {
	row := s.pg.Pool.QueryRow(ctx, `SELECT `+exportJobColumns+` FROM backup_export_jobs WHERE id = $1`, exportID)
	return s.scanExportJob(row)
}

// GetBackupExport returns one export job with a display output path.
func (s *AdminService) GetBackupExport(ctx context.Context, p domain.AdminPrincipal, exportID string) (BackupExportJob, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupArchiveRead) {
		return BackupExportJob{}, domain.ErrForbidden("仅平台超管或运维可查看完整导出")
	}
	job, err := s.loadExportJob(ctx, exportID)
	if err != nil {
		return BackupExportJob{}, domain.ErrNotFound("导出任务不存在")
	}
	return s.exportView(ctx, job), nil
}

func (s *AdminService) exportView(ctx context.Context, job BackupExportJob) BackupExportJob {
	if job.OutputLocation == "destination" && job.OutputPath != "" {
		row, err := s.loadBackupConfig(ctx)
		if err == nil && row.DestinationType == domain.BackupDestinationWebDAV {
			if u := webDAVFinalURL(row.WebDAVURL, job.OutputPath); u != "" {
				job.OutputPath = u
			}
		}
	}
	return job
}

// ListBackupExports pages export jobs newest first.
func (s *AdminService) ListBackupExports(ctx context.Context, p domain.AdminPrincipal, page, pageSize int) (BackupExportListResponse, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupArchiveRead) {
		return BackupExportListResponse{}, domain.ErrForbidden("仅平台超管或运维可查看完整导出")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var total int
	if err := s.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM backup_export_jobs`).Scan(&total); err != nil {
		return BackupExportListResponse{}, err
	}
	rows, err := s.pg.Pool.Query(ctx, `SELECT `+exportJobColumns+`
		FROM backup_export_jobs ORDER BY started_at DESC LIMIT $1 OFFSET $2`, pageSize, (page-1)*pageSize)
	if err != nil {
		return BackupExportListResponse{}, err
	}
	defer rows.Close()
	items := []BackupExportJob{}
	for rows.Next() {
		job, err := s.scanExportJob(rows)
		if err != nil {
			return BackupExportListResponse{}, err
		}
		items = append(items, s.exportView(ctx, job))
	}
	return BackupExportListResponse{Total: total, Page: page, PageSize: pageSize, Items: items}, rows.Err()
}

// CancelBackupExport cancels a queued/running export and cleans partials via
// the run loop's context handling.
func (s *AdminService) CancelBackupExport(ctx context.Context, p domain.AdminPrincipal, exportID string) (BackupExportJob, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupExportRun) {
		return BackupExportJob{}, domain.ErrForbidden("仅平台超管或运维可取消完整导出")
	}
	job, err := s.loadExportJob(ctx, exportID)
	if err != nil {
		return BackupExportJob{}, domain.ErrNotFound("导出任务不存在")
	}
	switch job.Status {
	case "queued":
		tag, err := s.pg.Pool.Exec(ctx, `
			UPDATE backup_export_jobs SET status='cancelled', completed_at=$2
			WHERE id=$1 AND status='queued'
		`, exportID, time.Now().UTC())
		if err != nil {
			return BackupExportJob{}, err
		}
		if tag.RowsAffected() == 0 {
			fresh, lerr := s.loadExportJob(ctx, exportID)
			if lerr != nil {
				return BackupExportJob{}, lerr
			}
			if fresh.Status == "running" {
				exportCancels.Lock()
				cancel, ok := exportCancels.m[exportID]
				exportCancels.Unlock()
				if ok && cancel != nil {
					cancel()
				}
			} else if fresh.Status != "cancelled" {
				return BackupExportJob{}, domain.ErrConflict(domain.ErrCodeConflict, "当前状态不可取消")
			}
		} else {
			job.Status = "cancelled"
		}
	case "running":
		exportCancels.Lock()
		cancel, ok := exportCancels.m[exportID]
		exportCancels.Unlock()
		if ok && cancel != nil {
			cancel()
		}
	default:
		return BackupExportJob{}, domain.ErrConflict(domain.ErrCodeConflict, "当前状态不可取消")
	}
	fresh, err := s.loadExportJob(ctx, exportID)
	if err != nil {
		return s.exportView(ctx, job), nil
	}
	return s.exportView(ctx, fresh), nil
}

// DeleteBackupExport removes the artifact and releases space. Super admin
// only with SensitiveActionGuard.
func (s *AdminService) DeleteBackupExport(ctx context.Context, p domain.AdminPrincipal, exportID string, guard domain.SensitiveActionGuard, clientIP string) error {
	if !domain.HasPermission(p.Role, domain.PermBackupArchiveDownload) {
		return domain.ErrForbidden("仅平台超级管理员可删除完整导出")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return err
	}
	job, err := s.loadExportJob(ctx, exportID)
	if err != nil {
		return domain.ErrNotFound("导出任务不存在")
	}
	if job.Status == "running" || job.Status == "queued" {
		return domain.ErrConflict(domain.ErrCodeConflict, "导出正在生成，请先取消")
	}
	if err := s.deleteExportArtifact(ctx, job); err != nil {
		return domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "删除导出产物失败："+sanitizeBackupError(err))
	}
	if _, err := s.pg.Pool.Exec(ctx, `DELETE FROM backup_export_jobs WHERE id = $1`, exportID); err != nil {
		return err
	}
	reason := guard.Reason
	s.RecordConfigAudit(ctx, p, "删除完整导出", &reason, clientIP, map[string]any{"export_id": exportID})
	return nil
}

func (s *AdminService) deleteExportArtifact(ctx context.Context, job BackupExportJob) error {
	if job.OutputLocation == "destination" {
		row, err := s.loadBackupConfig(ctx)
		if err != nil {
			return err
		}
		if row.DestinationType == domain.BackupDestinationWebDAV {
			client, err := s.webDAVClientFor(row)
			if err != nil {
				return err
			}
			return client.Delete(ctx, job.OutputPath)
		}
	}
	if err := os.Remove(job.OutputPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// --- Export download tickets ----------------------------------------------------

type exportTicket struct {
	ExportID  string
	ExpiresAt time.Time
}

var exportTickets = struct {
	sync.Mutex
	items map[string]exportTicket
}{items: map[string]exportTicket{}}

// CreateBackupExportDownloadTicket issues a 60s one-time ticket. Super admin
// only with SensitiveActionGuard.
func (s *AdminService) CreateBackupExportDownloadTicket(ctx context.Context, p domain.AdminPrincipal, exportID string, guard domain.SensitiveActionGuard, clientIP string) (BackupDownloadTicket, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupArchiveDownload) {
		return BackupDownloadTicket{}, domain.ErrForbidden("仅平台超级管理员可下载完整导出")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return BackupDownloadTicket{}, err
	}
	job, err := s.loadExportJob(ctx, exportID)
	if err != nil || job.Status != "success" {
		return BackupDownloadTicket{}, domain.ErrNotFound("可下载的导出不存在")
	}
	sha := ""
	if job.SHA256 != nil {
		sha = *job.SHA256
	}
	if sha == "" {
		return BackupDownloadTicket{}, domain.ErrConflict(domain.ErrCodeConflict, "导出校验信息缺失，无法下载")
	}
	filename := filepath.Base(job.OutputPath)
	if job.OutputLocation == "destination" {
		row, _ := s.loadBackupConfig(ctx)
		if row.DestinationType == domain.BackupDestinationWebDAV {
			filename = path.Base(job.OutputPath)
		}
	}
	ticket := uuid.NewString()
	exportTickets.Lock()
	exportTickets.items[ticket] = exportTicket{ExportID: exportID, ExpiresAt: time.Now().Add(60 * time.Second)}
	exportTickets.Unlock()
	reason := guard.Reason
	s.RecordConfigAudit(ctx, p, "签发完整导出下载票据", &reason, clientIP, map[string]any{"export_id": exportID})
	return BackupDownloadTicket{
		DownloadURL:      "/api/v1/admin/system/backup-exports/" + exportID + "/download?ticket=" + ticket,
		ExpiresInSeconds: 60,
		Filename:         filename,
		SizeBytes:        job.BytesWritten,
		SHA256:           sha,
	}, nil
}

// OpenBackupExport consumes a ticket and opens the export artifact stream.
func (s *AdminService) OpenBackupExport(ctx context.Context, exportID, ticket string) (io.ReadCloser, string, int64, error) {
	exportTickets.Lock()
	entry, ok := exportTickets.items[ticket]
	if ok {
		delete(exportTickets.items, ticket)
	}
	exportTickets.Unlock()
	if !ok || entry.ExportID != exportID || time.Now().After(entry.ExpiresAt) {
		return nil, "", 0, domain.NewAppError(http.StatusGone, domain.ErrCodeGone, "下载票据已失效")
	}
	job, err := s.loadExportJob(ctx, exportID)
	if err != nil || job.Status != "success" {
		return nil, "", 0, domain.ErrNotFound("导出不存在")
	}
	filename := filepath.Base(job.OutputPath)
	if job.OutputLocation == "destination" {
		row, _ := s.loadBackupConfig(ctx)
		if row.DestinationType == domain.BackupDestinationWebDAV {
			client, err := s.webDAVClientFor(row)
			if err != nil {
				return nil, "", 0, err
			}
			rc, err := client.Get(ctx, job.OutputPath)
			if err != nil {
				return nil, "", 0, domain.ErrNotFound("导出产物不存在")
			}
			return rc, filename, job.BytesWritten, nil
		}
	}
	fh, err := os.Open(job.OutputPath)
	if err != nil {
		return nil, "", 0, domain.ErrNotFound("导出产物不存在")
	}
	info, _ := fh.Stat()
	var size int64
	if info != nil {
		size = info.Size()
	}
	return fh, filename, size, nil
}

// --- Scheduled tick: retention of hosts exports, cert alerts, cron backups -----

// BackupTick is invoked from the cron maintenance pass (every 15 minutes).
// It cleans expired host exports, raises certificate alerts once per cert,
// and starts a scheduled backup when the configured cron expression matches
// within the look-back window.
func (s *AdminService) BackupTick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			// Background tick must never crash the maintenance loop.
		}
	}()
	s.recoverInterruptedBackupJobs(ctx)
	s.cleanupExpiredExports(ctx)
	s.notifyCertAlert(ctx, s.tlsCertificateInfo())

	row, err := s.loadBackupConfig(ctx)
	if err != nil || !row.hasRow || !row.Enabled || strings.TrimSpace(row.ScheduleCron) == "" {
		return
	}
	now := time.Now().In(shanghaiLocation).Truncate(time.Minute)
	for i := 0; i < 16; i++ {
		t := now.Add(-time.Duration(i) * time.Minute)
		if !domain.CronMatches(row.ScheduleCron, t) {
			continue
		}
		key := t.Format("2006-01-02T15:04")
		if row.LastScheduleKey == key {
			return
		}
		go func(scheduleKey string) {
			if _, berr := s.createBackupInternal(context.Background(), nil, true, "scheduled"); berr != nil {
				// Do not consume the scheduled slot when the backup could not
				// start or failed, so a later tick in the look-back window can
				// retry it.
				return
			}
			_ = s.setBackupLastScheduleKey(context.Background(), scheduleKey)
		}(key)
		return
	}
}

func (s *AdminService) cleanupExpiredExports(ctx context.Context) {
	rows, err := s.pg.Pool.Query(ctx, `
		SELECT `+exportJobColumns+` FROM backup_export_jobs
		WHERE status='success' AND expires_at IS NOT NULL AND expires_at < $1
		ORDER BY expires_at ASC LIMIT 20
	`, time.Now().UTC())
	if err != nil {
		return
	}
	jobs := []BackupExportJob{}
	for rows.Next() {
		job, serr := s.scanExportJob(rows)
		if serr == nil {
			jobs = append(jobs, job)
		}
	}
	rows.Close()
	for _, job := range jobs {
		_ = s.deleteExportArtifact(ctx, job)
		_, _ = s.pg.Pool.Exec(ctx, `DELETE FROM backup_export_jobs WHERE id = $1`, job.ID)
	}
}
