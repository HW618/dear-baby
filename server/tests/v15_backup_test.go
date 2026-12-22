package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const v15BackupKeyA = "v15-e2e-backup-key-material-A1"

func v15SuperAuth(t *testing.T, h *testHarness) map[string]string {
	t.Helper()
	login := h.sqliteAdminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword)
	return map[string]string{"Authorization": "Bearer " + login.Tokens.AccessToken}
}

func v15CreateAdmin(t *testing.T, h *testHarness, super map[string]string, role, password string) map[string]string {
	t.Helper()
	email := fmt.Sprintf("v15%s%d@example.com", role, time.Now().UnixNano()%1e9)
	var created struct {
		Admin struct {
			ID string `json:"id"`
		} `json:"admin"`
		SetupURL string `json:"setup_url"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "V15-" + role, "email": email, "role": role,
	}, super), http.StatusCreated, &created)
	token := created.SetupURL[strings.Index(created.SetupURL, "token=")+len("token="):]
	if i := strings.IndexAny(token, "&\"' \n"); i >= 0 {
		token = token[:i]
	}
	var scoped struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/auth/setup", map[string]any{
		"token": token, "new_password": password,
	}, nil), http.StatusOK, &scoped)
	if _, err := h.pg.Pool.Exec(context.Background(),
		`UPDATE admin_users SET force_twofa_setup = 0, must_change_password = FALSE WHERE email = $1`, email); err != nil {
		t.Fatalf("unforce 2fa: %v", err)
	}
	return map[string]string{"Authorization": "Bearer " + scoped.Tokens.AccessToken}
}

func v15ConfigureLocal(t *testing.T, h *testHarness, auth map[string]string, dbPath, mediaPath string) {
	t.Helper()
	v15ConfigureLocalOpts(t, h, auth, dbPath, mediaPath, false)
}

func v15ConfigureLocalOpts(t *testing.T, h *testHarness, auth map[string]string, dbPath, mediaPath string, syncThumbs bool) {
	t.Helper()
	h.mustJSON(h.doReq(http.MethodPut, "/api/v1/admin/system/backup-config", map[string]any{
		"admin_password":   h.cfg.BootstrapAdminPassword,
		"ack":              true,
		"reason":           "V1.5 测试目的地配置",
		"destination_type": "local_mount",
		"db_config_path":   dbPath,
		"media_path":       mediaPath,
		"sync_thumbnails":  syncThumbs,
		"retention_keep":   14,
		"enabled":          true,
	}, auth), http.StatusOK, nil)
}

func v15SetKey(t *testing.T, h *testHarness, auth map[string]string, key string) string {
	t.Helper()
	var out struct {
		KeyID string `json:"key_id"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backup-key", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword, "ack": true, "reason": "V1.5 测试设置备份密钥", "backup_key": key,
	}, auth), http.StatusOK, &out)
	return out.KeyID
}

