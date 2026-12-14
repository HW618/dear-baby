package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
)

// ErrorResponse matches components.schemas.ErrorResponse in api/openapi.yaml.
type ErrorResponse struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

type ctxKey string

const (
	ctxKeyMember   ctxKey = "member_principal"
	ctxKeyAdmin    ctxKey = "admin_principal"
	ctxKeyClientIP ctxKey = "client_ip"
)

func memberFromCtx(ctx context.Context) domain.MemberPrincipal {
	v, _ := ctx.Value(ctxKeyMember).(domain.MemberPrincipal)
	return v
}

func adminFromCtx(ctx context.Context) domain.AdminPrincipal {
	v, _ := ctx.Value(ctxKeyAdmin).(domain.AdminPrincipal)
	return v
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, err error) {
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		writeJSON(w, appErr.HTTPStatus, ErrorResponse{
			Code:    appErr.Code,
			Message: appErr.Message,
			Details: appErr.Details,
		})
		return
	}
	slog.Error("unhandled server error", "err", err)
	writeJSON(w, http.StatusInternalServerError, ErrorResponse{
		Code:    domain.ErrCodeInternal,
		Message: "服务器内部错误，请稍后再试",
	})
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return domain.ErrBadRequest("请求体不能为空")
	}
	limited := io.LimitReader(r.Body, 2<<20)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		return domain.ErrBadRequest("JSON 请求体格式错误")
	}
	return nil
}

// decodeOptionalJSON behaves like decodeJSON but treats an empty body as an
// empty object, for endpoints whose request body is optional.
func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	limited := io.LimitReader(r.Body, 2<<20)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return domain.ErrBadRequest("JSON 请求体格式错误")
	}
	return nil
}

func decodeJSONWithRawFields(r *http.Request, dst any) (map[string]json.RawMessage, error) {
	if r.Body == nil {
		return nil, domain.ErrBadRequest("请求体不能为空")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return nil, domain.ErrBadRequest("读取请求体失败")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, domain.ErrBadRequest("JSON 请求体格式错误")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return nil, domain.ErrBadRequest("JSON 请求体格式错误")
	}
	return fields, nil
}

func parseIfMatch(r *http.Request) (*int64, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return nil, nil
	}
	raw = strings.TrimPrefix(raw, "W/")
	raw = strings.Trim(raw, `" `)
	if raw == "" || raw == "*" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 1 {
		return nil, domain.ErrBadRequest("If-Match 版本号格式无效")
	}
	return &v, nil
}

func parsePageParams(r *http.Request) (page, pageSize int) {
	page = 1
	pageSize = 20
	if p := strings.TrimSpace(r.URL.Query().Get("page")); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n >= 1 {
			page = n
		}
	}
	if ps := strings.TrimSpace(r.URL.Query().Get("page_size")); ps != "" {
		if n, err := strconv.Atoi(ps); err == nil && n >= 1 && n <= 200 {
			pageSize = n
		}
	}
	return page, pageSize
}

func parseTrustedProxyCIDRs(cidrs []string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, raw := range cidrs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			prefixes = append(prefixes, p.Masked())
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil {
			prefixes = append(prefixes, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
		}
	}
	return prefixes
}

func isTrustedProxyAddr(addr netip.Addr, trusted []netip.Prefix) bool {
	if !addr.IsValid() || len(trusted) == 0 {
		return false
	}
	unmapped := addr.Unmap()
	for _, p := range trusted {
		if p.Contains(unmapped) {
			return true
		}
	}
	return false
}

func parseIPToken(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap(), true
	}
	if host, _, err := net.SplitHostPort(s); err == nil && host != "" {
		s = host
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap(), true
	}
	return netip.Addr{}, false
}

func resolveRemoteIP(r *http.Request) (netip.Addr, string) {
	raw := strings.TrimSpace(r.RemoteAddr)
	if addr, ok := parseIPToken(raw); ok {
		return addr, addr.String()
	}
	if host, _, err := net.SplitHostPort(raw); err == nil && host != "" {
		return netip.Addr{}, host
	}
	return netip.Addr{}, raw
}

