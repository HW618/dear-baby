package service

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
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
	return s.URLWithVariant(mediaID, "")
}

// URLWithVariant returns a relative signed proxy path for a media object.
// When variant is empty or "original", the legacy mediaId:exp signature is
// used so existing clients remain compatible. When variant is "thumb", the
// signature covers mediaId:exp:thumb and appends &variant=thumb.
func (s *MediaURLSigner) URLWithVariant(mediaID, variant string) string {
	if s == nil || strings.TrimSpace(mediaID) == "" {
		return ""
	}
	v := normalizeMediaVariant(variant)
	exp := s.now().Add(s.ttl).Unix()
	url := "/api/v1/media/" + mediaID + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + s.sign(mediaID, exp, v)
	if v != "" {
		url += "&variant=" + v
	}
	return url
}

// Verify checks exp and sig for mediaID. Signature compatibility (V1.4 §5.4):
//   - no variant param: legacy mediaId:exp payload;
//   - variant=original: legacy payload OR mediaId:exp:original (both通);
//   - variant=thumb: mediaId:exp:thumb payload only;
//   - any other variant value: 422 INVALID_ARGUMENT.
func (s *MediaURLSigner) Verify(mediaID, sig string, exp int64, variant string) error {
	if exp <= 0 || s.now().Unix() > exp {
		return domain.NewAppError(http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid, "媒体签名已过期", map[string]any{"expired": true})
	}
	raw := strings.ToLower(strings.TrimSpace(variant))
	sigOK := false
	switch raw {
	case "":
		sigOK = hmac.Equal([]byte(s.sign(mediaID, exp, "")), []byte(sig))
	case "original":
		sigOK = hmac.Equal([]byte(s.sign(mediaID, exp, "")), []byte(sig)) ||
			hmac.Equal([]byte(s.sign(mediaID, exp, "original")), []byte(sig))
	case "thumb":
		sigOK = hmac.Equal([]byte(s.sign(mediaID, exp, "thumb")), []byte(sig))
	default:
		return domain.NewAppError(http.StatusUnprocessableEntity, domain.ErrCodeInvalidArgument, "媒体变体参数不合法")
	}
	if !sigOK {
		return domain.NewAppError(http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid, "媒体签名无效", map[string]any{"expired": false})
	}
	return nil
}

func (s *MediaURLSigner) sign(mediaID string, exp int64, variant string) string {
	payload := mediaID + ":" + strconv.FormatInt(exp, 10)
	if variant != "" {
		payload += ":" + variant
	}
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func normalizeMediaVariant(variant string) string {
	v := strings.ToLower(strings.TrimSpace(variant))
	if v == "original" {
		return ""
	}
	return v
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

// MediaThumbURL returns a relative signed thumbnail proxy URL for an object ID.
func MediaThumbURL(mediaID string) string {
	s := activeMediaSigner.Load()
	if s == nil {
		return ""
	}
	return s.URLWithVariant(mediaID, "thumb")
}

// NormalizeThumbStatus maps empty or unrecognized stored statuses to "none"
// so API responses always satisfy the OpenAPI ThumbStatus enum.
func NormalizeThumbStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "none", "pending", "ready", "failed", "unavailable":
		return strings.TrimSpace(status)
	default:
		return "none"
	}
}

// ThumbURLFor returns the signed thumbnail URL only when status is ready.
func ThumbURLFor(status, mediaID string) *string {
	if NormalizeThumbStatus(status) != "ready" || strings.TrimSpace(mediaID) == "" {
		return nil
	}
	u := MediaThumbURL(mediaID)
	if u == "" {
		return nil
	}
	return &u
}

// MediaURLTTLSeconds returns the configured proxy URL lifetime.
func MediaURLTTLSeconds() int {
	s := activeMediaSigner.Load()
	if s == nil {
		return 900
	}
	return s.TTLSeconds()
}
