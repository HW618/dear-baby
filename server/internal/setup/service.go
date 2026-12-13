package setup

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/jackc/pgx/v5"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/redis/go-redis/v9"
)

// Service implements the one-time first-run setup contract.
type Service struct {
	rt      *config.Runtime
	tokens  *TokenStore
	logger  *slog.Logger
	version string

	mu  sync.Mutex
	now func() time.Time
}

// NewService wires the setup service on top of a loaded runtime.
func NewService(rt *config.Runtime, logger *slog.Logger, version string) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		rt:      rt,
		tokens:  NewTokenStore(rt.DataDir),
		logger:  logger,
		version: version,
		now:     time.Now,
	}
}

// Runtime exposes the runtime for handlers that need server identity.
func (s *Service) Runtime() *config.Runtime { return s.rt }

// Prepare ensures server identity and a setup token exist. It prints the
// plaintext token once, only to the host console/log.
func (s *Service) Prepare() error {
	if !s.rt.SetupRequired() {
		return nil
	}
	changed, err := s.rt.EnsureIdentity()
	if err != nil {
		return err
	}
	if changed || !s.rt.FileExists {
		if err := s.rt.Save(); err != nil {
			return fmt.Errorf("persist runtime config: %w", err)
		}
	}
	token, expires, generated, err := s.tokens.Ensure()
	if err != nil {
		return err
	}
	if generated {
		s.logger.Warn("first-run setup token issued; open the setup wizard and paste it",
			"setup_url", "/setup", "setup_token", token, "expires_at", expires.Format(time.RFC3339))
	} else {
		s.logger.Info("first-run setup is still pending; reuse the previously printed setup token",
			"setup_url", "/setup", "expires_at", expires.Format(time.RFC3339))
	}
	return nil
}

// SetupStatusResponse matches components.schemas.SetupStatusResponse.
type SetupStatusResponse struct {
	SetupRequired   bool       `json:"setup_required"`
	SetupCompleted  bool       `json:"setup_completed"`
	RestartRequired bool       `json:"restart_required"`
	SetupURL        *string    `json:"setup_url"`
	TokenConfigured bool       `json:"token_configured"`
	TokenExpiresAt  *time.Time `json:"token_expires_at"`
}

// Status is public and stays available after setup completes.
func (s *Service) Status() SetupStatusResponse {
	required := s.rt.SetupRequired()
	resp := SetupStatusResponse{
		SetupRequired:   required,
		SetupCompleted:  s.rt.Setup.Completed,
		RestartRequired: s.rt.RestartRequired(),
		TokenConfigured: s.tokens.Configured(),
		TokenExpiresAt:  s.tokens.ExpiresAt(),
	}
	if required {
		u := "/setup"
		resp.SetupURL = &u
	}
	return resp
}

// VerifyResponse matches components.schemas.SetupVerifyResponse.
type VerifyResponse struct {
	Valid     bool       `json:"valid"`
	ExpiresAt *time.Time `json:"expires_at"`
	ServerID  string     `json:"server_id"`
}

// Verify checks a token submitted in the request body.
func (s *Service) Verify(token string) (VerifyResponse, error) {
	if !s.rt.SetupRequired() {
		return VerifyResponse{}, s.completedError()
	}
	expires, err := s.tokens.Verify(token)
	if err != nil {
		return VerifyResponse{}, err
	}
	return VerifyResponse{Valid: true, ExpiresAt: &expires, ServerID: s.rt.ServerID}, nil
}

// Authenticate enforces X-Setup-Token on options/test/apply.
func (s *Service) Authenticate(header string) error {
	if !s.rt.SetupRequired() {
		return s.completedError()
	}
	_, err := s.tokens.Verify(strings.TrimSpace(header))
	return err
}

func (s *Service) completedError() *domain.AppError {
	details := map[string]any{}
	if s.rt.Setup.CompletedAt != nil {
		details["completed_at"] = s.rt.Setup.CompletedAt.UTC().Format(time.RFC3339)
	}
	return domain.NewAppError(http.StatusGone, domain.ErrCodeSetupAlreadyCompleted, "服务器已完成设置，请前往管理后台登录", details)
}

// PluginOption matches components.schemas.BackendPluginOption.
type PluginOption struct {
	ID                      string `json:"id"`
	Name                    string `json:"name"`
	Description             string `json:"description"`
	IsDefault               bool   `json:"is_default"`
	RequiresExternalService bool   `json:"requires_external_service"`
}

// BackendSummary is the sanitised BackendConfigSummary shape.
type BackendSummary struct {
	Database DatabaseSummary `json:"database"`
	Cache    CacheSummary    `json:"cache"`
	Storage  StorageSummary  `json:"storage"`
	Network  *NetworkSummary `json:"network,omitempty"`
}

