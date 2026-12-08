package domain

import (
	"strings"
	"testing"
	"time"
)

func TestGenerateFamilyCodeBijection(t *testing.T) {
	seen := make(map[string]int64, 5000)
	for seq := int64(1); seq <= 5000; seq++ {
		code, err := GenerateFamilyCode(seq, "test-feistel-secret")
		if err != nil {
			t.Fatalf("seq=%d failed: %v", seq, err)
		}
		if len(code) != 6 || code[0] < '1' || code[0] > '9' {
			t.Fatalf("invalid family code %q", code)
		}
		if prev, dup := seen[code]; dup {
			t.Fatalf("collision on %q between seq %d and %d", code, prev, seq)
		}
		seen[code] = seq
	}
}

func TestArgon2idAndCryptoHelpers(t *testing.T) {
	hash, err := HashPassword("dearbaby2026")
	if err != nil {
		t.Fatalf("hash password failed: %v", err)
	}
	if !VerifyPassword(hash, "dearbaby2026") {
		t.Fatalf("expected password verify to succeed")
	}
	if VerifyPassword(hash, "wrong-pass") {
		t.Fatalf("expected wrong password to fail")
	}

	enc, err := EncryptString("32-byte-secret-key-for-testing!!", "JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	dec, err := DecryptString("32-byte-secret-key-for-testing!!", enc)
	if err != nil || dec != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("decrypt mismatch: got %q err=%v", dec, err)
	}

	secret, uri, err := GenerateTOTPSecret("DearBaby", "ops@dearbaby.cn")
	if err != nil || secret == "" || !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("totp gen failed: secret=%q uri=%q err=%v", secret, uri, err)
	}

	code, dataURL, err := GenerateSVGCaptcha()
	if err != nil || len(code) != 4 || !strings.HasPrefix(dataURL, "data:image/svg+xml;base64,") {
		t.Fatalf("captcha gen failed: code=%q err=%v", code, err)
	}

	if got := ExtractTokenFromInput("https://dearbaby.app/invite/INV-123456"); got != "INV-123456" {
		t.Fatalf("extract from URL failed: got %q", got)
	}
	if got := ExtractTokenFromInput("请打开亲亲宝贝，口令：INV-ABCDEF"); got != "INV-ABCDEF" {
		t.Fatalf("extract from copy text failed: got %q", got)
	}
	if got := MaskRecipient("email", "mom@example.com"); got != "mo***@example.com" {
		t.Fatalf("mask email mismatch: %q", got)
	}
}

func TestValidateAndNormalizeCarePayload(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	// Valid formula
	res, err := ValidateAndNormalizeCarePayload(SubTypeFormula, map[string]any{
		"amount_ml": 120,
		"brand":     "爱他美",
	}, now)
	if err != nil || res["amount_ml"] != 120 {
		t.Fatalf("formula failed: %v %+v", err, res)
	}

	// Unknown property rejected (additionalProperties: false)
	if _, err := ValidateAndNormalizeCarePayload(SubTypeBottle, map[string]any{
		"amount_ml": 90,
		"extra":     1,
	}, now); err == nil {
		t.Fatalf("expected unknown field error")
	}

	// Food first try sets 72h allergy_watch_until
	food, err := ValidateAndNormalizeCarePayload(SubTypeFood, map[string]any{
		"food_type":    "solid",
		"food_name":    "米糊",
		"is_first_try": true,
	}, now)
	if err != nil {
		t.Fatalf("food failed: %v", err)
	}
	if food["allergy_watch_until"] != now.Add(72*time.Hour).Format(time.RFC3339) {
		t.Fatalf("expected 72h watch until, got %v", food["allergy_watch_until"])
	}

	// Abnormal stool color marks is_abnormal_color=true
	poop, err := ValidateAndNormalizeCarePayload(SubTypePoop, map[string]any{
		"poop_amount": "medium",
		"stool_color": "gray_white",
		"consistency": []string{"soft"},
	}, now)
	if err != nil || poop["is_abnormal_color"] != true {
		t.Fatalf("expected abnormal color true, got %+v err=%v", poop, err)
	}

	// Skin fixed vs custom
	skinFixed, err := ValidateAndNormalizeCarePayload(SubTypeSkin, map[string]any{"skin_status": "红疹"}, now)
	if err != nil || skinFixed["is_custom"] != false {
		t.Fatalf("expected fixed skin is_custom=false, got %+v err=%v", skinFixed, err)
	}
	skinCustom, err := ValidateAndNormalizeCarePayload(SubTypeSkin, map[string]any{"skin_status": "脸颊轻微起皮"}, now)
	if err != nil || skinCustom["is_custom"] != true {
		t.Fatalf("expected custom skin is_custom=true, got %+v err=%v", skinCustom, err)
	}
}

func TestTimeCalcAndCSVSanitize(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, LoadLocation(DefaultTimeZone))
	bday := time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC)
	months, label := CalcBabyAge(bday, now)
	if months != 3 || label != "3个月12天" {
		t.Fatalf("unexpected age: %d %q", months, label)
	}

	if SanitizeCSVCell("=cmd|'/C calc'!A0") != "'=cmd|'/C calc'!A0" {
		t.Fatalf("expected formula prefix guard")
	}
	if SanitizeCSVCell("+123") != "'+123" || SanitizeCSVCell("-123") != "'-123" || SanitizeCSVCell("@SUM(A1)") != "'@SUM(A1)" {
		t.Fatalf("expected +-@ formula prefix guard")
	}
	if SanitizeCSVCell("normal") != "normal" {
		t.Fatalf("normal string should remain unchanged")
	}
}
