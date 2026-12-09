package api

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type adminOpsHandler struct {
	authSvc  *service.AdminAuthService
	adminSvc *service.AdminService
}

func registerAdminOpsRoutes(mux *http.ServeMux, jwtSvc *service.JWTService, authSvc *service.AdminAuthService, adminSvc *service.AdminService) {
	h := &adminOpsHandler{authSvc: authSvc, adminSvc: adminSvc}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireAdminAuth(jwtSvc, authSvc, fn)
	}

	// AdminFamilies & Registration (13 ops)
	mux.HandleFunc("GET /api/v1/admin/families", auth(h.listFamilies))
	mux.HandleFunc("GET /api/v1/admin/families/{familyCode}", auth(h.getFamilyDetail))
	mux.HandleFunc("POST /api/v1/admin/families/{familyCode}/status", auth(h.postFamilyStatus))
	mux.HandleFunc("POST /api/v1/admin/families/{familyCode}/export", auth(h.postFamilyExport))
	mux.HandleFunc("POST /api/v1/admin/families/{familyCode}/reset-super-admin-password", auth(h.postFamilyResetSuperPassword))
	mux.HandleFunc("POST /api/v1/admin/families/{familyCode}/purge", auth(h.postFamilyPurge))
	mux.HandleFunc("POST /api/v1/admin/password-resets/{resetId}/send-email", auth(h.postPasswordResetSendEmail))
	mux.HandleFunc("GET /api/v1/admin/member-invites", auth(h.listMemberInvites))
	mux.HandleFunc("GET /api/v1/admin/registration/policy", auth(h.getRegPolicy))
	mux.HandleFunc("PATCH /api/v1/admin/registration/policy", auth(h.patchRegPolicy))
	mux.HandleFunc("GET /api/v1/admin/registration/invites", auth(h.listRegInvites))
	mux.HandleFunc("POST /api/v1/admin/registration/invites", auth(h.postRegInvite))
	mux.HandleFunc("POST /api/v1/admin/registration/invites/{inviteId}/extend", auth(h.postRegInviteExtend))
	mux.HandleFunc("POST /api/v1/admin/registration/invites/{inviteId}/revoke", auth(h.postRegInviteRevoke))

	// AdminAdmins & OpsRequests (10 ops)
	mux.HandleFunc("GET /api/v1/admin/admins", auth(h.listAdmins))
	mux.HandleFunc("POST /api/v1/admin/admins", auth(h.postAdmin))
	mux.HandleFunc("PATCH /api/v1/admin/admins/{adminId}/role", auth(h.patchAdminRole))
	mux.HandleFunc("POST /api/v1/admin/admins/{adminId}/kick", auth(h.postAdminKick))
	mux.HandleFunc("POST /api/v1/admin/admins/{adminId}/status", auth(h.postAdminStatus))
	mux.HandleFunc("DELETE /api/v1/admin/admins/{adminId}", auth(h.deleteAdmin))
	mux.HandleFunc("POST /api/v1/admin/admins/{adminId}/password-reset-link", auth(h.postAdminPasswordResetLink))
	mux.HandleFunc("POST /api/v1/admin/admins/{adminId}/transfer-super", auth(h.postAdminTransferSuper))
	mux.HandleFunc("GET /api/v1/admin/ops-requests", auth(h.listOpsRequests))
	mux.HandleFunc("GET /api/v1/admin/ops-requests/{requestId}", auth(h.getOpsRequest))
	mux.HandleFunc("POST /api/v1/admin/ops-requests/{requestId}/approve", auth(h.postOpsApprove))
	mux.HandleFunc("POST /api/v1/admin/ops-requests/{requestId}/reject", auth(h.postOpsReject))
	mux.HandleFunc("POST /api/v1/admin/ops-requests/{requestId}/complete", auth(h.postOpsComplete))

	// AdminVaccines, Feedback, Audit, Settings (11 ops)
	mux.HandleFunc("GET /api/v1/admin/vaccines", auth(h.listVaccines))
	mux.HandleFunc("POST /api/v1/admin/vaccines", auth(h.postVaccine))
	mux.HandleFunc("PATCH /api/v1/admin/vaccines/{vaccineId}", auth(h.patchVaccine))
	mux.HandleFunc("POST /api/v1/admin/vaccines/import", auth(h.postVaccinesImport))
	mux.HandleFunc("GET /api/v1/admin/feedback", auth(h.listFeedback))
	mux.HandleFunc("PATCH /api/v1/admin/feedback/{ticketId}", auth(h.patchFeedback))
	mux.HandleFunc("POST /api/v1/admin/feedback/{ticketId}/replies", auth(h.postFeedbackReply))
	mux.HandleFunc("GET /api/v1/admin/audit-logs", auth(h.listAuditLogs))
	mux.HandleFunc("GET /api/v1/admin/audit-logs/export", auth(h.exportAuditLogs))
	mux.HandleFunc("GET /api/v1/admin/settings", auth(h.getSettings))
	mux.HandleFunc("PATCH /api/v1/admin/settings", auth(h.patchSettings))

	// V1.1 AdminMilestones & Voice (5 ops)
	mux.HandleFunc("GET /api/v1/admin/milestones", auth(h.listMilestones))
	mux.HandleFunc("POST /api/v1/admin/milestones", auth(h.postMilestone))
	mux.HandleFunc("PATCH /api/v1/admin/milestones/{milestoneId}", auth(h.patchMilestone))
	mux.HandleFunc("GET /api/v1/admin/voice/stats", auth(h.getVoiceStats))
	mux.HandleFunc("PATCH /api/v1/admin/voice/settings", auth(h.patchVoiceSettings))
}

