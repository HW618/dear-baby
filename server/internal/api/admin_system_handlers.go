package api

import (
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/setup"
)

type adminSystemHandler struct {
	adminSvc *service.AdminService
	setupSvc *setup.Service
	rt       *config.Runtime
}

func registerAdminSystemRoutes(mux *http.ServeMux, jwtSvc *service.JWTService, authSvc *service.AdminAuthService, adminSvc *service.AdminService, setupSvc *setup.Service, rt *config.Runtime) {
	if adminSvc == nil || setupSvc == nil {
		return
	}
	h := &adminSystemHandler{adminSvc: adminSvc, setupSvc: setupSvc, rt: rt}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireAdminAuth(jwtSvc, authSvc, fn)
	}
	mux.HandleFunc("GET /api/v1/admin/system/backends", auth(h.getBackends))
	mux.HandleFunc("PUT /api/v1/admin/system/backends", auth(h.putBackends))
	mux.HandleFunc("POST /api/v1/admin/system/backends/test", auth(h.postBackendsTest))
	mux.HandleFunc("GET /api/v1/admin/system/database", auth(h.getSystemDatabase))
	mux.HandleFunc("POST /api/v1/admin/system/database/integrity-check", auth(h.postDatabaseIntegrity))
	mux.HandleFunc("GET /api/v1/admin/system/cache", auth(h.getSystemCache))
	mux.HandleFunc("POST /api/v1/admin/system/cache/test", auth(h.postSystemCacheTest))
	mux.HandleFunc("GET /api/v1/admin/system/backups", auth(h.listBackups))
	mux.HandleFunc("POST /api/v1/admin/system/backups", auth(h.createBackup))
	mux.HandleFunc("POST /api/v1/admin/system/backups/{backupId}/download-ticket", auth(h.createBackupTicket))
	mux.HandleFunc("GET /api/v1/admin/system/backups/{backupId}/download", h.downloadBackup)
	mux.HandleFunc("POST /api/v1/admin/system/backups/{backupId}/delete", auth(h.deleteBackup))
	// V1.5 backup destination, key, media sync and full export.
	mux.HandleFunc("GET /api/v1/admin/system/backup-config", auth(h.getBackupConfig))
	mux.HandleFunc("PUT /api/v1/admin/system/backup-config", auth(h.updateBackupConfig))
	mux.HandleFunc("POST /api/v1/admin/system/backup-config/test", auth(h.testBackupDestination))
	mux.HandleFunc("GET /api/v1/admin/system/backup-key", auth(h.getBackupKeyStatus))
	mux.HandleFunc("POST /api/v1/admin/system/backup-key", auth(h.setBackupKey))
	mux.HandleFunc("POST /api/v1/admin/system/backup-key/generate", auth(h.generateBackupKey))
	mux.HandleFunc("GET /api/v1/admin/system/backups/media-sync", auth(h.getMediaSyncStatus))
	mux.HandleFunc("POST /api/v1/admin/system/backups/media-sync", auth(h.triggerMediaSync))
	mux.HandleFunc("POST /api/v1/admin/system/backups/media-sync/retry-failed", auth(h.retryMediaSyncFailed))
	mux.HandleFunc("GET /api/v1/admin/system/backup-exports", auth(h.listBackupExports))
	mux.HandleFunc("POST /api/v1/admin/system/backup-exports", auth(h.createBackupExport))
	mux.HandleFunc("GET /api/v1/admin/system/backup-exports/{exportId}", auth(h.getBackupExport))
	mux.HandleFunc("POST /api/v1/admin/system/backup-exports/{exportId}/cancel", auth(h.cancelBackupExport))
	mux.HandleFunc("POST /api/v1/admin/system/backup-exports/{exportId}/download-ticket", auth(h.createBackupExportTicket))
	mux.HandleFunc("GET /api/v1/admin/system/backup-exports/{exportId}/download", h.downloadBackupExport)
	mux.HandleFunc("POST /api/v1/admin/system/backup-exports/{exportId}/delete", auth(h.deleteBackupExport))
	mux.HandleFunc("GET /api/v1/admin/system/tls-certificate", auth(h.getTLSCertificate))
	mux.HandleFunc("GET /api/v1/admin/notifications", auth(h.listNotifications))
	mux.HandleFunc("POST /api/v1/admin/notifications/{notificationId}/read", auth(h.markNotificationRead))
}

func (h *adminSystemHandler) getBackends(w http.ResponseWriter, r *http.Request) {
	principal := adminFromCtx(r.Context())
	if !isOpsOrSuper(principal.Role) {
		writeError(w, domain.ErrForbidden("仅平台超管或运维可查看后端配置"))
		return
	}
	writeJSON(w, http.StatusOK, h.setupSvc.Backends(r.Context()))
}

