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

func TestAppReleaseSoftDeleteRefusesCurrent(t *testing.T) {
	r, db := newTestAppReleaseRepo(t)
	ctx := context.Background()
	live := &domain.AppRelease{
		ID: "66666666-6666-6666-6666-666666666661", Platform: domain.AppReleasePlatformAndroid,
		Channel: domain.AppReleaseChannelStable, Version: "1.3.1", BuildNumber: 1,
		FileName: "a.apk", SizeBytes: 1,
		SHA256:          "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		StorageObjectID: "obj-1.3.1",
	}
	if err := r.Create(ctx, live); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(ctx, live.ID); err != nil {
		t.Fatal(err)
	}
	// A concurrent publish (for example a rollback) must not lose the current
	// row to a prune that raced ListPrunable.
	err := r.SoftDelete(ctx, live.ID)
	if err == nil {
		t.Fatal("soft deleting the current release must fail")
	}
	var appErr *domain.AppError
	if !errors.As(err, &appErr) || appErr.Code != domain.ErrCodeAppReleaseNotFound {
		t.Fatalf("SoftDelete current err = %v, want %s AppError", err, domain.ErrCodeAppReleaseNotFound)
	}
	got, err := r.ByID(ctx, live.ID)
	if err != nil {
		t.Fatalf("current release must survive: %v", err)
	}
	if !got.IsCurrent {
		t.Fatal("current release lost its is_current flag")
	}
	var deletedAt *string
	if err := db.Pool.QueryRow(ctx, `SELECT deleted_at FROM app_releases WHERE id = $1`, live.ID).Scan(&deletedAt); err != nil {
		t.Fatal(err)
	}
	if deletedAt != nil {
		t.Fatalf("current release must not be tombstoned, deleted_at = %v", *deletedAt)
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

func TestAppReleaseListPrunableKeepsRecentlyPublishedPrevious(t *testing.T) {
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
		mk("77777777-7777-7777-7777-777777777771", "1.3.1", 1),
		mk("77777777-7777-7777-7777-777777777772", "1.3.2", 2),
		mk("77777777-7777-7777-7777-777777777773", "1.3.3", 3),
	}
	for _, rel := range rels {
		if err := r.Create(ctx, rel); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Publish(ctx, rels[2].ID); err != nil {
		t.Fatal(err)
	}
	// Roll back to the oldest-created release; it is now current, while the
	// previously published newest release must not be pruned ahead of it.
	if err := r.Publish(ctx, rels[0].ID); err != nil {
		t.Fatal(err)
	}
	items, err := r.ListPrunable(ctx, domain.AppReleasePlatformAndroid, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("prunable with keep=1 = %d want 1", len(items))
	}
	if items[0].ID == rels[2].ID {
		t.Fatalf("recently published previous release %s must not be pruned first", rels[2].ID)
	}
}

func TestAppReleaseListPrunablePrefersRecentPublish(t *testing.T) {
	r, db := newTestAppReleaseRepo(t)
	ctx := context.Background()
	mk := func(id, version string, build int64) *domain.AppRelease {
		return &domain.AppRelease{
			ID: id, Platform: domain.AppReleasePlatformAndroid, Channel: domain.AppReleaseChannelStable,
			Version: version, BuildNumber: build, FileName: "a.apk", SizeBytes: 1,
			SHA256:          "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			StorageObjectID: "obj-" + version,
		}
	}
	// R1 is created before R2 but published most recently; recency must follow
	// published_at, not created_at, so R1 survives while never-published R2 is
	// pruned. R3 stays current and is excluded from the prunable set. Explicit
	// created_at values keep the fixture independent of clock resolution.
	r1 := mk("88888888-8888-8888-8888-888888888881", "1.3.1", 1)
	r2 := mk("88888888-8888-8888-8888-888888888882", "1.3.2", 2)
	r3 := mk("88888888-8888-8888-8888-888888888883", "1.3.3", 3)
	if err := r.Create(ctx, r1); err != nil {
		t.Fatal(err)
	}
	if err := r.Create(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if err := r.Create(ctx, r3); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx,
		`UPDATE app_releases SET created_at = $1 WHERE id = $2`,
		"2026-01-01T00:00:00.000Z", r1.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx,
		`UPDATE app_releases SET created_at = $1 WHERE id = $2`,
		"2026-01-02T00:00:00.000Z", r2.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(ctx, r1.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.Publish(ctx, r3.ID); err != nil {
		t.Fatal(err)
	}
	items, err := r.ListPrunable(ctx, domain.AppReleasePlatformAndroid, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("prunable with keep=1 = %d want 1", len(items))
	}
	if items[0].ID != r2.ID {
		t.Fatalf("prunable = %s want never-published %s", items[0].ID, r2.ID)
	}
}
