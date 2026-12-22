package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

// UploadSession mirrors the V1.3 upload_sessions row.
type UploadSession struct {
	ID              string
	FamilyID        string
	BabyID          *string
	MemberID        string
	Purpose         string
	Filename        string
	ContentType     string
	SizeBytes       int64
	SHA256          *string
	UploadTokenHash string
	OffsetBytes     int64
	Status          string
	StagingPath     string
	StorageBackend  *string
	StorageKey      *string
	StorageObjectID *string
	ExpiresAt       time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// MediaObject is the server-side view of a media object. bucket/object_key are
// never returned to clients.
type MediaObject struct {
	ID               string
	FamilyID         string
	Bucket           string
	ObjectKey        string
	Purpose          string
	ContentType      string
	SizeBytes        int64
	Status           string
	StorageBackend   string
	ContentHash      *string
	FamilyStatus     string
	ThumbStatus      string
	ThumbObjectKey   *string
	ThumbContentType *string
	ThumbSizeBytes   *int64
	ThumbWidth       *int
	ThumbHeight      *int
	ThumbUpdatedAt   *time.Time
}

// UploadRepo persists TUS upload sessions and resolves media objects.
type UploadRepo struct {
	pg *Postgres
}

func NewUploadRepo(pg *Postgres) *UploadRepo { return &UploadRepo{pg: pg} }

const uploadSessionCols = `
	id, family_id, baby_id, member_id, purpose, filename, content_type, size_bytes,
	sha256, upload_token_hash, offset_bytes, status, staging_path, storage_backend,
	storage_key, storage_object_id, expires_at, created_at, updated_at
`

func scanUploadSession(row pgx.Row) (UploadSession, error) {
	var s UploadSession
	err := row.Scan(
		&s.ID, &s.FamilyID, &s.BabyID, &s.MemberID, &s.Purpose, &s.Filename, &s.ContentType, &s.SizeBytes,
		&s.SHA256, &s.UploadTokenHash, &s.OffsetBytes, &s.Status, &s.StagingPath, &s.StorageBackend,
		&s.StorageKey, &s.StorageObjectID, &s.ExpiresAt, &s.CreatedAt, &s.UpdatedAt,
	)
	return s, err
}

func (r *UploadRepo) CreateSession(ctx context.Context, s UploadSession) error {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO upload_sessions (
			id, family_id, baby_id, member_id, purpose, filename, content_type, size_bytes,
			sha256, upload_token_hash, offset_bytes, status, staging_path, expires_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
	`, s.ID, s.FamilyID, s.BabyID, s.MemberID, s.Purpose, s.Filename, s.ContentType, s.SizeBytes,
		s.SHA256, s.UploadTokenHash, s.OffsetBytes, s.Status, s.StagingPath, s.ExpiresAt)
	return err
}

func (r *UploadRepo) GetSessionByTokenHash(ctx context.Context, tokenHash string) (UploadSession, error) {
	row := r.pg.Pool.QueryRow(ctx, `SELECT `+uploadSessionCols+` FROM upload_sessions WHERE upload_token_hash = $1`, tokenHash)
	s, err := scanUploadSession(row)
	if IsNoRows(err) {
		return s, domain.NewAppError(404, domain.ErrCodeUploadSessionNotFound, "上传会话不存在")
	}
	return s, err
}

// UpdateProgress persists a new offset and renews the 24h expiry.
func (r *UploadRepo) UpdateProgress(ctx context.Context, id string, offset int64, status string, expiresAt time.Time) error {
	_, err := r.pg.Pool.Exec(ctx, `
		UPDATE upload_sessions
		SET offset_bytes = $2, status = $3, expires_at = $4, updated_at = clock_timestamp()
		WHERE id = $1 AND status IN ('created','uploading')
	`, id, offset, status, expiresAt)
	return err
}

// MarkCompleted transitions the session to completed. Returns updated=false
// when a concurrent Complete already won the race, so the caller can discard
// its duplicate object and replay the winner's response.
func (r *UploadRepo) MarkCompleted(ctx context.Context, id, storageObjectID string) (bool, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE upload_sessions
		SET status = 'completed', storage_object_id = $2, updated_at = clock_timestamp()
		WHERE id = $1 AND status <> 'completed'
	`, id, storageObjectID)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() == 1, nil
}

// DeleteUploadedObject removes a storage_objects row created by the losing
// side of a concurrent Complete race. Family-scoped like every other query.
func (r *UploadRepo) DeleteUploadedObject(ctx context.Context, id, familyID string) error {
	_, err := r.pg.Pool.Exec(ctx, `DELETE FROM storage_objects WHERE id = $1 AND family_id = $2`, id, familyID)
	return err
}

func (r *UploadRepo) CancelSession(ctx context.Context, id string) error {
	_, err := r.pg.Pool.Exec(ctx, `
		UPDATE upload_sessions
		SET status = 'cancelled', updated_at = clock_timestamp()
		WHERE id = $1 AND status <> 'completed'
	`, id)
	return err
}

// ExpireStale transitions overdue created/uploading sessions to expired and
// returns the staging paths whose partial files the caller should remove. It
// also returns paths of sessions expired earlier (resolveSession lazily
// expires on touch without removing the file) whose path was not yet cleared.
// The UPDATE rechecks expires_at atomically, so a session whose expiry was
// just renewed by a chunk append is never selected.
func (r *UploadRepo) ExpireStale(ctx context.Context, now time.Time) ([]string, error) {
	seen := make(map[string]struct{})
	paths := []string{}
	add := func(p string) {
		if p == "" {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		seen[p] = struct{}{}
		paths = append(paths, p)
	}
	rows, err := r.pg.Pool.Query(ctx, `
		UPDATE upload_sessions
		SET status = 'expired', updated_at = clock_timestamp()
		WHERE status IN ('created','uploading') AND expires_at <= $1
		RETURNING staging_path
	`, now)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		add(p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = r.pg.Pool.Query(ctx, `
		SELECT staging_path FROM upload_sessions
		WHERE status = 'expired' AND staging_path <> ''
		LIMIT 500
	`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		add(p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return paths, nil
}

// ClearExpiredStagingPaths blanks staging_path on expired sessions once the
// caller has removed their partial files, so later sweeps stay cheap. The
// column is NOT NULL, so it is cleared to an empty string rather than NULL.
// Only paths the caller actually removed (or found already gone) are passed
// in; a failed removal keeps its path so a later sweep retries it.
func (r *UploadRepo) ClearExpiredStagingPaths(ctx context.Context, paths []string) (int64, error) {
	var total int64
	for start := 0; start < len(paths); start += 500 {
		end := start + 500
		if end > len(paths) {
			end = len(paths)
		}
		chunk := paths[start:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, p := range chunk {
			placeholders[i] = fmt.Sprintf("$%d", i+1)
			args[i] = p
		}
		ct, err := r.pg.Pool.Exec(ctx, `
			UPDATE upload_sessions
			SET staging_path = ''
			WHERE status = 'expired' AND staging_path IN (`+strings.Join(placeholders, ", ")+`)
		`, args...)
		if err != nil {
			return total, err
		}
		total += ct.RowsAffected()
	}
	return total, nil
}

// CreateUploadedObject inserts a completed storage_objects row.
func (r *UploadRepo) CreateUploadedObject(ctx context.Context, id, familyID, memberID, bucket, objectKey, purpose, contentType string, sizeBytes int64, contentHash, storageBackend string) error {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO storage_objects (
			id, family_id, object_key, bucket, purpose, content_type, size_bytes,
			status, uploaded_by_member_id, storage_backend, content_hash, archive_month
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'active',$8,$9,$10,$11)
	`, id, familyID, objectKey, bucket, purpose, contentType, sizeBytes, memberID, storageBackend, nullableString(contentHash), domain.ArchiveMonthOf(time.Now()))
	return err
}

func (r *UploadRepo) GetMediaObject(ctx context.Context, id string) (MediaObject, error) {
	var m MediaObject
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT so.id, COALESCE(so.family_id::text, ''), so.bucket, so.object_key, so.purpose, so.content_type,
		       so.size_bytes, so.status, so.storage_backend, so.content_hash, COALESCE(f.status, ''),
		       COALESCE(so.thumb_status, 'none'), so.thumb_object_key, so.thumb_content_type,
		       so.thumb_size_bytes, so.thumb_width, so.thumb_height, so.thumb_updated_at
		FROM storage_objects so
		LEFT JOIN families f ON f.id = so.family_id
		WHERE so.id = $1
	`, id).Scan(&m.ID, &m.FamilyID, &m.Bucket, &m.ObjectKey, &m.Purpose, &m.ContentType, &m.SizeBytes,
		&m.Status, &m.StorageBackend, &m.ContentHash, &m.FamilyStatus,
		&m.ThumbStatus, &m.ThumbObjectKey, &m.ThumbContentType, &m.ThumbSizeBytes, &m.ThumbWidth, &m.ThumbHeight, &m.ThumbUpdatedAt)
	if IsNoRows(err) {
		return m, domain.ErrNotFound("媒体对象不存在")
	}
	return m, err
}

// UpdateThumbStatus updates the derived thumbnail metadata on an active
// storage_objects row. Returns updated=false when the row no longer exists or
// is no longer active (e.g. deleted/orphaned concurrently).
func (r *UploadRepo) UpdateThumbStatus(ctx context.Context, id, status string, objectKey, contentType *string, sizeBytes *int64, width, height *int) (bool, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE storage_objects
		SET thumb_status = $2,
		    thumb_object_key = COALESCE($3, thumb_object_key),
		    thumb_content_type = COALESCE($4, thumb_content_type),
		    thumb_size_bytes = COALESCE($5, thumb_size_bytes),
		    thumb_width = COALESCE($6, thumb_width),
		    thumb_height = COALESCE($7, thumb_height),
		    thumb_updated_at = clock_timestamp()
		WHERE id = $1
		  AND status = 'active'
	`, id, status, objectKey, contentType, sizeBytes, width, height)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

// ResetPendingThumbnail resets one active row from 'pending' back to 'none'.
// The pending guard ensures a concurrent attempt that already reached 'ready'
// or 'failed' is never overwritten. Used when a worker panics or fails to
// persist the terminal state so the item can be picked up again.
func (r *UploadRepo) ResetPendingThumbnail(ctx context.Context, id string) (bool, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE storage_objects
		SET thumb_status = 'none',
		    thumb_updated_at = clock_timestamp()
		WHERE id = $1
		  AND status = 'active'
		  AND thumb_status = 'pending'
	`, id)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

// ResetAllPendingThumbnails resets every active 'pending' thumbnail to 'none'.
// The server is single-instance, so at process startup no worker can own a
// pending row; resetting all of them lets backfill regenerate immediately
// instead of waiting for the stale-age timeout.
func (r *UploadRepo) ResetAllPendingThumbnails(ctx context.Context) (int64, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE storage_objects
		SET thumb_status = 'none',
		    thumb_updated_at = clock_timestamp()
		WHERE status = 'active'
		  AND thumb_status = 'pending'
	`)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// ResetReadyThumbnail resets a 'ready' thumbnail to 'none' only when the row
// still carries the exact generation (thumb_updated_at) the caller observed
// missing. If a concurrent request already regenerated a newer ready row this
// is a no-op, so a fresh thumbnail is never clobbered.
func (r *UploadRepo) ResetReadyThumbnail(ctx context.Context, id string, expectedUpdatedAt *time.Time) (bool, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE storage_objects
		SET thumb_status = 'none',
		    thumb_updated_at = clock_timestamp()
		WHERE id = $1
		  AND status = 'active'
		  AND thumb_status = 'ready'
		  AND (thumb_updated_at = $2 OR (thumb_updated_at IS NULL AND $2 IS NULL))
	`, id, expectedUpdatedAt)
	if err != nil {
		return false, err
	}
	return ct.RowsAffected() > 0, nil
}

// ResetStalePendingThumbnails resets active objects stuck in 'pending' since
// before staleBefore back to 'none' so startup backfill or read paths can
// recover them after a crash or killed worker.
func (r *UploadRepo) ResetStalePendingThumbnails(ctx context.Context, staleBefore time.Time) (int64, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE storage_objects
		SET thumb_status = 'none',
		    thumb_updated_at = clock_timestamp()
		WHERE status = 'active'
		  AND thumb_status = 'pending'
		  AND (thumb_updated_at IS NULL OR thumb_updated_at < $1)
	`, staleBefore.UTC())
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// FindAlbumDedup returns the existing active album item id for a content hash.
func (r *UploadRepo) FindAlbumDedup(ctx context.Context, familyID, babyID, contentHash string) (string, bool, error) {
	var id string
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id FROM baby_album_items
		WHERE family_id = $1 AND baby_id = $2 AND content_hash = $3 AND is_deleted = FALSE
		LIMIT 1
	`, familyID, babyID, contentHash).Scan(&id)
	if IsNoRows(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// MarkIneligibleThumbnailsUnavailable transitions active objects that are not
// eligible for server thumbnails (e.g. legacy PDF health documents or avatars)
// from 'none' to 'unavailable' so DB state matches the API contract without
// occupying worker slots.
func (r *UploadRepo) MarkIneligibleThumbnailsUnavailable(ctx context.Context) (int64, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE storage_objects
		SET thumb_status = 'unavailable',
		    thumb_updated_at = clock_timestamp()
		WHERE status = 'active'
		  AND COALESCE(thumb_status, 'none') = 'none'
		  AND (
		    LOWER(content_type) LIKE 'application/pdf%'
		    OR purpose NOT IN ('baby_album', 'diary_photo', 'diaper_photo', 'health_photo', 'health_document')
		    OR (LOWER(content_type) NOT LIKE 'image/%' AND LOWER(content_type) NOT LIKE 'video/%')
		  )
	`)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// ListPendingThumbnailIDs returns active eligible objects whose thumbnail has
// not been generated yet (none) or whose last attempt failed (failed — one
// retry per startup), paginated by id cursor (used by startup backfill). The
// cursor compares uuid to uuid so the primary key index serves the scan.
func (r *UploadRepo) ListPendingThumbnailIDs(ctx context.Context, afterID string, limit int) ([]string, error) {
	if limit < 1 || limit > 1000 {
		limit = 200
	}
	const pendingThumbWhere = `
		WHERE status = 'active'
		  AND COALESCE(thumb_status, 'none') IN ('none', 'failed')
		  AND purpose IN ('baby_album', 'diary_photo', 'diaper_photo', 'health_photo', 'health_document')
		  AND LOWER(content_type) NOT LIKE 'application/pdf%'`
	var rows pgx.Rows
	var err error
	if afterID == "" {
		rows, err = r.pg.Pool.Query(ctx, `
			SELECT id FROM storage_objects`+pendingThumbWhere+`
			ORDER BY id ASC
			LIMIT $1
		`, limit)
	} else {
		rows, err = r.pg.Pool.Query(ctx, `
			SELECT id FROM storage_objects`+pendingThumbWhere+`
			  AND id > $1
			ORDER BY id ASC
			LIMIT $2
		`, afterID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return ids, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
