package setup

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

func newSQLiteSetupService(t *testing.T) (*Service, string) {
	t.Helper()
	clearSetupEnv(t)
	dir := t.TempDir()
	rt, err := config.LoadRuntime(config.RuntimeOptions{DataDir: dir, ConfigPath: filepath.Join(dir, "config.json")})
	if err != nil {
		t.Fatal(err)
	}
	return NewService(rt, nil, "v1.3.0"), dir
}

func TestApplySQLiteNoneLocalCompletesSetup(t *testing.T) {
	svc, dir := newSQLiteSetupService(t)
	if err := svc.Prepare(); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "dearbaby.db")
	mediaRoot := filepath.Join(dir, "media")
	resp, err := svc.Apply(context.Background(), ApplyRequest{
		Database: config.DatabaseConfig{Backend: config.BackendSQLite, SQLite: config.SQLiteConfig{Path: dbPath}},
		Cache:    config.CacheConfig{Backend: config.BackendNone},
		Storage:  config.StorageConfig{Backend: config.BackendLocal, Local: config.LocalStorageConfig{RootDir: mediaRoot}},
		Admin:    &AdminInput{Email: "owner@example.com", Name: "家庭管理员", Password: "Smoke-Pass-123!"},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !resp.SetupCompleted || !resp.RestartRequired || !resp.AdminCreated {
		t.Fatalf("unexpected response: %+v", resp)
	}
	reloaded, err := config.LoadRuntime(config.RuntimeOptions{DataDir: dir, ConfigPath: filepath.Join(dir, "config.json")})
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.Setup.Completed || reloaded.Database.Backend != config.BackendSQLite ||
		reloaded.Cache.Backend != config.BackendNone || reloaded.Storage.Backend != config.BackendLocal {
		t.Fatalf("config not persisted: %+v", reloaded)
	}
	if reloaded.Database.SQLite.Path != dbPath || reloaded.Storage.Local.RootDir != mediaRoot {
		t.Fatalf("paths not persisted: %+v", reloaded)
	}

	db, err := repo.OpenSQLite(context.Background(), repo.SQLiteConfig{Path: dbPath})
	if err != nil {
		t.Fatalf("open applied sqlite: %v", err)
	}
	defer db.Close()
	count, hasTable, err := db.CountAdmins(context.Background())
	if err != nil || !hasTable || count != 1 {
		t.Fatalf("admin count = %d, table=%v, err=%v", count, hasTable, err)
	}
	var kvTable int
	if err := db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='ephemeral_kv'`).Scan(&kvTable); err != nil || kvTable != 1 {
		t.Fatalf("ephemeral_kv missing: %d %v", kvTable, err)
	}
}

func TestApplySQLiteRejectsEnvLockedBackend(t *testing.T) {
	svc, dir := newSQLiteSetupService(t)
	if err := svc.Prepare(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DB_BACKEND", "postgres")
	rt, err := config.LoadRuntime(config.RuntimeOptions{DataDir: dir, ConfigPath: filepath.Join(dir, "config.json")})
	if err != nil {
		t.Fatal(err)
	}
	svc.rt = rt
	_, err = svc.Apply(context.Background(), ApplyRequest{
		Database: config.DatabaseConfig{Backend: config.BackendSQLite, SQLite: config.SQLiteConfig{Path: filepath.Join(dir, "db.sqlite")}},
		Cache:    config.CacheConfig{Backend: config.BackendNone},
		Storage:  config.StorageConfig{Backend: config.BackendLocal, Local: config.LocalStorageConfig{RootDir: filepath.Join(dir, "media")}},
		Admin:    &AdminInput{Email: "owner@example.com", Name: "管理员", Password: "Smoke-Pass-123!"},
	})
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeSetupEnvOverride {
		t.Fatalf("expected SETUP_ENV_OVERRIDE, got %v", err)
	}
}
