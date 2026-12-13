package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/setup"
)

type adminAuthInfraHandler struct {
	authSvc  *service.AdminAuthService
	adminSvc *service.AdminService
}

func registerAdminAuthAndInfraRoutes(mux *http.ServeMux, jwtSvc *service.JWTService, authSvc *service.AdminAuthService, adminSvc *service.AdminService, setupSvc *setup.Service, rt *config.Runtime) {
	h := &adminAuthInfraHandler{authSvc: authSvc, adminSvc: adminSvc}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireAdminAuth(jwtSvc, authSvc, fn)
	}

	// AdminAuth (9 ops)
	mux.HandleFunc("GET /api/v1/admin/auth/captcha", h.getCaptcha)
	mux.HandleFunc("POST /api/v1/admin/auth/login", h.postLogin)
	mux.HandleFunc("POST /api/v1/admin/auth/refresh", h.postRefresh)
	mux.HandleFunc("POST /api/v1/admin/auth/setup", h.postSetup)
	mux.HandleFunc("GET /api/v1/admin/auth/2fa", auth(h.get2FA))
	mux.HandleFunc("POST /api/v1/admin/auth/2fa", auth(h.post2FAInit))
	mux.HandleFunc("POST /api/v1/admin/auth/2fa/enable", auth(h.post2FAEnable))
	mux.HandleFunc("POST /api/v1/admin/auth/2fa/disable", auth(h.post2FADisable))
	mux.HandleFunc("POST /api/v1/admin/auth/logout", auth(h.postLogout))
	mux.HandleFunc("POST /api/v1/admin/auth/change-password", auth(h.postChangePassword))
	mux.HandleFunc("GET /api/v1/admin/me", auth(h.getMe))
	mux.HandleFunc("PATCH /api/v1/admin/me", auth(h.patchMe))

	// AdminInfra (16 ops)
	mux.HandleFunc("GET /api/v1/admin/dashboard", auth(h.getDashboard))
	mux.HandleFunc("GET /api/v1/admin/services", auth(h.getServices))
	mux.HandleFunc("POST /api/v1/admin/services/restart-requests", auth(h.postRestartRequests))
	mux.HandleFunc("POST /api/v1/admin/services/cache-clear", auth(h.postCacheClear))
	mux.HandleFunc("GET /api/v1/admin/database", auth(h.getDatabase))
	mux.HandleFunc("PATCH /api/v1/admin/database", auth(h.patchDatabase))
	mux.HandleFunc("POST /api/v1/admin/database/test", auth(h.postDatabaseTest))
	mux.HandleFunc("POST /api/v1/admin/database/backups", auth(h.postDatabaseBackups))
	mux.HandleFunc("POST /api/v1/admin/database/backups/{backupId}/download-requests", auth(h.postBackupDownloadRequest))
	mux.HandleFunc("GET /api/v1/admin/storage", auth(h.getStorage))
	mux.HandleFunc("PATCH /api/v1/admin/storage", auth(h.patchStorage))
	mux.HandleFunc("POST /api/v1/admin/storage/test", auth(h.postStorageTest))
	mux.HandleFunc("GET /api/v1/admin/storage/orphans", auth(h.getStorageOrphans))
	mux.HandleFunc("POST /api/v1/admin/storage/orphans/clean", auth(h.postStorageOrphansClean))
	mux.HandleFunc("GET /api/v1/admin/messaging", auth(h.getMessaging))
	mux.HandleFunc("PATCH /api/v1/admin/messaging", auth(h.patchMessaging))
	mux.HandleFunc("POST /api/v1/admin/messaging/test", auth(h.postMessagingTest))
	mux.HandleFunc("GET /api/v1/admin/redis", auth(h.getRedis))
	mux.HandleFunc("POST /api/v1/admin/redis/test", auth(h.postRedisTest))
	mux.HandleFunc("GET /api/v1/admin/redis/keys", auth(h.getRedisKeys))
	mux.HandleFunc("POST /api/v1/admin/redis/keys/delete", auth(h.postRedisKeysDelete))

	registerAdminSystemRoutes(mux, jwtSvc, authSvc, adminSvc, setupSvc, rt)
}

