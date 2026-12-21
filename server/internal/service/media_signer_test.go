package service

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
)

func newTestSigner() *MediaURLSigner {
	s := NewMediaURLSigner(config.Config{MediaSigningSecret: "test-media-secret"})
	s.now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	return s
}

func assertAppError(t *testing.T, err error, status int, code string) {
	t.Helper()
	var ae *domain.AppError
	if !errors.As(err, &ae) {
		t.Fatalf("err = %v, want AppError %d %s", err, status, code)
	}
	if ae.HTTPStatus != status || ae.Code != code {
		t.Fatalf("err = %d %s, want %d %s", ae.HTTPStatus, ae.Code, status, code)
	}
}

// V1.4 §5.4: signature compatibility matrix. Legacy mediaId:exp payloads stay
// valid for originals; thumb requires mediaId:exp:thumb; an explicit
// variant=original also accepts the :original payload; anything else is 422.
func TestMediaSignerVariantCompatibility(t *testing.T) {
	s := newTestSigner()
	id := "11111111-1111-1111-1111-111111111111"
	exp := time.Unix(1_700_000_000, 0).Add(time.Hour).Unix()

	legacySig := s.sign(id, exp, "")
	thumbSig := s.sign(id, exp, "thumb")
	originalSig := s.sign(id, exp, "original")

	cases := []struct {
		name    string
		sig     string
		variant string
		wantErr bool
	}{
		{"legacy no variant", legacySig, "", false},
		{"legacy explicit original", legacySig, "original", false},
		{"original payload explicit original", originalSig, "original", false},
		{"original payload no variant", originalSig, "", true},
		{"thumb payload thumb", thumbSig, "thumb", false},
		{"thumb payload no variant", thumbSig, "", true},
		{"thumb payload original", thumbSig, "original", true},
		{"legacy payload thumb", legacySig, "thumb", true},
		{"case-insensitive thumb", thumbSig, " Thumb ", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := s.Verify(id, tc.sig, exp, tc.variant)
			if tc.wantErr {
				assertAppError(t, err, http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid)
			} else if err != nil {
				t.Fatalf("Verify() = %v, want nil", err)
			}
		})
	}

	// Single-character tampering on mediaId, exp, and sig must all be rejected (V1.4 §12.2.4).
	tamperedID := "11111111-1111-1111-1111-111111111112"
	assertAppError(t, s.Verify(tamperedID, thumbSig, exp, "thumb"), http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid)
	assertAppError(t, s.Verify(id, thumbSig, exp+1, "thumb"), http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid)
	flippedChar := "A"
	if thumbSig[0] == 'A' {
		flippedChar = "B"
	}
	tamperedSig := flippedChar + thumbSig[1:]
	assertAppError(t, s.Verify(id, tamperedSig, exp, "thumb"), http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid)
}

func TestMediaSignerUnknownVariantAndExpiry(t *testing.T) {
	s := newTestSigner()
	id := "22222222-2222-2222-2222-222222222222"
	exp := time.Unix(1_700_000_000, 0).Add(time.Hour).Unix()

	err := s.Verify(id, s.sign(id, exp, ""), exp, "large")
	assertAppError(t, err, http.StatusUnprocessableEntity, domain.ErrCodeInvalidArgument)

	past := time.Unix(1_700_000_000, 0).Add(-time.Minute).Unix()
	err = s.Verify(id, s.sign(id, past, "thumb"), past, "thumb")
	assertAppError(t, err, http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid)
}

func TestMediaSignerURLWithVariantRoundTrip(t *testing.T) {
	s := newTestSigner()
	id := "33333333-3333-3333-3333-333333333333"

	legacy := s.URL(id)
	if legacy == "" || strings.Contains(legacy, "variant=") {
		t.Fatalf("legacy URL = %q, want no variant param", legacy)
	}
	thumb := s.URLWithVariant(id, "thumb")
	if !strings.Contains(thumb, "&variant=thumb") {
		t.Fatalf("thumb URL = %q, want variant=thumb", thumb)
	}
	// URLWithVariant("original") must stay on the legacy shape.
	orig := s.URLWithVariant(id, "original")
	if strings.Contains(orig, "variant=") {
		t.Fatalf("original URL = %q, want no variant param", orig)
	}
}
