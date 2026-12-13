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
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/google/uuid"
)

// SystemDatabaseResponse mirrors components.schemas.AdminDatabaseResponse.
type SystemDatabaseResponse struct {
	Backend          string                `json:"backend"`
	Status           string                `json:"status"`
	ConfigSource     string                `json:"config_source"`
	EnvOverrides     []string              `json:"env_overrides"`
	RestartRequired  bool                  `json:"restart_required"`
	MigrationVersion string                `json:"migration_version"`
	Config           SystemDatabaseConfig  `json:"config"`
	Metrics          SystemDatabaseMetrics `json:"metrics"`
}

type SystemDatabaseConfig struct {
	SQLite   *SystemSQLiteConfig   `json:"sqlite,omitempty"`
	Postgres *SystemPostgresConfig `json:"postgres,omitempty"`
}

type SystemSQLiteConfig struct {
	Path          string `json:"path"`
	JournalMode   string `json:"journal_mode"`
	Synchronous   string `json:"synchronous"`
	BusyTimeoutMs int    `json:"busy_timeout_ms"`
}

type SystemPostgresConfig struct {
	Host               string `json:"host"`
	Port               int    `json:"port"`
	DBName             string `json:"db_name"`
	DBUser             string `json:"db_user"`
	SSLMode            string `json:"ssl_mode"`
	PoolMin            int    `json:"pool_min"`
	PoolMax            int    `json:"pool_max"`
	PoolSummary        string `json:"pool_summary"`
	PasswordConfigured bool   `json:"password_configured"`
}

type SystemDatabaseMetrics struct {
	SQLite   *SystemSQLiteMetrics   `json:"sqlite,omitempty"`
	Postgres *SystemPostgresMetrics `json:"postgres,omitempty"`
}

type SystemSQLiteMetrics struct {
	DBSizeBytes     int64      `json:"db_size_bytes"`
	WALSizeBytes    int64      `json:"wal_size_bytes"`
	PageCount       int64      `json:"page_count"`
	PageSize        int        `json:"page_size"`
	FreelistCount   int64      `json:"freelist_count"`
	OpenConns       int        `json:"open_conns"`
	IntegrityStatus string     `json:"integrity_status"`
	LastCheckedAt   *time.Time `json:"last_checked_at"`
}

type SystemPostgresMetrics struct {
	ActiveConnections int    `json:"active_connections"`
	MaxConnections    int    `json:"max_connections"`
	DBSizeBytes       int64  `json:"db_size_bytes"`
	AvgQueryMs        int    `json:"avg_query_ms"`
	SlowQueries24h    int    `json:"slow_queries_24h"`
	ReplicationRole   string `json:"replication_role"`
}

