package api

import (
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/setup"
)

type setupHandler struct {
	cfg        config.Config
	rt         *config.Runtime
	svc        *setup.Service
	releaseSvc *service.ReleaseService
}

func registerSetupRoutes(mux *http.ServeMux, cfg config.Config, rt *config.Runtime, svc *setup.Service, releaseSvc *service.ReleaseService) {
	if svc == nil || rt == nil {
		return
	}
	h := &setupHandler{cfg: cfg, rt: rt, svc: svc, releaseSvc: releaseSvc}
	mux.HandleFunc("GET /api/v1/public/server-info", h.getServerInfo)
	mux.HandleFunc("GET /api/v1/setup/status", h.getStatus)
	mux.HandleFunc("POST /api/v1/setup/verify", h.postVerify)
	mux.HandleFunc("GET /api/v1/setup/options", h.getOptions)
	mux.HandleFunc("POST /api/v1/setup/test", h.postTest)
	mux.HandleFunc("POST /api/v1/setup/apply", h.postApply)
}

type serverEndpointCandidate struct {
	Type     string `json:"type"`
	URL      string `json:"url"`
	Priority int    `json:"priority"`
}

type serverInfoResponse struct {
	ServerID      string                    `json:"server_id"`
	DisplayName   string                    `json:"display_name"`
	ServerVersion string                    `json:"server_version"`
	APIVersion    string                    `json:"api_version"`
	MinAppVersion string                    `json:"min_app_version"`
	SetupRequired bool                      `json:"setup_required"`
	SetupURL      *string                   `json:"setup_url"`
	Backends      serverInfoBackends        `json:"backends"`
	Endpoints     []serverEndpointCandidate `json:"endpoints"`
	Capabilities  serverInfoCapabilities    `json:"capabilities"`
}

type serverInfoBackends struct {
	Database string `json:"database"`
	Cache    string `json:"cache"`
	Storage  string `json:"storage"`
}

type serverInfoCapabilities struct {
	TUSUpload       bool `json:"tus_upload"`
	VideoAlbum      bool `json:"video_album"`
	OfflineGeo      bool `json:"offline_geo"`
	LANDiscovery    bool `json:"lan_discovery"`
	MediaThumbnails bool `json:"media_thumbnails"`
	VideoPoster     bool `json:"video_poster"`
	HTTPS           bool `json:"https"`
}

// minAppVersion keeps the public server-info gate in sync with the release
// policy; setup mode has no release service and falls back to the default.
func (h *setupHandler) minAppVersion(ctx context.Context) string {
	if h.releaseSvc != nil {
		if pol, err := h.releaseSvc.Policy(ctx); err == nil && strings.TrimSpace(pol.MinSupportedVersion) != "" {
			return pol.MinSupportedVersion
		}
	}
	return "1.3.0"
}

func (h *setupHandler) getServerInfo(w http.ResponseWriter, r *http.Request) {
	required := h.rt.SetupRequired()
	resp := serverInfoResponse{
		ServerID:      h.rt.ServerID,
		DisplayName:   h.rt.DisplayName,
		ServerVersion: nonEmpty(h.cfg.ServerVersion, "v1.3.0"),
		APIVersion:    "v1",
		MinAppVersion: h.minAppVersion(r.Context()),
		SetupRequired: required,
		Backends: serverInfoBackends{
			Database: h.rt.Database.Backend,
			Cache:    h.rt.Cache.Backend,
			Storage:  h.rt.Storage.Backend,
		},
		Endpoints: h.endpointCandidates(r),
		Capabilities: serverInfoCapabilities{
			// TUS uploads are implemented; the offline geo dataset is not
			// bundled in this build, so the endpoint advertises false and
			// returns 503 GEO_NOT_AVAILABLE.
			TUSUpload:       true,
			VideoAlbum:      true,
			OfflineGeo:      false,
			LANDiscovery:    h.cfg.LANDiscoveryEnabled,
			MediaThumbnails: service.HasActiveThumbnailService(),
			VideoPoster:     service.HasActiveFFmpeg(),
			HTTPS:           h.httpsEnabled(r),
		},
	}
	if required {
		u := "/setup"
		resp.SetupURL = &u
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

// httpsEnabled reports whether this deployment terminates HTTPS (built-in
// TLS cert/key, https base URLs, or the current request arrived over TLS /
// a trusted forwarded proto). It exposes no certificate material — clients
// read the fingerprint from the TLS handshake itself (§7).
func (h *setupHandler) httpsEnabled(r *http.Request) bool {
	if strings.TrimSpace(h.cfg.TLSCertFile) != "" && strings.TrimSpace(h.cfg.TLSKeyFile) != "" {
		return true
	}
	for _, u := range []string{h.cfg.WANBaseURL, h.cfg.PublicBaseURL, h.cfg.LANBaseURL} {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(u)), "https://") {
			return true
		}
	}
	if r != nil && r.TLS != nil {
		return true
	}
	if r != nil {
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto == "https" {
			return true
		}
	}
	return false
}

