package repo

import (
	"context"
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
	ID             string
	FamilyID       string
	Bucket         string
	ObjectKey      string
	ContentType    string
	SizeBytes      int64
	Status         string
	StorageBackend string
	ContentHash    *string
	FamilyStatus   string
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

func (r *UploadRepo) GetSessionByID(ctx context.Context, id string) (UploadSession, error) {
	row := r.pg.Pool.QueryRow(ctx, `SELECT `+uploadSessionCols+` FROM upload_sessions WHERE id = $1`, id)
	s, err := scanUploadSession(row)
	if IsNoRows(err) {
		return s, domain.ErrNotFound("上传会话不存在")
	}
	return s, err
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

func (r *UploadRepo) MarkCompleted(ctx context.Context, id, storageObjectID string) error {
	_, err := r.pg.Pool.Exec(ctx, `
		UPDATE upload_sessions
		SET status = 'completed', storage_object_id = $2, updated_at = clock_timestamp()
		WHERE id = $1
	`, id, storageObjectID)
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

func (r *UploadRepo) ExpireStale(ctx context.Context, now time.Time) (int64, error) {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE upload_sessions
		SET status = 'expired', updated_at = clock_timestamp()
		WHERE status IN ('created','uploading') AND expires_at <= $1
	`, now)
	if err != nil {
		return 0, err
	}
	return ct.RowsAffected(), nil
}

// CreateUploadedObject inserts a completed storage_objects row.
func (r *UploadRepo) CreateUploadedObject(ctx context.Context, id, familyID, memberID, bucket, objectKey, purpose, contentType string, sizeBytes int64, contentHash, storageBackend string) error {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO storage_objects (
			id, family_id, object_key, bucket, purpose, content_type, size_bytes,
			status, uploaded_by_member_id, storage_backend, content_hash
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'active',$8,$9,$10)
	`, id, familyID, objectKey, bucket, purpose, contentType, sizeBytes, memberID, storageBackend, nullableString(contentHash))
	return err
}

func (r *UploadRepo) GetMediaObject(ctx context.Context, id string) (MediaObject, error) {
	var m MediaObject
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT so.id, COALESCE(so.family_id::text, ''), so.bucket, so.object_key, so.content_type,
		       so.size_bytes, so.status, so.storage_backend, so.content_hash, COALESCE(f.status, '')
		FROM storage_objects so
		LEFT JOIN families f ON f.id = so.family_id
		WHERE so.id = $1
	`, id).Scan(&m.ID, &m.FamilyID, &m.Bucket, &m.ObjectKey, &m.ContentType, &m.SizeBytes,
		&m.Status, &m.StorageBackend, &m.ContentHash, &m.FamilyStatus)
	if IsNoRows(err) {
		return m, domain.ErrNotFound("媒体对象不存在")
	}
	return m, err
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

func nullableString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