// GetSystemDatabase returns the contract V1.3 database monitor shape.
func (s *AdminService) GetSystemDatabase(ctx context.Context, p domain.AdminPrincipal) (SystemDatabaseResponse, error) {
	if !isOpsOrSuper(p.Role) {
		return SystemDatabaseResponse{}, domain.ErrForbidden("仅平台超管或运维可查看数据库")
	}
	backend := nonEmptyString(s.cfg.DatabaseBackend, "postgres")
	resp := SystemDatabaseResponse{
		Backend:      backend,
		Status:       "healthy",
		ConfigSource: nonEmptyString(s.cfg.ConfigSource, "defaults"),
		EnvOverrides: append([]string{}, s.cfg.EnvOverrides...),
	}
	if s.runtime != nil {
		resp.ConfigSource = s.runtime.Source
		resp.EnvOverrides = append([]string{}, s.runtime.Overrides...)
		resp.RestartRequired = s.runtime.RestartRequired()
	}
	if s.pg != nil {
		resp.MigrationVersion = s.pg.CurrentMigrationVersion(ctx)
	}
	if backend == "sqlite" {
		path := ""
		synchronous := "FULL"
		busyMs := 5000
		if s.runtime != nil {
			path = s.runtime.Database.SQLite.Path
			if s.runtime.Database.SQLite.Synchronous != "" {
				synchronous = s.runtime.Database.SQLite.Synchronous
			}
			if s.runtime.Database.SQLite.BusyTimeoutMs > 0 {
				busyMs = s.runtime.Database.SQLite.BusyTimeoutMs
			}
		}
		resp.Config.SQLite = &SystemSQLiteConfig{
			Path: path, JournalMode: "wal", Synchronous: synchronous, BusyTimeoutMs: busyMs,
		}
		m := SystemSQLiteMetrics{OpenConns: 1, PageSize: 4096, IntegrityStatus: "ok"}
		_ = s.pg.Pool.QueryRow(ctx, `PRAGMA page_count`).Scan(&m.PageCount)
		_ = s.pg.Pool.QueryRow(ctx, `PRAGMA page_size`).Scan(&m.PageSize)
		_ = s.pg.Pool.QueryRow(ctx, `PRAGMA freelist_count`).Scan(&m.FreelistCount)
		if path != "" {
			if info, err := os.Stat(path); err == nil {
				m.DBSizeBytes = info.Size()
			}
			if info, err := os.Stat(path + "-wal"); err == nil {
				m.WALSizeBytes = info.Size()
			}
		}
		now := time.Now().UTC()
		m.LastCheckedAt = &now
		resp.Metrics.SQLite = &m
		resp.Status = "healthy"
		return resp, nil
	}
	start := time.Now()
	metrics, err := s.pg.QueryDBMetrics(ctx)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		resp.Status = "down"
	}
	var version string
	var inRecovery bool
	_ = s.pg.Pool.QueryRow(ctx, `SELECT current_setting('server_version'), pg_is_in_recovery()`).Scan(&version, &inRecovery)
	role := "primary"
	if inRecovery {
		role = "replica"
	}
	resp.Config.Postgres = &SystemPostgresConfig{
		Host: s.cfg.PostgresHost, Port: s.cfg.PostgresPort, DBName: s.cfg.PostgresDB,
		DBUser: s.cfg.PostgresUser, SSLMode: "disable",
		PoolMin: 4, PoolMax: 30,
		PoolSummary:        fmt.Sprintf("%d/%d 活跃连接 · %.1fms", metrics.ActiveConnections, metrics.MaxConnections, float64(latency)),
		PasswordConfigured: strings.TrimSpace(s.cfg.PostgresPassword) != "",
	}
	resp.Metrics.Postgres = &SystemPostgresMetrics{
		ActiveConnections: metrics.ActiveConnections,
		MaxConnections:    metrics.MaxConnections,
		DBSizeBytes:       metrics.DBSizeBytes,
		AvgQueryMs:        metrics.AvgQueryMs,
		SlowQueries24h:    metrics.SlowQueries24h,
		ReplicationRole:   role,
	}
	return resp, nil
}

// DatabaseIntegrityCheckResponse mirrors components.schemas.DatabaseIntegrityCheckResponse.
type DatabaseIntegrityCheckResponse struct {
	Backend   string   `json:"backend"`
	OK        bool     `json:"ok"`
	LatencyMs int      `json:"latency_ms"`
	Summary   string   `json:"summary"`
	Issues    []string `json:"issues"`
}

