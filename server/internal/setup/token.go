package setup

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

// TokenTTL is the documented 24-hour setup token lifetime.
const TokenTTL = 24 * time.Hour

type tokenFile struct {
	Hash      string    `json:"hash"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TokenStore persists only the SHA-256 hash of the one-time setup token.
type TokenStore struct {
	path string
	now  func() time.Time
}

// NewTokenStore creates a store at <data_dir>/setup.hash.
func NewTokenStore(dataDir string) *TokenStore {
	return &TokenStore{path: filepath.Join(dataDir, "setup.hash"), now: time.Now}
}

// SetClock overrides the clock in tests.
func (s *TokenStore) SetClock(now func() time.Time) { s.now = now }

// Ensure makes sure a valid token hash exists. It returns the plaintext token
// only when this call generated it (or SETUP_TOKEN supplied a new one).
func (s *TokenStore) Ensure() (plaintext string, expiresAt time.Time, generated bool, err error) {
	envToken := strings.TrimSpace(os.Getenv("SETUP_TOKEN"))
	if envToken != "" {
		if len(envToken) < 16 || len(envToken) > 128 {
			return "", time.Time{}, false, fmt.Errorf("SETUP_TOKEN must be 16-128 characters")
		}
		existing, readErr := s.read()
		if readErr == nil && existing.Hash == hashToken(envToken) && time.Now().Before(existing.ExpiresAt) {
			return "", existing.ExpiresAt, false, nil
		}
		expires := s.now().UTC().Add(TokenTTL)
		if err := s.write(envToken, expires); err != nil {
			return "", time.Time{}, false, err
		}
		return envToken, expires, true, nil
	}

	existing, readErr := s.read()
	if readErr == nil && s.now().UTC().Before(existing.ExpiresAt) {
		return "", existing.ExpiresAt, false, nil
	}
	token, randomErr := randomToken()
	if randomErr != nil {
		return "", time.Time{}, false, randomErr
	}
	expires := s.now().UTC().Add(TokenTTL)
	if err := s.write(token, expires); err != nil {
		return "", time.Time{}, false, err
	}
	return token, expires, true, nil
}

// Verify checks a candidate token and maps failures to the documented codes.
func (s *TokenStore) Verify(candidate string) (time.Time, error) {
	record, err := s.read()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return time.Time{}, domain.NewAppError(http.StatusUnauthorized, domain.ErrCodeSetupTokenInvalid, "设置令牌无效，请查看宿主机启动日志或 SETUP_TOKEN")
		}
		return time.Time{}, domain.ErrInternal("读取设置令牌失败")
	}
	if s.now().UTC().After(record.ExpiresAt) {
		return time.Time{}, domain.NewAppError(http.StatusUnauthorized, domain.ErrCodeSetupTokenExpired, "设置令牌已过期，请重启服务生成新令牌",
			map[string]any{"expired_at": record.ExpiresAt.UTC().Format(time.RFC3339)})
	}
	if candidate == "" || subtle.ConstantTimeCompare([]byte(hashToken(strings.TrimSpace(candidate))), []byte(record.Hash)) != 1 {
		return time.Time{}, domain.NewAppError(http.StatusUnauthorized, domain.ErrCodeSetupTokenInvalid, "设置令牌无效")
	}
	return record.ExpiresAt, nil
}

// ExpiresAt returns the stored expiry, if any.
func (s *TokenStore) ExpiresAt() *time.Time {
	record, err := s.read()
	if err != nil {
		return nil
	}
	t := record.ExpiresAt.UTC()
	return &t
}

// Configured reports whether a setup.hash file exists.
func (s *TokenStore) Configured() bool {
	_, err := os.Stat(s.path)
	return err == nil
}

// Consume removes the token file after a successful apply.
func (s *TokenStore) Consume() error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *TokenStore) read() (tokenFile, error) {
	var record tokenFile
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return record, fmt.Errorf("parse setup.hash: %w", err)
	}
	return record, nil
}

func (s *TokenStore) write(plaintext string, expires time.Time) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	record := tokenFile{Hash: hashToken(plaintext), CreatedAt: s.now().UTC(), ExpiresAt: expires.UTC()}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
