package domain

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// parseFixedOffsetLocation parses fixed UTC offset strings such as "+05:30",
// "-03:30", "UTC+08:00", or "UTC-05:00" for fractional-hour timezones.
func parseFixedOffsetLocation(tz string) (*time.Location, bool) {
	s := strings.TrimSpace(tz)
	if strings.HasPrefix(s, "UTC") && len(s) > 3 {
		s = s[3:]
	}
	if len(s) != 6 || (s[0] != '+' && s[0] != '-') || s[3] != ':' {
		return nil, false
	}
	hh, errH := strconv.Atoi(s[1:3])
	mm, errM := strconv.Atoi(s[4:6])
	if errH != nil || errM != nil || hh < 0 || hh > 14 || mm < 0 || mm >= 60 {
		return nil, false
	}
	totalMinutes := hh*60 + mm
	if s[0] == '-' {
		totalMinutes = -totalMinutes
	}
	if totalMinutes < -12*60 || totalMinutes > 14*60 {
		return nil, false
	}
	return time.FixedZone("UTC"+s, totalMinutes*60), true
}

// locationCache memoizes successful IANA loads. time.LoadLocation re-reads
// and re-parses the tzdata file on every call, and callers invoke it once
// per record; *time.Location values are immutable and safe to share.
var locationCache sync.Map // string -> *time.Location

func loadLocationCached(name string) (*time.Location, error) {
	if cached, ok := locationCache.Load(name); ok {
		return cached.(*time.Location), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	actual, _ := locationCache.LoadOrStore(name, loc)
	return actual.(*time.Location), nil
}

// LoadLocation loads the requested IANA timezone or falls back to Asia/Shanghai.
func LoadLocation(tz string) *time.Location {
	trimmed := strings.TrimSpace(tz)
	if trimmed == "" {
		trimmed = DefaultTimeZone
	}
	if loc, ok := parseFixedOffsetLocation(trimmed); ok {
		return loc
	}
	loc, err := loadLocationCached(trimmed)
	if err != nil {
		loc, err = loadLocationCached(DefaultTimeZone)
		if err != nil {
			return time.FixedZone("CST", 8*3600)
		}
	}
	return loc
}

// LoadLocationStrict loads a valid IANA timezone or fixed UTC offset (defaulting to
// Asia/Shanghai when empty) and rejects unrecognized timezones such as "Mars/Base".
func LoadLocationStrict(tz string) (*time.Location, error) {
	trimmed := strings.TrimSpace(tz)
	if trimmed == "" {
		return LoadLocation(DefaultTimeZone), nil
	}
	if loc, ok := parseFixedOffsetLocation(trimmed); ok {
		return loc, nil
	}
	loc, err := loadLocationCached(trimmed)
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
