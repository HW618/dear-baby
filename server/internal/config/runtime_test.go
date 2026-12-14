package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRuntimeDefaultsAndEnvironmentOverride(t *testing.T) {
	clearRuntimeEnv(t)
	dir := t.TempDir()
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_BACKEND", "")
	t.Setenv("REDIS_ADDR", "")
	t.Setenv("S3_ENDPOINT", "")

	rt, err := LoadRuntime(RuntimeOptions{DataDir: dir, ConfigPath: filepath.Join(dir, "config.json")})
	if err != nil {
		t.Fatalf("LoadRuntime: %v", err)
	}
	if rt.SetupRequired() != true {
		t.Fatalf("new runtime must require setup")
	}
	if rt.Database.Backend != BackendSQLite || rt.Cache.Backend != BackendNone || rt.Storage.Backend != BackendLocal {
		t.Fatalf("unexpected defaults: %+v %+v %+v", rt.Database, rt.Cache, rt.Storage)
	}
	if rt.Source != ConfigSourceDefaults {
		t.Fatalf("expected defaults source, got %q", rt.Source)
	}

	t.Setenv("DATABASE_URL", "postgres://user@db.internal:5432/baby?sslmode=require")
	t.Setenv("REDIS_ADDR", "redis.internal:6379")
	t.Setenv("S3_ENDPOINT", "https://s3.example.com")
	t.Setenv("S3_BUCKET", "family-media")
	rt, err = LoadRuntime(RuntimeOptions{DataDir: dir, ConfigPath: filepath.Join(dir, "config.json")})
	if err != nil {
		t.Fatalf("LoadRuntime with env: %v", err)
	}
	if rt.Database.Backend != BackendPostgres || rt.Cache.Backend != BackendRedis || rt.Storage.Backend != BackendS3 {
		t.Fatalf("env did not select backends: %+v %+v %+v", rt.Database, rt.Cache, rt.Storage)
	}
	if rt.Database.Postgres.Host != "db.internal" || rt.Database.Postgres.DBName != "baby" || rt.Database.Postgres.DBUser != "user" {
		t.Fatalf("dsn not parsed: %+v", rt.Database.Postgres)
	}
	if rt.Source != ConfigSourceEnv {
		t.Fatalf("expected env source, got %q", rt.Source)
	}
	if len(rt.Overrides) == 0 {
		t.Fatalf("expected env overrides to be recorded")
	}
}

func TestRuntimeServerIDStableAcrossSaveAndReload(t *testing.T) {
	clearRuntimeEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	rt, err := LoadRuntime(RuntimeOptions{DataDir: dir, ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	changed, err := rt.EnsureIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if !changed || rt.ServerID == "" {
		t.Fatalf("expected generated server id")
	}
	if err := rt.Save(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config.json permissions = %o, want 600", info.Mode().Perm())
	}

	reloaded, err := LoadRuntime(RuntimeOptions{DataDir: dir, ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ServerID != rt.ServerID {
		t.Fatalf("server_id changed across reload: %q != %q", reloaded.ServerID, rt.ServerID)
	}
	if reloaded.Secrets.JWTMemberSecret != rt.Secrets.JWTMemberSecret {
		t.Fatalf("jwt secret changed across reload")
	}
}

func TestRuntimeFileSourceAndRestartRequired(t *testing.T) {
	clearRuntimeEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	rt, err := LoadRuntime(RuntimeOptions{DataDir: dir, ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	rt.Database.Backend = BackendPostgres
	rt.Database.Postgres.DSN = "postgres://u:p@127.0.0.1:5432/db?sslmode=disable"
	rt.Cache.Backend = BackendRedis
	rt.Cache.Redis.Addr = "127.0.0.1:6379"
	rt.Storage.Backend = BackendS3
	rt.Storage.S3.Endpoint = "http://127.0.0.1:9000"
	rt.Storage.S3.Bucket = "bucket"
	if _, err := rt.EnsureIdentity(); err != nil {
		t.Fatal(err)
	}
	if err := rt.Save(); err != nil {
		t.Fatal(err)
	}

	reloaded, err := LoadRuntime(RuntimeOptions{DataDir: dir, ConfigPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Source != ConfigSourceFile {
		t.Fatalf("source = %q, want file", reloaded.Source)
	}
	if reloaded.RestartRequired() {
		t.Fatalf("freshly reloaded config must not require restart")
	}

	reloaded.Cache.Redis.Addr = "127.0.0.1:6380"
	if err := reloaded.Save(); err != nil {
		t.Fatal(err)
	}
	if !reloaded.RestartRequired() {
		t.Fatalf("changed config should require restart")
	}
}

func TestRuntimeApplyToMapsSecretsAndBackends(t *testing.T) {
	clearRuntimeEnv(t)
	dir := t.TempDir()
	rt := DefaultRuntime(dir)
	rt.ServerID = "srv_test_1234567890"
	rt.DisplayName = "家庭服务器"
	rt.Database.Backend = BackendPostgres
	rt.Database.Postgres.Host = "127.0.0.1"
	rt.Database.Postgres.DBName = "dear_baby"
	rt.Database.Postgres.DBUser = "dearbaby"
	rt.Database.Postgres.Password = "pw"
	rt.Cache.Backend = BackendRedis
	rt.Cache.Redis.Addr = "127.0.0.1:6379"
	rt.Storage.Backend = BackendS3
	rt.Storage.S3.Endpoint = "http://127.0.0.1:9000"
	rt.Storage.S3.Bucket = "bucket"
	rt.Secrets.JWTMemberSecret = "member-secret"
	rt.Secrets.MediaSigningSecret = "media-secret"

	cfg := rt.ApplyTo(Config{})
	if cfg.ServerID != rt.ServerID || cfg.DisplayName != rt.DisplayName {
		t.Fatalf("identity not mapped")
	}
	if cfg.DatabaseBackend != BackendPostgres || cfg.CacheBackend != BackendRedis || cfg.StorageBackend != BackendS3 {
		t.Fatalf("backends not mapped")
	}
	if cfg.DatabaseURL == "" || cfg.PostgresPassword != "pw" {
		t.Fatalf("postgres config not mapped: %+v", cfg)
	}
	if cfg.JWTMemberSecret != "member-secret" || cfg.MediaSigningSecret != "media-secret" {
		t.Fatalf("secrets not mapped")
	}
}

func clearRuntimeEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"DATABASE_URL",
		"DB_BACKEND",
		"SQLITE_PATH",
		"POSTGRES_HOST",
		"POSTGRES_PORT",
		"POSTGRES_DB",
		"POSTGRES_USER",
		"POSTGRES_PASSWORD",
		"CACHE_BACKEND",
		"REDIS_ADDR",
		"REDIS_PASSWORD",
		"REDIS_DB",
		"STORAGE_BACKEND",
		"S3_ENDPOINT",
		"S3_BUCKET",
		"S3_REGION",
		"S3_ACCESS_KEY",
		"S3_SECRET_KEY",
		"S3_USE_PATH_STYLE",
		"LAN_BASE_URL",
		"WAN_BASE_URL",
		"PUBLIC_BASE_URL",
		"JWT_MEMBER_SECRET",
		"JWT_ADMIN_SECRET",
		"TOTP_ENC_KEY",
		"MEDIA_SIGNING_SECRET",
		"FAMILY_CODE_FEISTEL_KEY",
	} {
		t.Setenv(key, "")
	}
}
