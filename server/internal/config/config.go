package config

import (
	"os"
	"strings"
	"time"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	ServerAddr          string
	AppEnv              string
	LogLevel            string
	TimeZone            string
	PublicBaseURL       string
	CORSAllowedOrigins  []string
	DatabaseURL         string
	RedisAddr           string
	RedisPassword       string
	S3Endpoint          string
	S3PublicEndpoint    string
	S3Region            string
	S3Bucket            string
	S3AccessKey         string
	S3SecretKey         string
	S3UsePathStyle      bool
	JWTMemberSecret     string
	JWTAdminSecret      string
	JWTAccessTTL        time.Duration
	JWTRefreshTTL       time.Duration
	AdminRefreshTTL     time.Duration
	FamilyCodeSecretKey string
	IOSAppID            string
	AndroidPackageName  string
	AndroidCertSHA256   []string
}

// LoadFromEnv reads configuration from environment variables with local dev defaults.
func LoadFromEnv() Config {
	return Config{
		ServerAddr:          getEnv("SERVER_ADDR", "0.0.0.0:8080"),
		AppEnv:              getEnv("APP_ENV", "development"),
		LogLevel:            getEnv("LOG_LEVEL", "debug"),
		TimeZone:            getEnv("TZ", "Asia/Shanghai"),
		PublicBaseURL:       getEnv("PUBLIC_BASE_URL", "http://localhost:8080"),
		CORSAllowedOrigins:  splitCSV(getEnv("CORS_ALLOWED_ORIGINS", "*")),
		DatabaseURL:         getEnv("DATABASE_URL", "postgres://dearbaby:dearbaby_dev_change_me@127.0.0.1:5433/dear_baby?sslmode=disable"),
		RedisAddr:           getEnv("REDIS_ADDR", "127.0.0.1:6379"),
		RedisPassword:       os.Getenv("REDIS_PASSWORD"),
		S3Endpoint:          getEnv("S3_ENDPOINT", "http://127.0.0.1:9000"),
		S3PublicEndpoint:    getEnv("S3_PUBLIC_ENDPOINT", "http://127.0.0.1:9000"),
		S3Region:            getEnv("S3_REGION", "us-east-1"),
		S3Bucket:            getEnv("S3_BUCKET", "dear-baby-dev"),
		S3AccessKey:         getEnv("S3_ACCESS_KEY", "dearbaby_minio"),
		S3SecretKey:         getEnv("S3_SECRET_KEY", "dearbaby_minio_dev_change_me"),
		S3UsePathStyle:      getEnv("S3_USE_PATH_STYLE", "true") == "true",
		JWTMemberSecret:     getEnv("JWT_MEMBER_SECRET", "dev-member-jwt-secret-change-in-prod-min-32-bytes"),
		JWTAdminSecret:      getEnv("JWT_ADMIN_SECRET", "dev-admin-jwt-secret-change-in-prod-min-32-bytes"),
		JWTAccessTTL:        getDuration("JWT_ACCESS_TTL", 2*time.Hour),
		JWTRefreshTTL:       getDuration("JWT_REFRESH_TTL", 720*time.Hour),
		AdminRefreshTTL:     getDuration("ADMIN_REFRESH_TTL", 168*time.Hour),
		FamilyCodeSecretKey: getEnv("FAMILY_CODE_FEISTEL_KEY", "dev-feistel-secret-change-in-prod"),
		IOSAppID:            getEnv("IOS_APP_ID", "TEAMID.com.dearbaby.app"),
		AndroidPackageName:  getEnv("ANDROID_PACKAGE_NAME", "com.dearbaby.app"),
		AndroidCertSHA256:   splitCSV(os.Getenv("ANDROID_SHA256_CERT_FINGERPRINTS")),
	}
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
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
