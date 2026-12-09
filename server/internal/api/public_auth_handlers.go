package api

import (
	"net/http"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type publicAuthHandler struct {
	authSvc *service.AuthService
	jwtSvc  *service.JWTService
}

func registerPublicAndAuthRoutes(mux *http.ServeMux, authSvc *service.AuthService, jwtSvc *service.JWTService) {
	h := &publicAuthHandler{authSvc: authSvc, jwtSvc: jwtSvc}

	// Public endpoints (7)
	mux.HandleFunc("GET /api/v1/public/registration-policy", h.getRegistrationPolicy)
	mux.HandleFunc("GET /api/v1/public/auth/captcha", h.getPublicCaptcha)
	mux.HandleFunc("GET /api/v1/public/auth/family-code-check", h.getPublicFamilyCodeCheck)
	mux.HandleFunc("GET /api/v1/public/invite/{token}", h.getPublicInvite)
	mux.HandleFunc("GET /api/v1/public/password-reset/{token}", h.getPublicPasswordReset)
	mux.HandleFunc("POST /api/v1/public/password-reset/{token}/views", h.postPasswordResetViews)
	mux.HandleFunc("POST /api/v1/public/password-reset/{token}/confirm", h.postPasswordResetConfirm)

	// Member auth endpoints (7)
	mux.HandleFunc("POST /api/v1/auth/verification-codes", h.postVerificationCodes)
	mux.HandleFunc("POST /api/v1/auth/register-family", h.postRegisterFamily)
	mux.HandleFunc("POST /api/v1/auth/login/family", h.postLoginFamily)
	mux.HandleFunc("POST /api/v1/auth/login/invite", h.postLoginInvite)
	mux.HandleFunc("POST /api/v1/auth/refresh", h.postRefresh)
	mux.HandleFunc("POST /api/v1/auth/logout", requireMemberAuth(jwtSvc, authSvc, h.postLogout))
	mux.HandleFunc("PUT /api/v1/auth/password", requireMemberAuth(jwtSvc, authSvc, h.putPassword))

	// M2 QR Login & M3 WeChat Ecosystem (8)
	mux.HandleFunc("POST /api/v1/public/auth/qr/sessions", h.postCreateQRSession)
	mux.HandleFunc("GET /api/v1/public/auth/qr/sessions/{qrSessionId}", h.getPollQRSession)
	mux.HandleFunc("POST /api/v1/auth/qr/scan", requireMemberAuth(jwtSvc, authSvc, h.postScanQRSession))
	mux.HandleFunc("POST /api/v1/auth/qr/confirm", requireMemberAuth(jwtSvc, authSvc, h.postConfirmQRSession))
	mux.HandleFunc("POST /api/v1/public/auth/wechat-login", h.postWeChatLogin)
	mux.HandleFunc("GET /api/v1/auth/wechat/bindings", requireMemberAuth(jwtSvc, authSvc, h.getWeChatBindings))
	mux.HandleFunc("POST /api/v1/auth/wechat/bind", requireMemberAuth(jwtSvc, authSvc, h.postBindWeChat))
	mux.HandleFunc("DELETE /api/v1/auth/wechat/bind", requireMemberAuth(jwtSvc, authSvc, h.deleteBindWeChat))
}

func (h *publicAuthHandler) getRegistrationPolicy(w http.ResponseWriter, r *http.Request) {
	pol, err := h.authSvc.GetRegistrationPolicy(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (h *publicAuthHandler) getPublicCaptcha(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id, dataURL, exp, err := h.authSvc.GeneratePublicCaptcha(r.Context(), extractClientIP(r))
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

func (h *publicAuthHandler) getPublicFamilyCodeCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	res, err := h.authSvc.CheckFamilyCodeAvailability(r.Context(), r.URL.Query().Get("family_code"), extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *publicAuthHandler) getPublicInvite(w http.ResponseWriter, r *http.Request) {
	prev, err := h.authSvc.GetPublicInvitePreview(r.Context(), r.PathValue("token"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prev)
}

func (h *publicAuthHandler) getPublicPasswordReset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	info, err := h.authSvc.GetPublicPasswordResetInfo(r.Context(), r.PathValue("token"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *publicAuthHandler) postPasswordResetViews(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rem, err := h.authSvc.IncrementPasswordResetViews(r.Context(), r.PathValue("token"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"remaining_views": rem})
}

func (h *publicAuthHandler) postPasswordResetConfirm(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.authSvc.ConfirmPasswordReset(r.Context(), r.PathValue("token"), req.NewPassword, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "超级管理员密码已重置，请使用新密码登录"})
}

func (h *publicAuthHandler) postVerificationCodes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Channel string `json:"channel"`
		Target  string `json:"target"`
		Purpose string `json:"purpose"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	cooldown, err := h.authSvc.SendVerificationCode(r.Context(), req.Channel, req.Target, req.Purpose, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":             true,
		"cooldown_seconds": cooldown,
	})
}

func (h *publicAuthHandler) postRegisterFamily(w http.ResponseWriter, r *http.Request) {
	var req domain.RegisterFamilyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.authSvc.RegisterFamily(r.Context(), req, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *publicAuthHandler) postLoginFamily(w http.ResponseWriter, r *http.Request) {
	var req service.FamilyLoginInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.authSvc.LoginFamily(r.Context(), req, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *publicAuthHandler) postLoginInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TokenOrLink string `json:"token_or_link"`
		DeviceName  string `json:"device_name"`
		Platform    string `json:"platform"`
		WeChatCode  string `json:"wechat_code"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.authSvc.LoginInviteWithWeChat(r.Context(), req.TokenOrLink, req.DeviceName, req.Platform, req.WeChatCode, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *publicAuthHandler) postRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	tokens, err := h.authSvc.RefreshMember(r.Context(), req.RefreshToken, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tokens)
}

func (h *publicAuthHandler) postLogout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = decodeJSON(r, &req)
	p := memberFromCtx(r.Context())
	if err := h.authSvc.LogoutMember(r.Context(), p, req.RefreshToken); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "已退出登录"})
}

func (h *publicAuthHandler) putPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	p := memberFromCtx(r.Context())
	if err := h.authSvc.ChangeMemberPassword(r.Context(), p, req.CurrentPassword, req.NewPassword); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "密码已更新"})
}

