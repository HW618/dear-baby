package service

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

type fakeGuard struct{ err error }

func (f fakeGuard) VerifySensitiveAction(context.Context, domain.AdminPrincipal, domain.SensitiveActionGuard) error {
	return f.err
}

func newReleaseServiceForTest(t *testing.T) (*ReleaseService, *repo.Postgres, repo.ObjectStore) {
	t.Helper()
	dir := t.TempDir()
	db, err := repo.OpenSQLite(context.Background(), repo.SQLiteConfig{Path: filepath.Join(dir, "t.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	storage, err := repo.NewLocalStorage(context.Background(), filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewReleaseService(repo.NewAppReleaseRepo(db), storage, dir)
	svc.SetSensitiveGuard(fakeGuard{})
	return svc, db, storage
}

func apkBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("<manifest/>"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func adminPrincipal(role string) domain.AdminPrincipal {
	return domain.AdminPrincipal{AdminID: "aaaaaaaa-1111-1111-1111-111111111111", Name: "测试管理员", Role: role}
}

func seedAdmin(t *testing.T, db *repo.Postgres, p domain.AdminPrincipal) {
	t.Helper()
	_, err := db.Pool.Exec(context.Background(),
		`INSERT INTO admin_users (id, name, email, role, password_hash) VALUES ($1,$2,$3,$4,$5)`,
		p.AdminID, p.Name, "ota-test@example.com", p.Role, "x")
	if err != nil {
		t.Fatal(err)
	}
}

func guard(reason string) domain.SensitiveActionGuard {
	return domain.SensitiveActionGuard{Reason: reason, AdminPassword: "x", Ack: true}
}

func TestReleaseServiceCreatePublishAndStatus(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	apk := apkBytes(t)
	rel, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, ReleaseNotes: "修复上传",
		FileName: "dear-baby.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if rel.SHA256 == "" || rel.StorageObjectID == "" {
		t.Fatalf("missing integrity fields: %+v", rel)
	}
	if _, err := svc.Publish(ctx, p, rel.ID, guard("首次发布"), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status(ctx, domain.AppReleasePlatformAndroid, "1.3.0", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !status.UpdateAvailable || status.Latest == nil || status.Latest.BuildNumber != 4 {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.Latest.DownloadURL == "" || status.Mandatory {
		t.Fatalf("unexpected latest/mandatory: %+v", status)
	}
	wantURL := "/api/v1/public/app-releases/" + rel.ID + "/download"
	if status.Latest.DownloadURL != wantURL {
		t.Fatalf("download url = %q want %q", status.Latest.DownloadURL, wantURL)
	}
	if strings.Contains(status.Latest.DownloadURL, rel.StorageObjectID) {
		t.Fatalf("download url must not leak the storage object key: %q", status.Latest.DownloadURL)
	}
	// A client already on the same build must not be prompted.
	status, err = svc.Status(ctx, domain.AppReleasePlatformAndroid, "1.3.1", 4)
	if err != nil {
		t.Fatal(err)
	}
	if status.UpdateAvailable {
		t.Fatal("same build must not report an update")
	}
}

func TestReleaseServiceRejectsNonAPKAndDuplicate(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	bad := []byte("not a zip")
	_, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, FileName: "x.apk", SizeBytes: int64(len(bad)),
	}, bytes.NewReader(bad), "127.0.0.1")
	if err == nil || !strings.Contains(err.Error(), domain.ErrCodeAppReleaseInvalidAPK) {
		t.Fatalf("expected INVALID_APK, got %v", err)
	}
	apk := apkBytes(t)
	in := AndroidReleaseInput{Version: "1.3.1", BuildNumber: 4, FileName: "x.apk", SizeBytes: int64(len(apk))}
	if _, err := svc.CreateAndroid(ctx, p, in, bytes.NewReader(apk), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateAndroid(ctx, p, in, bytes.NewReader(apk), "127.0.0.1")
	if err == nil || !strings.Contains(err.Error(), domain.ErrCodeAppReleaseVersionExists) {
		t.Fatalf("expected RELEASE_VERSION_EXISTS, got %v", err)
	}
}

func TestReleaseServicePolicyAndForceFlag(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRoleOps)
	seedAdmin(t, db, p)
	if err := svc.SavePolicy(ctx, p, guard("提高最低版本"),
		domain.AppUpdatePolicy{MinSupportedVersion: "1.4.0", DownloadEnabled: true, Retention: 3}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status(ctx, domain.AppReleasePlatformAndroid, "1.3.0", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Mandatory || status.MinSupportedVersion != "1.4.0" {
		t.Fatalf("expected mandatory status, got %+v", status)
	}
}

func TestReleaseServiceIOSAndDeleteRules(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	ios, err := svc.CreateIOS(ctx, p, IOSReleaseInput{
		Version: "1.3.1", BuildNumber: 4, ExternalURL: "https://testflight.apple.com/join/abc",
	}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, p, ios.ID, guard("发布 iOS"), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status(ctx, domain.AppReleasePlatformIOS, "1.3.0", 0)
	if err != nil {
		t.Fatal(err)
	}
	if status.Latest == nil || status.Latest.ExternalURL == "" || status.Latest.DownloadURL != "" {
		t.Fatalf("iOS status must carry the store link only: %+v", status.Latest)
	}
	if err := svc.Delete(ctx, p, ios.ID, guard("删除当前版本"), "127.0.0.1"); err == nil ||
		!strings.Contains(err.Error(), domain.ErrCodeAppReleaseIsCurrent) {
		t.Fatalf("expected RELEASE_IS_CURRENT, got %v", err)
	}
	// Non-current releases can be deleted.
	android, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.2", BuildNumber: 5, FileName: "a.apk", SizeBytes: int64(len(apkBytes(t))),
	}, bytes.NewReader(apkBytes(t)), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, p, android.ID, guard("清理历史包"), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseServicePruneKeepsRetention(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	apk := apkBytes(t)
	var lastID string
	for i := int64(1); i <= 7; i++ {
		rel, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
			Version: "1.3." + string(rune('0'+i)), BuildNumber: i + 10,
			FileName: "a.apk", SizeBytes: int64(len(apk)),
		}, bytes.NewReader(apk), "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		lastID = rel.ID
		if _, err := svc.Publish(ctx, p, rel.ID, guard("发布"), "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	svc.PruneAll(ctx)
	list, err := svc.List(ctx, domain.AppReleasePlatformAndroid)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 5 {
		t.Fatalf("retention kept %d items, want exactly 5", len(list.Items))
	}
	var currentFound bool
	for _, item := range list.Items {
		if item.ID == lastID {
			currentFound = true
			if !item.IsCurrent {
				t.Fatalf("latest release %s must remain current", lastID)
			}
		}
	}
	if !currentFound {
		t.Fatalf("retention pruned the current release %s", lastID)
	}
}

func TestCronSchedulerRunReleasePrunePass(t *testing.T) {
	// A scheduler whose release dependency was never wired must be a no-op,
	// not a panic.
	(&CronScheduler{}).runReleasePrunePass(context.Background())

	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	apk := apkBytes(t)
	publish := func(version string, build int64) {
		t.Helper()
		rel, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
			Version: version, BuildNumber: build,
			FileName: "a.apk", SizeBytes: int64(len(apk)),
		}, bytes.NewReader(apk), "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Publish(ctx, p, rel.ID, guard("发布"), "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	for i := int64(1); i <= 7; i++ {
		publish("1.3."+string(rune('0'+i)), i+10)
	}
	// Publish prunes synchronously, so seven published releases leave the
	// retention limit (5). Upload-only releases do not prune; they give the
	// scheduler pass something real to remove.
	if got := releaseItemCount(t, svc); got != 5 {
		t.Fatalf("setup left %d releases, want 5", got)
	}
	upload := func(version string, build int64) {
		t.Helper()
		if _, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
			Version: version, BuildNumber: build,
			FileName: "a.apk", SizeBytes: int64(len(apk)),
		}, bytes.NewReader(apk), "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	upload("1.3.9", 29)
	if got := releaseItemCount(t, svc); got != 6 {
		t.Fatalf("expected 6 releases before the startup pass, got %d", got)
	}

	c := &CronScheduler{}
	c.SetReleaseDeps(svc)

	// SetReleaseDeps stamps the last run at wiring time, so the first pass on
	// the 15-minute ticker must not prune at startup.
	c.runReleasePrunePass(ctx)
	if got := releaseItemCount(t, svc); got != 6 {
		t.Fatalf("startup pass pruned to %d releases, want 6", got)
	}

	// Once the 24h window has elapsed the pass prunes down to the retention
	// limit (5 for the default policy).
	c.lastReleasePrune = time.Now().UTC().Add(-25 * time.Hour)
	c.runReleasePrunePass(ctx)
	if got := releaseItemCount(t, svc); got != 5 {
		t.Fatalf("pass after 24h kept %d releases, want 5", got)
	}

	// A release uploaded right after a real pass must survive the next tick:
	// the cadence gate returns before touching the service.
	upload("1.3.10", 30)
	if got := releaseItemCount(t, svc); got != 6 {
		t.Fatalf("expected 6 releases before the cadence check, got %d", got)
	}
	c.runReleasePrunePass(ctx)
	if got := releaseItemCount(t, svc); got != 6 {
		t.Fatalf("second pass within 24h pruned to %d releases, want 6 (cadence gate)", got)
	}

	// After the next window expires the pass prunes again.
	c.lastReleasePrune = time.Now().UTC().Add(-25 * time.Hour)
	c.runReleasePrunePass(ctx)
	if got := releaseItemCount(t, svc); got != 5 {
		t.Fatalf("pass after the second 24h window kept %d releases, want 5", got)
	}
}

func releaseItemCount(t *testing.T, svc *ReleaseService) int {
	t.Helper()
	list, err := svc.List(context.Background(), domain.AppReleasePlatformAndroid)
	if err != nil {
		t.Fatal(err)
	}
	return len(list.Items)
}

func TestReleaseServiceDownloadDisabled(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	apk := apkBytes(t)
	rel, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, FileName: "a.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, p, rel.ID, guard("发布"), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SavePolicy(ctx, p, guard("关闭自托管下载"),
		domain.AppUpdatePolicy{MinSupportedVersion: "1.3.0", DownloadEnabled: false, Retention: 5}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status(ctx, domain.AppReleasePlatformAndroid, "1.3.0", 3)
	if err != nil {
		t.Fatal(err)
	}
	if status.Latest != nil || status.UpdateAvailable {
		t.Fatalf("download disabled must suppress the android update, got %+v", status)
	}
}

func TestReleaseServiceIOSUsesSemverOnly(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	rel, err := svc.CreateIOS(ctx, p, IOSReleaseInput{
		Version: "1.3.1", BuildNumber: 9, ExternalURL: "https://apps.apple.com/app/id123",
	}, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, p, rel.ID, guard("发布 iOS"), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	// Same version with a much older build must not prompt: iOS ignores builds.
	status, err := svc.Status(ctx, domain.AppReleasePlatformIOS, "1.3.1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if status.UpdateAvailable {
		t.Fatalf("same iOS version must not report an update, got %+v", status)
	}
	status, err = svc.Status(ctx, domain.AppReleasePlatformIOS, "1.3.0", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !status.UpdateAvailable {
		t.Fatalf("older iOS version must report an update, got %+v", status)
	}
}

func TestReleaseServiceAuditActions(t *testing.T) {
	svc, db, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	seedAdmin(t, db, p)
	apk := apkBytes(t)
	first, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, FileName: "a.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, p, first.ID, guard("发布"), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SavePolicy(ctx, p, guard("策略"),
		domain.AppUpdatePolicy{MinSupportedVersion: "1.3.0", DownloadEnabled: true, Retention: 5}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.2", BuildNumber: 5, FileName: "a.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, p, second.ID, guard("清理历史包"), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Pool.Query(ctx,
		`SELECT action FROM audit_logs WHERE target_type = 'app_release' ORDER BY created_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]bool{}
	for rows.Next() {
		var action string
		if err := rows.Scan(&action); err != nil {
			t.Fatal(err)
		}
		got[action] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"app_release.upload", "app_release.publish", "app_release.policy_update", "app_release.delete",
	} {
		if !got[want] {
			t.Fatalf("audit actions missing %q, got %v", want, got)
		}
	}
}

func TestIsUniqueViolation(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"not null", errors.New("NOT NULL constraint failed: app_releases.version"), false},
		{"check", errors.New("CHECK constraint failed: chk_app_releases_payload"), false},
		{"foreign key", errors.New("FOREIGN KEY constraint failed"), false},
		{"unique", errors.New("UNIQUE constraint failed: app_releases.platform, app_releases.channel"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUniqueViolation(tc.err); got != tc.want {
				t.Fatalf("isUniqueViolation(%q) = %v want %v", tc.err, got, tc.want)
			}
		})
	}
}
