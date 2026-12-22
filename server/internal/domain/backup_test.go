package domain

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeStorePath(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"/mnt/backup/media/", "/mnt/backup/media", false},
		{"/mnt/backup/media", "/mnt/backup/media", false},
		{"/config-backups", "/config-backups", false},
		{"/", "/", false},
		{"", "", true},
		{"   ", "", true},
		{"/a/../b", "", true},
		{"/a/..", "", true},
		{"..", "", true},
		{"/a/b/../../c", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeStorePath(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeStorePath(%q) = %q, want error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeStorePath(%q) error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeStorePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPathsOverlapSegmentAware(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"/a/b", "/a/b", true},
		{"/a/b", "/a/bc", false},
		{"/a/b", "/a/b/c", true},
		{"/a/b/c", "/a/b", true},
		{"/mnt/x", "/mnt/y", false},
		{"/data", "/data/media", true},
	}
	for _, tc := range cases {
		if got := PathsOverlap(tc.a, tc.b); got != tc.want {
			t.Errorf("PathsOverlap(%q,%q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestValidateBackupDestPathsLocalMount(t *testing.T) {
	dataDir := "/srv/dear-baby"
	ok := []struct{ db, media string }{
		{"/mnt/backup/config", "/mnt/backup/media"},
		{"/mnt/a", "/mnt/b"},
	}
	for _, tc := range ok {
		if _, _, err := ValidateBackupDestPaths(BackupDestinationLocalMount, tc.db, tc.media, dataDir, nil); err != nil {
			t.Errorf("valid paths %q/%q rejected: %v", tc.db, tc.media, err)
		}
	}
	bad := []struct{ name, db, media string }{
		{"same", "/mnt/a", "/mnt/a"},
		{"contained", "/mnt/a", "/mnt/a/media"},
		{"relative", "relative/path", "/mnt/b"},
		{"root", "/", "/mnt/b"},
		{"data dir", "/srv/dear-baby/backups", "/mnt/b"},
		{"media root", "/mnt/a", "/srv/dear-baby/media"},
		{"incoming", "/srv/dear-baby/incoming/x", "/mnt/b"},
		{"dotdot", "/mnt/../etc", "/mnt/b"},
	}
	for _, tc := range bad {
		if _, _, err := ValidateBackupDestPaths(BackupDestinationLocalMount, tc.db, tc.media, dataDir, nil); err == nil {
			t.Errorf("%s: paths %q/%q accepted, want error", tc.name, tc.db, tc.media)
		}
	}
	// Trailing slash is normalized away before overlap checks.
	db, media, err := ValidateBackupDestPaths(BackupDestinationLocalMount, "/mnt/a/", "/mnt/b/", dataDir, nil)
	if err != nil || db != "/mnt/a" || media != "/mnt/b" {
		t.Fatalf("trailing slash normalization = %q/%q err=%v", db, media, err)
	}
}

func TestValidateBackupDestPathsWebDAV(t *testing.T) {
	if _, _, err := ValidateBackupDestPaths(BackupDestinationWebDAV, "/config-backups", "/media-backup", "/data", nil); err != nil {
		t.Fatalf("valid webdav paths rejected: %v", err)
	}
	if _, _, err := ValidateBackupDestPaths(BackupDestinationWebDAV, "config-backups", "/media-backup", "/data", nil); err == nil {
		t.Fatal("webdav path without leading slash accepted")
	}
	if _, _, err := ValidateBackupDestPaths(BackupDestinationWebDAV, "/a", "/a/b", "/data", nil); err == nil {
		t.Fatal("contained webdav paths accepted")
	}
}

func TestValidateBackupKeyMaterial(t *testing.T) {
	if err := ValidateBackupKeyMaterial("short"); err == nil {
		t.Fatal("short key accepted")
	}
	if err := ValidateBackupKeyMaterial("0123456789abcdef"); err != nil {
		t.Fatalf("16-char key rejected: %v", err)
	}
}

func TestCronExpressionAndMatching(t *testing.T) {
	valid := []string{"0 3 * * *", "*/15 9-17 * * 1-5", "0 0 1 * *", "30 4 1,15 * *"}
	for _, expr := range valid {
		if err := ValidateCronExpression(expr); err != nil {
			t.Errorf("ValidateCronExpression(%q): %v", expr, err)
		}
	}
	invalid := []string{"0 3 * *", "0 25 * * *", "bad 3 * * *", "0 3 * * 8", ""}
	for _, expr := range invalid {
		if err := ValidateCronExpression(expr); err == nil {
			t.Errorf("ValidateCronExpression(%q) accepted, want error", expr)
		}
	}
	// 2026-12-21 is a Monday.
	mon3am := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)
	if !CronMatches("0 3 * * *", mon3am) {
		t.Error("daily 03:00 should match")
	}
	if CronMatches("0 4 * * *", mon3am) {
		t.Error("04:00 should not match 03:00")
	}
	if !CronMatches("0 3 * * 1", mon3am) {
		t.Error("Monday (1) should match")
	}
	if CronMatches("0 3 * * 2", mon3am) {
		t.Error("Tuesday (2) should not match Monday")
	}
	if !CronMatches("*/30 * * * *", mon3am) {
		t.Error("step expression should match minute 0")
	}
	if !CronMatches("0 3 21 * *", mon3am) {
		t.Error("day-of-month 21 should match")
	}
}

func TestArchiveMonthOfShanghaiBoundary(t *testing.T) {
	// 2026-01-01T00:30 in Shanghai is still 2025-12-31 in UTC.
	ts := time.Date(2025, 12, 31, 16, 30, 0, 0, time.UTC)
	if got := ArchiveMonthOf(ts); got != "2026-01" {
		t.Fatalf("ArchiveMonthOf = %q, want 2026-01", got)
	}
	if !strings.HasPrefix(ArchiveMonthOf(time.Now()), "20") {
		t.Fatal("archive month format unexpected")
	}
}
