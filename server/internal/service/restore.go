package service

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

// RestoreManifest is written by the backup job. It deliberately excludes any
// secret material.
type RestoreManifest struct {
	SchemaVersion   int    `json:"schema_version"`
	ServerID        string `json:"server_id"`
	CreatedAt       string `json:"created_at"`
	DatabaseBackend string `json:"database_backend"`
	StorageBackend  string `json:"storage_backend"`
	IncludeMedia    bool   `json:"include_media"`
	IncludesSecrets bool   `json:"includes_secrets"`
}

// RestoreResult summarises an offline restore.
type RestoreResult struct {
	ServerID        string
	DatabaseBackend string
	StorageBackend  string
	AdminsReset     int64
	MembersReset    int64
	MediaFiles      int
}

// RestoreBackup restores a backup archive produced by the admin backup job.
// It refuses a mismatched server_id, restores the database (SQLite file or
// PostgreSQL SQL dump) and local media, then bumps every token_version so all
// existing sessions are invalidated. The server must be stopped while this
// runs; the CLI documents that requirement.
func RestoreBackup(ctx context.Context, archivePath string, rt *config.Runtime) (RestoreResult, error) {
	var out RestoreResult
	if rt == nil {
		return out, errors.New("runtime configuration is required")
	}
	archivePath = strings.TrimSpace(archivePath)
	if archivePath == "" {
		return out, errors.New("backup archive path is required")
	}
	fh, err := os.Open(archivePath)
	if err != nil {
		return out, fmt.Errorf("open backup: %w", err)
	}
	defer fh.Close()
	gz, err := gzip.NewReader(fh)
	if err != nil {
		return out, fmt.Errorf("read gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	work, err := os.MkdirTemp("", "dearbaby-restore-*")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(work)

	var manifest RestoreManifest
	var dbFile, sqlFile string
	mediaFiles := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, fmt.Errorf("read archive: %w", err)
		}
		name := filepath.ToSlash(hdr.Name)
		switch {
		case name == "manifest.json":
			raw, err := io.ReadAll(io.LimitReader(tr, 1<<20))
			if err != nil {
				return out, err
			}
			if err := json.Unmarshal(raw, &manifest); err != nil {
				return out, fmt.Errorf("parse manifest: %w", err)
			}
		case name == "database.db":
			dbFile = filepath.Join(work, "database.db")
			if err := writeArchiveFile(tr, dbFile, 0o600); err != nil {
				return out, err
			}
		case name == "database.sql":
			sqlFile = filepath.Join(work, "database.sql")
			if err := writeArchiveFile(tr, sqlFile, 0o600); err != nil {
				return out, err
			}
		case strings.HasPrefix(name, "media/") && !strings.HasSuffix(name, "/"):
			if rt.Storage.Backend != config.BackendLocal {
				continue
			}
			rel := strings.TrimPrefix(name, "media/")
			mediaRoot := strings.TrimSpace(rt.Storage.Local.RootDir)
			if mediaRoot == "" {
				mediaRoot = filepath.Join(rt.DataDir, "media")
			}
			dst, err := safeJoin(mediaRoot, rel)
			if err != nil {
				return out, err
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return out, err
			}
			if err := writeArchiveFile(tr, dst, 0o600); err != nil {
				return out, err
			}
			mediaFiles++
		}
	}
	if manifest.SchemaVersion == 0 {
		return out, errors.New("backup manifest missing")
	}
	if manifest.IncludesSecrets {
		return out, errors.New("backup must not contain secrets")
	}
	if rt.ServerID != "" && manifest.ServerID != "" && rt.ServerID != manifest.ServerID {
		return out, domain.NewAppError(409, domain.ErrCodeServerIDMismatch,
			"备份的 server_id 与当前配置不一致，已停止恢复", map[string]any{
				"backup_server_id": manifest.ServerID, "current_server_id": rt.ServerID,
			})
	}
	out.ServerID = manifest.ServerID
	out.DatabaseBackend = rt.Database.Backend
	out.StorageBackend = rt.Storage.Backend

	switch rt.Database.Backend {
	case config.BackendSQLite:
		if dbFile == "" {
			return out, errors.New("backup does not contain a SQLite database")
		}
		if err := installSQLiteBackup(ctx, rt, dbFile, &out); err != nil {
			return out, err
		}
	case config.BackendPostgres:
		if sqlFile == "" {
			return out, errors.New("backup does not contain a PostgreSQL SQL dump")
		}
		if err := restorePostgresDump(ctx, rt, sqlFile, &out); err != nil {
			return out, err
		}
	default:
		return out, fmt.Errorf("unsupported database backend %q", rt.Database.Backend)
	}
	if rt.Storage.Backend == config.BackendLocal && manifest.IncludeMedia {
		out.MediaFiles = mediaFiles
	}
	return out, nil
}