func withClientIP(trustedCIDRs []string, next http.Handler) http.Handler {
	trusted := parseTrustedProxyCIDRs(trustedCIDRs)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteAddr, clientIP := resolveRemoteIP(r)
		if isTrustedProxyAddr(remoteAddr, trusted) {
			resolvedFromXFF := false
			if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
				parts := strings.Split(xff, ",")
				var firstValid netip.Addr
				for i := len(parts) - 1; i >= 0; i-- {
					if candidate, ok := parseIPToken(parts[i]); ok {
						firstValid = candidate
						if !isTrustedProxyAddr(candidate, trusted) {
							clientIP = candidate.String()
							resolvedFromXFF = true
							break
						}
					}
				}
				if !resolvedFromXFF && firstValid.IsValid() {
					clientIP = firstValid.String()
					resolvedFromXFF = true
				}
			}
			if !resolvedFromXFF {
				if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
					if candidate, ok := parseIPToken(xri); ok {
						clientIP = candidate.String()
					}
				}
			}
		}
		ctx := context.WithValue(r.Context(), ctxKeyClientIP, clientIP)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func extractClientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(ctxKeyClientIP).(string); ok && ip != "" {
		return ip
	}
	_, ip := resolveRemoteIP(r)
	return ip
}

func extractBearer(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

func requireMemberAuth(jwtSvc *service.JWTService, authSvc *service.AuthService, next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := extractBearer(r)
		if tok == "" {
			writeError(w, domain.ErrUnauthorized("缺少认证令牌"))
			return
		}
		p, err := jwtSvc.ParseMemberAccess(tok)
		if err != nil {
			writeError(w, err)
			return
		}
		if err := authSvc.VerifyMemberTokenActive(r.Context(), p); err != nil {
			writeError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), ctxKeyMember, p)
		next(w, r.WithContext(ctx))
	}
}

func isAllowedDuringForced2FA(method, path string) bool {
	switch {
	case method == http.MethodGet && path == "/api/v1/admin/me":
		return true
	case method == http.MethodGet && path == "/api/v1/admin/auth/2fa":
		return true
	case method == http.MethodPost && path == "/api/v1/admin/auth/2fa":
		return true
	case method == http.MethodPost && path == "/api/v1/admin/auth/2fa/enable":
		return true
	case method == http.MethodPost && path == "/api/v1/admin/auth/logout":
		return true
	default:
		return false
	}
}

func isAllowedDuringPasswordChange(method, path string) bool {
	switch {
	case method == http.MethodGet && path == "/api/v1/admin/me":
		return true
	case method == http.MethodPost && path == "/api/v1/admin/auth/change-password":
		return true
	case method == http.MethodPost && path == "/api/v1/admin/auth/logout":
		return true
	default:
		return false
	}
}

func requireAdminAuth(jwtSvc *service.JWTService, adminAuthSvc *service.AdminAuthService, next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := extractBearer(r)
		if tok == "" {
			writeError(w, domain.ErrUnauthorized("缺少管理员认证令牌"))
			return
		}
		p, err := jwtSvc.ParseAdminAccess(tok)
		if err != nil {
			writeError(w, err)
			return
		}
		scope, err := adminAuthSvc.VerifyAdminTokenActive(r.Context(), p)
		if err != nil {
			writeError(w, err)
			return
		}
		if scope == domain.AdminScopePasswordChange && !isAllowedDuringPasswordChange(r.Method, r.URL.Path) {
			writeError(w, domain.NewAppError(http.StatusForbidden, domain.ErrCodeMustChangePassword, "请先修改初始密码后再访问管理后台"))
			return
		}
		if scope == domain.AdminScopeTwoFASetup && !isAllowedDuringForced2FA(r.Method, r.URL.Path) {
			writeError(w, domain.NewAppError(http.StatusForbidden, domain.ErrCodeTwoFASetupRequired, "请先完成两步验证 (2FA) 绑定后再访问管理后台"))
			return
		}
		ctx := context.WithValue(r.Context(), ctxKeyAdmin, p)
		next(w, r.WithContext(ctx))
	}
}

func withWriteRateLimit(redis repo.EphemeralStore, next http.Handler) http.Handler {
	if redis == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
			ip := extractClientIP(r)
			if ip != "" {
				cnt, err := redis.IncrWithTTL(r.Context(), "rl:write:"+ip, time.Minute)
				if err == nil && cnt > 240 {
					writeError(w, domain.ErrRateLimited("请求过于频繁，请稍后再试"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func withRecoverAndLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("http panic recovered", "panic", rec, "stack", string(debug.Stack()))
				writeError(rw, domain.ErrInternal("服务异常"))
			}
		}()
		next.ServeHTTP(rw, r)
		slog.Debug("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rw.status,
			"dur_ms", time.Since(start).Milliseconds(),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

// Unwrap lets http.ResponseController reach Flusher/Hijacker so media Range
// streaming and backup downloads keep working through the logging wrapper.
func (sr *statusRecorder) Unwrap() http.ResponseWriter { return sr.ResponseWriter }

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}
