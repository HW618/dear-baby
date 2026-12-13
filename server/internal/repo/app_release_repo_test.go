package repo

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
)

func newTestAppReleaseRepo(t *testing.T) (*AppReleaseRepo, *Postgres) {
	t.Helper()
	db, err := OpenSQLite(context.Background(), SQLiteConfig{Path: filepath.Join(t.TempDir(), "t.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewAppReleaseRepo(db), db
}

func TestAppReleasePolicyDefaultsAndSave(t *testing.T) {
	r, db := newTestAppReleaseRepo(t)
	ctx := context.Background()
	adminID := "aaaaaaaa-1111-1111-1111-111111111111"
	if _, err := db.Pool.Exec(ctx, `INSERT INTO admin_users (id, name, email, role, password_hash) VALUES ($1,$2,$3,$4,$5)`,
		adminID, "测试管理员", "ota-test@example.com", "platform_super", "x"); err != nil {
		t.Fatal(err)
	}
	pol, err := r.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pol.MinSupportedVersion != "1.3.0" || !pol.DownloadEnabled || pol.Retention != 5 {
		t.Fatalf("unexpected defaults: %+v", pol)
	}
	pol.MinSupportedVersion = "1.3.1"
	pol.DownloadEnabled = false
	if err := r.SavePolicy(ctx, pol, adminID); err != nil {
		t.Fatal(err)
	}
	got, _ := r.GetPolicy(ctx)
	if got.MinSupportedVersion != "1.3.1" || got.DownloadEnabled {
		t.Fatalf("policy not persisted: %+v", got)
	}
	var updatedBy string
	if err := db.Pool.QueryRow(ctx,
		`SELECT updated_by FROM platform_settings WHERE key = $1`, domain.SettingAppUpdatePolicy).Scan(&updatedBy); err != nil {
		t.Fatal(err)
	}
	if updatedBy != adminID {
		t.Fatalf("updated_by = %q want %q", updatedBy, adminID)
	}
}

func TestAppReleasePolicyFallbacks(t *testing.T) {
	ctx := context.Background()
	assertDefaults := func(r *AppReleaseRepo) {
		t.Helper()
		pol, err := r.GetPolicy(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if pol.MinSupportedVersion != "1.3.0" || !pol.DownloadEnabled || pol.Retention != 5 {
			t.Fatalf("unexpected defaults: %+v", pol)
		}
	}
	setRaw := func(db *Postgres, raw string) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx,
			`UPDATE platform_settings SET value = $1 WHERE key = $2`, raw, domain.SettingAppUpdatePolicy); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("missing setting", func(t *testing.T) {
		r, db := newTestAppReleaseRepo(t)
		if _, err := db.Pool.Exec(ctx,
			`DELETE FROM platform_settings WHERE key = $1`, domain.SettingAppUpdatePolicy); err != nil {
			t.Fatal(err)
		}
		assertDefaults(r)
	})

	t.Run("invalid json", func(t *testing.T) {
		r, db := newTestAppReleaseRepo(t)
		setRaw(db, `not-json`)
		assertDefaults(r)
	})

	for _, retention := range []int{0, 21} {
		retention := retention
		t.Run(fmt.Sprintf("retention %d out of range", retention), func(t *testing.T) {
			r, db := newTestAppReleaseRepo(t)
			setRaw(db, fmt.Sprintf(
				`{"min_supported_version":"1.3.2","download_enabled":false,"ios_store_url":"","retention":%d}`, retention))
			pol, err := r.GetPolicy(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if pol.Retention != 5 {
				t.Fatalf("retention = %d want 5", pol.Retention)
			}
			if pol.MinSupportedVersion != "1.3.2" || pol.DownloadEnabled {
				t.Fatalf("other fields must be preserved: %+v", pol)
			}
		})
	}
}

func TestAppReleaseCreatePublishRollback(t *testing.T) {
	r, _ := newTestAppReleaseRepo(t)
	ctx := context.Background()
	if cur, ok, err := r.Current(ctx, domain.AppReleasePlatformIOS, domain.AppReleaseChannelStable); err != nil || ok || cur.ID != "" {
		t.Fatalf("empty current = %+v ok=%v err=%v", cur, ok, err)
	}
	mk := func(id, version string, build int64) *domain.AppRelease {
		return &domain.AppRelease{
			ID: id, Platform: domain.AppReleasePlatformAndroid,
			Channel: domain.AppReleaseChannelStable, Version: version, BuildNumber: build,
			ReleaseNotes: "notes", FileName: "a.apk", SizeBytes: 10,
			SHA256:          "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			StorageObjectID: "obj-" + version,
		}
	}
	first, second := mk("11111111-1111-1111-1111-111111111111", "1.3.1", 4), mk("22222222-2222-2222-2222-222222222222", "1.3.2", 5)
	if err := r.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := r.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	cur, ok, err := r.Current(ctx, domain.AppReleasePlatformAndroid, domain.AppReleaseChannelStable)
	if err != nil || !ok || cur.ID != first.ID {
		t.Fatalf("current = %+v ok=%v err=%v", cur, ok, err)
	}
	if cur.PublishedAt == nil {
		t.Fatal("published_at must be set")
	}
	firstPublished := *cur.PublishedAt
	if err := r.Publish(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	cur, ok, _ = r.Current(ctx, domain.AppReleasePlatformAndroid, domain.AppReleaseChannelStable)
	if !ok || cur.ID != first.ID {
		t.Fatalf("rollback failed: %+v", cur)
	}
	if cur.PublishedAt == nil || !cur.PublishedAt.Equal(firstPublished) {
		t.Fatalf("published_at must be set once: first=%v now=%v", firstPublished, cur.PublishedAt)
	}
}

func TestAppReleaseSoftDeleteReleasesUniqueVersion(t *testing.T) {
	r, _ := newTestAppReleaseRepo(t)
	ctx := context.Background()
	rel := &domain.AppRelease{
		ID: "33333333-3333-3333-3333-333333333333", Platform: domain.AppReleasePlatformAndroid,
		Channel: domain.AppReleaseChannelStable, Version: "1.3.1", BuildNumber: 4,
		FileName: "a.apk", SizeBytes: 1,
		SHA256:          "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		StorageObjectID: "obj",
	}
	if err := r.Create(ctx, rel); err != nil {
		t.Fatal(err)
	}
	if err := r.SoftDelete(ctx, rel.ID); err != nil {
		t.Fatal(err)
	}
	again := *rel
	again.ID = "44444444-4444-4444-4444-444444444444"
	if err := r.Create(ctx, &again); err != nil {
		t.Fatalf("soft delete must free the unique version: %v", err)
	}
	if _, err := r.ByID(ctx, rel.ID); err == nil {
		t.Fatal("soft-deleted release must not be returned by ByID")
	} else {
		var appErr *domain.AppError
		if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeAppReleaseNotFound {
			t.Fatalf("ByID soft-deleted err = %v, want %s AppError", err, domain.ErrCodeAppReleaseNotFound)
		}
	}
}

func TestAppReleaseSoftDeleteFreesCurrentSlot(t *testing.T) {
	r, _ := newTestAppReleaseRepo(t)
	ctx := context.Background()
	mk := func(id, version string, build int64) *domain.AppRelease {
		return &domain.AppRelease{
			ID: id, Platform: domain.AppReleasePlatformAndroid, Channel: domain.AppReleaseChannelStable,
			Version: version, BuildNumber: build, FileName: "a.apk", SizeBytes: 1,
			SHA256:          "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			StorageObjectID: "obj-" + version,
		}
	}
	live := mk("66666666-6666-6666-6666-666666666661", "1.3.1", 1)
	if err := r.Create(ctx, live); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(ctx, live.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.SoftDelete(ctx, live.ID); err != nil {
		t.Fatal(err)
	}
	replacement := mk("66666666-6666-6666-6666-666666666662", "1.3.2", 2)
	if err := r.Create(ctx, replacement); err != nil {
		t.Fatalf("create replacement after soft delete: %v", err)
	}
	if err := r.Publish(ctx, replacement.ID); err != nil {
		t.Fatalf("publish replacement after soft delete: %v", err)
	}
	cur, ok, err := r.Current(ctx, domain.AppReleasePlatformAndroid, domain.AppReleaseChannelStable)
	if err != nil || !ok || cur.ID != replacement.ID {
		t.Fatalf("current = %+v ok=%v err=%v", cur, ok, err)
	}
}

func TestAppReleaseListPrunableExcludesCurrent(t *testing.T) {
	r, _ := newTestAppReleaseRepo(t)
	ctx := context.Background()
	mk := func(id, version string, build int64) *domain.AppRelease {
		return &domain.AppRelease{
			ID: id, Platform: domain.AppReleasePlatformAndroid, Channel: domain.AppReleaseChannelStable,
			Version: version, BuildNumber: build, FileName: "a.apk", SizeBytes: 1,
			SHA256:          "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			StorageObjectID: "obj-" + version,
		}
	}
	rels := []*domain.AppRelease{
		mk("55555555-5555-5555-5555-555555555551", "1.3.1", 1),
		mk("55555555-5555-5555-5555-555555555552", "1.3.2", 2),
		mk("55555555-5555-5555-5555-555555555553", "1.3.3", 3),
	}
	for _, rel := range rels {
		if err := r.Create(ctx, rel); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Publish(ctx, rels[2].ID); err != nil {
		t.Fatal(err)
	}
	items, err := r.ListPrunable(ctx, domain.AppReleasePlatformAndroid, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("prunable = %d want 2 (current excluded)", len(items))
	}
	items, err = r.ListPrunable(ctx, domain.AppReleasePlatformAndroid, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("prunable with keep=1 = %d want 1", len(items))
	}
}