func v15WaitBackupJob(t *testing.T, h *testHarness, auth map[string]string, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp := h.doReq(http.MethodGet, "/api/v1/admin/system/backups?page=1&page_size=50", nil, auth)
		if resp.Code != http.StatusOK {
			t.Fatalf("list backups: %d %s", resp.Code, resp.Body.String())
		}
		var list struct {
			Items []map[string]any `json:"items"`
		}
		_ = json.Unmarshal(resp.Body.Bytes(), &list)
		for _, it := range list.Items {
			if it["id"] == id {
				status, _ := it["status"].(string)
				if status == "success" || status == "partial" || status == "failed" {
					return it
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("backup job %s did not finish", id)
	return nil
}

func TestV15BackupConfigValidation(t *testing.T) {
	h := setupSQLiteHarness(t)
	ah := v15SuperAuth(t, h)
	guard := h.cfg.BootstrapAdminPassword

	bad := []struct {
		name string
		body map[string]any
		code string
	}{
		{"dotdot", map[string]any{"admin_password": guard, "ack": true, "destination_type": "local_mount",
			"db_config_path": "/mnt/../etc", "media_path": "/mnt/b", "retention_keep": 14, "enabled": true}, "BACKUP_PATH_INVALID"},
		{"data dir overlap", map[string]any{"admin_password": guard, "ack": true, "destination_type": "local_mount",
			"db_config_path": h.cfg.DataDir + "/backups", "media_path": "/mnt/b", "retention_keep": 14, "enabled": true}, "BACKUP_PATH_OVERLAP"},
		{"same paths", map[string]any{"admin_password": guard, "ack": true, "destination_type": "local_mount",
			"db_config_path": "/mnt/a", "media_path": "/mnt/a", "retention_keep": 14, "enabled": true}, "BACKUP_PATH_OVERLAP"},
		{"webdav no password", map[string]any{"admin_password": guard, "ack": true, "destination_type": "webdav",
			"webdav_url": "https://dav.example.com/backups", "webdav_username": "backup",
			"db_config_path": "/config", "media_path": "/media", "retention_keep": 14, "enabled": true}, "WEBDAV_PASSWORD_REQUIRED"},
	}
	for _, tc := range bad {
		resp := h.doReq(http.MethodPut, "/api/v1/admin/system/backup-config", tc.body, ah)
		if resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), tc.code) {
			t.Errorf("%s: %d %s, want 400 %s", tc.name, resp.Code, resp.Body.String(), tc.code)
		}
	}

	// Wrong guard password on key set → 401.
	resp := h.doReq(http.MethodPost, "/api/v1/admin/system/backup-key", map[string]any{
		"admin_password": "wrong-password", "ack": true, "reason": "错误密码验证用例", "backup_key": v15BackupKeyA,
	}, ah)
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("backup-key wrong guard: %d %s", resp.Code, resp.Body.String())
	}

	// Valid config with trailing slashes is normalized.
	root := t.TempDir()
	v15ConfigureLocal(t, h, ah, root+"/cfg/", root+"/media/")
	got := h.doReq(http.MethodGet, "/api/v1/admin/system/backup-config", nil, ah)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), root+"/cfg") || strings.Contains(got.Body.String(), root+"/cfg/\"") {
		t.Fatalf("normalized config: %d %s", got.Code, got.Body.String())
	}
}

