package service

import (
	"archive/zip"
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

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
	for i := int64(1); i <= 7; i++ {
		rel, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
			Version: "1.3." + string(rune('0'+i)), BuildNumber: i + 10,
			FileName: "a.apk", SizeBytes: int64(len(apk)),
		}, bytes.NewReader(apk), "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Publish(ctx, p, rel.ID, guard("发布"), "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	svc.PruneAll(ctx)
	list, err := svc.List(ctx, domain.AppReleasePlatformAndroid)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) > 5 {
		t.Fatalf("retention kept %d items, want <= 5", len(list.Items))
	}
}
