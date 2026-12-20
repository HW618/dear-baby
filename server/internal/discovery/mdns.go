package discovery

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/grandcat/zeroconf"
)

const (
	// ServiceType is the mDNS/DNS-SD service type advertised on the home LAN.
	ServiceType = "_dearbaby._tcp"
	// Domain is the standard link-local mDNS domain.
	Domain = "local."
)

// Options configures the mDNS advertiser. None of these fields contain secrets.
type Options struct {
	Enabled       bool
	ServerID      string
	DisplayName   string
	ServerVersion string
	ListenAddr    string
	LANBaseURL    string
}

// Advertiser wraps an active zeroconf registration.
type Advertiser struct {
	server *zeroconf.Server
	logger *slog.Logger
}

// Start registers the server on the local network via mDNS.
//
// Failure to bind multicast (common in restricted containers) is non-fatal:
// callers should log the error and keep serving HTTP as usual.
func Start(opts Options, logger *slog.Logger) (*Advertiser, error) {
	if !opts.Enabled {
		return nil, nil
	}
	port, err := ResolvePort(opts.ListenAddr, opts.LANBaseURL)
	if err != nil {
		return nil, err
	}
	instance := BuildInstanceName(opts.DisplayName, opts.ServerID)
	txt := BuildTXTRecords(opts)
	srv, err := zeroconf.Register(instance, ServiceType, Domain, port, txt, nil)
	if err != nil {
		return nil, fmt.Errorf("register mdns service: %w", err)
	}
	if logger != nil {
		logger.Info("lan mdns discovery started",
			"service", ServiceType,
			"instance", instance,
			"port", port,
		)
	}
	return &Advertiser{server: srv, logger: logger}, nil
}

// Stop unregisters the mDNS service and releases the multicast socket.
func (a *Advertiser) Stop() {
	if a == nil || a.server == nil {
		return
	}
	a.server.Shutdown()
	if a.logger != nil {
		a.logger.Info("lan mdns discovery stopped")
	}
}

// ResolvePort extracts the TCP port to advertise. It prefers ListenAddr
// (the actual port the HTTP server binds) and falls back to LANBaseURL.
func ResolvePort(listenAddr, lanBaseURL string) (int, error) {
	if p, ok := parsePortFromHostPort(listenAddr); ok {
		return p, nil
	}
	if raw := strings.TrimSpace(lanBaseURL); raw != "" {
		if u, err := url.Parse(raw); err == nil {
			if p := u.Port(); p != "" {
				if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
					return n, nil
				}
			}
			switch strings.ToLower(u.Scheme) {
			case "https":
				return 443, nil
			case "http":
				return 80, nil
			}
		}
	}
	return 0, fmt.Errorf("cannot resolve mDNS port from listenAddr=%q lanBaseURL=%q", listenAddr, lanBaseURL)
}

func parsePortFromHostPort(addr string) (int, bool) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return 0, false
	}
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(portStr)
	if err != nil || n <= 0 || n > 65535 {
		return 0, false
	}
	return n, true
}

// BuildInstanceName builds a DNS-SD safe instance name (<= 63 bytes) that
// includes a short server_id suffix to avoid collisions when multiple
// instances share a LAN.
func BuildInstanceName(displayName, serverID string) string {
	clean := strings.TrimSpace(displayName)
	clean = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '.' {
			return -1
		}
		return r
	}, clean)
	if clean == "" {
		clean = "dear-baby"
	}
	suffix := shortSuffix(serverID)
	if suffix == "" {
		return truncateUTF8(clean, 63)
	}
	maxBase := 63 - len(suffix) - 1
	return truncateUTF8(clean, maxBase) + "-" + suffix
}

func shortSuffix(serverID string) string {
	id := strings.TrimSpace(serverID)
	if id == "" {
		return ""
	}
	if len(id) <= 6 {
		return id
	}
	return id[len(id)-6:]
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if b.Len()+len(string(r)) > maxBytes {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// BuildTXTRecords returns public-only metadata for DNS-SD TXT records.
// Clients must still verify server_id via GET /api/v1/public/server-info.
func BuildTXTRecords(opts Options) []string {
	txt := []string{"v=1"}
	if id := strings.TrimSpace(opts.ServerID); id != "" {
		txt = append(txt, "id="+id)
	}
	if name := strings.TrimSpace(opts.DisplayName); name != "" {
		txt = append(txt, "name="+name)
	}
	if ver := strings.TrimSpace(opts.ServerVersion); ver != "" {
		txt = append(txt, "ver="+ver)
	}
	return txt
}
