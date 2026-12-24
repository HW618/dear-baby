package domain

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Sentinel categories for backup path validation failures. The service layer
// maps ErrBackupPathOverlap to BACKUP_PATH_OVERLAP and everything else to
// BACKUP_PATH_INVALID.
var (
	ErrBackupPathInvalid = errors.New("backup path invalid")
	ErrBackupPathOverlap = errors.New("backup path overlap")
)

// V1.5 backup destination types (design §4.1).
const (
	BackupDestinationLocalMount = "local_mount"
	BackupDestinationWebDAV     = "webdav"
)

// NormalizeStorePath applies the unified backup-path normalization (§4.1.3):
// trim whitespace and trailing slashes, reject empty values and any ".."
// traversal segment. The root "/" survives normalization so callers can
// reject it explicitly where a subdirectory is required.
func NormalizeStorePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", fmt.Errorf("path is required")
	}
	if strings.ContainsRune(p, 0) {
		return "", fmt.Errorf("path contains NUL")
	}
	// WebDAV sub-paths and POSIX local paths both use forward slashes.
	p = strings.ReplaceAll(p, "\\", "/")
	for p != "/" && strings.HasSuffix(p, "/") {
		p = p[:len(p)-1]
	}
	if p == "" {
		return "", fmt.Errorf("path is required")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path must not contain .. segments")
		}
	}
	return path.Clean(p), nil
}