type DatabaseSummary struct {
	Backend  string           `json:"backend"`
	SQLite   *SQLiteSummary   `json:"sqlite"`
	Postgres *PostgresSummary `json:"postgres"`
}

type SQLiteSummary struct {
	Path          string `json:"path"`
	BusyTimeoutMs int    `json:"busy_timeout_ms"`
	Synchronous   string `json:"synchronous"`
}

type PostgresSummary struct {
	Host               string `json:"host"`
	Port               int    `json:"port"`
	DBName             string `json:"db_name"`
	DBUser             string `json:"db_user"`
	SSLMode            string `json:"ssl_mode"`
	PoolMin            int    `json:"pool_min"`
	PoolMax            int    `json:"pool_max"`
	PasswordConfigured bool   `json:"password_configured"`
}

type CacheSummary struct {
	Backend string        `json:"backend"`
	Redis   *RedisSummary `json:"redis"`
}

type RedisSummary struct {
	Addr               string `json:"addr"`
	DB                 int    `json:"db"`
	PasswordConfigured bool   `json:"password_configured"`
}

type StorageSummary struct {
	Backend string        `json:"backend"`
	Local   *LocalSummary `json:"local"`
	S3      *S3Summary    `json:"s3"`
}

type LocalSummary struct {
	RootDir string `json:"root_dir"`
}

type S3Summary struct {
	Endpoint         string  `json:"endpoint"`
	BucketMasked     string  `json:"bucket_masked"`
	Region           string  `json:"region"`
	UsePathStyle     bool    `json:"use_path_style"`
	AccessKeyMasked  *string `json:"access_key_masked"`
	SecretConfigured bool    `json:"secret_configured"`
}

type NetworkSummary struct {
	LANBaseURL *string `json:"lan_base_url"`
	WANBaseURL *string `json:"wan_base_url"`
}

// OptionsResponse matches components.schemas.SetupOptionsResponse.
type OptionsResponse struct {
	ServerID        string         `json:"server_id"`
	DisplayName     string         `json:"display_name"`
	AdminExists     bool           `json:"admin_exists"`
	ForceAdminTwoFA bool           `json:"force_admin_twofa"`
	ConfigSource    string         `json:"config_source"`
	EnvOverrides    []string       `json:"env_overrides"`
	Defaults        BackendSummary `json:"defaults"`
	Effective       BackendSummary `json:"effective"`
	Database        []PluginOption `json:"database"`
	Cache           []PluginOption `json:"cache"`
	Storage         []PluginOption `json:"storage"`
}

// Options returns the wizard catalog plus the sanitised effective config.
func (s *Service) Options(ctx context.Context) OptionsResponse {
	defaults := config.DefaultRuntime(s.rt.DataDir)
	adminExists, _ := s.adminExists(ctx, s.rt.Database)
	return OptionsResponse{
		ServerID:        s.rt.ServerID,
		DisplayName:     s.rt.DisplayName,
		AdminExists:     adminExists,
		ForceAdminTwoFA: strings.EqualFold(strings.TrimSpace(getenv("FORCE_ADMIN_2FA")), "true"),
		ConfigSource:    s.rt.Source,
		EnvOverrides:    append([]string{}, s.rt.Overrides...),
		Defaults:        Summarize(defaults, true),
		Effective:       Summarize(s.rt, false),
		Database:        DatabaseOptions(),
		Cache:           CacheOptions(),
		Storage:         StorageOptions(),
	}
}

// The wizard only offers backends this build can start: SQLite/PostgreSQL,
// no-Redis/Redis and local/S3. Keeping the flags explicit prevents advertising
// an adapter that is not compiled in.
const (
	sqliteAdapterAvailable = true
	noneAdapterAvailable   = true
	localAdapterAvailable  = true
)

// DatabaseOptions lists the database plugins available in this build.
func DatabaseOptions() []PluginOption {
	out := []PluginOption{
		{ID: config.BackendPostgres, Name: "PostgreSQL 16+", Description: "复用已有 PostgreSQL 实例", IsDefault: true, RequiresExternalService: true},
	}
	if sqliteAdapterAvailable {
		out = append([]PluginOption{{ID: config.BackendSQLite, Name: "SQLite（内置）", Description: "零外部依赖，WAL 模式，单文件数据库", IsDefault: true}}, out...)
	}
	return out
}

// CacheOptions lists the ephemeral cache plugins available in this build.
func CacheOptions() []PluginOption {
	out := []PluginOption{
		{ID: config.BackendRedis, Name: "Redis 7+", Description: "临时态存入 Redis，会话吊销仍以数据库为准", IsDefault: true, RequiresExternalService: true},
	}
	if noneAdapterAvailable {
		out = append([]PluginOption{{ID: config.BackendNone, Name: "无 Redis（数据库临时态）", Description: "限流、验证码、OTP 存入当前数据库 ephemeral_kv", IsDefault: true}}, out...)
	}
	return out
}

