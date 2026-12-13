package web

import (
	"bytes"
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

// Handler serves SSR H5 landing pages (/invite/*, /join/*, /reset/*), the public product homepage (/),
// and the dynamic Web Admin Console (default /admin/*).
type Handler struct {
	cfg      config.Config
	authSvc  *service.AuthService
	adminSvc *service.AdminService
	tmpl     *template.Template

	siteMu       sync.RWMutex
	siteCache    domain.SitePublicSettings
	siteCachedAt time.Time
}

type homePageData struct {
	Site             domain.SitePublicSettings
	OpenRegistration bool
	ClosedTip        string
}

type adminPageData struct {
	AdminBasePath string
}

type setupPageData struct {
	ServerVersion string
	AdminBasePath string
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

// SetAdminService attaches AdminService for reading dynamic site and admin_path configuration.
func (h *Handler) SetAdminService(adminSvc *service.AdminService) {
	h.adminSvc = adminSvc
	h.InvalidateSiteCache()
}

// InvalidateSiteCache clears the cached site settings so changes take effect immediately.
func (h *Handler) InvalidateSiteCache() {
	h.siteMu.Lock()
	h.siteCachedAt = time.Time{}
	h.siteMu.Unlock()
}

func (h *Handler) defaultSiteSettings() domain.SitePublicSettings {
	adminPath := h.cfg.AdminPath
	if norm, err := domain.NormalizeAdminPath(adminPath); err == nil {
		adminPath = norm
	} else {
		adminPath = "/admin"
	}
	return domain.SitePublicSettings{
		AdminPath:        adminPath,
		BrandTitle:       "亲亲宝贝",
		HeroSubtitle:     "为家人设计的极简私密育儿记录：喂养、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。",
		AppVersion:       "v1.2.1",
		ReleaseNotes:     "成长中心与宝贝相册上线；支持语音快记、记录拍照、健康报告照片、健康档案与本地提醒。",
		WeChatMiniappTip: "微信小程序端同步开发中，现可直接使用 iOS / Android 客户端。",
	}
}

func (h *Handler) loadSiteSettings(ctx context.Context) domain.SitePublicSettings {
	h.siteMu.RLock()
	if !h.siteCachedAt.IsZero() && time.Since(h.siteCachedAt) < 5*time.Second {
		cached := h.siteCache
		h.siteMu.RUnlock()
		return cached
	}
	h.siteMu.RUnlock()

	site := h.defaultSiteSettings()
	if h.adminSvc != nil {
		if loaded, err := h.adminSvc.GetSitePublicSettings(ctx); err == nil {
			site = loaded
		}
	}

	h.siteMu.Lock()
	h.siteCache = site
	h.siteCachedAt = time.Now()
	h.siteMu.Unlock()
	return site
}

// EffectiveAdminPath returns the currently active admin console base path (e.g. "/admin").
func (h *Handler) EffectiveAdminPath(ctx context.Context) string {
	site := h.loadSiteSettings(ctx)
	if norm, err := domain.NormalizeAdminPath(site.AdminPath); err == nil {
		return norm
	}
	return "/admin"
}

// RegisterRoutes mounts SSR web pages onto the shared ServeMux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", h.handleHomePage)
	mux.HandleFunc("GET /invite/{token}", h.handleInvitePage)
	mux.HandleFunc("GET /join/{code}", h.handleJoinPage)
	mux.HandleFunc("GET /reset/{token}", h.handleResetPage)
	mux.HandleFunc("GET /setup", h.handleCompletedSetupPage)
	mux.HandleFunc("/", h.handleDynamicAdminOrNotFound)
}

// RegisterSetupRoutes serves the first-run wizard. It intentionally does not
// register "/" so the API router can redirect every other browser path.
func (h *Handler) RegisterSetupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /setup", h.handleSetupWizard)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/setup", http.StatusFound)
	})
}

func (h *Handler) handleSetupWizard(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	h.renderTemplate(w, http.StatusOK, "setup.html", setupPageData{
		ServerVersion: nonEmptyString(h.cfg.ServerVersion, "v1.3.0"),
	})
}

func (h *Handler) handleCompletedSetupPage(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, h.EffectiveAdminPath(r.Context()), http.StatusFound)
}

func (h *Handler) handleHomePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	data := homePageData{
		Site:             h.loadSiteSettings(r.Context()),
		OpenRegistration: true,
		ClosedTip:        "当前仅限邀请注册，请联系客服获取邀请链接",
	}
	if h.authSvc != nil {
		if pol, err := h.authSvc.GetRegistrationPolicy(r.Context()); err == nil {
			data.OpenRegistration = pol.OpenRegistration
			if strings.TrimSpace(pol.ClosedTip) != "" {
				data.ClosedTip = pol.ClosedTip
			}
		}
	}
	h.renderTemplate(w, http.StatusOK, "home.html", data)
}

func (h *Handler) handleDynamicAdminOrNotFound(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	adminBase := h.EffectiveAdminPath(r.Context())
	p := r.URL.Path
	switch {
	case p == adminBase:
		http.Redirect(w, r, adminBase+"/", http.StatusFound)
	case p == adminBase+"/setup":
		h.handleAdminSetup(w, r, adminBase)
	case p == adminBase+"/" || strings.HasPrefix(p, adminBase+"/"):
		h.handleAdminApp(w, r, adminBase)
	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) handleAdminApp(w http.ResponseWriter, _ *http.Request, adminBase string) {
	w.Header().Set("Cache-Control", "no-cache")
	h.renderTemplate(w, http.StatusOK, "admin.html", adminPageData{AdminBasePath: adminBase})
}

func (h *Handler) handleAdminSetup(w http.ResponseWriter, _ *http.Request, adminBase string) {
	w.Header().Set("Cache-Control", "no-cache")
	h.renderTemplate(w, http.StatusOK, "admin_setup.html", adminPageData{AdminBasePath: adminBase})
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

func nonEmptyString(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