func (h *adminAuthInfraHandler) getCaptcha(w http.ResponseWriter, r *http.Request) {
	id, dataURL, exp, err := h.authSvc.GenerateCaptcha(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"captcha_id":         id,
		"image_data_url":     dataURL,
		"expires_in_seconds": exp,
	})
}

func (h *adminAuthInfraHandler) postLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		CaptchaID   string `json:"captcha_id"`
		CaptchaCode string `json:"captcha_code"`
		TOTPCode    string `json:"totp_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.authSvc.Login(r.Context(), req.Email, req.Password, req.CaptchaID, req.CaptchaCode, req.TOTPCode, r.UserAgent(), extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminAuthInfraHandler) postRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	tokens, err := h.authSvc.Refresh(r.Context(), req.RefreshToken, r.UserAgent(), extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tokens)
}

func (h *adminAuthInfraHandler) postSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.authSvc.SetupAccount(r.Context(), req.Token, req.NewPassword, r.UserAgent(), extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *adminAuthInfraHandler) get2FA(w http.ResponseWriter, r *http.Request) {
	enabled, forced, err := h.authSvc.Get2FAStatus(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": enabled, "forced": forced})
}

func (h *adminAuthInfraHandler) post2FAInit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AdminPassword string `json:"admin_password"`
		TOTPCode      string `json:"totp_code"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	secret, otpauthURL, qrDataURL, err := h.authSvc.Init2FA(r.Context(), adminFromCtx(r.Context()), req.AdminPassword, req.TOTPCode)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"secret":      secret,
		"otpauth_url": otpauthURL,
		"qr_data_url": qrDataURL,
	})
}

func (h *adminAuthInfraHandler) post2FAEnable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TOTPCode string `json:"totp_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.authSvc.Enable2FA(r.Context(), adminFromCtx(r.Context()), req.TOTPCode, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "两步验证已开启"})
}

func (h *adminAuthInfraHandler) post2FADisable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AdminPassword string `json:"admin_password"`
		TOTPCode      string `json:"totp_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.authSvc.Disable2FA(r.Context(), adminFromCtx(r.Context()), req.AdminPassword, req.TOTPCode, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "两步验证已关闭"})
}

func (h *adminAuthInfraHandler) postLogout(w http.ResponseWriter, r *http.Request) {
	if err := h.authSvc.Logout(r.Context(), adminFromCtx(r.Context()), extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "管理员已安全退出"})
}

func (h *adminAuthInfraHandler) postChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.authSvc.ChangePassword(r.Context(), adminFromCtx(r.Context()), req.CurrentPassword, req.NewPassword, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "密码已修改，请重新登录"})
}

func (h *adminAuthInfraHandler) getMe(w http.ResponseWriter, r *http.Request) {
	item, err := h.authSvc.GetMe(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *adminAuthInfraHandler) patchMe(w http.ResponseWriter, r *http.Request) {
	var req domain.UpdateAdminMeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	item, _, err := h.authSvc.UpdateMe(r.Context(), adminFromCtx(r.Context()), req, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *adminAuthInfraHandler) getDashboard(w http.ResponseWriter, r *http.Request) {
	days := 7
	if d := strings.TrimSpace(r.URL.Query().Get("days")); d != "" {
		if n, err := strconv.Atoi(d); err == nil {
			days = n
		}
	}
	res, err := h.adminSvc.GetDashboard(r.Context(), days)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) getServices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.adminSvc.GetServices(r.Context()))
}