// StorageOptions lists the object storage plugins available in this build.
func StorageOptions() []PluginOption {
	out := []PluginOption{
		{ID: config.BackendS3, Name: "S3 兼容存储", Description: "AWS S3 / MinIO / OSS / COS，经服务端代理读取", IsDefault: true, RequiresExternalService: true},
	}
	if localAdapterAvailable {
		out = append([]PluginOption{{ID: config.BackendLocal, Name: "本地目录", Description: "媒体写入 DATA_DIR/media，经服务端代理读取", IsDefault: true}}, out...)
	}
	return out
}

// Summarize converts a runtime into the sanitised contract shape.
func Summarize(rt *config.Runtime, isDefault bool) BackendSummary {
	db := DatabaseSummary{Backend: rt.Database.Backend}
	if rt.Database.Backend == config.BackendSQLite || isDefault {
		db.SQLite = &SQLiteSummary{
			Path:          rt.Database.SQLite.Path,
			BusyTimeoutMs: rt.Database.SQLite.BusyTimeoutMs,
			Synchronous:   rt.Database.SQLite.Synchronous,
		}
	}
	if rt.Database.Backend == config.BackendPostgres {
		db.Postgres = &PostgresSummary{
			Host:               rt.Database.Postgres.Host,
			Port:               rt.Database.Postgres.Port,
			DBName:             rt.Database.Postgres.DBName,
			DBUser:             rt.Database.Postgres.DBUser,
			SSLMode:            rt.Database.Postgres.SSLMode,
			PoolMin:            rt.Database.Postgres.PoolMin,
			PoolMax:            rt.Database.Postgres.PoolMax,
			PasswordConfigured: rt.Database.Postgres.Password != "",
		}
	}
	cache := CacheSummary{Backend: rt.Cache.Backend}
	if rt.Cache.Backend == config.BackendRedis {
		cache.Redis = &RedisSummary{
			Addr:               rt.Cache.Redis.Addr,
			DB:                 rt.Cache.Redis.DB,
			PasswordConfigured: rt.Cache.Redis.Password != "",
		}
	}
	storage := StorageSummary{Backend: rt.Storage.Backend}
	if rt.Storage.Backend == config.BackendLocal {
		storage.Local = &LocalSummary{RootDir: rt.Storage.Local.RootDir}
	}
	if rt.Storage.Backend == config.BackendS3 {
		var ak *string
		if masked := MaskAccessKey(rt.Storage.S3.AccessKey); masked != "" {
			ak = &masked
		}
		storage.S3 = &S3Summary{
			Endpoint:         rt.Storage.S3.Endpoint,
			BucketMasked:     MaskBucket(rt.Storage.S3.Bucket),
			Region:           rt.Storage.S3.Region,
			UsePathStyle:     rt.Storage.S3.UsePathStyle,
			AccessKeyMasked:  ak,
			SecretConfigured: rt.Storage.S3.SecretKey != "",
		}
	}
	network := &NetworkSummary{LANBaseURL: rt.Network.LANBaseURL, WANBaseURL: rt.Network.WANBaseURL}
	return BackendSummary{Database: db, Cache: cache, Storage: storage, Network: network}
}

// MaskBucket keeps only the first two and last two characters.
func MaskBucket(bucket string) string {
	if len(bucket) <= 4 {
		return "••••"
	}
	return bucket[:2] + "••••" + bucket[len(bucket)-2:]
}

// MaskAccessKey keeps a short prefix so operators can identify the key.
func MaskAccessKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 4 {
		return "••••"
	}
	return key[:4] + "••••"
}

// ComponentCheckResult matches components.schemas.BackendComponentCheckResult.
type ComponentCheckResult struct {
	OK                 bool           `json:"ok"`
	Backend            string         `json:"backend"`
	LatencyMs          int            `json:"latency_ms"`
	Message            string         `json:"message"`
	NonEmpty           *bool          `json:"non_empty,omitempty"`
	ExistingAdminCount *int           `json:"existing_admin_count,omitempty"`
	Details            map[string]any `json:"details,omitempty"`
}

// TestRequest matches components.schemas.BackendTestRequest.
type TestRequest struct {
	Database *config.DatabaseConfig `json:"database"`
	Cache    *config.CacheConfig    `json:"cache"`
	Storage  *config.StorageConfig  `json:"storage"`
}

// TestResponse matches components.schemas.BackendTestResponse.
type TestResponse struct {
	AllOK   bool                             `json:"all_ok"`
	Results map[string]*ComponentCheckResult `json:"results"`
}

