package api

import (
	"context"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/web"
)

// AppDeps holds wired dependencies for the production HTTP router.
type AppDeps struct {
	Config       config.Config
	PG           *repo.Postgres
	Redis        *repo.Redis
	Storage      *repo.Storage
	JWT          *service.JWTService
	AuthSvc      *service.AuthService
	FamilySvc    *service.FamilyService
	BabySvc      *service.BabyService
	CareSvc      *service.CareService
	VoiceSvc     *service.VoiceService
	GrowthSvc    *service.GrowthService
	AlbumSvc     *service.AlbumService
	HealthDocSvc *service.HealthDocumentService
	VaccineSvc   *service.VaccineService
	FeedbackSvc  *service.FeedbackService
	AdminAuthSvc *service.AdminAuthService
	AdminSvc     *service.AdminService
	RegisterWeb  func(mux *http.ServeMux)
}

// NewRouter constructs a minimal router without DB dependencies (used by lightweight health tests).
func NewRouter(cfg config.Config) http.Handler {
	return NewRouterWithDeps(AppDeps{Config: cfg})
}

// NewRouterWithDeps constructs the full HTTP handler for API, SSR, and .well-known routes.
func NewRouterWithDeps(deps AppDeps) http.Handler {
	cfg := deps.Config
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":  "ok",
			"service": "dear-baby-server",
			"env":     cfg.AppEnv,
		})
	})

	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if deps.PG != nil {
			if _, err := deps.PG.Ping(ctx); err != nil {
				writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
					Code:    domain.ErrCodeInternal,
					Message: "PostgreSQL 未就绪",
				})
				return
			}
		}
		if deps.Redis != nil {
			if _, err := deps.Redis.Ping(ctx); err != nil {
				writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
					Code:    domain.ErrCodeInternal,
					Message: "Redis 未就绪",
				})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"status": "ready",
		})
	})

	mux.HandleFunc("GET /.well-known/apple-app-site-association", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"applinks": map[string]any{
				"details": []map[string]any{
					{
						"appIDs": []string{cfg.IOSAppID},
						"components": []map[string]string{
							{"/": "/invite/*"},
							{"/": "/join/*"},
							{"/": "/reset/*"},
						},
					},
				},
			},
		})
	})

	mux.HandleFunc("GET /.well-known/assetlinks.json", func(w http.ResponseWriter, _ *http.Request) {
		fingerprints := cfg.AndroidCertSHA256
		if fingerprints == nil {
			fingerprints = []string{}
		}
		payload := []map[string]any{
			{
				"relation": []string{"delegate_permission/common.handle_all_urls"},
				"target": map[string]any{
					"namespace":                "android_app",
					"package_name":             cfg.AndroidPackageName,
					"sha256_cert_fingerprints": fingerprints,
				},
			},
		}
		writeJSON(w, http.StatusOK, payload)
	})

	if staticFS, err := fs.Sub(web.Assets, "static"); err == nil {
		mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
	}

	registerPublicServerInfoRoutes(mux, cfg)

	if deps.AuthSvc != nil && deps.JWT != nil {
		registerPublicAndAuthRoutes(mux, deps.AuthSvc, deps.JWT)
		registerFamilyAndBabyRoutes(mux, deps.JWT, deps.AuthSvc, deps.FamilySvc, deps.BabySvc)
		registerCareVaccineFeedbackRoutes(mux, deps.JWT, deps.AuthSvc, deps.CareSvc, deps.VoiceSvc, deps.VaccineSvc, deps.FeedbackSvc, deps.HealthDocSvc)
		if deps.GrowthSvc != nil && deps.AlbumSvc != nil {
			registerGrowthAndAlbumRoutes(mux, deps.JWT, deps.AuthSvc, deps.GrowthSvc, deps.AlbumSvc)
		}
		if deps.HealthDocSvc != nil {
			registerHealthDocumentRoutes(mux, deps.JWT, deps.AuthSvc, deps.HealthDocSvc)
		}
		registerAdminAuthAndInfraRoutes(mux, deps.JWT, deps.AdminAuthSvc, deps.AdminSvc)
		registerAdminOpsRoutes(mux, deps.JWT, deps.AdminAuthSvc, deps.AdminSvc)

		if deps.RegisterWeb != nil {
			deps.RegisterWeb(mux)
		}

		mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusNotFound, ErrorResponse{
				Code:    domain.ErrCodeNotFound,
				Message: "API endpoint not found: " + r.Method + " " + r.URL.Path,
			})
		})
	} else {
		mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusNotImplemented, ErrorResponse{
				Code:    domain.ErrCodeNotImplemented,
				Message: "API endpoint scaffolded but not yet implemented: " + r.Method + " " + r.URL.Path,
			})
		})
	}

	handler := withWriteRateLimit(deps.Redis, mux)
	handler = withClientIP(cfg.TrustedProxyCIDRs, handler)
	handler = withCORS(cfg.CORSAllowedOrigins, handler)
	handler = withSecurityHeaders(handler)
	return withRecoverAndLog(handler)
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		} else {
			h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'self'")
		}
		next.ServeHTTP(w, r)
	})
}

func withCORS(allowedOrigins []string, next http.Handler) http.Handler {
	allowAll := len(allowedOrigins) == 0
	allowedSet := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		if origin == "*" {
			allowAll = true
		}
		allowedSet[origin] = struct{}{}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			if allowAll {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else if _, ok := allowedSet[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", strings.Join([]string{
				"Authorization",
				"Content-Type",
				"If-Match",
				"Idempotency-Key",
				"X-Request-Id",
				"Upload-Token",
				"Tus-Resumable",
				"Upload-Offset",
				"X-Setup-Token",
			}, ", "))
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
