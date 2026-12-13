package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
)

// MediaURLSigner builds the relative short-lived media proxy URLs required by
// V1.3. Clients only ever see /api/v1/media/{id}?exp=...&sig=...; S3 bucket and
// object keys stay inside the server.
type MediaURLSigner struct {
	secret string
	ttl    time.Duration
	now    func() time.Time
}

// NewMediaURLSigner derives the signing key from the runtime configuration.
func NewMediaURLSigner(cfg config.Config) *MediaURLSigner {
	secret := strings.TrimSpace(cfg.MediaSigningSecret)
	if secret == "" {
		secret = cfg.JWTMemberSecret
	}
	ttl := 15 * time.Minute
	return &MediaURLSigner{secret: secret, ttl: ttl, now: time.Now}
}

// TTLSeconds is returned to clients alongside a resolved URL.
func (s *MediaURLSigner) TTLSeconds() int {
	if s == nil || s.ttl <= 0 {
		return 900
	}
	return int(s.ttl.Seconds())
}

// URL returns a relative signed proxy path for a media object.
func (s *MediaURLSigner) URL(mediaID string) string {
	if s == nil || strings.TrimSpace(mediaID) == "" {
		return ""
	}
	exp := s.now().Add(s.ttl).Unix()
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write([]byte(mediaID + ":" + strconv.FormatInt(exp, 10)))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return "/api/v1/media/" + mediaID + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + sig
}

var activeMediaSigner atomic.Pointer[MediaURLSigner]

// ConfigureMediaURLSigner installs the process-wide media signer. It is called
// once during startup before any request is served.
func ConfigureMediaURLSigner(cfg config.Config) {
	activeMediaSigner.Store(NewMediaURLSigner(cfg))
}

// MediaURL returns a relative proxy URL for an object ID, or "" when no signer
// is configured (unit tests that do not exercise media).
func MediaURL(mediaID string) string {
	s := activeMediaSigner.Load()
	if s == nil {
		return ""
	}
	return s.URL(mediaID)
}

// MediaURLTTLSeconds returns the configured proxy URL lifetime.
func MediaURLTTLSeconds() int {
	s := activeMediaSigner.Load()
	if s == nil {
		return 900
	}
	return s.TTLSeconds()
}
