package setup

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/minio/minio-go/v7"
)

// BackendStatus is the per-component status shape used by the admin backend
// page.
type BackendStatus struct {
	Status    string  `json:"status"`
	LatencyMs *int    `json:"latency_ms"`
	Message   *string `json:"message"`
}

// BackendsResponse matches components.schemas.AdminBackendsResponse.
type BackendsResponse struct {
	ServerID        string            `json:"server_id"`
	ConfigSource    string            `json:"config_source"`
	EnvOverrides    []string          `json:"env_overrides"`
	RestartRequired bool              `json:"restart_required"`
	Active          BackendSummary    `json:"active"`
	Staged          *BackendSummary   `json:"staged"`
	Available       BackendsAvailable `json:"available"`
	Statuses        BackendsStatuses  `json:"statuses"`
}

type BackendsAvailable struct {
	Database []PluginOption `json:"database"`
	Cache    []PluginOption `json:"cache"`
	Storage  []PluginOption `json:"storage"`
}

type BackendsStatuses struct {
	Database BackendStatus `json:"database"`
	Cache    BackendStatus `json:"cache"`
	Storage  BackendStatus `json:"storage"`
}

// BackendsUpdateRequest is the validated payload for PUT /admin/system/backends.
type BackendsUpdateRequest struct {
	Database               config.DatabaseConfig `json:"database"`
	Cache                  config.CacheConfig    `json:"cache"`
	Storage                config.StorageConfig  `json:"storage"`
	AcknowledgeNoMigration bool                  `json:"acknowledge_no_migration"`
}

// Backends returns the active/staged backend view with health status.
func (s *Service) Backends(ctx context.Context) BackendsResponse {
	active := s.rt.ActiveRuntime()
	test := s.Test(ctx, TestRequest{Database: &active.Database, Cache: &active.Cache, Storage: &active.Storage})
	resp := BackendsResponse{
		ServerID:        s.rt.ServerID,
		ConfigSource:    s.rt.Source,
		EnvOverrides:    append([]string{}, s.rt.Overrides...),
		RestartRequired: s.rt.RestartRequired(),
		Active:          Summarize(active, false),
		Available: BackendsAvailable{
			Database: DatabaseOptions(),
			Cache:    CacheOptions(),
			Storage:  StorageOptions(),
		},
		Statuses: BackendsStatuses{
			Database: backendStatus(respResult(test, "database")),
			Cache:    backendStatus(respResult(test, "cache")),
			Storage:  backendStatus(respResult(test, "storage")),
		},
	}
	if resp.RestartRequired {
		staged := Summarize(s.rt, false)
		resp.Staged = &staged
	}
	return resp
}

func respResult(test TestResponse, key string) *ComponentCheckResult {
	if test.Results == nil {
		return nil
	}
	return test.Results[key]
}

func backendStatus(res *ComponentCheckResult) BackendStatus {
	if res == nil {
		msg := "未检测"
		return BackendStatus{Status: "down", Message: &msg}
	}
	status := "healthy"
	if !res.OK {
		status = "down"
	}
	latency := res.LatencyMs
	msg := res.Message
	return BackendStatus{Status: status, LatencyMs: &latency, Message: &msg}
}

// SaveBackends validates, tests and persists a target backend selection. It
// never hot-swaps a backend: the caller must restart the host process.
func (s *Service) SaveBackends(ctx context.Context, req BackendsUpdateRequest) (BackendsResponse, error) {
	if req.Database.Backend != config.BackendPostgres {
		return BackendsResponse{}, backendTestFailed("database", "本版本尚未启用 SQLite 后端")
	}
	if req.Cache.Backend != config.BackendRedis && req.Cache.Backend != config.BackendNone {
		return BackendsResponse{}, backendTestFailed("cache", "未知缓存后端")
	}
	if req.Storage.Backend != config.BackendS3 && req.Storage.Backend != config.BackendLocal {
		return BackendsResponse{}, backendTestFailed("storage", "未知对象存储后端")
	}
	if err := s.backendEnvConflicts(req); err != nil {
		return BackendsResponse{}, err
	}
	if req.Database.Backend == config.BackendSQLite && strings.TrimSpace(req.Database.SQLite.Path) == "" {
		req.Database.SQLite.Path = strings.TrimSpace(s.rt.Database.SQLite.Path)
		if req.Database.SQLite.Path == "" {
			req.Database.SQLite.Path = filepath.Join(s.rt.DataDir, "dearbaby.db")
		}
	}
	if req.Storage.Backend == config.BackendLocal && strings.TrimSpace(req.Storage.Local.RootDir) == "" {
		req.Storage.Local.RootDir = strings.TrimSpace(s.rt.Storage.Local.RootDir)
		if req.Storage.Local.RootDir == "" {
			req.Storage.Local.RootDir = filepath.Join(s.rt.DataDir, "media")
		}
	}
	active := s.rt.ActiveRuntime()
	// Blank secret fields mean "keep the currently active secret"; the admin
	// page never receives the plaintext value to echo back.
	if req.Database.Postgres.Password == "" {
		req.Database.Postgres.Password = active.Database.Postgres.Password
	}
	if req.Cache.Redis.Password == "" {
		req.Cache.Redis.Password = active.Cache.Redis.Password
	}
	if req.Storage.S3.AccessKey == "" {
		req.Storage.S3.AccessKey = active.Storage.S3.AccessKey
	}
	if req.Storage.S3.SecretKey == "" {
		req.Storage.S3.SecretKey = active.Storage.S3.SecretKey
	}
	if req.Storage.S3.Bucket == "" {
		req.Storage.S3.Bucket = active.Storage.S3.Bucket
	}
	test := s.Test(ctx, TestRequest{Database: &req.Database, Cache: &req.Cache, Storage: &req.Storage})
	if !test.AllOK {
		for _, key := range []string{"database", "cache", "storage"} {
			if res := test.Results[key]; res != nil && !res.OK {
				return BackendsResponse{}, backendTestFailed(key, res.Message)
			}
		}
		return BackendsResponse{}, backendTestFailed("database", "后端测试未通过")
	}

	databaseChanged := req.Database.Backend != active.Database.Backend
	storageChanged := req.Storage.Backend != active.Storage.Backend
	if databaseChanged && !req.AcknowledgeNoMigration {
		count, _ := s.adminExistsCount(ctx, req.Database)
		if count > 0 {
			return BackendsResponse{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackendSwitchRequiresMigration,
				"目标数据库非空，请先运行迁移工具或显式确认", map[string]any{
					"target": "database", "backend": req.Database.Backend, "existing_count": count,
				})
		}
	}
	if storageChanged && !req.AcknowledgeNoMigration {
		count, err := s.objectCount(ctx, req.Storage)
		if err == nil && count > 0 {
			return BackendsResponse{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeBackendSwitchRequiresMigration,
				"目标对象存储非空，请先运行媒体迁移工具或显式确认", map[string]any{
					"target": "storage", "backend": req.Storage.Backend, "existing_count": count,
				})
		}
	}

	s.rt.Database = sanitizeDatabase(req.Database)
	s.rt.Cache = sanitizeCache(req.Cache)
	s.rt.Storage = sanitizeStorage(req.Storage)
	if err := s.rt.Save(); err != nil {
		return BackendsResponse{}, domain.ErrInternal("写入 config.json 失败：" + err.Error())
	}
	return s.Backends(ctx), nil
}

