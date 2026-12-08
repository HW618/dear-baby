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

	// Public endpoints (5)
	mux.HandleFunc("GET /api/v1/public/registration-policy", h.getRegistrationPolicy)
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
}

func (h *publicAuthHandler) getRegistrationPolicy(w http.ResponseWriter, r *http.Request) {
	pol, err := h.authSvc.GetRegistrationPolicy(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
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
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.authSvc.LoginInvite(r.Context(), req.TokenOrLink, req.DeviceName, req.Platform, extractClientIP(r))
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