func (h *adminOpsHandler) listFamilies(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := parsePageParams(r)
	total, items, err := h.adminSvc.ListFamilies(r.Context(), q.Get("q"), q.Get("status"), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *adminOpsHandler) getFamilyDetail(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetFamilyDetail(r.Context(), adminFromCtx(r.Context()), r.PathValue("familyCode"), extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postFamilyStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		domain.SensitiveActionGuard
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.adminSvc.UpdateFamilyStatus(r.Context(), adminFromCtx(r.Context()), r.PathValue("familyCode"), req.Status, req.SensitiveActionGuard, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "家庭状态已更新"})
}

func (h *adminOpsHandler) postFamilyExport(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	req, err := h.adminSvc.RequestFamilyExport(r.Context(), adminFromCtx(r.Context()), r.PathValue("familyCode"), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, req)
}

func (h *adminOpsHandler) postFamilyResetSuperPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ConfirmFamilyCode string  `json:"confirm_family_code"`
		AdminPassword     string  `json:"admin_password"`
		Reason            string  `json:"reason"`
		ReasonDetail      *string `json:"reason_detail"`
		Ack               bool    `json:"ack"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.ResetSuperAdminPassword(
		r.Context(), adminFromCtx(r.Context()),
		r.PathValue("familyCode"), req.ConfirmFamilyCode, req.AdminPassword,
		req.Reason, req.ReasonDetail, req.Ack, extractClientIP(r),
	)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *adminOpsHandler) postFamilyPurge(w http.ResponseWriter, r *http.Request) {
	var req domain.FamilyPurgeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.adminSvc.PurgeFamily(r.Context(), adminFromCtx(r.Context()), r.PathValue("familyCode"), req, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "家庭已硬删除"})
}

func (h *adminOpsHandler) postPasswordResetSendEmail(w http.ResponseWriter, r *http.Request) {
	if err := h.adminSvc.SendResetEmail(r.Context(), adminFromCtx(r.Context()), r.PathValue("resetId"), extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "已发送重置邮件至绑定邮箱"})
}

func (h *adminOpsHandler) listMemberInvites(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := parsePageParams(r)
	total, items, err := h.adminSvc.ListMemberInvites(r.Context(), q.Get("q"), q.Get("status"), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *adminOpsHandler) getRegPolicy(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetAdminRegistrationPolicy(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) patchRegPolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OpenRegistration     *bool   `json:"open_registration"`
		ClosedTip            *string `json:"closed_tip"`
		KeepIssuedInvites    *bool   `json:"keep_issued_invites"`
		KeepJoinEntry        *bool   `json:"keep_join_entry"`
		EmailVerifyEnabled   *bool   `json:"email_verify_enabled"`
		SMSVerifyEnabled     *bool   `json:"sms_verify_enabled"`
		RateLimitEnabled     *bool   `json:"rate_limit_enabled"`
		RateLimitWindowHours *int    `json:"rate_limit_window_hours"`
		RateLimitMaxPerIP    *int    `json:"rate_limit_max_per_ip"`
		RateLimitMaxPerEmail *int    `json:"rate_limit_max_per_email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.PatchRegistrationPolicy(
		r.Context(), adminFromCtx(r.Context()),
		req.OpenRegistration, req.ClosedTip, req.KeepIssuedInvites, req.KeepJoinEntry,
		req.EmailVerifyEnabled, req.SMSVerifyEnabled,
		req.RateLimitEnabled, req.RateLimitWindowHours, req.RateLimitMaxPerIP, req.RateLimitMaxPerEmail,
		extractClientIP(r),
	)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) listRegInvites(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := parsePageParams(r)
	stats, total, items, err := h.adminSvc.ListRegistrationInvites(r.Context(), q.Get("q"), q.Get("status"), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats":     stats,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *adminOpsHandler) postRegInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExpiryHours int    `json:"expiry_hours"`
		MaxUses     int    `json:"max_uses"`
		Note        string `json:"note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.MaxUses == 0 {
		req.MaxUses = 1
	}
	item, err := h.adminSvc.CreateRegistrationInvite(r.Context(), adminFromCtx(r.Context()), req.ExpiryHours, req.MaxUses, req.Note, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *adminOpsHandler) postRegInviteExtend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExtendHours int `json:"extend_hours"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	item, err := h.adminSvc.ExtendRegistrationInvite(r.Context(), adminFromCtx(r.Context()), r.PathValue("inviteId"), req.ExtendHours, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *adminOpsHandler) postRegInviteRevoke(w http.ResponseWriter, r *http.Request) {
	item, err := h.adminSvc.RevokeRegistrationInvite(r.Context(), adminFromCtx(r.Context()), r.PathValue("inviteId"), extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *adminOpsHandler) listAdmins(w http.ResponseWriter, r *http.Request) {
	items, err := h.authSvc.ListAdmins(r.Context(), adminFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *adminOpsHandler) postAdmin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string `json:"name"`
		Email           string `json:"email"`
		Role            string `json:"role"`
		ForceTwoFASetup *bool  `json:"force_twofa_setup"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	force2FA := true
	if req.ForceTwoFASetup != nil {
		force2FA = *req.ForceTwoFASetup
	}
	res, err := h.authSvc.CreateAdmin(r.Context(), adminFromCtx(r.Context()), req.Name, req.Email, req.Role, force2FA, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *adminOpsHandler) patchAdminRole(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role string `json:"role"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.authSvc.UpdateAdminRole(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), req.Role, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postAdminKick(w http.ResponseWriter, r *http.Request) {
	if err := h.authSvc.KickAdmin(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "已强制下线该管理员所有会话"})
}

func (h *adminOpsHandler) postAdminStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.authSvc.UpdateAdminStatus(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), req.Status, req.Reason, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) deleteAdmin(w http.ResponseWriter, r *http.Request) {
	if err := h.authSvc.DeleteAdmin(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *adminOpsHandler) postAdminPasswordResetLink(w http.ResponseWriter, r *http.Request) {
	var req domain.AdminReauthRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.authSvc.ReissueSetupLink(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), req, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postAdminTransferSuper(w http.ResponseWriter, r *http.Request) {
	var req domain.AdminReauthRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.authSvc.TransferSuper(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), req, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "超管已转让，请双方重新登录"})
}

func (h *adminOpsHandler) listOpsRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := parsePageParams(r)
	total, items, err := h.adminSvc.ListOpsRequests(r.Context(), adminFromCtx(r.Context()), q.Get("request_type"), q.Get("status"), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *adminOpsHandler) getOpsRequest(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetOpsRequest(r.Context(), adminFromCtx(r.Context()), r.PathValue("requestId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postOpsApprove(w http.ResponseWriter, r *http.Request) {
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.ApproveOpsRequest(r.Context(), adminFromCtx(r.Context()), r.PathValue("requestId"), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postOpsReject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.RejectOpsRequest(r.Context(), adminFromCtx(r.Context()), r.PathValue("requestId"), req.Reason, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postOpsComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ResultNote string `json:"result_note"`
	}
	_ = decodeJSON(r, &req)
	res, err := h.adminSvc.CompleteOpsRequest(r.Context(), adminFromCtx(r.Context()), r.PathValue("requestId"), req.ResultNote, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) listVaccines(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := parsePageParams(r)
	total, items, err := h.adminSvc.ListVaccines(r.Context(), q.Get("q"), q.Get("category"), q.Get("enabled"), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *adminOpsHandler) postVaccine(w http.ResponseWriter, r *http.Request) {
	var req domain.CreateVaccineCatalogRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.CreateVaccine(r.Context(), adminFromCtx(r.Context()), req, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *adminOpsHandler) patchVaccine(w http.ResponseWriter, r *http.Request) {
	var req domain.UpdateVaccineCatalogRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.UpdateVaccine(r.Context(), adminFromCtx(r.Context()), r.PathValue("vaccineId"), req, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postVaccinesImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxImportCSVBytes+4096)
	if err := r.ParseMultipartForm(domain.MaxImportCSVBytes); err != nil {
		writeError(w, domain.ErrValidation("上传文件无效或超过 2MB 限制"))
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, domain.ErrValidation("缺少 file 上传字段"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, domain.MaxImportCSVBytes+1))
	if err != nil {
		writeError(w, domain.ErrValidation("读取 CSV 文件失败"))
		return
	}
	if len(data) > domain.MaxImportCSVBytes {
		writeError(w, domain.ErrValidation("CSV 文件大小不能超过 2MB"))
		return
	}
	imported, skipped, err := h.adminSvc.ImportVaccinesCSV(r.Context(), adminFromCtx(r.Context()), data, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{
		"imported_count": imported,
		"skipped_count":  skipped,
	})
}

func (h *adminOpsHandler) listFeedback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := parsePageParams(r)
	counts, total, items, err := h.adminSvc.ListFeedback(r.Context(), q.Get("q"), q.Get("status"), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"counts":    counts,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *adminOpsHandler) patchFeedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status       *string `json:"status"`
		InternalNote *string `json:"internal_note"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.PatchFeedback(r.Context(), adminFromCtx(r.Context()), r.PathValue("ticketId"), req.Status, req.InternalNote, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) postFeedbackReply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.ReplyFeedback(r.Context(), adminFromCtx(r.Context()), r.PathValue("ticketId"), req.Content, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *adminOpsHandler) listAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, pageSize := parsePageParams(r)
	total, items, err := h.adminSvc.ListAuditLogs(r.Context(), q.Get("q"), q.Get("module"), q.Get("risk_level"), page, pageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
		"items":     items,
	})
}

func (h *adminOpsHandler) exportAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 2000
	if l := strings.TrimSpace(q.Get("limit")); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	csvBytes, err := h.adminSvc.ExportAuditLogsCSV(
		r.Context(), adminFromCtx(r.Context()),
		q.Get("q"), q.Get("module"), q.Get("risk_level"),
		q.Get("start_date"), q.Get("end_date"), limit, extractClientIP(r),
	)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="dearbaby-audit-logs.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(csvBytes)
}

func (h *adminOpsHandler) getSettings(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetSettings(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) patchSettings(w http.ResponseWriter, r *http.Request) {
	var req domain.UpdateAdminSystemSettingsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.UpdateSettings(r.Context(), adminFromCtx(r.Context()), req, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) listMilestones(w http.ResponseWriter, r *http.Request) {
	items, err := h.adminSvc.ListMilestoneCatalog(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *adminOpsHandler) postMilestone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code        string  `json:"code"`
		Title       string  `json:"title"`
		StageLabel  string  `json:"stage_label"`
		MinMonth    int     `json:"min_month"`
		MaxMonth    int     `json:"max_month"`
		Description *string `json:"description"`
		SortOrder   int     `json:"sort_order"`
		IsEnabled   *bool   `json:"is_enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	enabled := true
	if req.IsEnabled != nil {
		enabled = *req.IsEnabled
	}
	if req.SortOrder == 0 {
		req.SortOrder = 100
	}
	res, err := h.adminSvc.CreateMilestoneCatalog(r.Context(), adminFromCtx(r.Context()), req.Code, req.Title, req.StageLabel, req.MinMonth, req.MaxMonth, req.Description, req.SortOrder, enabled, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *adminOpsHandler) patchMilestone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title       *string `json:"title"`
		StageLabel  *string `json:"stage_label"`
		MinMonth    *int    `json:"min_month"`
		MaxMonth    *int    `json:"max_month"`
		Description *string `json:"description"`
		SortOrder   *int    `json:"sort_order"`
		IsEnabled   *bool   `json:"is_enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.UpdateMilestoneCatalog(r.Context(), adminFromCtx(r.Context()), r.PathValue("milestoneId"), req.Title, req.StageLabel, req.MinMonth, req.MaxMonth, req.Description, req.SortOrder, req.IsEnabled, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) getVoiceStats(w http.ResponseWriter, r *http.Request) {
	res, err := h.adminSvc.GetVoiceStats(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *adminOpsHandler) patchVoiceSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled             *bool `json:"enabled"`
		DailyQuotaPerFamily *int  `json:"daily_quota_per_family"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.adminSvc.UpdateVoiceSettings(r.Context(), adminFromCtx(r.Context()), req.Enabled, req.DailyQuotaPerFamily, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