func (s *AdminService) RunDatabaseIntegrityCheck(ctx context.Context, p domain.AdminPrincipal, mode string) (DatabaseIntegrityCheckResponse, error) {
	if !isOpsOrSuper(p.Role) {
		return DatabaseIntegrityCheckResponse{}, domain.ErrForbidden("仅平台超管或运维可执行数据库检查")
	}
	if mode != "full" {
		mode = "quick"
	}
	backend := nonEmptyString(s.cfg.DatabaseBackend, "postgres")
	start := time.Now()
	resp := DatabaseIntegrityCheckResponse{Backend: backend, Issues: []string{}}
	if backend == "sqlite" {
		result, err := s.pg.SQLiteIntegrityCheck(ctx, mode == "full")
		resp.LatencyMs = int(time.Since(start).Milliseconds())
		if err != nil {
			resp.Summary = "SQLite 完整性检查失败"
			resp.Issues = append(resp.Issues, err.Error())
			return resp, nil
		}
		resp.OK = strings.EqualFold(strings.TrimSpace(result), "ok")
		if resp.OK {
			resp.Summary = "SQLite 完整性检查通过"
		} else {
			resp.Summary = "SQLite 完整性检查发现问题"
			resp.Issues = append(resp.Issues, result)
		}
		return resp, nil
	}
	if backend != "postgres" {
		resp.Summary = "未知数据库后端"
		resp.Issues = []string{"unsupported backend"}
		resp.LatencyMs = int(time.Since(start).Milliseconds())
		return resp, nil
	}
	var one int
	err := s.pg.Pool.QueryRow(ctx, `SELECT 1`).Scan(&one)
	resp.LatencyMs = int(time.Since(start).Milliseconds())
	if err != nil {
		resp.Summary = "PostgreSQL 连接检查失败"
		resp.Issues = append(resp.Issues, err.Error())
		return resp, nil
	}
	var active int
	_ = s.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM pg_stat_activity WHERE datname = current_database()`).Scan(&active)
	resp.OK = true
	resp.Summary = fmt.Sprintf("PostgreSQL %s 连接正常，当前 %d 个连接", mode, active)
	return resp, nil
}

// SystemCacheResponse mirrors components.schemas.AdminCacheResponse.
type SystemCacheResponse struct {
	Backend      string             `json:"backend"`
	Status       string             `json:"status"`
	ConfigSource string             `json:"config_source"`
	EnvOverrides []string           `json:"env_overrides"`
	LatencyMs    *int               `json:"latency_ms"`
	Config       SystemCacheConfig  `json:"config"`
	Metrics      SystemCacheMetrics `json:"metrics"`
}

type SystemCacheConfig struct {
	None  *SystemCacheNoneConfig  `json:"none,omitempty"`
	Redis *SystemCacheRedisConfig `json:"redis,omitempty"`
}

type SystemCacheNoneConfig struct {
	StorageTable string `json:"storage_table"`
}

type SystemCacheRedisConfig struct {
	Addr               string `json:"addr"`
	DB                 int    `json:"db"`
	PasswordConfigured bool   `json:"password_configured"`
}

type SystemCacheMetrics struct {
	None  *SystemCacheNoneMetrics  `json:"none,omitempty"`
	Redis *SystemCacheRedisMetrics `json:"redis,omitempty"`
}

type SystemCacheNoneMetrics struct {
	ActiveKeys         int64      `json:"active_keys"`
	ExpiredPendingKeys int64      `json:"expired_pending_keys"`
	LastCleanupAt      *time.Time `json:"last_cleanup_at"`
}

type SystemCacheRedisMetrics struct {
	Version          string  `json:"version"`
	UptimeSeconds    int64   `json:"uptime_seconds"`
	ConnectedClients int     `json:"connected_clients"`
	UsedMemoryBytes  int64   `json:"used_memory_bytes"`
	UsedMemoryHuman  string  `json:"used_memory_human"`
	HitRatePercent   float64 `json:"hit_rate_percent"`
	TotalKeys        int64   `json:"total_keys"`
	OpsPerSec        int64   `json:"ops_per_sec"`
}

func (s *AdminService) GetSystemCache(ctx context.Context, p domain.AdminPrincipal) (SystemCacheResponse, error) {
	if !isOpsOrSuper(p.Role) {
		return SystemCacheResponse{}, domain.ErrForbidden("仅平台超管或运维可查看缓存")
	}
	backend := nonEmptyString(s.cfg.CacheBackend, "redis")
	resp := SystemCacheResponse{
		Backend: backend, Status: "healthy",
		ConfigSource: nonEmptyString(s.cfg.ConfigSource, "defaults"),
		EnvOverrides: append([]string{}, s.cfg.EnvOverrides...),
	}
	if s.runtime != nil {
		resp.ConfigSource = s.runtime.Source
		resp.EnvOverrides = append([]string{}, s.runtime.Overrides...)
	}
	if backend == "none" {
		resp.Config.None = &SystemCacheNoneConfig{StorageTable: "ephemeral_kv"}
		resp.Metrics.None = &SystemCacheNoneMetrics{}
		if stats, ok := s.redis.(interface {
			KVStats(ctx context.Context) (int64, int64, error)
		}); ok {
			active, expired, err := stats.KVStats(ctx)
			if err != nil {
				resp.Status = "down"
			} else {
				resp.Metrics.None.ActiveKeys = active
				resp.Metrics.None.ExpiredPendingKeys = expired
			}
		}
		return resp, nil
	}
	status, err := s.GetRedisStatus(ctx, p)
	lat := status.LatencyMs
	resp.LatencyMs = &lat
	if err != nil {
		return resp, err
	}
	resp.Config.Redis = &SystemCacheRedisConfig{Addr: status.Config.Addr, DB: status.Config.DB, PasswordConfigured: status.Config.PasswordConfigured}
	if status.Status != "healthy" {
		resp.Status = "down"
		return resp, nil
	}
	resp.Metrics.Redis = &SystemCacheRedisMetrics{
		Version: status.Info.Version, UptimeSeconds: status.Info.UptimeSeconds,
		ConnectedClients: status.Info.ConnectedClients,
		UsedMemoryBytes:  status.Info.UsedMemoryBytes, UsedMemoryHuman: status.Info.UsedMemoryHuman,
		HitRatePercent: status.Info.HitRatePercent, TotalKeys: status.Info.TotalKeys, OpsPerSec: status.Info.OpsPerSec,
	}
	return resp, nil
}

// --- Backups ---------------------------------------------------------------

// BackupJob mirrors components.schemas.AdminBackupJob.
type BackupJob struct {
	ID              string     `json:"id"`
	BackupType      string     `json:"backup_type"`
	DatabaseBackend string     `json:"database_backend"`
	StorageBackend  string     `json:"storage_backend"`
	IncludeMedia    bool       `json:"include_media"`
	IncludesSecrets bool       `json:"includes_secrets"`
	SizeBytes       int64      `json:"size_bytes"`
	DurationMs      int        `json:"duration_ms"`
	Status          string     `json:"status"`
	ErrorMessage    *string    `json:"error_message"`
	CreatedByName   *string    `json:"created_by_name"`
	StartedAt       time.Time  `json:"started_at"`
	CompletedAt     *time.Time `json:"completed_at"`
	ArchivePath     string     `json:"-"`
}

// BackupsResponse mirrors components.schemas.AdminBackupListResponse.
type BackupsResponse struct {
	Total               int         `json:"total"`
	Page                int         `json:"page"`
	PageSize            int         `json:"page_size"`
	StorageBackupNotice string      `json:"storage_backup_notice"`
	Items               []BackupJob `json:"items"`
}

func (s *AdminService) ListBackups(ctx context.Context, p domain.AdminPrincipal, page, pageSize int) (BackupsResponse, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return BackupsResponse{}, domain.ErrForbidden("仅平台超级管理员可查看备份")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var total int
	if err := s.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM backup_jobs`).Scan(&total); err != nil {
		return BackupsResponse{}, err
	}
	rows, err := s.pg.Pool.Query(ctx, `
		SELECT id, backup_type, database_backend, storage_backend, include_media,
		       size_bytes, duration_ms, status, error_message, started_at, completed_at,
		       archive_path, COALESCE((SELECT name FROM admin_users WHERE id = backup_jobs.created_by), '')
		FROM backup_jobs
		ORDER BY started_at DESC
		LIMIT $1 OFFSET $2
	`, pageSize, (page-1)*pageSize)
	if err != nil {
		return BackupsResponse{}, err
	}
	defer rows.Close()
	items := make([]BackupJob, 0, pageSize)
	for rows.Next() {
		var job BackupJob
		var createdByName string
		if err := rows.Scan(&job.ID, &job.BackupType, &job.DatabaseBackend, &job.StorageBackend, &job.IncludeMedia,
			&job.SizeBytes, &job.DurationMs, &job.Status, &job.ErrorMessage, &job.StartedAt, &job.CompletedAt,
			&job.ArchivePath, &createdByName); err != nil {
			return BackupsResponse{}, err
		}
		job.IncludesSecrets = false
		if createdByName != "" {
			job.CreatedByName = &createdByName
		}
		items = append(items, job)
	}
	notice := "S3 后端仅备份媒体清单，不复制对象本体；完整媒体恢复依赖 S3 版本/生命周期或外部备份。"
	return BackupsResponse{Total: total, Page: page, PageSize: pageSize, StorageBackupNotice: notice, Items: items}, rows.Err()
}