func TestV15BackupKeyGenerateAndEncryptedArchive(t *testing.T) {
	h := setupSQLiteHarness(t)
	ah := v15SuperAuth(t, h)
	guard := h.cfg.BootstrapAdminPassword
	root := t.TempDir()
	dbPath := root + "/config-backups"
	mediaPath := root + "/media-backup"
	v15ConfigureLocal(t, h, ah, dbPath, mediaPath)

	// Backup without key → 409 BACKUP_KEY_NOT_CONFIGURED.
	resp := h.doReq(http.MethodPost, "/api/v1/admin/system/backups", map[string]any{
		"include_media": false, "reason": "无密钥创建", "admin_password": guard, "ack": true,
	}, ah)
	if resp.Code != http.StatusConflict || !strings.Contains(resp.Body.String(), "BACKUP_KEY_NOT_CONFIGURED") {
		t.Fatalf("backup without key: %d %s", resp.Code, resp.Body.String())
	}

	// Generate: plaintext returned exactly once.
	var gen struct {
		KeyID     string `json:"key_id"`
		BackupKey string `json:"backup_key"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backup-key/generate", map[string]any{
		"admin_password": guard, "ack": true, "reason": "V1.5 测试生成备份密钥",
	}, ah), http.StatusCreated, &gen)
	if gen.BackupKey == "" || !strings.HasPrefix(gen.KeyID, "KID-") {
		t.Fatalf("generate: %+v", gen)
	}
	status := h.doReq(http.MethodGet, "/api/v1/admin/system/backup-key", nil, ah)
	if status.Code != http.StatusOK || strings.Contains(status.Body.String(), gen.BackupKey) ||
		!strings.Contains(status.Body.String(), gen.KeyID) {
		t.Fatalf("key status leaks or mismatches: %d %s", status.Code, status.Body.String())
	}

	// Rotate to a known key; KeyID changes.
	keyIDA := v15SetKey(t, h, ah, v15BackupKeyA)
	if keyIDA == gen.KeyID || !strings.HasPrefix(keyIDA, "KID-") {
		t.Fatalf("rotation KeyID: %q vs generated %q", keyIDA, gen.KeyID)
	}

	// Create encrypted backup.
	var job struct {
		ID string `json:"id"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backups", map[string]any{
		"include_media": false, "reason": "V1.5 加密备份", "admin_password": guard, "ack": true,
	}, ah), http.StatusAccepted, &job)
	done := v15WaitBackupJob(t, h, ah, job.ID)
	if done["status"] != "success" {
		t.Fatalf("job status: %v err=%v", done["status"], done["error_message"])
	}
	if done["key_id"] != keyIDA {
		t.Fatalf("job key_id = %v, want %s", done["key_id"], keyIDA)
	}
	filename, _ := done["archive_filename"].(string)
	if !strings.HasSuffix(filename, ".tar.gz.enc") {
		t.Fatalf("archive filename: %q", filename)
	}
	raw, err := os.ReadFile(filepath.Join(dbPath, filename))
	if err != nil {
		t.Fatalf("archive file: %v", err)
	}
	if !strings.HasPrefix(string(raw), "DEARB0001") {
		t.Fatal("archive is not a V1.5 encrypted container")
	}
	if strings.Contains(string(raw), "v15-e2e-backup") {
		t.Fatal("archive leaks key material")
	}

	// Download via one-time ticket, single use.
	var tk struct {
		URL string `json:"download_url"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backups/"+job.ID+"/download-ticket", map[string]any{
		"reason": "V1.5 下载验证", "admin_password": guard, "ack": true,
	}, ah), http.StatusCreated, &tk)
	dl := h.doReq(http.MethodGet, tk.URL, nil, nil)
	if dl.Code != http.StatusOK || !strings.HasPrefix(dl.Body.String(), "DEARB0001") {
		t.Fatalf("download: %d bytes=%d", dl.Code, dl.Body.Len())
	}
	again := h.doReq(http.MethodGet, tk.URL, nil, nil)
	if again.Code == http.StatusOK {
		t.Fatal("download ticket reused")
	}

	// Delete releases the file.
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backups/"+job.ID+"/delete", map[string]any{
		"admin_password": guard, "ack": true, "reason": "V1.5 删除验证",
	}, ah), http.StatusOK, nil)
	if _, err := os.Stat(filepath.Join(dbPath, filename)); !os.IsNotExist(err) {
		t.Fatalf("archive still exists after delete: %v", err)
	}
}

type v15MediaRun struct {
	Status  string `json:"status"`
	Added   int    `json:"added_count"`
	Changed int    `json:"changed_count"`
	Skipped int    `json:"skipped_count"`
	Failed  int    `json:"failed_count"`
	Error   string `json:"error_message"`
}

func v15WaitMediaSync(t *testing.T, h *testHarness, auth map[string]string, done func(v15MediaRun) bool) v15MediaRun {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	var last v15MediaRun
	for time.Now().Before(deadline) {
		resp := h.doReq(http.MethodGet, "/api/v1/admin/system/backups/media-sync", nil, auth)
		if resp.Code != http.StatusOK {
			t.Fatalf("media-sync status: %d %s", resp.Code, resp.Body.String())
		}
		var wrapper struct {
			LatestRun *v15MediaRun `json:"latest_run"`
		}
		_ = json.Unmarshal(resp.Body.Bytes(), &wrapper)
		if wrapper.LatestRun != nil {
			last = *wrapper.LatestRun
			if last.Status == "success" || last.Status == "failed" || last.Status == "partial" {
				if done(last) {
					return last
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("media sync did not reach expected state: %+v", last)
	return last
}

func TestV15MediaSyncIncremental(t *testing.T) {
	h := setupSQLiteHarness(t)
	ah := v15SuperAuth(t, h)
	root := t.TempDir()
	mediaPath := root + "/media-backup"
	v15ConfigureLocal(t, h, ah, root+"/config-backups", mediaPath)

	rel := "originals/2026/01/fam-v15/album/a.jpg"
	src := filepath.Join(h.cfg.LocalStorageRoot, rel)
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("image-a-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	thumbRel := "thumbnails/2026/01/fam-v15/album/a.jpg"
	thumbSrc := filepath.Join(h.cfg.LocalStorageRoot, thumbRel)
	if err := os.MkdirAll(filepath.Dir(thumbSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(thumbSrc, []byte("thumb"), 0o644); err != nil {
		t.Fatal(err)
	}

	trigger := func() {
		resp := h.doReq(http.MethodPost, "/api/v1/admin/system/backups/media-sync", nil, ah)
		if resp.Code != http.StatusAccepted {
			t.Fatalf("media-sync trigger: %d %s", resp.Code, resp.Body.String())
		}
	}

	trigger()
	run := v15WaitMediaSync(t, h, ah, func(r v15MediaRun) bool { return r.Added >= 1 || r.Failed > 0 })
	// Note: harness may seed no other originals; a.jpg must be added, thumb excluded.
	if _, err := os.Stat(filepath.Join(mediaPath, rel)); err != nil {
		t.Fatalf("synced original missing: %v (run %+v)", err, run)
	}
	if _, err := os.Stat(filepath.Join(mediaPath, thumbRel)); !os.IsNotExist(err) {
		t.Fatal("thumbnail synced despite include_thumbnails=false")
	}

	trigger()
	run = v15WaitMediaSync(t, h, ah, func(r v15MediaRun) bool { return r.Skipped >= 1 && r.Added == 0 })
	_ = run

	// Modify source (different size) → changed.
	if err := os.WriteFile(src, []byte("image-a-v2-longer-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	trigger()
	v15WaitMediaSync(t, h, ah, func(r v15MediaRun) bool { return r.Changed >= 1 })

	// Delete source → destination copy must survive.
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	trigger()
	v15WaitMediaSync(t, h, ah, func(r v15MediaRun) bool { return r.Status == "success" })
	if _, err := os.Stat(filepath.Join(mediaPath, rel)); err != nil {
		t.Fatalf("destination copy deleted with source: %v", err)
	}

	// Explicit opt-in (config sync_thumbnails) syncs thumbnails.
	v15ConfigureLocalOpts(t, h, ah, root+"/config-backups", mediaPath, true)
	trigger()
	v15WaitMediaSync(t, h, ah, func(r v15MediaRun) bool { return r.Added >= 1 })
	if _, err := os.Stat(filepath.Join(mediaPath, thumbRel)); err != nil {
		t.Fatalf("thumbnail not synced after opt-in: %v", err)
	}
}

func TestV15FullExportLifecycle(t *testing.T) {
	h := setupSQLiteHarness(t)
	ah := v15SuperAuth(t, h)
	guard := h.cfg.BootstrapAdminPassword
	root := t.TempDir()
	v15ConfigureLocal(t, h, ah, root+"/config-backups", root+"/media-backup")
	v15SetKey(t, h, ah, v15BackupKeyA)

	// Register a family so storage_objects has a valid FK target.
	suffix := fmt.Sprintf("v15exp%d", time.Now().UnixNano()%1e9)
	reg := h.doReq(http.MethodPost, "/api/v1/auth/register-family", map[string]any{
		"email": suffix + "@example.com", "password": "Smoke-Pass-123!", "family_code": suffix,
		"family_name": "导出验证之家", "admin_username": "妈妈", "privacy_consent": true,
		"baby": map[string]any{"nickname": "小导出", "gender": "girl", "birthday": "2026-01-15"},
	}, nil)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", reg.Code, reg.Body.String())
	}
	var familyID string
	if err := h.pg.Pool.QueryRow(context.Background(), `SELECT id::text FROM families LIMIT 1`).Scan(&familyID); err != nil {
		t.Fatalf("family: %v", err)
	}
	objectKey := fmt.Sprintf("originals/2026/01/%s/baby_album/obj-v15-export.jpg", familyID)
	content := []byte("fake-jpeg-for-export-test")
	abs := filepath.Join(h.cfg.LocalStorageRoot, objectKey)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, content, 0o644); err != nil {
		t.Fatal(err)
	}
	var memberID string
	if err := h.pg.Pool.QueryRow(context.Background(),
		`SELECT id::text FROM members WHERE family_id = $1 ORDER BY created_at LIMIT 1`, familyID).Scan(&memberID); err != nil {
		t.Fatalf("member: %v", err)
	}
	if _, err := h.pg.Pool.Exec(context.Background(), `
		INSERT INTO storage_objects (family_id, object_key, bucket, purpose, content_type, size_bytes, status, uploaded_by_member_id, storage_backend, archive_month)
		VALUES ($1, $2, 'local', 'baby_album', 'image/jpeg', $3, 'active', $4, 'local', '2026-01')`,
		familyID, objectKey, len(content), memberID); err != nil {
		t.Fatalf("insert object: %v", err)
	}

	var created struct {
		ID string `json:"id"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backup-exports", map[string]any{
		"admin_password": guard, "ack": true, "reason": "V1.5 导出验证", "output_location": "host",
	}, ah), http.StatusAccepted, &created)

	type exportView struct {
		Status       string `json:"status"`
		BytesWritten int64  `json:"bytes_written"`
	}
	waitExport := func(want string) exportView {
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			resp := h.doReq(http.MethodGet, "/api/v1/admin/system/backup-exports/"+created.ID, nil, ah)
			if resp.Code != http.StatusOK {
				t.Fatalf("get export: %d %s", resp.Code, resp.Body.String())
			}
			var ev exportView
			_ = json.Unmarshal(resp.Body.Bytes(), &ev)
			if ev.Status == want {
				return ev
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Fatalf("export did not reach %s", want)
		return exportView{}
	}
	ev := waitExport("success")
	if ev.BytesWritten <= 0 {
		t.Fatalf("export bytes_written = %d", ev.BytesWritten)
	}

	var tk struct {
		URL string `json:"download_url"`
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backup-exports/"+created.ID+"/download-ticket", map[string]any{
		"admin_password": guard, "ack": true, "reason": "V1.5 导出下载验证",
	}, ah), http.StatusCreated, &tk)
	dl := h.doReq(http.MethodGet, tk.URL, nil, nil)
	if dl.Code != http.StatusOK || dl.Body.Len() < 2 || dl.Body.Bytes()[0] != 0x1f || dl.Body.Bytes()[1] != 0x8b {
		t.Fatalf("export download: %d bytes=%d", dl.Code, dl.Body.Len())
	}

	// Cancel on a finished export → 409.
	cancel := h.doReq(http.MethodPost, "/api/v1/admin/system/backup-exports/"+created.ID+"/cancel", map[string]any{
		"admin_password": guard, "ack": true, "reason": "V1.5 导出取消验证",
	}, ah)
	if cancel.Code != http.StatusConflict {
		t.Fatalf("cancel finished export: %d %s", cancel.Code, cancel.Body.String())
	}

	// Delete → gone.
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/system/backup-exports/"+created.ID+"/delete", map[string]any{
		"admin_password": guard, "ack": true, "reason": "V1.5 导出删除验证",
	}, ah), http.StatusOK, nil)
	gone := h.doReq(http.MethodGet, "/api/v1/admin/system/backup-exports/"+created.ID, nil, ah)
	if gone.Code != http.StatusNotFound {
		t.Fatalf("export after delete: %d %s", gone.Code, gone.Body.String())
	}
}

