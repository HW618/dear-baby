package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HW618/dear-baby/server/internal/api"
	"github.com/HW618/dear-baby/server/internal/config"
)

func TestHealthAndWellKnownRoutes(t *testing.T) {
	cfg := config.LoadFromEnv()
	handler := api.NewRouterWithDeps(api.AppDeps{Config: cfg})

	t.Run("GET /healthz", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if body["status"] != "ok" {
			t.Fatalf("expected status=ok, got %q", body["status"])
		}
	})

	t.Run("GET /.well-known/apple-app-site-association", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/.well-known/apple-app-site-association", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
	})

	t.Run("GET /api/v1/public/registration-policy returns OpenAPI ErrorResponse envelope while unimplemented", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/registration-policy", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("expected 501, got %d", rec.Code)
		}
		var errResp api.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("invalid error json: %v", err)
		}
		if errResp.Code == "" || errResp.Message == "" {
			t.Fatalf("expected non-empty code and message, got %+v", errResp)
		}
	})
}
