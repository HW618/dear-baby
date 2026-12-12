package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/HW618/dear-baby/server/internal/config"
)

// registerPublicServerInfoRoutes exposes the unauthenticated server identity
// endpoint used by the V1.3 client for LAN/WAN probing and setup detection.
//
// This is intentionally independent of the database so it keeps answering 200
// while the server is still being initialized.
func registerPublicServerInfoRoutes(mux *http.ServeMux, cfg config.Config) {
	mux.HandleFunc("GET /api/v1/public/server-info", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, buildServerInfo(cfg))
	})
}

func buildServerInfo(cfg config.Config) map[string]any {
	return map[string]any{
		"server_id":       serverIdentity(cfg),
		"display_name":    serverDisplayName(),
		"server_version":  cfg.ServerVersion,
		"api_version":     "v1",
		"min_app_version": "1.2.0",
		"setup_required":  false,
		"setup_url":       nil,
		"backends": map[string]string{
			"database": "postgres",
			"cache":    "redis",
			"storage":  "s3",
		},
		"endpoints": advertisedEndpoints(cfg),
		"capabilities": map[string]bool{
			// V1.2.1 server: resumable TUS, the offline geo database and mDNS
			// discovery arrive with the V1.3 backend tasks. Reporting false is
			// what lets a V1.3 client fall back safely instead of failing.
			"tus_upload":    false,
			"video_album":   true,
			"offline_geo":   false,
			"lan_discovery": false,
		},
	}
}

// serverIdentity returns a stable ID for this installation. An explicit
// SERVER_ID always wins. Otherwise it is derived from the admin JWT secret,
// which is generated once per deployment and never rotated with the database
// password or public domain.
func serverIdentity(cfg config.Config) string {
	if explicit := strings.TrimSpace(os.Getenv("SERVER_ID")); explicit != "" {
		if len(explicit) >= 8 && len(explicit) <= 64 {
			return explicit
		}
	}
	seed := cfg.JWTAdminSecret + "|" + cfg.AdminPath
	sum := sha256.Sum256([]byte(seed))
	return "srv_" + hex.EncodeToString(sum[:])[:24]
}

func serverDisplayName() string {
	if name := strings.TrimSpace(os.Getenv("SERVER_DISPLAY_NAME")); name != "" {
		return name
	}
	return "亲亲宝贝家庭服务器"
}

func advertisedEndpoints(cfg config.Config) []map[string]any {
	type candidate struct {
		kind     string
		url      string
		priority int
	}
	var candidates []candidate

	lan := strings.TrimRight(strings.TrimSpace(os.Getenv("SERVER_LAN_URL")), "/")
	wan := strings.TrimRight(strings.TrimSpace(os.Getenv("SERVER_WAN_URL")), "/")
	if lan != "" {
		candidates = append(candidates, candidate{kind: "lan", url: lan, priority: 10})
	}
	if wan != "" {
		candidates = append(candidates, candidate{kind: "wan", url: wan, priority: 20})
	}
	if len(candidates) == 0 && cfg.PublicBaseURL != "" {
		kind := "wan"
		if isPrivateBaseURL(cfg.PublicBaseURL) {
			kind = "lan"
		}
		candidates = append(candidates, candidate{kind: kind, url: cfg.PublicBaseURL, priority: 10})
	}

	out := make([]map[string]any, 0, len(candidates))
	for _, item := range candidates {
		out = append(out, map[string]any{
			"type":     item.kind,
			"url":      item.url,
			"priority": item.priority,
		})
	}
	return out
}

func isPrivateBaseURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	if strings.HasPrefix(host, "10.") ||
		strings.HasPrefix(host, "192.168.") ||
		strings.HasPrefix(host, "127.") {
		return true
	}
	if strings.HasPrefix(host, "172.") {
		// 172.16.0.0 – 172.31.255.255
		parts := strings.Split(host, ".")
		if len(parts) == 4 {
			switch parts[1] {
			case "16", "17", "18", "19", "20", "21", "22", "23",
				"24", "25", "26", "27", "28", "29", "30", "31":
				return true
			}
		}
	}
	return false
}
