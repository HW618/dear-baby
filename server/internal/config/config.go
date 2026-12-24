package config

import (
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	ServerAddr                string
	AppEnv                    string
	LogLevel                  string
	PublicBaseURL             string
	AdminPath                 string
	CORSAllowedOrigins        []string
	TrustedProxyCIDRs         []string
	DatabaseURL               string
	PostgresHost              string
	PostgresPort              int
	PostgresDB                string
	PostgresUser              string
	PostgresPassword          string
	RedisAddr                 string
	RedisPassword             string
	RedisDB                   int
	S3Endpoint                string
	S3PublicEndpoint          string
	S3Region                  string
	S3Bucket                  string
	S3AccessKey               string
	S3SecretKey               string
	S3UsePathStyle            bool
	JWTMemberSecret           string
	JWTAdminSecret            string
	JWTAccessTTL              time.Duration
	JWTRefreshTTL             time.Duration
	AdminRefreshTTL           time.Duration
	TOTPEncKey                string
	SMTPPassword              string
	SMSAccessKey              string
	BootstrapAdminEmail       string
	BootstrapAdminPassword    string
	BootstrapAdminName        string
	BootstrapPasswordProvided bool
	ServerVersion             string
	BuildTime                 string
	LastDeployer              string
	IOSAppID                  string
	AndroidPackageName        string
	AndroidCertSHA256         []string
	VoiceASREndpoint          string
	VoiceASRAPIKey            string
	VoiceASRModel             string
	VoiceLLMEndpoint          string
	VoiceLLMAPIKey            string
	VoiceLLMModel             string
	WeChatMiniAppID           string
	WeChatMiniAppSecret       string

	// V1.5 built-in TLS (optional; empty keeps plain HTTP or reverse-proxy TLS).
	TLSCertFile string
	TLSKeyFile  string

	// V1.3 runtime identity, backend selection and setup state.
	ServerID            string
	DisplayName         string
	DataDir             string
	ConfigPath          string
	ConfigSource        string
	EnvOverrides        []string
	DatabaseBackend     string
	CacheBackend        string
	StorageBackend      string
	SetupCompleted      bool
	LANBaseURL          string
	WANBaseURL          string
	LANDiscoveryEnabled bool
	LocalStorageRoot    string
	MediaSigningSecret  string
	Runtime             *Runtime
}

