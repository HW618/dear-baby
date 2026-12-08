package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
)

func TestWebSSRRoutes(t *testing.T) {
	h, err := NewHandler(config.Config{PublicBaseURL: "http://localhost:8080"}, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	t.Run("root and /admin redirect to /admin/", func(t *testing.T) {
		for _, path := range []string{"/", "/admin"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/admin/" {
				t.Fatalf("GET %s expected 302 -> /admin/, got %d location=%q", path, rec.Code, rec.Header().Get("Location"))
			}
		}
	})

	t.Run("/admin/ and SPA sub-paths render admin.html", func(t *testing.T) {
		for _, path := range []string{"/admin/", "/admin/families", "/admin/settings"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s expected 200, got %d", path, rec.Code)
			}
			ct := rec.Header().Get("Content-Type")
			if !strings.Contains(ct, "text/html") {
				t.Fatalf("GET %s expected text/html, got %q", path, ct)
			}
			body := rec.Body.String()
			if !strings.Contains(body, "亲亲宝贝 · 管理后台") || !strings.Contains(body, "/static/admin.js") {
				t.Fatalf("GET %s missing expected markers", path)
			}
		}
	})

	t.Run("/admin/setup renders admin_setup.html", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/admin/setup?token=testtok", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "管理员账号初始化") || !strings.Contains(body, "/api/v1/admin/auth/setup") {
			t.Fatalf("unexpected setup HTML body")
		}
	})

	t.Run("H5 landing routes handle missing tokens gracefully with no-store", func(t *testing.T) {
		cases := []struct {
			path   string
			marker string
		}{
			{path: "/invite/missing", marker: "邀请链接已失效"},
			{path: "/join/INVALID1", marker: "注册邀请暂不可用"},
			{path: "/reset/missing", marker: "重置链接已失效"},
		}
		for _, tc := range cases {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s expected 404 without authSvc, got %d", tc.path, rec.Code)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("GET %s expected Cache-Control: no-store, got %q", tc.path, rec.Header().Get("Cache-Control"))
			}
			if !strings.Contains(rec.Body.String(), tc.marker) {
				t.Fatalf("GET %s expected marker %q", tc.path, tc.marker)
			}
		}
	})
}