type backendsUpdateBody struct {
	domain.SensitiveActionGuard
	Database               config.DatabaseConfig `json:"database"`
	Cache                  config.CacheConfig    `json:"cache"`
	Storage                config.StorageConfig  `json:"storage"`
	AcknowledgeNoMigration bool                  `json:"acknowledge_no_migration"`
}

func (h *adminSystemHandler) putBackends(w http.ResponseWriter, r *http.Request) {
	principal := adminFromCtx(r.Context())
	if principal.Role != domain.AdminRolePlatformSuper {
		writeError(w, domain.ErrForbidden("仅平台超级管理员可保存后端配置"))
		return
	}
	var body backendsUpdateBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := h.adminSvc.VerifySensitiveAction(r.Context(), principal, body.SensitiveActionGuard); err != nil {
		writeError(w, err)
		return
	}
	view, err := h.setupSvc.SaveBackends(r.Context(), setup.BackendsUpdateRequest{
		Database:               body.Database,
		Cache:                  body.Cache,
		Storage:                body.Storage,
		AcknowledgeNoMigration: body.AcknowledgeNoMigration,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	reason := body.Reason
	h.adminSvc.RecordConfigAudit(r.Context(), principal, "保存后端配置（待重启生效）", &reason, extractClientIP(r), map[string]any{
		"database": body.Database.Backend,
		"cache":    body.Cache.Backend,
		"storage":  body.Storage.Backend,
	})
	staged := view.Staged
	if staged == nil {
		staged = &view.Active
	}
	message := "后端配置未变化，无需重启。"
	if view.RestartRequired {
		message = "后端配置已保存，请在宿主机重启 dearbaby-server 后生效。"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"restart_required": view.RestartRequired,
		"staged":           staged,
		"message":          message,
	})
}

func (h *adminSystemHandler) postBackendsTest(w http.ResponseWriter, r *http.Request) {
	principal := adminFromCtx(r.Context())
	if !isOpsOrSuper(principal.Role) {
		writeError(w, domain.ErrForbidden("仅平台超管或运维可测试后端连接"))
		return
	}
	var req setup.TestRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.setupSvc.Test(r.Context(), req))
}

func isOpsOrSuper(role string) bool {
	return role == domain.AdminRolePlatformSuper || role == domain.AdminRoleOps
}