// LoadFromEnv reads configuration from environment variables with local dev defaults.
func LoadFromEnv() Config {
	dbURL := getEnv("DATABASE_URL", "postgres://dearbaby:dearbaby_dev_change_me@127.0.0.1:5433/dear_baby?sslmode=disable")
	baseHost, basePort, baseDB, baseUser, basePass := parsePostgresDefaults(dbURL)
	pgHost := getEnv("POSTGRES_HOST", baseHost)
	pgPort := getInt("POSTGRES_PORT", basePort)
	pgDB := getEnv("POSTGRES_DB", baseDB)
	pgUser := getEnv("POSTGRES_USER", baseUser)
	pgPass := getEnv("POSTGRES_PASSWORD", basePass)
	if pgHost != baseHost || pgPort != basePort || pgDB != baseDB || pgUser != baseUser || pgPass != basePass {
		dbURL = rebuildPostgresURL(dbURL, pgHost, pgPort, pgDB, pgUser, pgPass)
	}

	bootstrapPassword := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	bootstrapPasswordProvided := strings.TrimSpace(bootstrapPassword) != ""
	if bootstrapPassword == "" {
		bootstrapPassword = "dearbaby2026"
	}

	return Config{
		ServerAddr:                getEnv("SERVER_ADDR", "0.0.0.0:8080"),
		AppEnv:                    getEnv("APP_ENV", "development"),
		LogLevel:                  getEnv("LOG_LEVEL", "debug"),
		PublicBaseURL:             strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		AdminPath:                 normalizeConfigAdminPath(getEnv("ADMIN_PATH", "/admin")),
		CORSAllowedOrigins:        splitCSV(getEnv("CORS_ALLOWED_ORIGINS", "*")),
		TrustedProxyCIDRs:         splitCSV(os.Getenv("TRUSTED_PROXY_CIDRS")),
		DatabaseURL:               dbURL,
		PostgresHost:              pgHost,
		PostgresPort:              pgPort,
		PostgresDB:                pgDB,
		PostgresUser:              pgUser,
		PostgresPassword:          pgPass,
		RedisAddr:                 getEnv("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:             os.Getenv("REDIS_PASSWORD"),
		RedisDB:                   getInt("REDIS_DB", 0),
		S3Endpoint:                getEnv("S3_ENDPOINT", "http://127.0.0.1:9000"),
		S3PublicEndpoint:          getEnv("S3_PUBLIC_ENDPOINT", "http://127.0.0.1:9000"),
		S3Region:                  getEnv("S3_REGION", "us-east-1"),
		S3Bucket:                  getEnv("S3_BUCKET", "dear-baby-dev"),
		S3AccessKey:               getEnv("S3_ACCESS_KEY", "dearbaby_minio"),
		S3SecretKey:               getEnv("S3_SECRET_KEY", "dearbaby_minio_dev_change_me"),
		S3UsePathStyle:            getBool("S3_USE_PATH_STYLE", true),
		JWTMemberSecret:           getEnv("JWT_MEMBER_SECRET", "dev-member-jwt-secret-change-in-prod-min-32-bytes"),
		JWTAdminSecret:            getEnv("JWT_ADMIN_SECRET", "dev-admin-jwt-secret-change-in-prod-min-32-bytes"),
		JWTAccessTTL:              getDuration("JWT_ACCESS_TTL", 2*time.Hour),
		JWTRefreshTTL:             getDuration("JWT_REFRESH_TTL", 720*time.Hour),
		AdminRefreshTTL:           getDuration("ADMIN_REFRESH_TTL", 168*time.Hour),
		TOTPEncKey:                getEnv("TOTP_ENC_KEY", "dev-32byte-aes-gcm-key-change-me"),
		SMTPPassword:              os.Getenv("SMTP_PASSWORD"),
		SMSAccessKey:              os.Getenv("SMS_ACCESS_KEY"),
		BootstrapAdminEmail:       getEnv("BOOTSTRAP_ADMIN_EMAIL", "ops@dearbaby.cn"),
		BootstrapAdminPassword:    bootstrapPassword,
		BootstrapAdminName:        getEnv("BOOTSTRAP_ADMIN_NAME", "周敏"),
		BootstrapPasswordProvided: bootstrapPasswordProvided,
		ServerVersion:             getEnv("SERVER_VERSION", "v1.5.0"),
		TLSCertFile:               strings.TrimSpace(os.Getenv("TLS_CERT_FILE")),
		TLSKeyFile:                strings.TrimSpace(os.Getenv("TLS_KEY_FILE")),
		BuildTime:                 getEnv("BUILD_TIME", "2026-12-08T20:00:00+08:00"),
		LastDeployer:              getEnv("LAST_DEPLOYER", "dear-baby-ci"),
		IOSAppID:                  getEnv("IOS_APP_ID", "TEAMID.com.dearbaby.app"),
		AndroidPackageName:        getEnv("ANDROID_PACKAGE_NAME", "com.dearbaby.app"),
		AndroidCertSHA256:         splitCSV(os.Getenv("ANDROID_SHA256_CERT_FINGERPRINTS")),
		VoiceASREndpoint:          strings.TrimRight(os.Getenv("VOICE_ASR_ENDPOINT"), "/"),
		VoiceASRAPIKey:            os.Getenv("VOICE_ASR_API_KEY"),
		VoiceASRModel:             getEnv("VOICE_ASR_MODEL", "whisper-1"),
		VoiceLLMEndpoint:          strings.TrimRight(os.Getenv("VOICE_LLM_ENDPOINT"), "/"),
		VoiceLLMAPIKey:            os.Getenv("VOICE_LLM_API_KEY"),
		VoiceLLMModel:             getEnv("VOICE_LLM_MODEL", "gpt-4o-mini"),
		WeChatMiniAppID:           os.Getenv("WECHAT_MINIAPP_APPID"),
		WeChatMiniAppSecret:       os.Getenv("WECHAT_MINIAPP_SECRET"),
		LANDiscoveryEnabled:       getBool("LAN_DISCOVERY_ENABLED", true),
	}
}

func getBool(key string, fallback bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func parsePostgresDefaults(raw string) (host string, port int, dbName, user, pass string) {
	host, port, dbName, user, pass = "127.0.0.1", 5433, "dear_baby", "dearbaby", "dearbaby_dev_change_me"
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	if h := u.Hostname(); h != "" {
		host = h
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			port = n
		}
	}
	if p := strings.TrimPrefix(u.Path, "/"); p != "" {
		dbName = p
	}
	if u.User != nil {
		if un := u.User.Username(); un != "" {
			user = un
		}
		if pw, ok := u.User.Password(); ok {
			pass = pw
		}
	}
	return
}

func rebuildPostgresURL(baseURL, host string, port int, dbName, user, pass string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme == "" {
		return postgresDSN(PostgresConfig{
			Host: host, Port: port, DBName: dbName, DBUser: user, Password: pass,
		})
	}
	u.Host = net.JoinHostPort(host, strconv.Itoa(port))
	u.Path = "/" + strings.TrimPrefix(dbName, "/")
	if user != "" {
		if pass != "" {
			u.User = url.UserPassword(user, pass)
		} else {
			u.User = url.User(user)
		}
	} else {
		u.User = nil
	}
	return u.String()
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		n, err := strconv.Atoi(v)
		if err == nil {
			return n
		}
		slog.Warn("invalid integer config env value; using default", "key", key, "value", v, "default", fallback, "err", err)
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		d, err := time.ParseDuration(v)
		if err == nil {
			return d
		}
		slog.Warn("invalid duration config env value; using default", "key", key, "value", v, "default", fallback, "err", err)
	}
	return fallback
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func normalizeConfigAdminPath(raw string) string {
	p, err := domain.NormalizeAdminPath(raw)
	if err != nil {
		return "/admin"
	}
	return p
}
