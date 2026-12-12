package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HW618/dear-baby/server/internal/config"
)

func TestServerInfoIsPublicAndStable(t *testing.T) {
	cfg := config.Config{
		ServerVersion:  "v1.2.1",
		PublicBaseURL:  "http://192.168.1.20:8080",
		JWTAdminSecret: "unit-test-admin-secret",
		AdminPath:      "/admin",
	}
	router := NewRouter(cfg)

	first := httptest.NewRecorder()
	router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/api/v1/public/server-info", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("server-info status = %d, body = %s", first.Code, first.Body.String())
	}
	if got := first.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}

	var payload struct {
		ServerID      string `json:"server_id"`
		DisplayName   string `json:"display_name"`
		ServerVersion string `json:"server_version"`
		MinAppVersion string `json:"min_app_version"`
		SetupRequired bool   `json:"setup_required"`
		Backends      struct {
			Database string `json:"database"`
			Cache    string `json:"cache"`
			Storage  string `json:"storage"`
		} `json:"backends"`
		Endpoints []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"endpoints"`
		Capabilities map[string]bool `json:"capabilities"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.ServerID) < 8 || len(payload.ServerID) > 64 {
		t.Fatalf("server_id length = %d (%q)", len(payload.ServerID), payload.ServerID)
	}
	if payload.SetupRequired {
		t.Fatal("V1.2 server must report setup_required=false")
	}
	if payload.Backends.Database != "postgres" || payload.Backends.Cache != "redis" || payload.Backends.Storage != "s3" {
		t.Fatalf("unexpected backends: %+v", payload.Backends)
	}
	if len(payload.Endpoints) != 1 || payload.Endpoints[0].Type != "lan" {
		t.Fatalf("private public base URL must advertise a LAN endpoint: %+v", payload.Endpoints)
	}
	if payload.Capabilities["tus_upload"] || payload.Capabilities["offline_geo"] || payload.Capabilities["lan_discovery"] {
		t.Fatalf("V1.2 server must not claim V1.3 capabilities: %+v", payload.Capabilities)
	}
	if !payload.Capabilities["video_album"] {
		t.Fatal("video_album should be true since V1.2.2")
	}

	second := httptest.NewRecorder()
	router.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/api/v1/public/server-info", nil))
	var again struct {
		ServerID string `json:"server_id"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &again); err != nil {
		t.Fatalf("decode second: %v", err)
	}
	if again.ServerID != payload.ServerID {
		t.Fatalf("server_id changed between calls: %q vs %q", payload.ServerID, again.ServerID)
	}
}

func TestServerInfoPublicHostBecomesWAN(t *testing.T) {
	info := buildServerInfo(config.Config{
		ServerVersion:  "v1.2.1",
		PublicBaseURL:  "https://baby.example.com",
		JWTAdminSecret: "unit-test-admin-secret",
		AdminPath:      "/admin",
	})
	endpoints := info["endpoints"].([]map[string]any)
	if len(endpoints) != 1 || endpoints[0]["type"] != "wan" {
		t.Fatalf("public host must advertise WAN: %+v", endpoints)
	}
}