func (h *adminAuthInfraHandler) postRestartRequests(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	req, err := h.adminSvc.CreateRestartRequest(r.Context(), adminFromCtx(r.Context()), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (h *adminAuthInfraHandler) postCacheClear(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	deleted, err := h.adminSvc.ClearCache(r.Context(), adminFromCtx(r.Context()), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: fmt.Sprintf("已清理 %d 个安全缓存键（Session 黑名单不受影响）", deleted)})
}

func (h *adminAuthInfraHandler) getDatabase(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetDatabase(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) patchDatabase(w http.ResponseWriter, r *http.Request) {
	var in service.UpdateDBConfigInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.UpdateDatabase(r.Context(), adminFromCtx(r.Context()), in, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) postDatabaseTest(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.TestDatabase(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) postDatabaseBackups(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	req, err := h.adminSvc.RequestManualBackup(r.Context(), adminFromCtx(r.Context()), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, req)
}

func (h *adminAuthInfraHandler) postBackupDownloadRequest(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	req, err := h.adminSvc.RequestBackupDownload(r.Context(), adminFromCtx(r.Context()), r.PathValue("backupId"), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (h *adminAuthInfraHandler) getStorage(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetStorage(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) patchStorage(w http.ResponseWriter, r *http.Request) {
	var in service.UpdateStorageConfigInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.UpdateStorage(r.Context(), adminFromCtx(r.Context()), in, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) postStorageTest(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.TestStorage(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) getStorageOrphans(w http.ResponseWriter, r *http.Request) {
	cnt, totalBytes, items, err := h.adminSvc.ListStorageOrphans(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total_count": cnt,
		"total_bytes": totalBytes,
		"items":       items,
	})
}

func (h *adminAuthInfraHandler) postStorageOrphansClean(w http.ResponseWriter, r *http.Request) {
	var req struct {
		domain.SensitiveActionGuard
		ObjectIDs []string `json:"object_ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	delCnt, freedBytes, err := h.adminSvc.CleanStorageOrphans(r.Context(), adminFromCtx(r.Context()), req.SensitiveActionGuard, req.ObjectIDs, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted_count": delCnt,
		"freed_bytes":   freedBytes,
	})
}

func (h *adminAuthInfraHandler) getMessaging(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := 1, 20
	if p := strings.TrimSpace(q.Get("logs_page")); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n >= 1 {
			page = n
		}
	}
	if ps := strings.TrimSpace(q.Get("logs_page_size")); ps != "" {
		if n, err := strconv.Atoi(ps); err == nil && n >= 1 && n <= 100 {
			pageSize = n
		}
	}
	res, err := h.adminSvc.GetMessaging(r.Context(), adminFromCtx(r.Context()), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) patchMessaging(w http.ResponseWriter, r *http.Request) {
	var in service.UpdateMessagingInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.UpdateMessaging(r.Context(), adminFromCtx(r.Context()), in, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) postMessagingTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Channel   string `json:"channel"`
		Recipient string `json:"recipient"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.adminSvc.TestMessaging(r.Context(), adminFromCtx(r.Context()), req.Channel, req.Recipient, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "测试消息已发送并记录脱敏日志"})
}

func (h *adminAuthInfraHandler) getRedis(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetRedisStatus(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) postRedisTest(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.TestRedis(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) getRedisKeys(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n >= 1 && n <= 100 {
			limit = n
		}
	}
	res, err := h.adminSvc.ListRedisKeys(r.Context(), adminFromCtx(r.Context()), q.Get("prefix"), q.Get("q"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminAuthInfraHandler) postRedisKeysDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		domain.SensitiveActionGuard
		Keys   []string `json:"keys"`
		Prefix string   `json:"prefix"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	deleted, err := h.adminSvc.DeleteRedisKeys(r.Context(), adminFromCtx(r.Context()), req.SensitiveActionGuard, req.Keys, req.Prefix, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted_count": deleted,
		"message":       fmt.Sprintf("已安全删除 %d 个 Redis 键", deleted),
	})
}
