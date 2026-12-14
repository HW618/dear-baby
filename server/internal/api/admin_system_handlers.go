package api

import (
	"io"
	"net/http"
	"os"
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
	archivePath, err := h.adminSvc.ConsumeBackupTicket(r.PathValue("backupId"), ticket)
	if err != nil {
		writeError(w, err)
		return
	}
	fh, err := os.Open(archivePath)
	if err != nil {
		writeError(w, domain.ErrNotFound("备份归档不存在"))
		return
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		writeError(w, domain.ErrInternal("读取备份归档失败"))
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(archivePath)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, fh)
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
