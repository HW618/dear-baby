package service

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

func buildBackupArchive(t *testing.T, path, serverID string, dbBytes []byte, media map[string]string) {
	t.Helper()
	fh, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(fh)
	tw := tar.NewWriter(gz)
	write := func(name string, body []byte) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", []byte(`{"schema_version":1,"server_id":"`+serverID+`","database_backend":"sqlite","storage_backend":"local","include_media":true,"includes_secrets":false}`))
	write("database.db", dbBytes)
	for name, body := range media {
		write("media/"+name, []byte(body))
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreBackupSQLite(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	src, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: filepath.Join(srcDir, "source.db")})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.InsertAdminIfMissing(ctx, "管理员", "owner@example.com", "hash", false); err != nil {
		t.Fatal(err)
	}
	dumpPath := filepath.Join(srcDir, "snapshot.db")
	if err := src.SQLiteBackup(ctx, dumpPath); err != nil {
		t.Fatal(err)
	}
	src.Close()
	dbBytes, err := os.ReadFile(dumpPath)
	if err != nil {
		t.Fatal(err)
	}

	targetDir := t.TempDir()
	archive := filepath.Join(targetDir, "backup.tar.gz")
	buildBackupArchive(t, archive, "srv_restore_test", dbBytes, map[string]string{"families/f/photo.png": "image"})

	rt := config.DefaultRuntime(targetDir)
	rt.DataDir = targetDir
	rt.ServerID = "srv_restore_test"
	rt.Database.Backend = config.BackendSQLite
	rt.Database.SQLite.Path = filepath.Join(targetDir, "restored.db")
	rt.Storage.Backend = config.BackendLocal
	rt.Storage.Local.RootDir = filepath.Join(targetDir, "media")

	result, err := RestoreBackup(ctx, archive, rt)
	if err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if result.AdminsReset != 1 || result.MediaFiles != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if _, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: rt.Database.SQLite.Path}); err != nil {
		t.Fatalf("restored database cannot open: %v", err)
	}
	var version int64
	db, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: rt.Database.SQLite.Path})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT token_version FROM admin_users LIMIT 1`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if version != 2 {
		t.Fatalf("token_version = %d, want 2", version)
	}
	if body, err := os.ReadFile(filepath.Join(rt.Storage.Local.RootDir, "families/f/photo.png")); err != nil || string(body) != "image" {
		t.Fatalf("media restore: %v %q", err, body)
	}
}

func TestRestoreBackupRejectsServerIDMismatch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: filepath.Join(dir, "source.db")})
	if err != nil {
		t.Fatal(err)
	}
	dump := filepath.Join(dir, "snapshot.db")
	if err := db.SQLiteBackup(ctx, dump); err != nil {
		t.Fatal(err)
	}
	db.Close()
	raw, _ := os.ReadFile(dump)
	archive := filepath.Join(dir, "backup.tar.gz")
	buildBackupArchive(t, archive, "srv_other", raw, nil)

	rt := config.DefaultRuntime(t.TempDir())
	rt.ServerID = "srv_current"
	rt.Database.Backend = config.BackendSQLite
	rt.Database.SQLite.Path = filepath.Join(t.TempDir(), "restored.db")
	_, err = RestoreBackup(ctx, archive, rt)
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeServerIDMismatch {
		t.Fatalf("expected SERVER_ID_MISMATCH, got %v", err)
	}
}