// HasDotDotSegment reports whether any path segment is "..".
func HasDotDotSegment(raw string) bool {
	for _, seg := range strings.Split(strings.ReplaceAll(raw, "\\", "/"), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

// PathsOverlap reports whether two normalized slash paths are equal or one
// contains the other (segment-aware, so /a/b does not overlap /a/bc).
func PathsOverlap(a, b string) bool {
	a = strings.TrimSuffix(strings.TrimSpace(a), "/")
	b = strings.TrimSuffix(strings.TrimSpace(b), "/")
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// ValidateBackupDestPaths validates the independent database/config and
// media save paths for a destination type (§4.1.3). dataDir is DATA_DIR;
// extraProtected lists additional absolute roots that local paths must not
// overlap (e.g. the configured local media root when it differs).
func ValidateBackupDestPaths(destinationType, dbConfigPath, mediaPath, dataDir string, extraProtected []string) (string, string, error) {
	dbNorm, err := NormalizeStorePath(dbConfigPath)
	if err != nil {
		return "", "", fmt.Errorf("%w: 数据库与配置保存路径无效：%v", ErrBackupPathInvalid, err)
	}
	mediaNorm, err := NormalizeStorePath(mediaPath)
	if err != nil {
		return "", "", fmt.Errorf("%w: 媒体保存路径无效：%v", ErrBackupPathInvalid, err)
	}
	if PathsOverlap(dbNorm, mediaNorm) {
		return "", "", fmt.Errorf("%w: 数据库与配置保存路径、媒体保存路径不能相同或互相包含", ErrBackupPathOverlap)
	}
	switch destinationType {
	case BackupDestinationLocalMount:
		for _, p := range []string{dbNorm, mediaNorm} {
			if !filepath.IsAbs(filepath.FromSlash(p)) {
				return "", "", fmt.Errorf("%w: 本地保存路径必须为绝对路径：%s", ErrBackupPathInvalid, p)
			}
			if p == "/" {
				return "", "", fmt.Errorf("%w: 本地保存路径不能为根目录", ErrBackupPathInvalid)
			}
		}
		protected := []string{}
		if strings.TrimSpace(dataDir) != "" {
			base := filepath.Clean(dataDir)
			protected = append(protected,
				filepath.ToSlash(base),
				filepath.ToSlash(filepath.Join(base, "media")),
				filepath.ToSlash(filepath.Join(base, "incoming")),
			)
		}
		for _, extra := range extraProtected {
			if strings.TrimSpace(extra) != "" {
				protected = append(protected, filepath.ToSlash(filepath.Clean(extra)))
			}
		}
		for _, p := range []string{dbNorm, mediaNorm} {
			for _, root := range protected {
				if PathsOverlap(p, root) {
					return "", "", fmt.Errorf("%w: 本地保存路径不能与 DATA_DIR 或其 media/incoming 子目录重叠（防递归备份）：%s", ErrBackupPathOverlap, p)
				}
			}
		}
	case BackupDestinationWebDAV:
		for _, p := range []string{dbNorm, mediaNorm} {
			if !strings.HasPrefix(p, "/") {
				return "", "", fmt.Errorf("%w: WebDAV 保存路径必须以 / 开头（相对于 WebDAV 基础地址）：%s", ErrBackupPathInvalid, p)
			}
		}
	default:
		return "", "", fmt.Errorf("%w: 不支持的备份目的地类型：%s", ErrBackupPathInvalid, destinationType)
	}
	return dbNorm, mediaNorm, nil
}

// ArchiveMonthOf renders the archive month (YYYY-MM) of an instant in the
// server timezone (Asia/Shanghai, §3.1). It is stamped at ingest time and
// never recomputed from later metadata edits.
func ArchiveMonthOf(t time.Time) string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.Local
	}
	return t.In(loc).Format("2006-01")
}

// ValidateBackupKeyMaterial enforces the minimum backup-key length (§4.1.5:
// manual/imported keys must be at least 16 characters).
func ValidateBackupKeyMaterial(key string) error {
	k := strings.TrimSpace(key)
	if utf8.RuneCountInString(k) < 16 {
		return fmt.Errorf("备份密钥长度至少为 16 位")
	}
	if utf8.RuneCountInString(k) > 512 {
		return fmt.Errorf("备份密钥过长")
	}
	return nil
}

// ValidateCronExpression validates a standard 5-field cron expression
// (minute hour day-of-month month day-of-week).
func ValidateCronExpression(expr string) error {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return fmt.Errorf("定时表达式必须为 5 段（分 时 日 月 周）")
	}
	ranges := [][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	for i, f := range fields {
		if _, err := parseCronField(f, ranges[i][0], ranges[i][1]); err != nil {
			return fmt.Errorf("第 %d 段 %q 无效", i+1, f)
		}
	}
	return nil
}

// CronMatches reports whether the 5-field cron expression matches t.
func CronMatches(expr string, t time.Time) bool {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return false
	}
	vals := []int{t.Minute(), t.Hour(), t.Day(), int(t.Month()), int(t.Weekday())}
	ranges := [][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	domMatch, dowMatch := true, true
	for i, f := range fields {
		set, err := parseCronField(f, ranges[i][0], ranges[i][1])
		if err != nil {
			return false
		}
		v := vals[i]
		if i == 4 && v == 0 {
			v = 7 // Sunday may be written as 0 or 7
		}
		matched := set[v]
		if i == 2 {
			domMatch = matched
		} else if i == 4 {
			dowMatch = matched
		} else if !matched {
			return false
		}
	}
	// Standard cron semantics: when both dom and dow are restricted either
	// may match; when one is *, the other decides.
	if fields[2] != "*" && fields[4] != "*" {
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

func parseCronField(field string, minV, maxV int) (map[int]bool, error) {
	out := map[int]bool{}
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty element")
		}
		base := part
		step := 1
		if idx := strings.Index(part, "/"); idx >= 0 {
			base = part[:idx]
			n, err := strconv.Atoi(part[idx+1:])
			if err != nil || n < 1 {
				return nil, fmt.Errorf("invalid step")
			}
			step = n
		}
		var lo, hi int
		if base == "*" {
			lo, hi = minV, maxV
		} else if idx := strings.Index(base, "-"); idx >= 0 {
			a, errA := strconv.Atoi(base[:idx])
			b, errB := strconv.Atoi(base[idx+1:])
			if errA != nil || errB != nil {
				return nil, fmt.Errorf("invalid range")
			}
			lo, hi = a, b
		} else {
			v, err := strconv.Atoi(base)
			if err != nil {
				return nil, fmt.Errorf("invalid value")
			}
			lo, hi = v, v
		}
		if lo < minV || hi > maxV || lo > hi {
			return nil, fmt.Errorf("value out of range")
		}
		for v := lo; v <= hi; v += step {
			out[v] = true
		}
	}
	return out, nil
}