func (s *Service) adminExistsCount(ctx context.Context, db config.DatabaseConfig) (int, error) {
	if db.Backend != config.BackendPostgres {
		return 0, nil
	}
	count, ok, err := s.countAdmins(ctx, db)
	if err != nil || !ok {
		return 0, err
	}
	return count, nil
}

func (s *Service) objectCount(ctx context.Context, storage config.StorageConfig) (int, error) {
	if storage.Backend == config.BackendLocal {
		return countLocalObjects(storage.Local.RootDir)
	}
	if storage.Backend != config.BackendS3 {
		return 0, nil
	}
	client, err := newS3Client(storage.S3)
	if err != nil {
		return 0, err
	}
	objects := client.ListObjects(ctx, storage.S3.Bucket, minio.ListObjectsOptions{Recursive: true, MaxKeys: 1})
	count := 0
	for object := range objects {
		if object.Err != nil {
			return count, object.Err
		}
		count++
		if count > 0 {
			// One object is enough to know the target is non-empty.
			return count, nil
		}
	}
	return count, nil
}

func (s *Service) backendEnvConflicts(req BackendsUpdateRequest) error {
	type conflict struct {
		Field     string `json:"field"`
		EnvKey    string `json:"env_key"`
		Requested string `json:"requested"`
		Effective string `json:"effective"`
	}
	locked := map[string]bool{}
	for _, key := range s.rt.Overrides {
		locked[key] = true
	}
	var conflicts []conflict
	add := func(field, envKey, requested, effective string) {
		if locked[field] && requested != "" && effective != "" && requested != effective {
			conflicts = append(conflicts, conflict{Field: field, EnvKey: envKey, Requested: requested, Effective: effective})
		}
	}
	add("database.backend", envKeyFor("DB_BACKEND", "DATABASE_URL"), req.Database.Backend, s.rt.Database.Backend)
	add("database.postgres.host", "POSTGRES_HOST", req.Database.Postgres.Host, s.rt.Database.Postgres.Host)
	add("database.postgres.db_name", "POSTGRES_DB", req.Database.Postgres.DBName, s.rt.Database.Postgres.DBName)
	add("database.postgres.db_user", "POSTGRES_USER", req.Database.Postgres.DBUser, s.rt.Database.Postgres.DBUser)
	add("cache.backend", "CACHE_BACKEND", req.Cache.Backend, s.rt.Cache.Backend)
	add("cache.redis.addr", "REDIS_ADDR", req.Cache.Redis.Addr, s.rt.Cache.Redis.Addr)
	add("storage.backend", "STORAGE_BACKEND", req.Storage.Backend, s.rt.Storage.Backend)
	add("storage.s3.endpoint", "S3_ENDPOINT", req.Storage.S3.Endpoint, s.rt.Storage.S3.Endpoint)
	add("storage.s3.bucket", "S3_BUCKET", req.Storage.S3.Bucket, s.rt.Storage.S3.Bucket)
	if len(conflicts) > 0 {
		return domain.NewAppError(http.StatusConflict, domain.ErrCodeSetupEnvOverride,
			"提交值与环境变量覆盖冲突，请修改环境变量后重试", map[string]any{"conflicts": conflicts})
	}
	return nil
}

func (s *Service) countAdmins(ctx context.Context, db config.DatabaseConfig) (int, bool, error) {
	if db.Backend != config.BackendPostgres {
		return 0, false, nil
	}
	conn, err := connectPostgres(ctx, db)
	if err != nil {
		return 0, false, err
	}
	defer conn.Close(context.Background())
	return adminCount(ctx, conn)
}

// countLocalObjects reports whether the target local directory already holds
// files. It stops at the first hit because only emptiness matters here.
func countLocalObjects(root string) (int, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return 0, nil
	}
	var count int
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		count++
		return fs.SkipAll
	})
	if err != nil {
		return 0, err
	}
	return count, nil
}
