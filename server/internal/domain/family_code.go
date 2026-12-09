package domain

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
)

var (
	customFamilyCodeRe     = regexp.MustCompile(`^[a-z0-9_]{6,20}$`)
	hasAlphanumericCodeRe  = regexp.MustCompile(`[a-z0-9]`)
	familyCodeReservedList = map[string]struct{}{
		"admin":         {},
		"administrator": {},
		"system":        {},
		"root":          {},
		"superuser":     {},
		"platform":      {},
		"official":      {},
		"support":       {},
		"service":       {},
		"public":        {},
		"private":       {},
		"invite":        {},
		"static":        {},
		"healthz":       {},
		"readyz":        {},
		"well_known":    {},
		"api_v1":        {},
		"dearbaby":      {},
		"dear_baby":     {},
		"qinqin":        {},
		"qinqinbaby":    {},
		"qinqin_baby":   {},
	}
)

// NormalizeFamilyCode trims whitespace and normalizes custom family_code to lowercase.
func NormalizeFamilyCode(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateFamilyCode checks format (6..20 chars of [a-z0-9_], at least 1 alphanumeric)
// and reserved word restrictions. Returns (normalized, reasonCode, errorMessage).
func ValidateFamilyCode(raw string) (string, string, string) {
	norm := NormalizeFamilyCode(raw)
	if !customFamilyCodeRe.MatchString(norm) || !hasAlphanumericCodeRe.MatchString(norm) {
		return norm, "INVALID_FORMAT", "家庭 ID 须为 6–20 位字母、数字或下划线组合，且至少包含 1 个字母或数字"
	}
	if IsReservedFamilyCode(norm) {
		return norm, "RESERVED", "该家庭 ID 为系统保留词，请更换其他组合"
	}
	return norm, "", ""
}

// IsReservedFamilyCode reports whether a normalized family code is reserved.
func IsReservedFamilyCode(norm string) bool {
	if _, ok := familyCodeReservedList[norm]; ok {
		return true
	}
	for _, prefix := range []string{"admin_", "system_", "official_", "dearbaby_"} {
		if strings.HasPrefix(norm, prefix) {
			return true
		}
	}
	return false
}

// BuildFamilyCodeCandidates generates an ordered pool of valid candidate family IDs
// derived from raw input so the repository can filter out taken codes and pick 3.
func BuildFamilyCodeCandidates(raw string, poolSize int) []string {
	if poolSize <= 0 {
		poolSize = 24
	}
	norm := NormalizeFamilyCode(raw)
	var b strings.Builder
	for _, r := range norm {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	base := strings.Trim(b.String(), "_")
	if len(base) < 3 || IsReservedFamilyCode(base) {
		base = "baby_home"
	}

	trimBase := func(maxLen int) string {
		if len(base) <= maxLen {
			return base
		}
		trimmed := strings.TrimRight(base[:maxLen], "_")
		if len(trimmed) < 3 {
			return "baby_home"
		}
		return trimmed
	}

	seen := make(map[string]struct{}, poolSize)
	out := make([]string, 0, poolSize)
	add := func(cand string) {
		if len(out) >= poolSize {
			return
		}
		cand = NormalizeFamilyCode(cand)
		if _, reason, _ := ValidateFamilyCode(cand); reason != "" {
			return
		}
		if _, dup := seen[cand]; dup {
			return
		}
		seen[cand] = struct{}{}
		out = append(out, cand)
	}

	// Deterministic friendly suffixes first, then varied numeric suffixes.
	suffixes := []string{"_26", "_88", "_home", "_baby", "_01", "_2026", "_66", "_99"}
	for _, sfx := range suffixes {
		maxBase := 20 - len(sfx)
		add(trimBase(maxBase) + sfx)
	}
	for len(out) < poolSize {
		n := 100 + rand.Intn(8900)
		sfx := fmt.Sprintf("_%d", n)
		add(trimBase(20-len(sfx)) + sfx)
	}
	return out
}
