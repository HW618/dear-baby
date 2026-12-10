package domain

import (
	"regexp"
	"strings"
)

var (
	adminPathRe      = regexp.MustCompile(`^/[a-z0-9_-]+(?:/[a-z0-9_-]+)*$`)
	reservedWebRoots = map[string]struct{}{
		"api":         {},
		"invite":      {},
		"join":        {},
		"reset":       {},
		"static":      {},
		".well-known": {},
		"healthz":     {},
		"readyz":      {},
		"favicon.ico": {},
		"robots.txt":  {},
	}
)

// NormalizeAdminPath validates and normalizes a custom admin portal base path (e.g. "/admin", "/ops-portal").
func NormalizeAdminPath(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		return "", ErrValidation("管理端路径不能为空")
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if len(p) < 2 || len(p) > 32 {
		return "", ErrValidation("管理端路径长度需在 2–32 个字符之间")
	}
	if !adminPathRe.MatchString(p) {
		return "", ErrValidation("管理端路径仅支持小写字母、数字、下划线、短横线与斜杠（如 /ops-portal）")
	}
	firstSeg := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 2)[0]
	if _, reserved := reservedWebRoots[firstSeg]; reserved {
		return "", ErrValidation("该路径与系统保留路由冲突，请更换其他路径")
	}
	return p, nil
}

// ValidateOptionalURL checks that an optional download URL is empty or uses http(s) / root-relative path.
func ValidateOptionalURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if len(s) > 500 {
		return "", ErrValidation("下载链接长度不能超过 500 个字符")
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") || strings.HasPrefix(s, "/") {
		return s, nil
	}
	return "", ErrValidation("下载链接须以 https://、http:// 或 / 开头")
}
