package setup

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	clearSetupEnv(t)
	dir := t.TempDir()
	rt, err := config.LoadRuntime(config.RuntimeOptions{DataDir: dir, ConfigPath: dir + "/config.json"})
	if err != nil {
		t.Fatal(err)
	}
	rt.Database.Backend = config.BackendPostgres
	rt.Database.Postgres.Host = "127.0.0.1"
	rt.Database.Postgres.Port = 1
	rt.Database.Postgres.DBName = "missing"
	rt.Cache.Backend = config.BackendRedis
	rt.Cache.Redis.Addr = "127.0.0.1:1"
	rt.Storage.Backend = config.BackendS3
	rt.Storage.S3.Endpoint = "http://127.0.0.1:1"
	rt.Storage.S3.Bucket = "bucket"
	rt.Storage.S3.AccessKey = "access-key-value"
	rt.Storage.S3.SecretKey = "secret-key-value"
	if _, err := rt.EnsureIdentity(); err != nil {
		t.Fatal(err)
	}
	return NewService(rt, nil, "v1.3.0")
}

func TestOptionsListsPluginsAndNeverLeaksSecrets(t *testing.T) {
	svc := newTestService(t)
	opts := svc.Options(context.Background())
	if len(opts.Database) != 2 || opts.Database[0].ID != config.BackendSQLite || opts.Database[1].ID != config.BackendPostgres {
		t.Fatalf("unexpected database catalog: %+v", opts.Database)
	}
	if len(opts.Cache) != 2 || opts.Cache[0].ID != config.BackendNone || opts.Cache[1].ID != config.BackendRedis {
		t.Fatalf("unexpected cache catalog: %+v", opts.Cache)
	}
	if len(opts.Storage) != 2 || opts.Storage[0].ID != config.BackendLocal || opts.Storage[1].ID != config.BackendS3 {
		t.Fatalf("unexpected storage catalog: %+v", opts.Storage)
	}
	if opts.Effective.Storage.S3 == nil || opts.Effective.Storage.S3.SecretConfigured != true {
		t.Fatalf("expected secret_configured=true")
	}
	raw, err := json.Marshal(opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-key-value", "access-key-value"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("options response leaked secret %q", secret)
		}
	}
	if strings.Contains(string(raw), `"bucket"`) {
		t.Fatalf("options response must only expose bucket_masked")
	}
}

func TestTestRejectsUnavailableBackends(t *testing.T) {
	svc := newTestService(t)
	resp := svc.Test(context.Background(), TestRequest{
		Database: &config.DatabaseConfig{Backend: config.BackendSQLite},
		Cache:    &config.CacheConfig{Backend: config.BackendNone},
		Storage:  &config.StorageConfig{Backend: config.BackendLocal, Local: config.LocalStorageConfig{RootDir: t.TempDir()}},
	})
	if resp.AllOK {
		t.Fatalf("the target postgres database is unreachable, so not all backends pass")
	}
	if !resp.Results["database"].OK {
		t.Fatalf("sqlite with a writable path must report OK: %+v", resp.Results["database"])
	}
	if resp.Results["cache"].OK {
		t.Fatalf("cache=none must fail when the target database is unreachable")
	}
	if !resp.Results["storage"].OK {
		t.Fatalf("local storage with a writable directory must pass: %+v", resp.Results["storage"])
	}
}

func TestApplyRejectsUnsupportedBackendBeforeWriting(t *testing.T) {
	svc := newTestService(t)
	_, err := svc.Apply(context.Background(), ApplyRequest{
		Database: config.DatabaseConfig{Backend: "mysql"},
		Cache:    config.CacheConfig{Backend: config.BackendRedis},
		Storage:  config.StorageConfig{Backend: config.BackendS3},
	})
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeBackendTestFailed {
		t.Fatalf("expected BACKEND_TEST_FAILED, got %v", err)
	}
	if svc.rt.Setup.Completed {
		t.Fatalf("apply must not mark setup complete on failure")
	}
}

func TestStatusAndCompletedErrors(t *testing.T) {
	svc := newTestService(t)
	if _, _, _, err := svc.tokens.Ensure(); err != nil {
		t.Fatal(err)
	}
	status := svc.Status()
	if !status.SetupRequired || status.SetupCompleted {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.SetupURL == nil || *status.SetupURL != "/setup" {
		t.Fatalf("setup_url must be /setup")
	}
	if !status.TokenConfigured {
		t.Fatalf("token should be configured")
	}

	svc.rt.Setup.Completed = true
	if _, err := svc.Verify("anything"); err == nil {
		t.Fatalf("verify after completion must fail")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeSetupAlreadyCompleted {
			t.Fatalf("expected SETUP_ALREADY_COMPLETED, got %v", err)
		}
	}
}

func clearSetupEnv(t *testing.T) {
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