func (s *AdminService) CreateBackup(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, includeMedia bool, clientIP string) (BackupJob, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return BackupJob{}, domain.ErrForbidden("仅平台超级管理员可创建备份")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return BackupJob{}, err
	}
	var running int
	_ = s.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM backup_jobs WHERE status = 'running'`).Scan(&running)
	if running > 0 {
		return BackupJob{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackupInProgress, "已有备份任务正在运行")
	}
	databaseBackend := nonEmptyString(s.cfg.DatabaseBackend, "postgres")
	storageBackend := nonEmptyString(s.cfg.StorageBackend, "s3")
	if databaseBackend == "postgres" {
		if _, err := exec.LookPath("pg_dump"); err != nil {
			return BackupJob{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable,
				"宿主机缺少 pg_dump，无法创建 PostgreSQL 备份", map[string]any{"backend": "database", "missing_tool": "pg_dump"})
		}
	}
	job := BackupJob{
		ID: uuid.NewString(), BackupType: "manual", DatabaseBackend: databaseBackend,
		StorageBackend: storageBackend, IncludeMedia: includeMedia && storageBackend == "local",
		IncludesSecrets: false, Status: "running", StartedAt: time.Now().UTC(),
	}
	backupRoot := filepath.Join(s.cfg.DataDir, "backups")
	if err := os.MkdirAll(backupRoot, 0o700); err != nil {
		return BackupJob{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "无法创建备份目录")
	}
	job.ArchivePath = filepath.Join(backupRoot, job.ID+".tar.gz")
	if _, err := s.pg.Pool.Exec(ctx, `
		INSERT INTO backup_jobs (id, backup_type, database_backend, storage_backend, include_media, archive_path, status, created_by, started_at)
		VALUES ($1,$2,$3,$4,$5,$6,'running',$7,$8)
	`, job.ID, job.BackupType, job.DatabaseBackend, job.StorageBackend, job.IncludeMedia, job.ArchivePath, p.AdminID, job.StartedAt); err != nil {
		return BackupJob{}, err
	}
	started := time.Now()
	err := s.writeBackupArchive(ctx, &job)
	duration := int(time.Since(started).Milliseconds())
	finished := time.Now().UTC()
	job.DurationMs = duration
	job.CompletedAt = &finished
	if err != nil {
		job.Status = "failed"
		msg := err.Error()
		job.ErrorMessage = &msg
	} else {
		job.Status = "success"
	}
	_, _ = s.pg.Pool.Exec(ctx, `
		UPDATE backup_jobs SET status=$2, error_message=$3, size_bytes=$4, duration_ms=$5, completed_at=$6
		WHERE id=$1
	`, job.ID, job.Status, job.ErrorMessage, job.SizeBytes, job.DurationMs, job.CompletedAt)
	reason := guard.Reason
	s.RecordConfigAudit(ctx, p, "创建备份", &reason, clientIP, map[string]any{
		"backup_id": job.ID, "database_backend": job.DatabaseBackend, "storage_backend": job.StorageBackend,
		"include_media": job.IncludeMedia, "status": job.Status,
	})
	if err != nil {
		return job, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "备份创建失败："+err.Error())
	}
	return job, nil
}

func (s *AdminService) writeBackupArchive(ctx context.Context, job *BackupJob) error {
	fh, err := os.OpenFile(job.ArchivePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer fh.Close()
	hasher := sha256.New()
	mw := io.MultiWriter(fh, hasher)
	gz := gzip.NewWriter(mw)
	tw := tar.NewWriter(gz)

	dbDumpPath := filepath.Join(filepath.Dir(job.ArchivePath), job.ID+".sql")
	if job.DatabaseBackend == "sqlite" {
		sqliteDump := filepath.Join(filepath.Dir(job.ArchivePath), job.ID+".db")
		if err := s.pg.SQLiteBackup(ctx, sqliteDump); err != nil {
			return fmt.Errorf("sqlite backup failed: %w", err)
		}
		defer os.Remove(sqliteDump)
		if err := addTarFile(tw, sqliteDump, "database.db"); err != nil {
			return err
		}
	} else if job.DatabaseBackend == "postgres" {
		cmd := exec.CommandContext(ctx, "pg_dump", "--no-owner", "--no-privileges")
		cmd.Env = append(os.Environ(),
			"PGHOST="+s.cfg.PostgresHost,
			fmt.Sprintf("PGPORT=%d", s.cfg.PostgresPort),
			"PGDATABASE="+s.cfg.PostgresDB,
			"PGUSER="+s.cfg.PostgresUser,
			"PGPASSWORD="+s.cfg.PostgresPassword,
		)
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("pg_dump failed: %w", err)
		}
		if err := os.WriteFile(dbDumpPath, out, 0o600); err != nil {
			return err
		}
		defer os.Remove(dbDumpPath)
		if err := addTarFile(tw, dbDumpPath, "database.sql"); err != nil {
			return err
		}
	}

	manifest := map[string]any{
		"schema_version":   1,
		"server_id":        s.serverID(),
		"created_at":       job.StartedAt,
		"database_backend": job.DatabaseBackend,
		"storage_backend":  job.StorageBackend,
		"include_media":    job.IncludeMedia,
		"includes_secrets": false,
	}
	raw, _ := json.MarshalIndent(manifest, "", "  ")
	if err := addTarBytes(tw, "manifest.json", raw); err != nil {
		return err
	}
	if job.StorageBackend == "local" && job.IncludeMedia {
		mediaRoot := s.cfg.LocalStorageRoot
		if mediaRoot == "" {
			mediaRoot = filepath.Join(s.cfg.DataDir, "media")
		}
		if err := addTarDir(tw, mediaRoot, "media"); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := fh.Sync(); err != nil {
		return err
	}
	info, err := os.Stat(job.ArchivePath)
	if err != nil {
		return err
	}
	job.SizeBytes = info.Size()
	_ = hasher
	return nil
}

func (s *AdminService) serverID() string {
	if s.runtime != nil {
		return s.runtime.ServerID
	}
	return ""
}

func addTarFile(tw *tar.Writer, path, name string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = name
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	fh, err := os.Open(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	_, err = io.Copy(tw, fh)
	return err
}

func addTarBytes(tw *tar.Writer, name string, data []byte) error {
	hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: time.Now()}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func addTarDir(tw *tar.Writer, root, prefix string) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return addTarFile(tw, path, filepath.Join(prefix, rel))
	})
}

// Backup ticket store (60s, single use).
type backupTicket struct {
	BackupID  string
	ExpiresAt time.Time
}

var backupTickets = struct {
	sync.Mutex
	items map[string]backupTicket
}{items: map[string]backupTicket{}}

// BackupDownloadTicket mirrors components.schemas.BackupDownloadTicketResponse.
type BackupDownloadTicket struct {
	DownloadURL      string `json:"download_url"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
	Filename         string `json:"filename"`
	SizeBytes        int64  `json:"size_bytes"`
	SHA256           string `json:"sha256"`
}