// Test checks the requested (or effective) backends without persisting anything.
func (s *Service) Test(ctx context.Context, req TestRequest) TestResponse {
	db := s.rt.Database
	if req.Database != nil {
		db = *req.Database
	}
	cache := s.rt.Cache
	if req.Cache != nil {
		cache = *req.Cache
	}
	storage := s.rt.Storage
	if req.Storage != nil {
		storage = *req.Storage
	}
	dbResult := s.testDatabase(ctx, db)
	cacheResult := s.testCache(ctx, db, cache)
	storageResult := s.testStorage(ctx, storage)
	return TestResponse{
		AllOK: dbResult.OK && cacheResult.OK && storageResult.OK,
		Results: map[string]*ComponentCheckResult{
			"database": dbResult,
			"cache":    cacheResult,
			"storage":  storageResult,
		},
	}
}

func (s *Service) testDatabase(ctx context.Context, db config.DatabaseConfig) *ComponentCheckResult {
	start := time.Now()
	res := &ComponentCheckResult{Backend: db.Backend}
	switch db.Backend {
	case config.BackendPostgres:
		dsn := postgresDSN(db.Postgres)
		connCfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			res.Message = "PostgreSQL 连接参数无效"
			res.Details = map[string]any{"reason": err.Error()}
			return res
		}
		conn, err := pgx.ConnectConfig(ctx, connCfg)
		if err != nil {
			res.Message = "无法连接 PostgreSQL"
			res.Details = map[string]any{"reason": sanitizeDBError(err)}
			res.LatencyMs = int(time.Since(start).Milliseconds())
			return res
		}
		defer conn.Close(context.Background())
		if err := conn.Ping(ctx); err != nil {
			res.Message = "PostgreSQL PING 失败"
			res.Details = map[string]any{"reason": sanitizeDBError(err)}
			res.LatencyMs = int(time.Since(start).Milliseconds())
			return res
		}
		count, hasAdminTable, err := adminCount(ctx, conn)
		if err != nil {
			res.Message = "读取目标数据库结构失败"
			res.Details = map[string]any{"reason": err.Error()}
			res.LatencyMs = int(time.Since(start).Milliseconds())
			return res
		}
		nonEmpty := hasAdminTable && count > 0
		res.NonEmpty = &nonEmpty
		res.ExistingAdminCount = &count
		res.OK = true
		res.LatencyMs = int(time.Since(start).Milliseconds())
		if nonEmpty {
			res.Message = fmt.Sprintf("连接正常，目标库已有 %d 个管理员（将跳过创建）", count)
		} else {
			res.Message = "连接正常，目标库为空或尚未初始化管理员"
		}
		return res
	case config.BackendSQLite:
		count, hasTable, err := repo.ProbeSQLiteAdminCount(ctx, db.SQLite.Path)
		res.LatencyMs = int(time.Since(start).Milliseconds())
		if err != nil {
			res.Message = "无法打开 SQLite 数据库文件"
			res.Details = map[string]any{"reason": err.Error()}
			return res
		}
		nonEmpty := hasTable && count > 0
		res.NonEmpty = &nonEmpty
		res.ExistingAdminCount = &count
		res.OK = true
		if nonEmpty {
			res.Message = fmt.Sprintf("SQLite 文件可读写，已有 %d 个管理员（将跳过创建）", count)
		} else {
			res.Message = "SQLite 文件可读写，目标库为空或尚未初始化管理员"
		}
		return res
	default:
		res.Message = "未知数据库后端"
		return res
	}
}

func (s *Service) testCache(ctx context.Context, db config.DatabaseConfig, cache config.CacheConfig) *ComponentCheckResult {
	start := time.Now()
	res := &ComponentCheckResult{Backend: cache.Backend}
	switch cache.Backend {
	case config.BackendRedis:
		client := redis.NewClient(&redis.Options{
			Addr:         cache.Redis.Addr,
			Password:     cache.Redis.Password,
			DB:           cache.Redis.DB,
			DialTimeout:  3 * time.Second,
			ReadTimeout:  3 * time.Second,
			WriteTimeout: 3 * time.Second,
		})
		defer client.Close()
		err := client.Ping(ctx).Err()
		res.LatencyMs = int(time.Since(start).Milliseconds())
		if err != nil {
			res.Message = "Redis PING 失败"
			res.Details = map[string]any{"reason": err.Error()}
			return res
		}
		res.OK = true
		res.Message = "Redis PING 正常"
		return res
	case config.BackendNone:
		// cache=none stores temporary state in the target database, so the
		// database backend must be reachable. The ephemeral_kv table itself is
		// created by migrations during Apply.
		switch db.Backend {
		case config.BackendPostgres:
			conn, err := connectPostgres(ctx, db)
			res.LatencyMs = int(time.Since(start).Milliseconds())
			if err != nil {
				res.Message = "无法连接数据库，临时态存储不可用"
				res.Details = map[string]any{"reason": sanitizeDBError(err)}
				return res
			}
			defer conn.Close(context.Background())
			if err := conn.Ping(ctx); err != nil {
				res.Message = "数据库 PING 失败，临时态存储不可用"
				res.Details = map[string]any{"reason": sanitizeDBError(err)}
				return res
			}
		case config.BackendSQLite:
			path := strings.TrimSpace(db.SQLite.Path)
			if path == "" {
				res.Message = "cache=none 需要 SQLite 数据库路径"
				return res
			}
			if dir := filepath.Dir(path); dir != "" {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					res.Message = "SQLite 目录不可写，临时态存储不可用"
					res.Details = map[string]any{"reason": err.Error()}
					return res
				}
			}
			res.LatencyMs = int(time.Since(start).Milliseconds())
		default:
			res.Message = "cache=none 需要可用的数据库后端"
			return res
		}
		res.OK = true
		res.Message = "将使用数据库 ephemeral_kv 存储限流、验证码与临时票据"
		return res
	default:
		res.Message = "未知缓存后端"
		return res
	}
}

