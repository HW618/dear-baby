package config

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// V1.3 runtime configuration: <data_dir>/config.json merged with environment
// variables. The file is the durable source for setup state, backend choices
// and the stable server identity; environment variables always win.
const (
	RuntimeSchemaVersion = 1

	BackendSQLite   = "sqlite"
	BackendPostgres = "postgres"
	BackendNone     = "none"
	BackendRedis    = "redis"
	BackendLocal    = "local"
	BackendS3       = "s3"

	ConfigSourceDefaults = "defaults"
	ConfigSourceFile     = "file"
	ConfigSourceMixed    = "mixed"
	ConfigSourceEnv      = "env"

	DefaultDataDir     = "/data"
	DefaultDisplayName = "亲亲宝贝家庭服务器"
)

// SetupState records first-run completion. setup.completed is the only flag
// that moves the process from setup mode to normal mode.
type SetupState struct {
	Completed   bool       `json:"completed"`
	CompletedAt *time.Time `json:"completed_at"`
}

// NetworkConfig holds optional LAN/WAN discovery base URLs.
type NetworkConfig struct {
	LANBaseURL *string `json:"lan_base_url"`
	WANBaseURL *string `json:"wan_base_url"`
}

// SQLiteConfig holds SQLite backend settings.
type SQLiteConfig struct {
	Path          string `json:"path"`
	BusyTimeoutMs int    `json:"busy_timeout_ms"`
	Synchronous   string `json:"synchronous"`
}