func (h *publicAuthHandler) postCreateQRSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceName string `json:"device_name"`
		Platform   string `json:"platform"`
	}
	if r.Body != nil {
		_ = decodeJSON(r, &req)
	}
	res, err := h.authSvc.CreateQRSession(r.Context(), req.DeviceName, req.Platform)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *publicAuthHandler) getPollQRSession(w http.ResponseWriter, r *http.Request) {
	res, err := h.authSvc.PollQRSession(r.Context(), r.PathValue("qrSessionId"), r.URL.Query().Get("qr_token"), extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *publicAuthHandler) postScanQRSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		QRSessionID string `json:"qr_session_id"`
		QRToken     string `json:"qr_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.authSvc.ScanQRSession(r.Context(), memberFromCtx(r.Context()), req.QRSessionID, req.QRToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *publicAuthHandler) postConfirmQRSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		QRSessionID    string `json:"qr_session_id"`
		QRToken        string `json:"qr_token"`
		Action         string `json:"action"`
		TargetMemberID string `json:"target_member_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if err := h.authSvc.ConfirmQRSession(r.Context(), memberFromCtx(r.Context()), req.QRSessionID, req.QRToken, req.Action, req.TargetMemberID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "扫码授权操作已处理"})
}

func (h *publicAuthHandler) postWeChatLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code       string `json:"code"`
		FamilyCode string `json:"family_code"`
		MemberID   string `json:"member_id"`
		DeviceName string `json:"device_name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	res, err := h.authSvc.WeChatMiniappLogin(r.Context(), req.Code, req.FamilyCode, req.MemberID, req.DeviceName, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *publicAuthHandler) getWeChatBindings(w http.ResponseWriter, r *http.Request) {
	items, err := h.authSvc.ListWeChatBindings(r.Context(), memberFromCtx(r.Context()))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *publicAuthHandler) postBindWeChat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code       string `json:"code"`
		BindTicket string `json:"bind_ticket"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	item, err := h.authSvc.BindWeChatAccount(r.Context(), memberFromCtx(r.Context()), req.Code, req.BindTicket)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *publicAuthHandler) deleteBindWeChat(w http.ResponseWriter, r *http.Request) {
	if err := h.authSvc.UnbindWeChatAccount(r.Context(), memberFromCtx(r.Context())); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "微信号已解绑"})
}