func (s *Service) testStorage(ctx context.Context, storage config.StorageConfig) *ComponentCheckResult {
	start := time.Now()
	res := &ComponentCheckResult{Backend: storage.Backend}
	switch storage.Backend {
	case config.BackendS3:
		client, err := newS3Client(storage.S3)
		if err != nil {
			res.Message = "S3 连接参数无效"
			res.Details = map[string]any{"reason": err.Error()}
			return res
		}
		exists, err := client.BucketExists(ctx, storage.S3.Bucket)
		res.LatencyMs = int(time.Since(start).Milliseconds())
		if err != nil {
			res.Message = "无法访问 S3 Bucket"
			res.Details = map[string]any{"reason": err.Error()}
			return res
		}
		if !exists {
			res.Message = "S3 Bucket 不存在"
			res.Details = map[string]any{"bucket_masked": MaskBucket(storage.S3.Bucket)}
			return res
		}
		probeKey := fmt.Sprintf(".healthcheck/probe-%d.txt", time.Now().UnixNano())
		_, putErr := client.PutObject(ctx, storage.S3.Bucket, probeKey, strings.NewReader("dear-baby-ok"), 12, minio.PutObjectOptions{ContentType: "text/plain"})
		if putErr != nil {
			res.Message = "S3 写入测试失败"
			res.Details = map[string]any{"reason": putErr.Error()}
			return res
		}
		_ = client.RemoveObject(ctx, storage.S3.Bucket, probeKey, minio.RemoveObjectOptions{})
		res.OK = true
		res.Message = "S3 Bucket 可读写"
		return res
	case config.BackendLocal:
		root := strings.TrimSpace(storage.Local.RootDir)
		if root == "" {
			res.Message = "本地存储目录不能为空"
			return res
		}
		if err := os.MkdirAll(root, 0o700); err != nil {
			res.Message = "无法创建本地存储目录"
			res.Details = map[string]any{"reason": err.Error()}
			return res
		}
		probe, err := os.CreateTemp(root, ".setup-probe-*")
		if err != nil {
			res.Message = "本地存储目录不可写"
			res.Details = map[string]any{"reason": err.Error()}
			return res
		}
		name := probe.Name()
		_ = probe.Close()
		_ = os.Remove(name)
		res.LatencyMs = int(time.Since(start).Milliseconds())
		res.OK = true
		res.Message = "本地存储目录可读写"
		return res
	default:
		res.Message = "未知对象存储后端"
		return res
	}
}

func newS3Client(cfg config.S3Config) (*minio.Client, error) {
	u, err := url.Parse(strings.TrimSpace(cfg.Endpoint))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid S3 endpoint")
	}
	lookup := minio.BucketLookupAuto
	if cfg.UsePathStyle {
		lookup = minio.BucketLookupPath
	}
	opts := &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:       strings.EqualFold(u.Scheme, "https"),
		Region:       cfg.Region,
		BucketLookup: lookup,
	}
	if opts.Secure {
		opts.Transport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	}
	return minio.New(u.Host, opts)
}

// AdminInput matches SetupApplyRequest.admin.
type AdminInput struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

// ApplyRequest matches components.schemas.SetupApplyRequest.
type ApplyRequest struct {
	DisplayName             *string               `json:"display_name"`
	Database                config.DatabaseConfig `json:"database"`
	Cache                   config.CacheConfig    `json:"cache"`
	Storage                 config.StorageConfig  `json:"storage"`
	Network                 *config.NetworkConfig `json:"network"`
	Admin                   *AdminInput           `json:"admin"`
	AcknowledgeExistingData bool                  `json:"acknowledge_existing_data"`
}