// PostgresConfig holds PostgreSQL backend settings. Password stays in the
// 0600 config file and is never returned by an API response.
type PostgresConfig struct {
	DSN      string `json:"dsn"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	DBName   string `json:"db_name"`
	DBUser   string `json:"db_user"`
	Password string `json:"password"`
	SSLMode  string `json:"ssl_mode"`
	PoolMin  int    `json:"pool_min"`
	PoolMax  int    `json:"pool_max"`
}

// DatabaseConfig selects exactly one database backend.
type DatabaseConfig struct {
	Backend  string         `json:"backend"`
	SQLite   SQLiteConfig   `json:"sqlite"`
	Postgres PostgresConfig `json:"postgres"`
}

// RedisConfig holds optional Redis settings.
type RedisConfig struct {
	Addr     string `json:"addr"`
	Password string `json:"password"`
	DB       int    `json:"db"`
}

// CacheConfig selects exactly one ephemeral backend.
type CacheConfig struct {
	Backend string      `json:"backend"`
	Redis   RedisConfig `json:"redis"`
}

// LocalStorageConfig points at DATA_DIR/media by default.
type LocalStorageConfig struct {
	RootDir string `json:"root_dir"`
}

// S3Config holds S3-compatible object storage settings.
type S3Config struct {
	Endpoint     string `json:"endpoint"`
	Bucket       string `json:"bucket"`
	Region       string `json:"region"`
	AccessKey    string `json:"access_key"`
	SecretKey    string `json:"secret_key"`
	UsePathStyle bool   `json:"use_path_style"`
}

// StorageConfig selects exactly one object storage backend.
type StorageConfig struct {
	Backend string             `json:"backend"`
	Local   LocalStorageConfig `json:"local"`
	S3      S3Config           `json:"s3"`
}

// SecretsConfig holds generated application secrets. Values are only written
// to the 0600 config file and never echoed by an API response.
type SecretsConfig struct {
	JWTMemberSecret      string `json:"jwt_member_secret"`
	JWTAdminSecret       string `json:"jwt_admin_secret"`
	TOTPEncKey           string `json:"totp_enc_key"`
	MediaSigningSecret   string `json:"media_signing_secret"`
	FamilyCodeFeistelKey string `json:"family_code_feistel_key"`
}

// Runtime is the parsed config.json plus the metadata needed by the setup
// wizard and admin backend page (source and env override list).
type Runtime struct {
	SchemaVersion int            `json:"schema_version"`
	ServerID      string         `json:"server_id"`
	DisplayName   string         `json:"display_name"`
	Setup         SetupState     `json:"setup"`
	Network       NetworkConfig  `json:"network"`
	Database      DatabaseConfig `json:"database"`
	Cache         CacheConfig    `json:"cache"`
	Storage       StorageConfig  `json:"storage"`
	Secrets       SecretsConfig  `json:"secrets"`

	// DataDir and ConfigPath are derived at load time and never serialized.
	DataDir    string `json:"-"`
	ConfigPath string `json:"-"`
	// Source/Overrides describe where the backend selection came from.
	Source    string   `json:"-"`
	Overrides []string `json:"-"`
	// FileExists reports whether config.json was present at load time.
	FileExists bool `json:"-"`
	// fileExplicit records which backend groups were present in config.json.
	fileExplicit map[string]bool `json:"-"`
	// Boot snapshot used to detect staged (restart-pending) changes.
	bootSnapshot string         `json:"-"`
	bootDatabase DatabaseConfig `json:"-"`
	bootCache    CacheConfig    `json:"-"`
	bootStorage  StorageConfig  `json:"-"`
	bootNetwork  NetworkConfig  `json:"-"`
}

// RuntimeOptions controls file discovery.
type RuntimeOptions struct {
	DataDir    string
	ConfigPath string
}

// DefaultRuntime returns the documented zero-config defaults. SQLite/none/local
// are the contractual defaults even though this build may reject them at
// startup until the adapters land.
func DefaultRuntime(dataDir string) *Runtime {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = DefaultDataDir
	}
	mediaDir := filepath.Join(dataDir, "media")
	return &Runtime{
		SchemaVersion: RuntimeSchemaVersion,
		DisplayName:   DefaultDisplayName,
		Setup:         SetupState{Completed: false},
		Database: DatabaseConfig{
			Backend:  BackendSQLite,
			SQLite:   SQLiteConfig{Path: filepath.Join(dataDir, "dearbaby.db"), BusyTimeoutMs: 5000, Synchronous: "FULL"},
			Postgres: PostgresConfig{Port: 5432, SSLMode: "disable", PoolMin: 4, PoolMax: 30},
		},
		Cache:   CacheConfig{Backend: BackendNone},
		Storage: StorageConfig{Backend: BackendLocal, Local: LocalStorageConfig{RootDir: mediaDir}, S3: S3Config{Region: "us-east-1", UsePathStyle: true}},
	}
}

// ResolveRuntimeOptions derives DATA_DIR and the config path from flags and env.
func ResolveRuntimeOptions(flagConfigPath string) RuntimeOptions {
	dataDir := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = DefaultDataDir
	}
	configPath := strings.TrimSpace(flagConfigPath)
	if configPath == "" {
		configPath = strings.TrimSpace(os.Getenv("CONFIG_FILE"))
	}
	if configPath == "" {
		configPath = filepath.Join(dataDir, "config.json")
	}
	return RuntimeOptions{DataDir: dataDir, ConfigPath: configPath}
}

// LoadRuntime reads config.json (if present), applies defaults and then
// environment overrides. A missing file is not an error: the runtime is
// persisted on first setup boot so server_id stays stable.
func LoadRuntime(opts RuntimeOptions) (*Runtime, error) {
	rt := DefaultRuntime(opts.DataDir)
	rt.DataDir = opts.DataDir
	rt.ConfigPath = opts.ConfigPath
	rt.fileExplicit = map[string]bool{}

	raw, err := os.ReadFile(opts.ConfigPath)
	switch {
	case err == nil:
		rt.FileExists = true
		if err := json.Unmarshal(raw, rt); err != nil {
			return nil, fmt.Errorf("parse config file %s: %w", opts.ConfigPath, err)
		}
		var probe map[string]json.RawMessage
		if err := json.Unmarshal(raw, &probe); err == nil {
			for _, key := range []string{"database", "cache", "storage"} {
				if _, ok := probe[key]; ok {
					rt.fileExplicit[key] = true
				}
			}
		}
		rt.normalize()
	case errors.Is(err, os.ErrNotExist):
		// defaults stand
	default:
		return nil, fmt.Errorf("read config file %s: %w", opts.ConfigPath, err)
	}

	rt.applyEnvOverrides()
	rt.computeSource()
	rt.captureBoot()
	return rt, nil
}

func (r *Runtime) captureBoot() {
	r.bootSnapshot = r.stagedFingerprint()
	r.bootDatabase = r.Database
	r.bootCache = r.Cache
	r.bootStorage = r.Storage
	r.bootNetwork = r.Network
}

// ActiveRuntime returns the backend selection that is currently serving
// traffic (captured when the process started). It is what admin status pages
// compare a staged config against.
func (r *Runtime) ActiveRuntime() *Runtime {
	copy := *r
	copy.Database = r.bootDatabase
	copy.Cache = r.bootCache
	copy.Storage = r.bootStorage
	copy.Network = r.bootNetwork
	return &copy
}

func (r *Runtime) normalize() {
	if r.SchemaVersion == 0 {
		r.SchemaVersion = RuntimeSchemaVersion
	}
	if strings.TrimSpace(r.DisplayName) == "" {
		r.DisplayName = DefaultDisplayName
	}
	if r.Database.Backend == "" {
		r.Database.Backend = BackendSQLite
	}
	if r.Database.SQLite.Path == "" {
		r.Database.SQLite.Path = filepath.Join(r.DataDir, "dearbaby.db")
	}
	if r.Database.SQLite.BusyTimeoutMs == 0 {
		r.Database.SQLite.BusyTimeoutMs = 5000
	}
	if r.Database.SQLite.Synchronous == "" {
		r.Database.SQLite.Synchronous = "FULL"
	}
	if r.Database.Postgres.Port == 0 {
		r.Database.Postgres.Port = 5432
	}
	if r.Database.Postgres.SSLMode == "" {
		r.Database.Postgres.SSLMode = "disable"
	}
	if r.Cache.Backend == "" {
		r.Cache.Backend = BackendNone
	}
	if r.Storage.Backend == "" {
		r.Storage.Backend = BackendLocal
	}
	if r.Storage.Local.RootDir == "" {
		r.Storage.Local.RootDir = filepath.Join(r.DataDir, "media")
	}
	if r.Storage.S3.Region == "" {
		r.Storage.S3.Region = "us-east-1"
	}
}

func (r *Runtime) applyEnvOverrides() {
	overrides := map[string]struct{}{}
	add := func(key string) { overrides[key] = struct{}{} }

	if v := strings.TrimSpace(os.Getenv("DB_BACKEND")); v != "" {
		r.Database.Backend = strings.ToLower(v)
		add("database.backend")
	}
	if v := strings.TrimSpace(os.Getenv("SQLITE_PATH")); v != "" {
		r.Database.SQLite.Path = v
		add("database.sqlite.path")
	}
	if v := strings.TrimSpace(os.Getenv("DATABASE_URL")); v != "" {
		r.Database.Backend = BackendPostgres
		r.Database.Postgres.DSN = v
		if host, port, dbName, user, pass, ok := parseDSN(v); ok {
			r.Database.Postgres.Host = host
			r.Database.Postgres.Port = port
			r.Database.Postgres.DBName = dbName
			r.Database.Postgres.DBUser = user
			if pass != "" {
				r.Database.Postgres.Password = pass
			}
		}
		add("database.postgres.dsn")
	}
	if v := strings.TrimSpace(os.Getenv("POSTGRES_HOST")); v != "" {
		r.Database.Backend = BackendPostgres
		r.Database.Postgres.Host = v
		add("database.postgres.host")
	}
	if v := strings.TrimSpace(os.Getenv("POSTGRES_PORT")); v != "" {
		r.Database.Backend = BackendPostgres
		if n, err := parseInt(v); err == nil {
			r.Database.Postgres.Port = n
		}
		add("database.postgres.port")
	}
	if v := strings.TrimSpace(os.Getenv("POSTGRES_DB")); v != "" {
		r.Database.Backend = BackendPostgres
		r.Database.Postgres.DBName = v
		add("database.postgres.db_name")
	}
	if v := strings.TrimSpace(os.Getenv("POSTGRES_USER")); v != "" {
		r.Database.Backend = BackendPostgres
		r.Database.Postgres.DBUser = v
		add("database.postgres.db_user")
	}
	if v, ok := os.LookupEnv("POSTGRES_PASSWORD"); ok && strings.TrimSpace(v) != "" {
		r.Database.Backend = BackendPostgres
		r.Database.Postgres.Password = v
		add("database.postgres.password")
	}

	if v := strings.TrimSpace(os.Getenv("CACHE_BACKEND")); v != "" {
		r.Cache.Backend = strings.ToLower(v)
		add("cache.backend")
	}
	if v := strings.TrimSpace(os.Getenv("REDIS_ADDR")); v != "" {
		r.Cache.Backend = BackendRedis
		r.Cache.Redis.Addr = v
		add("cache.redis.addr")
	}
	if v, ok := os.LookupEnv("REDIS_PASSWORD"); ok && strings.TrimSpace(v) != "" {
		r.Cache.Redis.Password = v
		add("cache.redis.password")
	}
	if v := strings.TrimSpace(os.Getenv("REDIS_DB")); v != "" {
		if n, err := parseInt(v); err == nil {
			r.Cache.Redis.DB = n
		}
		add("cache.redis.db")
	}

	if v := strings.TrimSpace(os.Getenv("STORAGE_BACKEND")); v != "" {
		r.Storage.Backend = strings.ToLower(v)
		add("storage.backend")
	}
	if v := strings.TrimSpace(os.Getenv("S3_ENDPOINT")); v != "" {
		r.Storage.Backend = BackendS3
		r.Storage.S3.Endpoint = v
		add("storage.s3.endpoint")
	}
	if v := strings.TrimSpace(os.Getenv("S3_BUCKET")); v != "" {
		r.Storage.Backend = BackendS3
		r.Storage.S3.Bucket = v
		add("storage.s3.bucket")
	}
	if v := strings.TrimSpace(os.Getenv("S3_REGION")); v != "" {
		r.Storage.S3.Region = v
		add("storage.s3.region")
	}
	if v := strings.TrimSpace(os.Getenv("S3_ACCESS_KEY")); v != "" {
		r.Storage.S3.AccessKey = v
		add("storage.s3.access_key")
	}
	if v := strings.TrimSpace(os.Getenv("S3_SECRET_KEY")); v != "" {
		r.Storage.S3.SecretKey = v
		add("storage.s3.secret_key")
	}
	if v := strings.TrimSpace(os.Getenv("S3_USE_PATH_STYLE")); v != "" {
		r.Storage.S3.UsePathStyle = strings.EqualFold(v, "true")
		add("storage.s3.use_path_style")
	}

	if v := strings.TrimSpace(os.Getenv("LAN_BASE_URL")); v != "" {
		r.Network.LANBaseURL = &v
		add("network.lan_base_url")
	}
	if v := strings.TrimSpace(os.Getenv("WAN_BASE_URL")); v != "" {
		r.Network.WANBaseURL = &v
		add("network.wan_base_url")
	}
	if v := strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")); v != "" {
		// PUBLIC_BASE_URL is the historical single public address. Treat it as
		// the WAN candidate unless WAN_BASE_URL is set explicitly.
		if r.Network.WANBaseURL == nil {
			r.Network.WANBaseURL = &v
			add("network.wan_base_url")
		}
	}

	// Application secrets can be supplied by the environment for existing
	// deployments. They are not listed in env_overrides because that list is
	// defined as backend/network keys only.
	if v := strings.TrimSpace(os.Getenv("JWT_MEMBER_SECRET")); v != "" {
		r.Secrets.JWTMemberSecret = v
	}
	if v := strings.TrimSpace(os.Getenv("JWT_ADMIN_SECRET")); v != "" {
		r.Secrets.JWTAdminSecret = v
	}
	if v := strings.TrimSpace(os.Getenv("TOTP_ENC_KEY")); v != "" {
		r.Secrets.TOTPEncKey = v
	}
	if v := strings.TrimSpace(os.Getenv("MEDIA_SIGNING_SECRET")); v != "" {
		r.Secrets.MediaSigningSecret = v
	}
	if v := strings.TrimSpace(os.Getenv("FAMILY_CODE_FEISTEL_KEY")); v != "" {
		r.Secrets.FamilyCodeFeistelKey = v
	}

	if len(overrides) > 0 {
		r.Overrides = make([]string, 0, len(overrides))
		for k := range overrides {
			r.Overrides = append(r.Overrides, k)
		}
		sort.Strings(r.Overrides)
	}
}

func (r *Runtime) computeSource() {
	switch {
	case len(r.Overrides) > 0:
		r.Source = ConfigSourceEnv
	case !r.FileExists:
		r.Source = ConfigSourceDefaults
	case r.fileExplicit["database"] && r.fileExplicit["cache"] && r.fileExplicit["storage"]:
		r.Source = ConfigSourceFile
	default:
		r.Source = ConfigSourceMixed
	}
}

// SetupRequired reports whether the first-run wizard must be served.
func (r *Runtime) SetupRequired() bool { return !r.Setup.Completed }

// BackendBackendSummary is referenced by setup/admin handlers.
func (r *Runtime) BackendSummary() (database, cache, storage string) {
	return r.Database.Backend, r.Cache.Backend, r.Storage.Backend
}

// HasExplicitEnvConfig implements the V1.2 upgrade rule: an existing deployment
// with backend env vars is treated as already configured and skips setup mode.
func (r *Runtime) HasExplicitEnvConfig() bool {
	for _, key := range []string{
		"DATABASE_URL", "DB_BACKEND", "POSTGRES_HOST", "SQLITE_PATH",
		"CACHE_BACKEND", "REDIS_ADDR",
		"STORAGE_BACKEND", "S3_ENDPOINT", "S3_BUCKET",
	} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

// EnsureIdentity generates and persists the stable server_id and secrets when
// they are missing. The generated values are written to config.json when the
// data directory is writable; setup mode requires persistence and fails loudly.
func (r *Runtime) EnsureIdentity() (changed bool, err error) {
	if strings.TrimSpace(r.ServerID) == "" {
		id, genErr := NewServerID()
		if genErr != nil {
			return false, genErr
		}
		r.ServerID = id
		changed = true
	}
	if r.Secrets.JWTMemberSecret == "" {
		r.Secrets.JWTMemberSecret = randomHex(32)
		changed = true
	}
	if r.Secrets.JWTAdminSecret == "" {
		r.Secrets.JWTAdminSecret = randomHex(32)
		changed = true
	}
	if r.Secrets.TOTPEncKey == "" {
		r.Secrets.TOTPEncKey = randomHex(32)
		changed = true
	}
	if r.Secrets.MediaSigningSecret == "" {
		r.Secrets.MediaSigningSecret = randomHex(32)
		changed = true
	}
	if r.Secrets.FamilyCodeFeistelKey == "" {
		r.Secrets.FamilyCodeFeistelKey = randomHex(32)
		changed = true
	}
	return changed, nil
}

// NewServerID returns a time-ordered-looking stable identifier with the
// documented srv_ prefix (length 8..64).
func NewServerID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate server id: %w", err)
	}
	return "srv_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)), nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failure is unrecoverable; never fall back to a weak value.
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(buf)
}

// Save atomically writes config.json with 0600 permissions.
func (r *Runtime) Save() error {
	// Normalise before serialising so a reload compares equal and does not
	// report a phantom restart-required state.
	r.normalize()
	if err := os.MkdirAll(filepath.Dir(r.ConfigPath), 0o700); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}
	r.SchemaVersion = RuntimeSchemaVersion
	raw, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	raw = append(raw, '\n')
	tmp := r.ConfigPath + ".tmp"
	fh, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open temp config: %w", err)
	}
	if _, err := fh.Write(raw); err != nil {
		_ = fh.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := fh.Sync(); err != nil {
		_ = fh.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("fsync temp config: %w", err)
	}
	if err := fh.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close temp config: %w", err)
	}
	if err := os.Rename(tmp, r.ConfigPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace config: %w", err)
	}
	if dir, err := os.Open(filepath.Dir(r.ConfigPath)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	r.FileExists = true
	return nil
}

// AppliedConfigFingerprint is the persisted backend selection used to detect
// staged changes that need a restart.
func (r *Runtime) AppliedConfigFingerprint() string { return r.stagedFingerprint() }

// RestartRequired compares the on-disk config with the boot-time snapshot.
func (r *Runtime) RestartRequired() bool {
	if !r.FileExists {
		return false
	}
	raw, err := os.ReadFile(r.ConfigPath)
	if err != nil {
		return false
	}
	var disk Runtime
	if err := json.Unmarshal(raw, &disk); err != nil {
		return false
	}
	disk.DataDir = r.DataDir
	disk.normalize()
	return fingerprint(&disk) != r.bootSnapshot
}

// MarkBootSnapshot records the just-applied config. Called after normal mode
// successfully opens every active backend.
func (r *Runtime) MarkBootSnapshot() { r.captureBoot() }

func (r *Runtime) stagedFingerprint() string { return fingerprint(r) }

func fingerprint(r *Runtime) string {
	// Network candidates are applied live by server-info, so they do not make
	// a restart necessary. Only backend choices are restart-gated.
	payload := struct {
		Database DatabaseConfig `json:"database"`
		Cache    CacheConfig    `json:"cache"`
		Storage  StorageConfig  `json:"storage"`
	}{r.Database, r.Cache, r.Storage}
	raw, _ := json.Marshal(payload)
	return string(raw)
}

// ApplyTo copies the effective runtime values into the legacy Config shape so
// existing services keep working unchanged.
func (r *Runtime) ApplyTo(base Config) Config {
	cfg := base
	cfg.ServerID = r.ServerID
	cfg.DisplayName = r.DisplayName
	cfg.DataDir = r.DataDir
	cfg.ConfigPath = r.ConfigPath
	cfg.ConfigSource = r.Source
	cfg.EnvOverrides = append([]string(nil), r.Overrides...)
	cfg.DatabaseBackend = r.Database.Backend
	cfg.CacheBackend = r.Cache.Backend
	cfg.StorageBackend = r.Storage.Backend
	cfg.SetupCompleted = r.Setup.Completed
	cfg.Runtime = r

	if r.Network.LANBaseURL != nil {
		cfg.LANBaseURL = strings.TrimRight(*r.Network.LANBaseURL, "/")
	}
	if r.Network.WANBaseURL != nil {
		cfg.WANBaseURL = strings.TrimRight(*r.Network.WANBaseURL, "/")
		cfg.PublicBaseURL = cfg.WANBaseURL
	}
	if cfg.LANBaseURL != "" && cfg.WANBaseURL == "" {
		cfg.PublicBaseURL = cfg.LANBaseURL
	}

	if r.Secrets.JWTMemberSecret != "" {
		cfg.JWTMemberSecret = r.Secrets.JWTMemberSecret
	}
	if r.Secrets.JWTAdminSecret != "" {
		cfg.JWTAdminSecret = r.Secrets.JWTAdminSecret
	}
	if r.Secrets.TOTPEncKey != "" {
		cfg.TOTPEncKey = r.Secrets.TOTPEncKey
	}
	if r.Secrets.MediaSigningSecret != "" {
		cfg.MediaSigningSecret = r.Secrets.MediaSigningSecret
	}
	if r.Secrets.FamilyCodeFeistelKey != "" {
		cfg.FamilyCodeSecretKey = r.Secrets.FamilyCodeFeistelKey
	}

	if r.Database.Backend == BackendPostgres {
		cfg.DatabaseURL = postgresDSN(r.Database.Postgres)
		cfg.PostgresHost = r.Database.Postgres.Host
		cfg.PostgresPort = r.Database.Postgres.Port
		cfg.PostgresDB = r.Database.Postgres.DBName
		cfg.PostgresUser = r.Database.Postgres.DBUser
		cfg.PostgresPassword = r.Database.Postgres.Password
	}
	if r.Cache.Backend == BackendRedis {
		cfg.RedisAddr = r.Cache.Redis.Addr
		cfg.RedisPassword = r.Cache.Redis.Password
		cfg.RedisDB = r.Cache.Redis.DB
	}
	if r.Storage.Backend == BackendS3 {
		cfg.S3Endpoint = r.Storage.S3.Endpoint
		cfg.S3Region = r.Storage.S3.Region
		cfg.S3Bucket = r.Storage.S3.Bucket
		cfg.S3AccessKey = r.Storage.S3.AccessKey
		cfg.S3SecretKey = r.Storage.S3.SecretKey
		cfg.S3UsePathStyle = r.Storage.S3.UsePathStyle
	}
	cfg.LocalStorageRoot = r.Storage.Local.RootDir
	return cfg
}

func postgresDSN(p PostgresConfig) string {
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
	user := p.DBUser
	sslMode := p.SSLMode
	if sslMode == "" {
		sslMode = "disable"
	}
	u := &url.URL{Scheme: "postgres", Host: fmt.Sprintf("%s:%d", host, port), Path: "/" + dbName}
	if user != "" {
		if p.Password != "" {
			u.User = url.UserPassword(user, p.Password)
		} else {
			u.User = url.User(user)
		}
	}
	q := u.Query()
	q.Set("sslmode", sslMode)
	u.RawQuery = q.Encode()
	return u.String()
}

func parseDSN(raw string) (host string, port int, dbName, user, pass string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", 0, "", "", "", false
	}
	host = u.Hostname()
	port = 5432
	if p := u.Port(); p != "" {
		if n, convErr := parseInt(p); convErr == nil {
			port = n
		}
	}
	dbName = strings.TrimPrefix(u.Path, "/")
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	return host, port, dbName, user, pass, true
}

func parseInt(raw string) (int, error) {
	var n int
	_, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &n)
	if err != nil {
		return 0, err
	}
	return n, nil
}
