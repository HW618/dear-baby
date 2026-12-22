package tests

import (
	"net/http"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
)

func TestV13_AdminSystemDatabaseCacheAndBackups(t *testing.T) {
	h := setupHarness(t)
	admin := h.loginBootstrapSuperAdmin()
	auth := map[string]string{"Authorization": "Bearer " + admin}

	var db struct {
		Backend          string `json:"backend"`
		Status           string `json:"status"`
		MigrationVersion string `json:"migration_version"`
		Metrics          struct {
			Postgres struct {
				ActiveConnections int `json:"active_connections"`
			} `json:"postgres"`
		} `json:"metrics"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/admin/system/database", nil, auth), http.StatusOK, &db)
	if db.Backend != "postgres" || db.Status != "healthy" || db.Metrics.Postgres.ActiveConnections < 1 {
		t.Fatalf("unexpected database response: %+v", db)
	}
	if db.MigrationVersion == "" {
		t.Fatalf("migration_version is empty")
	}

	check := h.doReq("POST", "/api/v1/admin/system/database/integrity-check", map[string]any{"mode": "quick"}, auth)
	if check.Code != http.StatusOK || !strings.Contains(check.Body.String(), `"ok":true`) {
		t.Fatalf("integrity check = %d body=%s", check.Code, check.Body.String())
	}

	var cache struct {
		Backend   string `json:"backend"`
		Status    string `json:"status"`
		LatencyMs *int   `json:"latency_ms"`
		Metrics   struct {
			Redis struct {
				Version string `json:"version"`
			} `json:"redis"`
		} `json:"metrics"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/admin/system/cache", nil, auth), http.StatusOK, &cache)
	if cache.Backend != "redis" || cache.Status != "healthy" || cache.Metrics.Redis.Version == "" {
		t.Fatalf("unexpected cache response: %+v", cache)
	}

	var list struct {
		Total int `json:"total"`
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/admin/system/backups?page=1&page_size=10", nil, auth), http.StatusOK, &list)
	if list.Items == nil {
		t.Fatalf("backup items should be an empty array, got null")
	}

	// V1.5: configure destination + key first, then create is honest about a
	// missing pg_dump; if the tool exists it returns 202.
	destRoot := t.TempDir()
	h.mustJSON(h.doReq("PUT", "/api/v1/admin/system/backup-config", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword, "ack": true, "destination_type": "local_mount",
		"db_config_path": destRoot + "/config-backups", "media_path": destRoot + "/media-backup",
		"retention_keep": 14, "enabled": true,
	}, auth), http.StatusOK, nil)
	h.mustJSON(h.doReq("POST", "/api/v1/admin/system/backup-key", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword, "ack": true, "reason": "PG 集成备份密钥", "backup_key": "pg-integration-backup-key-123456",
	}, auth), http.StatusOK, nil)
	create := h.doReq("POST", "/api/v1/admin/system/backups", map[string]any{
		"reason": "integration backup probe", "admin_password": h.cfg.BootstrapAdminPassword, "ack": true, "include_media": false,
	}, auth)
	if create.Code != http.StatusServiceUnavailable && create.Code != http.StatusAccepted {
		t.Fatalf("backup create = %d body=%s", create.Code, create.Body.String())
	}
	if create.Code == http.StatusServiceUnavailable && !strings.Contains(create.Body.String(), domain.ErrCodeBackendUnavailable) {
		t.Fatalf("expected BACKEND_UNAVAILABLE, got %s", create.Body.String())
	}
}