func (s *AdminService) CreateBackupDownloadTicket(ctx context.Context, p domain.AdminPrincipal, backupID string, guard domain.SensitiveActionGuard, clientIP string) (BackupDownloadTicket, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return BackupDownloadTicket{}, domain.ErrForbidden("仅平台超级管理员可下载备份")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return BackupDownloadTicket{}, err
	}
	var archivePath, status string
	var sizeBytes int64
	err := s.pg.Pool.QueryRow(ctx, `SELECT archive_path, status, size_bytes FROM backup_jobs WHERE id = $1`, backupID).Scan(&archivePath, &status, &sizeBytes)
	if err != nil {
		return BackupDownloadTicket{}, domain.ErrNotFound("备份不存在")
	}
	if status != "success" {
		return BackupDownloadTicket{}, domain.ErrConflict(domain.ErrCodeConflict, "备份未成功完成，无法下载")
	}
	if _, err := os.Stat(archivePath); err != nil {
		return BackupDownloadTicket{}, domain.ErrNotFound("备份归档不存在")
	}
	sum, _ := fileSHA(archivePath)
	ticket := uuid.NewString()
	backupTickets.Lock()
	backupTickets.items[ticket] = backupTicket{BackupID: backupID, ExpiresAt: time.Now().Add(60 * time.Second)}
	backupTickets.Unlock()
	reason := guard.Reason
	s.RecordConfigAudit(ctx, p, "签发备份下载票据", &reason, clientIP, map[string]any{"backup_id": backupID})
	return BackupDownloadTicket{
		DownloadURL:      "/api/v1/admin/system/backups/" + backupID + "/download?ticket=" + ticket,
		ExpiresInSeconds: 60,
		Filename:         filepath.Base(archivePath),
		SizeBytes:        sizeBytes,
		SHA256:           sum,
	}, nil
}

