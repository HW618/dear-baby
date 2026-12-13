package setup

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

func TestTokenEnsureVerifyAndExpiry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SETUP_TOKEN", "")
	store := NewTokenStore(dir)
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return now })

	token, expires, generated, err := store.Ensure()
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !generated || len(token) < 16 {
		t.Fatalf("expected generated token, got %q", token)
	}
	if !expires.Equal(now.Add(TokenTTL)) {
		t.Fatalf("unexpected expiry %v", expires)
	}
	if _, err := store.Verify(token); err != nil {
		t.Fatalf("Verify valid token: %v", err)
	}
	if _, err := store.Verify("wrong-token-value-000"); err == nil {
		t.Fatalf("expected invalid token error")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeSetupTokenInvalid {
			t.Fatalf("unexpected error code: %v", err)
		}
	}

	now = now.Add(TokenTTL + time.Minute)
	if _, err := store.Verify(token); err == nil {
		t.Fatalf("expected expired token error")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeSetupTokenExpired {
			t.Fatalf("unexpected error code: %v", err)
		}
	}
}

func TestTokenEnvOverrideAndConsume(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SETUP_TOKEN", "operator-provided-token-1234")
	store := NewTokenStore(dir)
	token, _, generated, err := store.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if !generated || token != "operator-provided-token-1234" {
		t.Fatalf("env token not used: %q %v", token, generated)
	}
	if _, err := store.Verify(token); err != nil {
		t.Fatalf("Verify env token: %v", err)
	}
	if err := store.Consume(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Verify(token); err == nil {
		t.Fatalf("expected token missing after consume")
	}
	if _, err := os.Stat(dir + "/setup.hash"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup.hash should be removed")
	}
}
