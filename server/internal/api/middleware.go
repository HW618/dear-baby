package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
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
	ctxKeyMember ctxKey = "member_principal"
	ctxKeyAdmin  ctxKey = "admin_principal"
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

func extractClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
			return strings.TrimSpace(parts[0])
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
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
		if err := adminAuthSvc.VerifyAdminTokenActive(r.Context(), p); err != nil {
			writeError(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), ctxKeyAdmin, p)
		next(w, r.WithContext(ctx))
	}
}

func withWriteRateLimit(redis *repo.Redis, next http.Handler) http.Handler {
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

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}