// ApplyResponse matches components.schemas.SetupApplyResponse.
type ApplyResponse struct {
	ServerID             string `json:"server_id"`
	SetupCompleted       bool   `json:"setup_completed"`
	RestartRequired      bool   `json:"restart_required"`
	AdminCreated         bool   `json:"admin_created"`
	AdminSkippedExisting bool   `json:"admin_skipped_existing"`
	MigrationVersion     string `json:"migration_version"`
	Message              string `json:"message"`
}

// Apply migrates the target database, creates the first administrator and
// atomically persists config.json. It never restarts the process.
func (s *Service) Apply(ctx context.Context, req ApplyRequest) (ApplyResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.rt.SetupRequired() {
		return ApplyResponse{}, s.completedError()
	}
	if err := s.detectEnvConflicts(req); err != nil {
		return ApplyResponse{}, err
	}
	if req.Database.Backend == config.BackendSQLite {
		if strings.TrimSpace(req.Database.SQLite.Path) == "" {
			req.Database.SQLite.Path = strings.TrimSpace(s.rt.Database.SQLite.Path)
		}
		if strings.TrimSpace(req.Database.SQLite.Path) == "" {
			req.Database.SQLite.Path = filepath.Join(s.rt.DataDir, "dearbaby.db")
		}
		if req.Database.SQLite.BusyTimeoutMs <= 0 {
			req.Database.SQLite.BusyTimeoutMs = 5000
		}
		if strings.TrimSpace(req.Database.SQLite.Synchronous) == "" {
			req.Database.SQLite.Synchronous = "FULL"
		}
	}
	if req.Storage.Backend == config.BackendLocal && strings.TrimSpace(req.Storage.Local.RootDir) == "" {
		req.Storage.Local.RootDir = strings.TrimSpace(s.rt.Storage.Local.RootDir)
		if req.Storage.Local.RootDir == "" {
			req.Storage.Local.RootDir = filepath.Join(s.rt.DataDir, "media")
		}
	}
	if req.Database.Backend != config.BackendPostgres && req.Database.Backend != config.BackendSQLite {
		return ApplyResponse{}, backendTestFailed("database", "未知数据库后端")
	}
	if req.Cache.Backend != config.BackendRedis && req.Cache.Backend != config.BackendNone {
		return ApplyResponse{}, backendTestFailed("cache", "未知缓存后端")
	}
	if req.Storage.Backend != config.BackendS3 && req.Storage.Backend != config.BackendLocal {
		return ApplyResponse{}, backendTestFailed("storage", "未知对象存储后端")
	}

	test := s.Test(ctx, TestRequest{Database: &req.Database, Cache: &req.Cache, Storage: &req.Storage})
	if !test.AllOK {
		for _, key := range []string{"database", "cache", "storage"} {
			if res := test.Results[key]; res != nil && !res.OK {
				return ApplyResponse{}, backendTestFailed(key, res.Message)
			}
		}
		return ApplyResponse{}, backendTestFailed("database", "后端连通性测试未通过")
	}

	var db *repo.Postgres
	var migrationVersion string
	var err error
	if req.Database.Backend == config.BackendSQLite {
		db, err = repo.OpenSQLite(ctx, repo.SQLiteConfig{
			Path:          req.Database.SQLite.Path,
			BusyTimeoutMs: req.Database.SQLite.BusyTimeoutMs,
			Synchronous:   req.Database.SQLite.Synchronous,
		})
		if err != nil {
			return ApplyResponse{}, domain.NewAppError(http.StatusUnprocessableEntity, domain.ErrCodeBackendTestFailed,
				"SQLite 初始化失败", map[string]any{"backend": "database", "reason": err.Error()})
		}
		migrationVersion = "0002_seed"
	} else {
		dsn := postgresDSN(req.Database.Postgres)
		migrationVersion, err = RunPostgresMigrations(ctx, dsn)
		if err != nil {
			return ApplyResponse{}, domain.NewAppError(http.StatusUnprocessableEntity, domain.ErrCodeBackendTestFailed,
				"目标数据库迁移失败", map[string]any{"backend": "database", "reason": err.Error()})
		}
		db, err = repo.NewPostgres(ctx, dsn)
		if err != nil {
			return ApplyResponse{}, backendTestFailed("database", "无法连接 PostgreSQL")
		}
	}
	defer db.Close()

	count, _, err := db.CountAdmins(ctx)
	if err != nil {
		return ApplyResponse{}, domain.ErrInternal("读取目标数据库管理员失败")
	}
	adminCreated := false
	adminSkipped := count > 0
	if !adminSkipped {
		if req.Admin == nil {
			return ApplyResponse{}, domain.ErrValidation("目标库没有管理员，请填写首个超级管理员邮箱、用户名和密码")
		}
		admin := *req.Admin
		admin.Email = strings.ToLower(strings.TrimSpace(admin.Email))
		admin.Name = strings.TrimSpace(admin.Name)
		if !strings.Contains(admin.Email, "@") || admin.Name == "" {
			return ApplyResponse{}, domain.ErrValidation("管理员邮箱或用户名不合法")
		}
		if err := domain.ValidateAdminPassword(admin.Password, admin.Email); err != nil {
			return ApplyResponse{}, domain.ErrValidation(err.Error())
		}
		hash, err := domain.HashPassword(admin.Password)
		if err != nil {
			return ApplyResponse{}, domain.ErrInternal("生成管理员密码哈希失败")
		}
		forceTwoFA := strings.EqualFold(strings.TrimSpace(getenv("FORCE_ADMIN_2FA")), "true")
		if err := db.InsertAdminIfMissing(ctx, admin.Name, admin.Email, hash, forceTwoFA); err != nil {
			return ApplyResponse{}, domain.NewAppError(http.StatusUnprocessableEntity, domain.ErrCodeBackendTestFailed,
				"创建首个管理员失败", map[string]any{"backend": "database", "reason": err.Error()})
		}
		adminCreated = true
	}

	if changed, err := s.rt.EnsureIdentity(); err != nil {
		return ApplyResponse{}, err
	} else if changed {
		// Persisted below with the rest of the config.
	}
	if err := db.UpsertAppMeta(ctx, "server_id", s.rt.ServerID); err != nil {
		return ApplyResponse{}, domain.ErrInternal("写入 server_id 失败")
	}
	displayName := s.rt.DisplayName
	if req.DisplayName != nil && strings.TrimSpace(*req.DisplayName) != "" {
		displayName = strings.TrimSpace(*req.DisplayName)
	}
	if err := db.UpsertAppMeta(ctx, "display_name", displayName); err != nil {
		return ApplyResponse{}, domain.ErrInternal("写入显示名失败")
	}
	_ = db.UpsertAppMeta(ctx, "schema_version", fmt.Sprintf("%d", config.RuntimeSchemaVersion))
	_ = db.UpsertAppMeta(ctx, "setup_completed", "true")

	completedAt := s.now().UTC()
	s.rt.DisplayName = displayName
	s.rt.Database = sanitizeDatabase(req.Database)
	s.rt.Cache = sanitizeCache(req.Cache)
	s.rt.Storage = sanitizeStorage(req.Storage)
	if req.Network != nil {
		s.rt.Network = *req.Network
	}
	s.rt.Setup = config.SetupState{Completed: true, CompletedAt: &completedAt}
	if err := s.rt.Save(); err != nil {
		return ApplyResponse{}, domain.ErrInternal("写入 config.json 失败：" + err.Error())
	}
	if err := s.tokens.Consume(); err != nil {
		s.logger.Warn("remove setup.hash failed", "err", err)
	}
	s.rt.MarkBootSnapshot()

	message := "设置已应用。请重启宿主机上的 dearbaby-server 使新的后端配置生效。"
	if adminSkipped {
		message = "设置已应用，已沿用目标库现有管理员。请重启宿主机上的 dearbaby-server 使配置生效。"
	}
	return ApplyResponse{
		ServerID:             s.rt.ServerID,
		SetupCompleted:       true,
		RestartRequired:      true,
		AdminCreated:         adminCreated,
		AdminSkippedExisting: adminSkipped,
		MigrationVersion:     MigrationVersionLabel(migrationVersion),
		Message:              message,
	}, nil
}

