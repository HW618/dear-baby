package repo

import (
	"context"
	"encoding/json"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// AppReleaseRepo persists app OTA release metadata and the app_update.policy
// platform setting. The same SQL serves PostgreSQL and SQLite.
type AppReleaseRepo struct {
	pg *Postgres
}

func NewAppReleaseRepo(pg *Postgres) *AppReleaseRepo { return &AppReleaseRepo{pg: pg} }

// PG exposes the connection so the service layer can write audit logs.
func (r *AppReleaseRepo) PG() *Postgres { return r.pg }

const appReleaseColumns = `id, platform, channel, version, build_number, release_notes,
	COALESCE(file_name, ''), COALESCE(size_bytes, 0), COALESCE(sha256, ''),
	COALESCE(storage_object_id, ''), COALESCE(external_url, ''), is_current,
	published_at, created_at, created_by`

func scanAppRelease(row interface{ Scan(dest ...any) error }) (domain.AppRelease, error) {
	var r domain.AppRelease
	err := row.Scan(
		&r.ID, &r.Platform, &r.Channel, &r.Version, &r.BuildNumber, &r.ReleaseNotes,
		&r.FileName, &r.SizeBytes, &r.SHA256, &r.StorageObjectID, &r.ExternalURL,
		&r.IsCurrent, &r.PublishedAt, &r.CreatedAt, &r.CreatedBy,
	)
	return r, err
}

// GetPolicy loads the update policy, falling back to defaults when the setting
// is missing, unreadable, or has out-of-range values.
func (r *AppReleaseRepo) GetPolicy(ctx context.Context) (domain.AppUpdatePolicy, error) {
	defaults := domain.DefaultAppUpdatePolicy()
	pol := defaults
	var raw []byte
	err := r.pg.Pool.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1`, domain.SettingAppUpdatePolicy).Scan(&raw)
	if IsNoRows(err) {
		return pol, nil
	}
	if err != nil {
		return pol, err
	}
	if err := json.Unmarshal(raw, &pol); err != nil {
		return defaults, nil
	}
	if pol.MinSupportedVersion == "" {
		pol.MinSupportedVersion = defaults.MinSupportedVersion
	}
	if pol.Retention < 1 || pol.Retention > 20 {
		pol.Retention = defaults.Retention
	}
	return pol, nil
}

// SavePolicy persists the update policy and records the operating admin.
func (r *AppReleaseRepo) SavePolicy(ctx context.Context, pol domain.AppUpdatePolicy, adminID string) error {
	id := adminID
	return upsertPlatformSetting(ctx, r.pg.Pool, domain.SettingAppUpdatePolicy, pol, &id)
}

// Create inserts a new release and fills in its generated created_at.
func (r *AppReleaseRepo) Create(ctx context.Context, rel *domain.AppRelease) error {
	if rel.Channel == "" {
		rel.Channel = domain.AppReleaseChannelStable
	}
	var createdBy any
	if rel.CreatedBy != nil && *rel.CreatedBy != "" {
		createdBy = *rel.CreatedBy
	}
	return r.pg.Pool.QueryRow(ctx, `
		INSERT INTO app_releases (
			id, platform, channel, version, build_number, release_notes,
			file_name, size_bytes, sha256, storage_object_id, external_url, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING created_at
	`, rel.ID, rel.Platform, rel.Channel, rel.Version, rel.BuildNumber, rel.ReleaseNotes,
		nullableString(rel.FileName), nullableInt64(rel.SizeBytes), nullableString(rel.SHA256),
		nullableString(rel.StorageObjectID), nullableString(rel.ExternalURL), createdBy,
	).Scan(&rel.CreatedAt)
}

// List returns non-deleted releases, newest first, optionally filtered by platform.
func (r *AppReleaseRepo) List(ctx context.Context, platform string) ([]domain.AppRelease, error) {
	q := `SELECT ` + appReleaseColumns + ` FROM app_releases WHERE deleted_at IS NULL`
	args := []any{}
	if platform != "" {
		q += ` AND platform = $1`
		args = append(args, platform)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := r.pg.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AppRelease, 0)
	for rows.Next() {
		rel, err := scanAppRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

// ByID returns a non-deleted release or a 404 app error.
func (r *AppReleaseRepo) ByID(ctx context.Context, id string) (domain.AppRelease, error) {
	rel, err := scanAppRelease(r.pg.Pool.QueryRow(ctx,
		`SELECT `+appReleaseColumns+` FROM app_releases WHERE id = $1 AND deleted_at IS NULL`, id))
	if IsNoRows(err) {
		return domain.AppRelease{}, domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
	}
	return rel, err
}

// Current returns the release currently published for a platform/channel.
func (r *AppReleaseRepo) Current(ctx context.Context, platform, channel string) (domain.AppRelease, bool, error) {
	rel, err := scanAppRelease(r.pg.Pool.QueryRow(ctx,
		`SELECT `+appReleaseColumns+` FROM app_releases
		 WHERE platform = $1 AND channel = $2 AND is_current AND deleted_at IS NULL LIMIT 1`, platform, channel))
	if IsNoRows(err) {
		return domain.AppRelease{}, false, nil
	}
	if err != nil {
		return domain.AppRelease{}, false, err
	}
	return rel, true, nil
}

// VersionExists reports whether a live release already uses the version/build.
func (r *AppReleaseRepo) VersionExists(ctx context.Context, platform, channel, version string, build int64) (bool, error) {
	var exists bool
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM app_releases
			WHERE platform = $1 AND channel = $2 AND version = $3 AND build_number = $4
			  AND deleted_at IS NULL
		)`, platform, channel, version, build).Scan(&exists)
	return exists, err
}

// Publish makes id the current release for its platform/channel, atomically
// clearing the previous current row. Publishing the already-current row is
// idempotent.
func (r *AppReleaseRepo) Publish(ctx context.Context, id string) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var platform, channel string
	if err := tx.QueryRow(ctx,
		`SELECT platform, channel FROM app_releases WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id,
	).Scan(&platform, &channel); err != nil {
		if IsNoRows(err) {
			return domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
		}
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE app_releases
		SET is_current = FALSE, updated_at = clock_timestamp()
		WHERE platform = $1 AND channel = $2 AND is_current AND deleted_at IS NULL
	`, platform, channel); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE app_releases
		SET is_current = TRUE,
		    published_at = COALESCE(published_at, clock_timestamp()),
		    updated_at = clock_timestamp()
		WHERE id = $1
	`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SoftDelete tombstones a non-current release. The NOT is_current guard keeps
// a concurrent publish (for example a rollback) from losing its current row
// between ListPrunable and this update.
func (r *AppReleaseRepo) SoftDelete(ctx context.Context, id string) error {
	tag, err := r.pg.Pool.Exec(ctx, `
		UPDATE app_releases
		SET deleted_at = clock_timestamp(), is_current = FALSE, updated_at = clock_timestamp()
		WHERE id = $1 AND deleted_at IS NULL AND NOT is_current
	`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
	}
	return nil
}

// sqliteAllRows is the largest int64; SQLite requires LIMIT before OFFSET.
const sqliteAllRows int64 = 9223372036854775807

// ListPrunable returns non-current releases for a platform after skipping the
// newest keep rows. Recency follows published_at so a recently published (for
// example rolled-back-to) release is retained ahead of an older-created row.
func (r *AppReleaseRepo) ListPrunable(ctx context.Context, platform string, keep int) ([]domain.AppRelease, error) {
	if keep < 0 {
		keep = 0
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+appReleaseColumns+` FROM app_releases
		WHERE platform = $1 AND deleted_at IS NULL AND NOT is_current
		ORDER BY COALESCE(published_at, created_at) DESC, created_at DESC, id DESC
		LIMIT $3 OFFSET $2
	`, platform, keep, sqliteAllRows)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AppRelease, 0)
	for rows.Next() {
		rel, err := scanAppRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

func nullableInt64(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}
