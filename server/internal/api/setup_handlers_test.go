package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/setup"
)

func newSetupTestServer(t *testing.T) (http.Handler, *config.Runtime) {
	t.Helper()
	clearAPITestEnv(t)
	t.Setenv("SETUP_TOKEN", "setup-token-for-tests-1234")
	t.Setenv("DB_BACKEND", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("REDIS_ADDR", "")
	t.Setenv("S3_ENDPOINT", "")
	t.Setenv("S3_BUCKET", "")
	dir := t.TempDir()
	rt, err := config.LoadRuntime(config.RuntimeOptions{DataDir: dir, ConfigPath: dir + "/config.json"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := rt.ApplyTo(config.Config{ServerVersion: "v1.3.0", ServerAddr: "127.0.0.1:0"})
	svc := setup.NewService(rt, nil, cfg.ServerVersion)
	if err := svc.Prepare(); err != nil {
		t.Fatal(err)
	}
	return NewSetupRouter(cfg, rt, svc, nil), rt
}

func do(t *testing.T, h http.Handler, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSetupModeServerInfoAndGating(t *testing.T) {
	h, rt := newSetupTestServer(t)
	rec := do(t, h, "GET", "/api/v1/public/server-info", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("server-info status = %d body=%s", rec.Code, rec.Body.String())
	}
	var info serverInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if info.ServerID != rt.ServerID || info.ServerID == "" {
		t.Fatalf("server_id mismatch: %q vs %q", info.ServerID, rt.ServerID)
	}
	if !info.SetupRequired || info.SetupURL == nil || *info.SetupURL != "/setup" {
		t.Fatalf("unexpected setup flags: %+v", info)
	}
	if info.Backends.Database != config.BackendSQLite {
		t.Fatalf("expected default sqlite backend, got %q", info.Backends.Database)
	}
	body := rec.Body.String()
	for _, forbidden := range []string{"secret", "bucket", "object_key", "password"} {
		if strings.Contains(strings.ToLower(body), forbidden) {
			t.Fatalf("server-info leaked %q: %s", forbidden, body)
		}
	}

	statusRec := do(t, h, "GET", "/api/v1/setup/status", nil, nil)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("status = %d", statusRec.Code)
	}
	var status setup.SetupStatusResponse
	if err := json.Unmarshal(statusRec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.SetupRequired || !status.TokenConfigured {
		t.Fatalf("unexpected setup status: %+v", status)
	}

	business := do(t, h, "GET", "/api/v1/admin/services", nil, nil)
	if business.Code != http.StatusServiceUnavailable {
		t.Fatalf("business API in setup mode = %d body=%s", business.Code, business.Body.String())
	}
	var errResp ErrorResponse
	if err := json.Unmarshal(business.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Code != "SETUP_REQUIRED" {
		t.Fatalf("expected SETUP_REQUIRED, got %s", errResp.Code)
	}
}

func TestServerInfoAdvertisesConfiguredLANAndWANEndpoints(t *testing.T) {
	h, rt := newSetupTestServer(t)
	lan := "http://192.168.1.20:8080/"
	wan := "https://baby.example.com/"
	rt.Network = config.NetworkConfig{LANBaseURL: &lan, WANBaseURL: &wan}

	rec := do(t, h, "GET", "/api/v1/public/server-info", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("server-info status = %d body=%s", rec.Code, rec.Body.String())
	}
	var info serverInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if len(info.Endpoints) != 2 {
		t.Fatalf("endpoints = %+v, want lan and wan", info.Endpoints)
	}
	if got := info.Endpoints[0]; got.Type != "lan" || got.URL != "http://192.168.1.20:8080" || got.Priority != 10 {
		t.Fatalf("unexpected lan endpoint: %+v", got)
	}
	if got := info.Endpoints[1]; got.Type != "wan" || got.URL != "https://baby.example.com" || got.Priority != 20 {
		t.Fatalf("unexpected wan endpoint: %+v", got)
	}
}

func TestServerInfoFallsBackToPublicRequestHostAsWAN(t *testing.T) {
	h, _ := newSetupTestServer(t)

	rec := do(t, h, "GET", "/api/v1/public/server-info", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("server-info status = %d body=%s", rec.Code, rec.Body.String())
	}
	var info serverInfoResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &info); err != nil {
		t.Fatal(err)
	}
	if len(info.Endpoints) != 1 || info.Endpoints[0].Type != "wan" {
		t.Fatalf("public request host must advertise wan: %+v", info.Endpoints)
	}
}

func TestSetupTokenVerifyOptionsAndUnsupportedApply(t *testing.T) {
	h, _ := newSetupTestServer(t)

	bad := do(t, h, "POST", "/api/v1/setup/verify", map[string]any{"setup_token": "wrong-token-value"}, nil)
	if bad.Code != http.StatusUnauthorized || !strings.Contains(bad.Body.String(), "SETUP_TOKEN_INVALID") {
		t.Fatalf("wrong token = %d body=%s", bad.Code, bad.Body.String())
	}

	good := do(t, h, "POST", "/api/v1/setup/verify", map[string]any{"setup_token": "setup-token-for-tests-1234"}, nil)
	if good.Code != http.StatusOK {
		t.Fatalf("valid token = %d body=%s", good.Code, good.Body.String())
	}

	noAuth := do(t, h, "GET", "/api/v1/setup/options", nil, nil)
	if noAuth.Code != http.StatusUnauthorized {
		t.Fatalf("options without token = %d", noAuth.Code)
	}

	opts := do(t, h, "GET", "/api/v1/setup/options", nil, map[string]string{"X-Setup-Token": "setup-token-for-tests-1234"})
	if opts.Code != http.StatusOK {
		t.Fatalf("options = %d body=%s", opts.Code, opts.Body.String())
	}
	var options setup.OptionsResponse
	if err := json.Unmarshal(opts.Body.Bytes(), &options); err != nil {
		t.Fatal(err)
	}
	if len(options.Database) == 0 || len(options.Cache) == 0 || len(options.Storage) == 0 {
		t.Fatalf("plugin catalog missing")
	}

	apply := do(t, h, "POST", "/api/v1/setup/apply", map[string]any{
		"database": map[string]any{"backend": "mysql"},
		"cache":    map[string]any{"backend": "none"},
		"storage":  map[string]any{"backend": "local"},
	}, map[string]string{"X-Setup-Token": "setup-token-for-tests-1234"})
	if apply.Code != http.StatusUnprocessableEntity || !strings.Contains(apply.Body.String(), "BACKEND_TEST_FAILED") {
		t.Fatalf("unsupported apply = %d body=%s", apply.Code, apply.Body.String())
	}
}

func clearAPITestEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"DATABASE_URL",
		"DB_BACKEND",
		"SQLITE_PATH",
		"POSTGRES_HOST",
		"POSTGRES_PORT",
		"POSTGRES_DB",
		"POSTGRES_USER",
		"POSTGRES_PASSWORD",
		"CACHE_BACKEND",
		"REDIS_ADDR",
		"REDIS_PASSWORD",
		"REDIS_DB",
		"STORAGE_BACKEND",
		"S3_ENDPOINT",
		"S3_BUCKET",
		"S3_REGION",
		"S3_ACCESS_KEY",
		"S3_SECRET_KEY",
		"S3_USE_PATH_STYLE",
		"LAN_BASE_URL",
		"WAN_BASE_URL",
		"PUBLIC_BASE_URL",
		"JWT_MEMBER_SECRET",
		"JWT_ADMIN_SECRET",
		"TOTP_ENC_KEY",
		"MEDIA_SIGNING_SECRET",
		"FAMILY_CODE_FEISTEL_KEY",
	} {
		t.Setenv(key, "")
	}
}

func TestServerInfoMinAppVersionDefaultsWithoutReleaseService(t *testing.T) {
	h := &setupHandler{}
	if got := h.minAppVersion(context.Background()); got != "1.3.0" {
		t.Fatalf("default min_app_version = %q", got)
	}
}
