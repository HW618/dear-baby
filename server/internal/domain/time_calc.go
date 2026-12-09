package domain

import (
	"fmt"
	"strings"
	"time"
)

// LoadLocation loads the requested IANA timezone or falls back to Asia/Shanghai.
func LoadLocation(tz string) *time.Location {
	if strings.TrimSpace(tz) == "" {
		tz = DefaultTimeZone
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc, err = time.LoadLocation(DefaultTimeZone)
		if err != nil {
			return time.FixedZone("CST", 8*3600)
		}
	}
	return loc
}

// LoadLocationStrict loads a valid IANA timezone (defaulting to Asia/Shanghai when empty)
// and rejects unrecognized timezones such as "Mars/Base".
func LoadLocationStrict(tz string) (*time.Location, error) {
	trimmed := strings.TrimSpace(tz)
	if trimmed == "" {
		return LoadLocation(DefaultTimeZone), nil
	}
	loc, err := time.LoadLocation(trimmed)
	if err != nil {
		return nil, ErrUnprocessable("无效的 IANA 时区: " + trimmed)
	}
	return loc, nil
}

// ParseDayWindow parses an optional YYYY-MM-DD date in tz (defaulting to today in tz)
// and returns (normalizedDateStr, isToday, dayStartUTC, dayEndUTC).
func ParseDayWindow(dateStr, tz string, now time.Time) (string, bool, time.Time, time.Time, error) {
	loc, err := LoadLocationStrict(tz)
	if err != nil {
		return "", false, time.Time{}, time.Time{}, err
	}
	localNow := now.In(loc)
	todayStr := localNow.Format("2006-01-02")

	targetStr := strings.TrimSpace(dateStr)
	if targetStr == "" {
		targetStr = todayStr
	}
	parsed, err := time.ParseInLocation("2006-01-02", targetStr, loc)
	if err != nil {
		return "", false, time.Time{}, time.Time{}, ErrBadRequest("invalid date format, expected YYYY-MM-DD")
	}
	start := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	return targetStr, targetStr == todayStr, start.UTC(), end.UTC(), nil
}

// CalcBabyAge computes complete months and human-friendly Chinese age label.
func CalcBabyAge(birthday time.Time, now time.Time) (int, string) {
	loc := LoadLocation(DefaultTimeZone)
	bLocal := time.Date(birthday.Year(), birthday.Month(), birthday.Day(), 0, 0, 0, 0, loc)
	nLocal := now.In(loc)
	today := time.Date(nLocal.Year(), nLocal.Month(), nLocal.Day(), 0, 0, 0, 0, loc)

	if today.Before(bLocal) {
		return 0, "未出生"
	}

	months := (today.Year()-bLocal.Year())*12 + int(today.Month()-bLocal.Month())
	anniv := clampedMonthAnniversary(bLocal, months)
	if today.Before(anniv) {
		months--
		anniv = clampedMonthAnniversary(bLocal, months)
	}
	if months < 0 {
		months = 0
		anniv = bLocal
	}

	todayUTC := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	annivUTC := time.Date(anniv.Year(), anniv.Month(), anniv.Day(), 0, 0, 0, 0, time.UTC)
	days := int(todayUTC.Sub(annivUTC) / (24 * time.Hour))
	if days < 0 {
		days = 0
	}

	if months == 0 {
		return 0, fmt.Sprintf("出生第%d天", days+1)
	}
	if months >= 12 {
		years := months / 12
		remMonths := months % 12
		if remMonths == 0 && days == 0 {
			return months, fmt.Sprintf("%d岁", years)
		}
		if remMonths == 0 {
			return months, fmt.Sprintf("%d岁%d天", years, days)
		}
		return months, fmt.Sprintf("%d岁%d个月", years, remMonths)
	}
	if days == 0 {
		return months, fmt.Sprintf("%d个月", months)
	}
	return months, fmt.Sprintf("%d个月%d天", months, days)
}

func clampedMonthAnniversary(bLocal time.Time, addMonths int) time.Time {
	if addMonths <= 0 {
		return bLocal
	}
	totalMonths := bLocal.Year()*12 + int(bLocal.Month()-1) + addMonths
	y := totalMonths / 12
	m := time.Month(totalMonths%12 + 1)
	d := bLocal.Day()
	if maxD := daysInMonth(y, m); d > maxD {
		d = maxD
	}
	return time.Date(y, m, d, 0, 0, 0, 0, bLocal.Location())
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// VaccineDisplayStatus computes dynamic display_status for a vaccine record.
func VaccineDisplayStatus(status string, scheduledDate time.Time, now time.Time) string {
	if status == VaccineStatusPending {
		loc := LoadLocation(DefaultTimeZone)
		todayStr := now.In(loc).Format("2006-01-02")
		schedStr := scheduledDate.Format("2006-01-02")
		if schedStr < todayStr {
			return VaccineDisplayOverdue
		}
	}
	return status
}

// MemberStatusLabel computes member status_label matching OpenAPI enum (online/offline/pending/disabled).
func MemberStatusLabel(isActive bool, lastActiveAt *time.Time, now time.Time) string {
	if !isActive {
		return "disabled"
	}
	if lastActiveAt == nil {
		return "pending"
	}
	if now.Sub(*lastActiveAt) <= 15*time.Minute {
		return "online"
	}
	return "offline"
}

// RegInviteDisplayStatus computes display_status for a registration invite.
func RegInviteDisplayStatus(state string, usedCount, maxUses int, expiresAt, now time.Time) string {
	if state == "revoked" {
		return "revoked"
	}
	if usedCount >= maxUses {
		return "exhausted"
	}
	if !expiresAt.After(now) {
		return "expired"
	}
	return "active"
}

// MemberInviteStatus computes status for an invite_tokens row.
func MemberInviteStatus(usedAt *time.Time, isRevoked bool, expiresAt, now time.Time) string {
	if usedAt != nil {
		return "used"
	}
	if isRevoked {
		return "revoked"
	}
	if !expiresAt.After(now) {
		return "expired"
	}
	return "unused"
}

// SanitizeCSVCell prevents spreadsheet formula injection (API-SPEC.md §4.6).
func SanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}