func sanitizeDatabase(in config.DatabaseConfig) config.DatabaseConfig {
	in.Backend = strings.ToLower(strings.TrimSpace(in.Backend))
	in.Postgres.DSN = strings.TrimSpace(in.Postgres.DSN)
	in.Postgres.Host = strings.TrimSpace(in.Postgres.Host)
	in.Postgres.DBName = strings.TrimSpace(in.Postgres.DBName)
	in.Postgres.DBUser = strings.TrimSpace(in.Postgres.DBUser)
	if in.Postgres.Port == 0 {
		in.Postgres.Port = 5432
	}
	if in.Postgres.SSLMode == "" {
		in.Postgres.SSLMode = "disable"
	}
	if in.Postgres.PoolMin == 0 {
		in.Postgres.PoolMin = 4
	}
	if in.Postgres.PoolMax == 0 {
		in.Postgres.PoolMax = 30
	}
	return in
}

func sanitizeCache(in config.CacheConfig) config.CacheConfig {
	in.Backend = strings.ToLower(strings.TrimSpace(in.Backend))
	in.Redis.Addr = strings.TrimSpace(in.Redis.Addr)
	return in
}

func sanitizeStorage(in config.StorageConfig) config.StorageConfig {
	in.Backend = strings.ToLower(strings.TrimSpace(in.Backend))
	in.S3.Endpoint = strings.TrimSpace(in.S3.Endpoint)
	in.S3.Bucket = strings.TrimSpace(in.S3.Bucket)
	in.S3.Region = strings.TrimSpace(in.S3.Region)
	if in.S3.Region == "" {
		in.S3.Region = "us-east-1"
	}
	in.Local.RootDir = strings.TrimSpace(in.Local.RootDir)
	return in
}

