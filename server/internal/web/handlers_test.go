package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
)

func TestWebSSRRoutes(t *testing.T) {
	h, err := NewHandler(config.Config{PublicBaseURL: "http://localhost:8080", AdminPath: "/admin"}, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	t.Run("root renders public product homepage without admin link", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET / expected 200, got %d", rec.Code)
		}
		body := rec.Body.String()
		for _, marker := range []string{"亲亲宝贝", "客户端下载", "三步开启全家协同育儿", "/static/home.css"} {
			if !strings.Contains(body, marker) {
				t.Fatalf("GET / missing expected marker %q", marker)
			}
		}
		if strings.Contains(body, "/admin") {
			t.Fatalf("GET / must not expose admin path")
		}
	})

	t.Run("/admin redirects to /admin/", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/admin/" {
			t.Fatalf("GET /admin expected 302 -> /admin/, got %d location=%q", rec.Code, rec.Header().Get("Location"))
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
			if !strings.Contains(body, "亲亲宝贝 · 管理后台") || !strings.Contains(body, "/static/admin.js") || !strings.Contains(body, `content="/admin"`) {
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
		if !strings.Contains(body, "管理员账号初始化") || !strings.Contains(body, "/api/v1/admin/auth/setup") || !strings.Contains(body, `data-admin-base="/admin"`) {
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

func TestCustomAdminPathRouting(t *testing.T) {
	h, err := NewHandler(config.Config{PublicBaseURL: "http://localhost:8080", AdminPath: "/ops-portal"}, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	for _, oldPath := range []string{"/admin", "/admin/", "/admin/setup"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, oldPath, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected old path %s to return 404, got %d", oldPath, rec.Code)
		}
	}

	recRedir := httptest.NewRecorder()
	mux.ServeHTTP(recRedir, httptest.NewRequest(http.MethodGet, "/ops-portal", nil))
	if recRedir.Code != http.StatusFound || recRedir.Header().Get("Location") != "/ops-portal/" {
		t.Fatalf("expected 302 -> /ops-portal/, got %d loc=%q", recRedir.Code, recRedir.Header().Get("Location"))
	}

	recApp := httptest.NewRecorder()
	mux.ServeHTTP(recApp, httptest.NewRequest(http.MethodGet, "/ops-portal/", nil))
	if recApp.Code != http.StatusOK || !strings.Contains(recApp.Body.String(), `content="/ops-portal"`) {
		t.Fatalf("expected 200 with admin-base=/ops-portal, got %d", recApp.Code)
	}

	recHome := httptest.NewRecorder()
	mux.ServeHTTP(recHome, httptest.NewRequest(http.MethodGet, "/", nil))
	if recHome.Code != http.StatusOK || strings.Contains(recHome.Body.String(), "/ops-portal") || strings.Contains(recHome.Body.String(), "/admin") {
		t.Fatalf("homepage must remain 200 without leaking admin paths")
	}
}