// ConsumeBackupTicket atomically consumes a download ticket.
func (s *AdminService) ConsumeBackupTicket(backupID, ticket string) (string, error) {
	backupTickets.Lock()
	entry, ok := backupTickets.items[ticket]
	if ok {
		delete(backupTickets.items, ticket)
	}
	backupTickets.Unlock()
	if !ok || entry.BackupID != backupID || time.Now().After(entry.ExpiresAt) {
		return "", domain.NewAppError(http.StatusGone, domain.ErrCodeGone, "下载票据已失效")
	}
	var archivePath, status string
	if err := s.pg.Pool.QueryRow(context.Background(), `SELECT archive_path, status FROM backup_jobs WHERE id = $1`, backupID).Scan(&archivePath, &status); err != nil || status != "success" {
		return "", domain.ErrNotFound("备份不存在")
	}
	return archivePath, nil
}

func (s *AdminService) DeleteBackup(ctx context.Context, p domain.AdminPrincipal, backupID string, guard domain.SensitiveActionGuard, clientIP string) error {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.ErrForbidden("仅平台超级管理员可删除备份")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return err
	}
	var archivePath, status string
	if err := s.pg.Pool.QueryRow(ctx, `SELECT archive_path, status FROM backup_jobs WHERE id = $1`, backupID).Scan(&archivePath, &status); err != nil {
		return domain.ErrNotFound("备份不存在")
	}
	if status == "running" {
		return domain.ErrConflict(domain.ErrCodeConflict, "备份正在运行，不能删除")
	}
	_ = os.Remove(archivePath)
	if _, err := s.pg.Pool.Exec(ctx, `DELETE FROM backup_jobs WHERE id = $1`, backupID); err != nil {
		return err
	}
	reason := guard.Reason
	s.RecordConfigAudit(ctx, p, "删除备份", &reason, clientIP, map[string]any{"backup_id": backupID})
	return nil
}

func fileSHA(path string) (string, error) {
	fh, err := os.Open(path)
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