func (h *setupHandler) endpointCandidates(r *http.Request) []serverEndpointCandidate {
	out := make([]serverEndpointCandidate, 0, 2)
	if h.rt.Network.LANBaseURL != nil && strings.TrimSpace(*h.rt.Network.LANBaseURL) != "" {
		out = append(out, serverEndpointCandidate{Type: "lan", URL: strings.TrimRight(*h.rt.Network.LANBaseURL, "/"), Priority: 10})
	}
	if h.rt.Network.WANBaseURL != nil && strings.TrimSpace(*h.rt.Network.WANBaseURL) != "" {
		out = append(out, serverEndpointCandidate{Type: "wan", URL: strings.TrimRight(*h.rt.Network.WANBaseURL, "/"), Priority: 20})
	}
	if len(out) == 0 {
		// Fall back to the request host so a fresh LAN install still reports a
		// usable candidate. This never exposes credentials or storage keys.
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto == "http" || proto == "https" {
			scheme = proto
		}
		host := r.Host
		if host == "" {
			return out
		}
		candidateType := "wan"
		if hostOnly := stripPort(host); isPrivateHost(hostOnly) {
			candidateType = "lan"
		}
		out = append(out, serverEndpointCandidate{Type: candidateType, URL: scheme + "://" + host, Priority: 10})
	}
	return out
}

func (h *setupHandler) getStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, h.svc.Status())
}

func (h *setupHandler) postVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SetupToken string `json:"setup_token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.svc.Verify(req.SetupToken)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

func (h *setupHandler) getOptions(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Authenticate(r.Header.Get("X-Setup-Token")); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, h.svc.Options(r.Context()))
}

func (h *setupHandler) postTest(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Authenticate(r.Header.Get("X-Setup-Token")); err != nil {
		writeError(w, err)
		return
	}
	var req setup.TestRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.svc.Test(r.Context(), req))
}

func (h *setupHandler) postApply(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Authenticate(r.Header.Get("X-Setup-Token")); err != nil {
		writeError(w, err)
		return
	}
	var req setup.ApplyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.svc.Apply(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// registerSetupModeFallbacks closes every non-wizard API path with the
// documented SETUP_REQUIRED error and redirects browser paths to /setup.
func registerSetupModeFallbacks(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/public/registration-policy", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"open_registration":    true,
			"closed_tip":           "",
			"keep_issued_invites":  true,
			"keep_join_entry":      true,
			"email_verify_enabled": true,
			"sms_verify_enabled":   true,
		})
	})
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusServiceUnavailable, ErrorResponse{
			Code:    domain.ErrCodeSetupRequired,
			Message: "服务器尚未完成首次设置",
			Details: map[string]any{"setup_url": "/setup"},
		})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/setup", http.StatusFound)
	})
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return strings.Trim(host, "[]")
}

func isPrivateHost(host string) bool {
	if strings.HasSuffix(host, ".local") || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}
