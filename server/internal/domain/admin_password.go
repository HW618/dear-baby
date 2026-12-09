package domain

import (
	"strings"
	"unicode/utf8"
)

var commonAdminPasswords = map[string]struct{}{
	"password1234": {}, "123456789012": {}, "qwerty123456": {},
	"admin1234567": {}, "dearbaby2026": {}, "qinqinbaby2026": {},
	"111111111111": {}, "000000000000": {}, "abc123456789": {},
	"Password1234!": {}, "Admin@123456": {}, "qwertyuiop12": {},
}

// ValidateAdminPassword enforces the platform admin password policy:
// 12–64 characters, not a known common password, and not derived from the
// login email local part.
func ValidateAdminPassword(password, email string) error {
	n := utf8.RuneCountInString(password)
	if n < 12 || n > 64 {
		return ErrValidation("管理员密码长度需在 12–64 个字符之间")
	}
	lower := strings.ToLower(password)
	if _, bad := commonAdminPasswords[lower]; bad {
		return ErrValidation("密码过于常见，请更换")
	}
	local := strings.ToLower(strings.SplitN(strings.TrimSpace(email), "@", 2)[0])
	if local != "" && strings.Contains(lower, local) {
		return ErrValidation("密码不能包含邮箱账号名")
	}
	return nil
}