func TestV15TLSNotificationsAndRBAC(t *testing.T) {
	h := setupSQLiteHarness(t)
	ah := v15SuperAuth(t, h)
	guard := h.cfg.BootstrapAdminPassword

	tlsResp := h.doReq(http.MethodGet, "/api/v1/admin/system/tls-certificate", nil, ah)
	if tlsResp.Code != http.StatusOK || !strings.Contains(tlsResp.Body.String(), `"tls_mode":"disabled"`) {
		t.Fatalf("tls-certificate: %d %s", tlsResp.Code, tlsResp.Body.String())
	}

	notif := h.doReq(http.MethodGet, "/api/v1/admin/notifications?page=1&page_size=10", nil, ah)
	if notif.Code != http.StatusOK || !strings.Contains(notif.Body.String(), `"items"`) {
		t.Fatalf("notifications: %d %s", notif.Code, notif.Body.String())
	}

	// Settings toggles persist.
	var settings struct {
		NotifyBackupFailure *bool `json:"notify_backup_failure"`
	}
	h.mustJSON(h.doReq(http.MethodGet, "/api/v1/admin/settings", nil, ah), http.StatusOK, &settings)
	if settings.NotifyBackupFailure == nil || !*settings.NotifyBackupFailure {
		t.Fatalf("default notify_backup_failure: %v", settings.NotifyBackupFailure)
	}
	h.mustJSON(h.doReq(http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"notify_backup_failure": false,
	}, ah), http.StatusOK, nil)
	h.mustJSON(h.doReq(http.MethodGet, "/api/v1/admin/settings", nil, ah), http.StatusOK, &settings)
	if settings.NotifyBackupFailure == nil || *settings.NotifyBackupFailure {
		t.Fatal("notify_backup_failure toggle did not persist false")
	}

	// Support: no backup surface at all.
	support := v15CreateAdmin(t, h, ah, "support", "Support-Pass-123!")
	if got := h.doReq(http.MethodGet, "/api/v1/admin/system/backup-config", nil, support); got.Code != http.StatusForbidden {
		t.Fatalf("support backup-config: %d %s", got.Code, got.Body.String())
	}
	if got := h.doReq(http.MethodGet, "/api/v1/admin/system/backup-key", nil, support); got.Code != http.StatusForbidden {
		t.Fatalf("support backup-key: %d %s", got.Code, got.Body.String())
	}
	if got := h.doReq(http.MethodPost, "/api/v1/admin/system/backups", map[string]any{
		"admin_password": "Support-Pass-123!", "ack": true,
	}, support); got.Code != http.StatusForbidden {
		t.Fatalf("support create backup: %d %s", got.Code, got.Body.String())
	}

	// Ops: may read config and run backups, but not manage keys or download.
	ops := v15CreateAdmin(t, h, ah, "ops", "Ops-Pass-12345!")
	if got := h.doReq(http.MethodGet, "/api/v1/admin/system/backup-config", nil, ops); got.Code != http.StatusOK {
		t.Fatalf("ops backup-config: %d %s", got.Code, got.Body.String())
	}
	if got := h.doReq(http.MethodPost, "/api/v1/admin/system/backup-key", map[string]any{
		"admin_password": "Ops-Pass-12345!", "ack": true, "reason": "运维密钥权限验证", "backup_key": v15BackupKeyA,
	}, ops); got.Code != http.StatusForbidden {
		t.Fatalf("ops backup-key: %d %s", got.Code, got.Body.String())
	}
	if got := h.doReq(http.MethodPost, "/api/v1/admin/system/backups/00000000-0000-0000-0000-000000000000/download-ticket", map[string]any{
		"admin_password": "Ops-Pass-12345!", "ack": true, "reason": "rbac probe",
	}, ops); got.Code != http.StatusForbidden {
		t.Fatalf("ops download-ticket: %d %s", got.Code, got.Body.String())
	}
	_ = guard
}
