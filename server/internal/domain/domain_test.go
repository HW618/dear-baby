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
	pngCode, pngURL, err := GeneratePNGCaptcha()
	if err != nil || len(pngCode) != 4 || !strings.HasPrefix(pngURL, "data:image/png;base64,") {
		t.Fatalf("png captcha gen failed: code=%q err=%v", pngCode, err)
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
	loc := LoadLocation(DefaultTimeZone)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, loc)
	bday := time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC)
	months, label := CalcBabyAge(bday, now)
	if months != 3 || label != "3个月12天" {
		t.Fatalf("unexpected age: %d %q", months, label)
	}

	// End-of-month clamping regression tests (2026-01-31 birthday)
	jan31 := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		now        time.Time
		wantMonths int
		wantLabel  string
	}{
		{time.Date(2026, 2, 28, 12, 0, 0, 0, loc), 1, "1个月"},
		{time.Date(2026, 3, 1, 12, 0, 0, 0, loc), 1, "1个月1天"},
		{time.Date(2026, 3, 30, 12, 0, 0, 0, loc), 1, "1个月30天"},
		{time.Date(2026, 3, 31, 12, 0, 0, 0, loc), 2, "2个月"},
		{time.Date(2026, 4, 30, 12, 0, 0, 0, loc), 3, "3个月"},
		{time.Date(2026, 5, 1, 12, 0, 0, 0, loc), 3, "3个月1天"},
	}
	for _, tc := range cases {
		m, lbl := CalcBabyAge(jan31, tc.now)
		if m != tc.wantMonths || lbl != tc.wantLabel {
			t.Fatalf("jan31 at %s: got (%d, %q), want (%d, %q)", tc.now.Format("2006-01-02"), m, lbl, tc.wantMonths, tc.wantLabel)
		}
	}

	// Leap-day birthday (2024-02-29)
	feb29 := time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC)
	if m, lbl := CalcBabyAge(feb29, time.Date(2025, 2, 28, 12, 0, 0, 0, loc)); m != 12 || lbl != "1岁" {
		t.Fatalf("leap day 1y: got (%d, %q)", m, lbl)
	}
	if m, lbl := CalcBabyAge(feb29, time.Date(2025, 3, 1, 12, 0, 0, 0, loc)); m != 12 || lbl != "1岁1天" {
		t.Fatalf("leap day 1y1d: got (%d, %q)", m, lbl)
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

func TestCustomFamilyCodeAndSiteSettingsValidation(t *testing.T) {
	valid := []string{"100001", "lin_home", "Lin_Family_2026", "a12345", "a_123456789012345678"}
	for _, raw := range valid {
		norm, reason, msg := ValidateFamilyCode(raw)
		if reason != "" || norm != strings.ToLower(strings.TrimSpace(raw)) {
			t.Fatalf("expected valid family code %q, got norm=%q reason=%q msg=%q", raw, norm, reason, msg)
		}
	}

	invalid := []struct {
		raw    string
		reason string
	}{
		{"abc12", "INVALID_FORMAT"},
		{"______", "INVALID_FORMAT"},
		{"a12345678901234567890", "INVALID_FORMAT"},
		{"lin-home", "INVALID_FORMAT"},
		{"admin", "INVALID_FORMAT"}, // 5 chars
		{"system", "RESERVED"},
		{"dearbaby", "RESERVED"},
		{"admin_home", "RESERVED"},
	}
	for _, tc := range invalid {
		_, reason, _ := ValidateFamilyCode(tc.raw)
		if reason != tc.reason {
			t.Fatalf("raw=%q expected reason %q, got %q", tc.raw, tc.reason, reason)
		}
	}

	cands := BuildFamilyCodeCandidates("lin_home", 6)
	if len(cands) != 6 {
		t.Fatalf("expected 6 candidates, got %d", len(cands))
	}
	for _, c := range cands {
		if _, reason, _ := ValidateFamilyCode(c); reason != "" {
			t.Fatalf("generated invalid candidate %q: %s", c, reason)
		}
	}

	if got, err := NormalizeAdminPath("/Ops-Portal/"); err != nil || got != "/ops-portal" {
		t.Fatalf("expected /ops-portal, got %q err=%v", got, err)
	}
	for _, bad := range []string{"/", "/api", "/api/v1", "/invite", "/join", "/static", "/bad path"} {
		if _, err := NormalizeAdminPath(bad); err == nil {
			t.Fatalf("expected NormalizeAdminPath(%q) to fail", bad)
		}
	}
	if _, err := ValidateOptionalURL("javascript:alert(1)"); err == nil {
		t.Fatalf("expected javascript URL to be rejected")
	}
	if got, err := ValidateOptionalURL("https://example.com/app.apk"); err != nil || got != "https://example.com/app.apk" {
		t.Fatalf("expected valid https URL, got %q err=%v", got, err)
	}
}

func TestLoadLocationStrictWithFixedOffsets(t *testing.T) {
	for _, validTZ := range []string{"", "Asia/Shanghai", "UTC", "Etc/GMT", "Etc/GMT-8", "+05:30", "-03:30", "UTC+05:30"} {
		loc, err := LoadLocationStrict(validTZ)
		if err != nil || loc == nil {
			t.Fatalf("expected valid timezone %q, got loc=%v err=%v", validTZ, loc, err)
		}
	}
	for _, badTZ := range []string{"Mars/Base", "+15:00", "-13:00", "+05:99", "CST"} {
		if _, err := LoadLocationStrict(badTZ); err == nil {
			t.Fatalf("expected LoadLocationStrict(%q) to fail", badTZ)
		}
	}
}

func TestHasPermission(t *testing.T) {
	if !HasPermission(AdminRolePlatformSuper, PermFamilyPurge) {
		t.Fatal("platform_super should have family.purge")
	}
	if HasPermission(AdminRoleOps, PermFamilyPurge) {
		t.Fatal("ops must not have family.purge")
	}
	if !HasPermission(AdminRoleOps, PermOpsApprove) {
		t.Fatal("ops should have ops.approve")
	}
	if HasPermission(AdminRoleSupport, PermOpsApprove) {
		t.Fatal("support must not have ops.approve")
	}
}

func TestValidateAdminPassword(t *testing.T) {
	if err := ValidateAdminPassword("short", "a@example.com"); err == nil {
		t.Fatal("expected short password rejection")
	}
	if err := ValidateAdminPassword("dearbaby2026", "a@example.com"); err == nil {
		t.Fatal("expected common password rejection")
	}
	if err := ValidateAdminPassword("AliceStrongPass!2026", "alice@example.com"); err == nil {
		t.Fatal("expected email-derived password rejection")
	}
	if err := ValidateAdminPassword("V7!kQ2#pL9@xN4", "a@example.com"); err != nil {
		t.Fatalf("expected strong password accepted, got %v", err)
	}
}
