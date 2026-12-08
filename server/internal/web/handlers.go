package web

import (
	"bytes"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

// Handler serves SSR H5 landing pages (/invite/*, /join/*, /reset/*) and the Web Admin Console (/admin/*).
type Handler struct {
	cfg     config.Config
	authSvc *service.AuthService
	tmpl    *template.Template
}

type invitePageData struct {
	Valid          bool
	ErrorMessage   string
	FamilyName     string
	AvatarChar     string
	BabyNickname   string
	BabyAgeLabel   string
	InviterLabel   string
	MemberUsername string
	ExpiresAtLabel string
	DeepLink       string
	Token          string
	TokenPreview   string
}

type joinPageData struct {
	Valid          bool
	ErrorMessage   string
	Code           string
	RemainingUses  int
	MaxUses        int
	ExpiresAtLabel string
	DeepLink       string
}

type resetPageData struct {
	Valid          bool
	ErrorMessage   string
	Token          string
	FamilyName     string
	MemberUsername string
	RemainingViews int
	ExpiresAtLabel string
}

// NewHandler parses embedded HTML templates and creates a SSR web handler.
func NewHandler(cfg config.Config, authSvc *service.AuthService) (*Handler, error) {
	tmpl, err := template.ParseFS(Assets, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Handler{
		cfg:     cfg,
		authSvc: authSvc,
		tmpl:    tmpl,
	}, nil
}

// RegisterRoutes mounts SSR web pages onto the shared ServeMux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusFound)
	})
	mux.HandleFunc("GET /admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusFound)
	})
	mux.HandleFunc("GET /admin/setup", h.handleAdminSetup)
	mux.HandleFunc("GET /admin/", h.handleAdminApp)

	mux.HandleFunc("GET /invite/{token}", h.handleInvitePage)
	mux.HandleFunc("GET /join/{code}", h.handleJoinPage)
	mux.HandleFunc("GET /reset/{token}", h.handleResetPage)
}

func (h *Handler) handleAdminApp(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	h.renderTemplate(w, http.StatusOK, "admin.html", nil)
}

func (h *Handler) handleAdminSetup(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	h.renderTemplate(w, http.StatusOK, "admin_setup.html", nil)
}

func (h *Handler) handleInvitePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token := strings.TrimSpace(r.PathValue("token"))
	data := invitePageData{}
	if h.authSvc == nil || token == "" {
		data.ErrorMessage = "邀请链接无效或已失效"
		h.renderTemplate(w, http.StatusNotFound, "invite.html", data)
		return
	}

	prev, err := h.authSvc.GetPublicInvitePreview(r.Context(), token)
	if err != nil {
		status, msg := mapSSRError(err, "邀请链接不存在或已失效")
		data.ErrorMessage = msg
		h.renderTemplate(w, status, "invite.html", data)
		return
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	data.Valid = true
	data.FamilyName = prev.FamilyName
	data.AvatarChar = firstCharOrDefault(prev.FamilyName, "亲")
	data.BabyNickname = prev.BabyNickname
	if data.BabyNickname == "" {
		data.BabyNickname = "宝宝"
	}
	data.BabyAgeLabel = prev.BabyAgeLabel
	data.InviterLabel = prev.InviterLabel
	if data.InviterLabel == "" {
		data.InviterLabel = "家庭管理员"
	}
	if prev.MemberUsername != nil {
		data.MemberUsername = *prev.MemberUsername
	}
	data.ExpiresAtLabel = prev.ExpiresAt.In(loc).Format("2006-01-02 15:04")
	data.Token = token
	data.TokenPreview = domain.FormatTokenPreview(token)
	data.DeepLink = "dearbaby://invite/" + url.PathEscape(token)
	h.renderTemplate(w, http.StatusOK, "invite.html", data)
}

func (h *Handler) handleJoinPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	code := strings.ToUpper(strings.TrimSpace(r.PathValue("code")))
	data := joinPageData{}
	if h.authSvc == nil || code == "" {
		data.ErrorMessage = "注册邀请不存在或已失效"
		h.renderTemplate(w, http.StatusNotFound, "join.html", data)
		return
	}

	prev, err := h.authSvc.GetPublicJoinPreview(r.Context(), code)
	if err != nil {
		status, msg := mapSSRError(err, "注册邀请不存在或已失效")
		data.ErrorMessage = msg
		h.renderTemplate(w, status, "join.html", data)
		return
	}

	if !prev.IsUsable {
		msg := prev.UnavailableCause
		if msg == "" {
			msg = "该注册邀请暂不可用"
		}
		data.ErrorMessage = msg
		h.renderTemplate(w, http.StatusGone, "join.html", data)
		return
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	data.Valid = true
	data.Code = prev.Code
	data.RemainingUses = prev.RemainingUses
	data.MaxUses = prev.MaxUses
	data.ExpiresAtLabel = prev.ExpiresAt.In(loc).Format("2006-01-02 15:04")
	data.DeepLink = "dearbaby://join/" + url.PathEscape(prev.Code)
	h.renderTemplate(w, http.StatusOK, "join.html", data)
}

func (h *Handler) handleResetPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token := strings.TrimSpace(r.PathValue("token"))
	data := resetPageData{}
	if h.authSvc == nil || token == "" {
		data.ErrorMessage = "重置链接不存在或已失效"
		h.renderTemplate(w, http.StatusNotFound, "reset.html", data)
		return
	}

	info, err := h.authSvc.GetPublicPasswordResetInfo(r.Context(), token)
	if err != nil {
		status, msg := mapSSRError(err, "重置链接不存在、已使用或已过期")
		data.ErrorMessage = msg
		h.renderTemplate(w, status, "reset.html", data)
		return
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	data.Valid = true
	data.Token = token
	data.FamilyName = info.FamilyName
	data.MemberUsername = info.MemberUsername
	data.RemainingViews = info.RemainingViews
	data.ExpiresAtLabel = info.ExpiresAt.In(loc).Format("2006-01-02 15:04")
	h.renderTemplate(w, http.StatusOK, "reset.html", data)
}

func (h *Handler) renderTemplate(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := h.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "template render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func mapSSRError(err error, fallback string) (int, string) {
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		return appErr.HTTPStatus, appErr.Message
	}
	return http.StatusInternalServerError, fallback
}

func firstCharOrDefault(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return fallback
	}
	return string(r)
}