func installSQLiteBackup(ctx context.Context, rt *config.Runtime, dbFile string, out *RestoreResult) error {
	target := strings.TrimSpace(rt.Database.SQLite.Path)
	if target == "" {
		target = filepath.Join(rt.DataDir, "dearbaby.db")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	// Move the restored file into place and remove stale WAL/SHM sidecars.
	_ = os.Remove(target + "-wal")
	_ = os.Remove(target + "-shm")
	if err := os.Rename(dbFile, target); err != nil {
		return fmt.Errorf("install sqlite database: %w", err)
	}
	_ = os.Chmod(target, 0o600)
	db, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{
		Path: target, BusyTimeoutMs: rt.Database.SQLite.BusyTimeoutMs, Synchronous: rt.Database.SQLite.Synchronous,
	})
	if err != nil {
		return fmt.Errorf("open restored sqlite: %w", err)
	}
	defer db.Close()
	if result, err := db.SQLiteIntegrityCheck(ctx, true); err != nil || !strings.EqualFold(strings.TrimSpace(result), "ok") {
		return fmt.Errorf("restored sqlite integrity check failed: %v %s", err, result)
	}
	admins, err := resetTokenVersions(ctx, db)
	if err != nil {
		return err
	}
	out.AdminsReset = admins[0]
	out.MembersReset = admins[1]
	return nil
}

func restorePostgresDump(ctx context.Context, rt *config.Runtime, sqlFile string, out *RestoreResult) error {
	psql, err := exec.LookPath("psql")
	if err != nil {
		return domain.NewAppError(503, domain.ErrCodeBackendUnavailable,
			"宿主机缺少 psql，无法恢复 PostgreSQL 备份", map[string]any{"missing_tool": "psql"})
	}
	p := rt.Database.Postgres
	host := p.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := p.Port
	if port == 0 {
		port = 5432
	}
	cmd := exec.CommandContext(ctx, psql, "--no-owner", "--no-privileges", "--file", sqlFile)
	cmd.Env = append(os.Environ(),
		"PGHOST="+host, fmt.Sprintf("PGPORT=%d", port), "PGDATABASE="+p.DBName,
		"PGUSER="+p.DBUser, "PGPASSWORD="+p.Password,
	)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("psql restore failed: %s", strings.TrimSpace(string(output)))
	}
	cfg := rt.ApplyTo(config.LoadFromEnv())
	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		return errors.New("postgres dsn is required")
	}
	db, err := repo.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	admins, err := resetTokenVersions(ctx, db)
	if err != nil {
		return err
	}
	out.AdminsReset = admins[0]
	out.MembersReset = admins[1]
	return nil
}

// resetTokenVersions invalidates every existing session after a restore.
func resetTokenVersions(ctx context.Context, db *repo.Postgres) ([2]int64, error) {
	var out [2]int64
	admins, err := db.Pool.Exec(ctx, `UPDATE admin_users SET token_version = token_version + 1`)
	if err != nil {
		return out, fmt.Errorf("reset admin token_version: %w", err)
	}
	members, err := db.Pool.Exec(ctx, `UPDATE members SET token_version = token_version + 1`)
	if err != nil {
		return out, fmt.Errorf("reset member token_version: %w", err)
	}
	out[0] = admins.RowsAffected()
	out[1] = members.RowsAffected()
	return out, nil
}

func writeArchiveFile(r io.Reader, path string, mode os.FileMode) error {
	fh, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(fh, r); err != nil {
		_ = fh.Close()
		return err
	}
	if err := fh.Sync(); err != nil {
		_ = fh.Close()
		return err
	}
	return fh.Close()
}

func safeJoin(root, rel string) (string, error) {
	cleaned := filepath.Clean(rel)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("invalid archive path %q", rel)
	}
	return filepath.Join(root, cleaned), nil
}