// detectEnvConflicts returns SETUP_ENV_OVERRIDE when a submitted value differs
// from an environment-locked effective value.
func (s *Service) detectEnvConflicts(req ApplyRequest) error {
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
	if req.Network != nil {
		if req.Network.LANBaseURL != nil {
			eff := ""
			if s.rt.Network.LANBaseURL != nil {
				eff = *s.rt.Network.LANBaseURL
			}
			add("network.lan_base_url", "LAN_BASE_URL", *req.Network.LANBaseURL, eff)
		}
		if req.Network.WANBaseURL != nil {
			eff := ""
			if s.rt.Network.WANBaseURL != nil {
				eff = *s.rt.Network.WANBaseURL
			}
			add("network.wan_base_url", envKeyFor("WAN_BASE_URL", "PUBLIC_BASE_URL"), *req.Network.WANBaseURL, eff)
		}
	}
	if len(conflicts) > 0 {
		return domain.NewAppError(http.StatusConflict, domain.ErrCodeSetupEnvOverride,
			"提交值与环境变量覆盖冲突，请修改环境变量后重试", map[string]any{"conflicts": conflicts})
	}
	return nil
}

func envKeyFor(primary, fallback string) string {
	if strings.TrimSpace(getenv(primary)) != "" {
		return primary
	}
	return fallback
}

func (s *Service) adminExists(ctx context.Context, db config.DatabaseConfig) (bool, error) {
	if db.Backend == config.BackendSQLite {
		count, hasTable, err := repo.ProbeSQLiteAdminCount(ctx, db.SQLite.Path)
		if err != nil {
			return false, err
		}
		return hasTable && count > 0, nil
	}
	if db.Backend != config.BackendPostgres {
		return false, nil
	}
	conn, err := connectPostgres(ctx, db)
	if err != nil {
		return false, err
	}
	defer conn.Close(context.Background())
	count, hasTable, err := adminCount(ctx, conn)
	if err != nil {
		return false, err
	}
	return hasTable && count > 0, nil
}

func connectPostgres(ctx context.Context, db config.DatabaseConfig) (*pgx.Conn, error) {
	connCfg, err := pgx.ParseConfig(postgresDSN(db.Postgres))
	if err != nil {
		return nil, err
	}
	return pgx.ConnectConfig(ctx, connCfg)
}

func adminCount(ctx context.Context, conn *pgx.Conn) (count int, hasTable bool, err error) {
	if err := conn.QueryRow(ctx, `SELECT to_regclass('public.admin_users') IS NOT NULL`).Scan(&hasTable); err != nil {
		return 0, false, err
	}
	if !hasTable {
		return 0, false, nil
	}
	if err := conn.QueryRow(ctx, `SELECT count(*)::int FROM admin_users`).Scan(&count); err != nil {
		return 0, true, err
	}
	return count, true, nil
}

func backendTestFailed(backend, reason string) *domain.AppError {
	return domain.NewAppError(http.StatusUnprocessableEntity, domain.ErrCodeBackendTestFailed,
		"后端测试未通过："+reason, map[string]any{"backend": backend, "reason": reason})
}

func postgresDSN(p config.PostgresConfig) string {
	if strings.TrimSpace(p.DSN) != "" {
		return p.DSN
	}
	host := p.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := p.Port
	if port == 0 {
		port = 5432
	}
	dbName := p.DBName
	if dbName == "" {
		dbName = "dear_baby"
	}
	sslMode := p.SSLMode
	if sslMode == "" {
		sslMode = "disable"
	}
	u := &url.URL{Scheme: "postgres", Host: fmt.Sprintf("%s:%d", host, port), Path: "/" + dbName}
	if p.DBUser != "" {
		if p.Password != "" {
			u.User = url.UserPassword(p.DBUser, p.Password)
		} else {
			u.User = url.User(p.DBUser)
		}
	}
	q := u.Query()
	q.Set("sslmode", sslMode)
	u.RawQuery = q.Encode()
	return u.String()
}

// sanitizeDBError strips the DSN that pgx includes in connection errors.
func sanitizeDBError(err error) string {
	msg := err.Error()
	if idx := strings.Index(msg, "postgres://"); idx >= 0 {
		msg = msg[:idx] + "postgres://<redacted>"
	}
	return msg
}

func getenv(key string) string { return strings.TrimSpace(os.Getenv(key)) }