func (h *adminSystemHandler) getSystemDatabase(w http.ResponseWriter, r *http.Request) {
	resp, err := h.adminSvc.GetSystemDatabase(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) postDatabaseIntegrity(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode string `json:"mode"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.adminSvc.RunDatabaseIntegrityCheck(r.Context(), adminFromCtx(r.Context()), body.Mode)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) getSystemCache(w http.ResponseWriter, r *http.Request) {
	resp, err := h.adminSvc.GetSystemCache(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) postSystemCacheTest(w http.ResponseWriter, r *http.Request) {
	resp, err := h.adminSvc.TestRedis(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) listBackups(w http.ResponseWriter, r *http.Request) {
	page := parseIntQuery(r, "page", 1)
	pageSize := parseIntQuery(r, "page_size", 20)
	resp, err := h.adminSvc.ListBackups(r.Context(), adminFromCtx(r.Context()), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

type backupCreateBody struct {
	domain.SensitiveActionGuard
	IncludeMedia *bool `json:"include_media"`
}

func (h *adminSystemHandler) createBackup(w http.ResponseWriter, r *http.Request) {
	var body backupCreateBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	includeMedia := true
	if body.IncludeMedia != nil {
		includeMedia = *body.IncludeMedia
	}
	job, err := h.adminSvc.CreateBackup(r.Context(), adminFromCtx(r.Context()), body.SensitiveActionGuard, includeMedia, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (h *adminSystemHandler) createBackupTicket(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	ticket, err := h.adminSvc.CreateBackupDownloadTicket(r.Context(), adminFromCtx(r.Context()), r.PathValue("backupId"), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ticket)
}

func (h *adminSystemHandler) downloadBackup(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	rc, filename, size, err := h.adminSvc.OpenBackupDownload(r.Context(), r.PathValue("backupId"), ticket)
	if err != nil {
		writeError(w, err)
		return
	}
	defer rc.Close()
	streamAttachment(w, filename, size, rc)
}

func streamAttachment(w http.ResponseWriter, filename string, size int64, rc io.ReadCloser) {
	contentType := "application/gzip"
	if strings.HasSuffix(strings.ToLower(filename), ".enc") {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(filename)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func (h *adminSystemHandler) deleteBackup(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	if err := h.adminSvc.DeleteBackup(r.Context(), adminFromCtx(r.Context()), r.PathValue("backupId"), guard, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "备份已删除"})
}

// --- V1.5 handlers -------------------------------------------------------------

func (h *adminSystemHandler) getBackupConfig(w http.ResponseWriter, r *http.Request) {
	resp, err := h.adminSvc.GetBackupConfig(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) updateBackupConfig(w http.ResponseWriter, r *http.Request) {
	var body service.UpdateBackupDestinationConfigRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.adminSvc.UpdateBackupConfig(r.Context(), adminFromCtx(r.Context()), body, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) testBackupDestination(w http.ResponseWriter, r *http.Request) {
	var body service.UpdateBackupDestinationConfigRequest
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.adminSvc.TestBackupDestination(r.Context(), adminFromCtx(r.Context()), &body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) getBackupKeyStatus(w http.ResponseWriter, r *http.Request) {
	resp, err := h.adminSvc.GetBackupKeyStatus(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

type setBackupKeyBody struct {
	domain.SensitiveActionGuard
	BackupKey string `json:"backup_key"`
}

func (h *adminSystemHandler) setBackupKey(w http.ResponseWriter, r *http.Request) {
	var body setBackupKeyBody
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.adminSvc.SetBackupKey(r.Context(), adminFromCtx(r.Context()), body.BackupKey, body.SensitiveActionGuard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) generateBackupKey(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.adminSvc.GenerateBackupKey(r.Context(), adminFromCtx(r.Context()), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	// The plaintext key is returned exactly once; never log the body.
	writeJSON(w, http.StatusCreated, resp)
}

func (h *adminSystemHandler) getMediaSyncStatus(w http.ResponseWriter, r *http.Request) {
	resp, err := h.adminSvc.GetMediaSyncStatus(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) triggerMediaSync(w http.ResponseWriter, r *http.Request) {
	run, err := h.adminSvc.TriggerMediaSync(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

func (h *adminSystemHandler) retryMediaSyncFailed(w http.ResponseWriter, r *http.Request) {
	run, err := h.adminSvc.RetryMediaSyncFailed(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}

func (h *adminSystemHandler) listBackupExports(w http.ResponseWriter, r *http.Request) {
	page := parseIntQuery(r, "page", 1)
	pageSize := parseIntQuery(r, "page_size", 20)
	resp, err := h.adminSvc.ListBackupExports(r.Context(), adminFromCtx(r.Context()), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) createBackupExport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OutputLocation string `json:"output_location"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	job, err := h.adminSvc.CreateBackupExport(r.Context(), adminFromCtx(r.Context()), body.OutputLocation, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (h *adminSystemHandler) getBackupExport(w http.ResponseWriter, r *http.Request) {
	job, err := h.adminSvc.GetBackupExport(r.Context(), adminFromCtx(r.Context()), r.PathValue("exportId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *adminSystemHandler) cancelBackupExport(w http.ResponseWriter, r *http.Request) {
	job, err := h.adminSvc.CancelBackupExport(r.Context(), adminFromCtx(r.Context()), r.PathValue("exportId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *adminSystemHandler) createBackupExportTicket(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	ticket, err := h.adminSvc.CreateBackupExportDownloadTicket(r.Context(), adminFromCtx(r.Context()), r.PathValue("exportId"), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ticket)
}

func (h *adminSystemHandler) downloadBackupExport(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	rc, filename, size, err := h.adminSvc.OpenBackupExport(r.Context(), r.PathValue("exportId"), ticket)
	if err != nil {
		writeError(w, err)
		return
	}
	defer rc.Close()
	streamAttachment(w, filename, size, rc)
}

func (h *adminSystemHandler) deleteBackupExport(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	if err := h.adminSvc.DeleteBackupExport(r.Context(), adminFromCtx(r.Context()), r.PathValue("exportId"), guard, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "导出已删除"})
}

func (h *adminSystemHandler) getTLSCertificate(w http.ResponseWriter, r *http.Request) {
	resp, err := h.adminSvc.GetTLSCertificate(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) listNotifications(w http.ResponseWriter, r *http.Request) {
	unreadOnly := r.URL.Query().Get("unread_only") == "true"
	resp, err := h.adminSvc.ListNotifications(r.Context(), adminFromCtx(r.Context()), unreadOnly)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminSystemHandler) markNotificationRead(w http.ResponseWriter, r *http.Request) {
	if err := h.adminSvc.MarkNotificationRead(r.Context(), adminFromCtx(r.Context()), r.PathValue("notificationId")); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "已标记为已读"})
}

func parseIntQuery(r *http.Request, key string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}
