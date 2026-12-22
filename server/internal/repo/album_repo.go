package repo

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type AlbumRepo struct {
	pg *Postgres
}

func NewAlbumRepo(pg *Postgres) *AlbumRepo {
	return &AlbumRepo{pg: pg}
}

func (r *AlbumRepo) GetStorageLimits(ctx context.Context) (maxFileMB int, signedTTLMinutes int) {
	return getActiveStorageLimits(ctx, r.pg.Pool)
}

func (r *AlbumRepo) CreateStorageObject(ctx context.Context, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType string, sizeBytes int64, refType string, refID *string) (string, error) {
	return insertStorageObject(ctx, r.pg.Pool, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType, sizeBytes, refType, refID)
}

func (r *AlbumRepo) GetStorageObjectsByIDs(ctx context.Context, objectIDs []string) (map[string]StorageObjectMeta, error) {
	return getStorageObjectMetasByIDs(ctx, r.pg.Pool, objectIDs)
}

// GetStorageObjectMetas loads metadata for the given object IDs scoped to one family in a single query.
// IDs that do not belong to the family (or do not exist) are absent from the result.
func (r *AlbumRepo) GetStorageObjectMetas(ctx context.Context, familyID string, objectIDs []string) (map[string]StorageObjectMeta, error) {
	out := make(map[string]StorageObjectMeta, len(objectIDs))
	if len(objectIDs) == 0 {
		return out, nil
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, COALESCE(family_id::text, ''), bucket, object_key, purpose, status, content_type, size_bytes, COALESCE(thumb_status, 'none')
		FROM storage_objects
		WHERE family_id = $1 AND id = ANY($2::uuid[])
	`, familyID, objectIDs)
	if err != nil {
		if IsInvalidTextRep(err) {
			return out, domain.ErrValidation("文件对象 ID 须为合法 UUID")
		}
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var m StorageObjectMeta
		if err := rows.Scan(&m.ID, &m.FamilyID, &m.Bucket, &m.ObjectKey, &m.Purpose, &m.Status, &m.ContentType, &m.SizeBytes, &m.ThumbStatus); err != nil {
			return out, err
		}
		out[m.ID] = m
	}
	return out, rows.Err()
}

const albumSelectCols = `
	ba.id, ba.baby_id, ba.uploader_id, u.username, ba.storage_object_id,
	so.bucket, so.object_key, so.content_type, so.size_bytes, COALESCE(so.thumb_status, 'none'),
	ba.media_type, ba.taken_at, ba.taken_offset_minutes, ba.taken_month, ba.taken_latitude, ba.taken_longitude,
	ba.location_city, ba.location_district, ba.location_source, ba.metadata_source, ba.content_hash,
	ba.title, ba.description, ba.message, ba.caption, ba.tags,
	ba.width, ba.height, ba.duration_sec, ba.is_favorite,
	ba.version, ba.is_deleted, ba.updated_at, b.birthday,
	EXISTS (
		SELECT 1 FROM growth_diary_entries ge
		WHERE ge.family_id = ba.family_id AND ge.baby_id = ba.baby_id
		  AND ge.is_deleted = FALSE AND ge.album_refs @> ARRAY[ba.id]
	) AS milestone_linked
`

const albumFromJoins = `
	FROM baby_album_items ba
	JOIN members u ON u.id = ba.uploader_id AND u.family_id = ba.family_id
	JOIN babies b ON b.id = ba.baby_id AND b.family_id = ba.family_id
	JOIN storage_objects so ON so.id = ba.storage_object_id AND so.family_id = ba.family_id
`

func scanAlbumItem(row pgx.Row) (domain.BabyAlbumItem, error) {
	var it domain.BabyAlbumItem
	var tags []string
	var bday time.Time
	err := row.Scan(
		&it.ID, &it.BabyID, &it.UploaderID, &it.UploaderName, &it.StorageObjectID,
		&it.Bucket, &it.ObjectKey, &it.ContentType, &it.SizeBytes, &it.ThumbStatus,
		&it.MediaType, &it.TakenAt, &it.TakenOffsetMinutes, &it.TakenMonth, &it.TakenLatitude, &it.TakenLongitude,
		&it.LocationCity, &it.LocationDistrict, &it.LocationSource, &it.MetadataSource, &it.ContentHash,
		&it.Title, &it.Description, &it.Message, &it.Caption, &tags,
		&it.Width, &it.Height, &it.DurationSec, &it.IsFavorite,
		&it.Version, &it.IsDeleted, &it.UpdatedAt, &bday,
		&it.MilestoneLinked,
	)
	if err != nil {
		return it, err
	}
	if tags == nil {
		it.Tags = []string{}
	} else {
		it.Tags = tags
	}
	_, it.AgeLabelAtTaken = domain.CalcBabyAge(bday, it.TakenAt)
	return it, nil
}

func (r *AlbumRepo) GetAlbumItemByID(ctx context.Context, familyID, babyID, itemID string) (domain.BabyAlbumItem, error) {
	it, err := scanAlbumItem(r.pg.Pool.QueryRow(ctx, `
		SELECT `+albumSelectCols+albumFromJoins+`
		WHERE ba.id = $1 AND ba.family_id = $2 AND ba.baby_id = $3
	`, itemID, familyID, babyID))
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return it, domain.ErrNotFound("相册条目不存在")
	}
	return it, err
}

func (r *AlbumRepo) CheckAlbumConflictOrReplay(ctx context.Context, familyID, babyID, itemID string) (replay *domain.BabyAlbumItem, conflict bool, err error) {
	var ownerFam, ownerBaby string
	err = r.pg.Pool.QueryRow(ctx, `SELECT family_id, baby_id FROM baby_album_items WHERE id = $1`, itemID).Scan(&ownerFam, &ownerBaby)
	if IsNoRows(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if ownerFam != familyID || ownerBaby != babyID {
		return nil, true, nil
	}
	it, err := r.GetAlbumItemByID(ctx, familyID, babyID, itemID)
	if err != nil {
		return nil, false, err
	}
	return &it, false, nil
}

func (r *AlbumRepo) CreateAlbumItem(ctx context.Context, familyID, babyID, memberID string, req domain.CreateAlbumItemRequest) (domain.BabyAlbumItem, error) {
	tags := req.Tags
	if tags == nil {
		tags = []string{}
	}
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		if IsCheckViolation(err) {
			return domain.BabyAlbumItem{}, domain.ErrValidation("相册条目字段或标签数量不符合约束")
		}
		return domain.BabyAlbumItem{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO baby_album_items (
			id, family_id, baby_id, uploader_id, updated_by_id,
			storage_object_id, media_type, taken_at,
			taken_offset_minutes, taken_latitude, taken_longitude, location_city, location_district,
			location_source, metadata_source, content_hash,
			title, description, message, caption, tags,
			width, height, duration_sec, is_favorite, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $4,
			$5, $6, $7,
			$8, $9, $10, $11, $12,
			$13, $14, $15,
			$16, $17, $18, $19, $20,
			$21, $22, $23, $24, clock_timestamp(), clock_timestamp()
		)
	`, req.ID, familyID, babyID, memberID,
		req.StorageObjectID, req.MediaType, req.TakenAt.UTC(),
		req.TakenOffsetMinutes, req.TakenLatitude, req.TakenLongitude, req.LocationCity, req.LocationDistrict,
		req.LocationSource, req.MetadataSource, nullableString(derefStringPtr(req.ContentHash)),
		req.Title, req.Description, req.Message, req.Caption, tags,
		req.Width, req.Height, req.DurationSec, req.IsFavorite)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			// Same-UUID race: another request inserted this item first.
			_ = tx.Rollback(ctx)
			existing, conflict, cErr := r.CheckAlbumConflictOrReplay(ctx, familyID, babyID, req.ID)
			if cErr != nil {
				return domain.BabyAlbumItem{}, cErr
			}
			if conflict {
				return domain.BabyAlbumItem{}, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
			}
			if existing != nil {
				return *existing, nil
			}
		}
		if IsCheckViolation(err) {
			return domain.BabyAlbumItem{}, domain.ErrValidation("相册条目字段或标签数量不符合约束")
		}
		return domain.BabyAlbumItem{}, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE storage_objects SET ref_entity_type = 'baby_album_item', ref_entity_id = $1
		WHERE id = $2 AND family_id = $3
	`, req.ID, req.StorageObjectID, familyID); err != nil {
		return domain.BabyAlbumItem{}, err
	}
	_, _ = tx.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, familyID)

	if err := tx.Commit(ctx); err != nil {
		return domain.BabyAlbumItem{}, err
	}
	return r.GetAlbumItemByID(ctx, familyID, babyID, req.ID)
}

func (r *AlbumRepo) ListAlbumItems(ctx context.Context, familyID, babyID string, favoriteOnly bool, tag, month, tz string, limit int, cursor string) ([]domain.BabyAlbumItem, *string, error) {
	if limit < 1 || limit > 100 {
		limit = 30
	}
	conds := []string{"ba.family_id = $1", "ba.baby_id = $2", "ba.is_deleted = FALSE", "so.status = 'active'"}
	args := []any{familyID, babyID}

	if favoriteOnly {
		conds = append(conds, "ba.is_favorite = TRUE")
	}
	if strings.TrimSpace(tag) != "" {
		args = append(args, strings.TrimSpace(tag))
		conds = append(conds, fmt.Sprintf("$%d = ANY(ba.tags)", len(args)))
	}
	if strings.TrimSpace(month) != "" {
		loc, err := time.LoadLocation(strings.TrimSpace(tz))
		if err != nil {
			return nil, nil, domain.ErrValidation("tz 须为合法 IANA 时区")
		}
		mStart, err := time.ParseInLocation("2006-01", strings.TrimSpace(month), loc)
		if err != nil {
			return nil, nil, domain.ErrValidation("month 须为 YYYY-MM")
		}
		mEnd := mStart.AddDate(0, 1, 0)
		args = append(args, strings.TrimSpace(month), mStart.UTC(), mEnd.UTC())
		n := len(args)
		conds = append(conds, fmt.Sprintf(
			"((ba.taken_offset_minutes IS NOT NULL AND ba.taken_month = $%d) OR (ba.taken_offset_minutes IS NULL AND ba.taken_at >= $%d AND ba.taken_at < $%d))",
			n-2, n-1, n))
	}
	if cursor != "" {
		if raw, err := base64.RawURLEncoding.DecodeString(cursor); err == nil {
			parts := strings.SplitN(string(raw), "|", 2)
			if len(parts) == 2 {
				if ts, err := time.Parse(time.RFC3339Nano, parts[0]); err == nil {
					args = append(args, ts, parts[1])
					n := len(args)
					conds = append(conds, fmt.Sprintf("(ba.taken_at, ba.id) < ($%d, $%d::uuid)", n-1, n))
				}
			}
		}
	}
	args = append(args, limit+1)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT %s %s
		WHERE %s
		ORDER BY ba.taken_at DESC, ba.id DESC
		LIMIT $%d
	`, albumSelectCols, albumFromJoins, strings.Join(conds, " AND "), len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	items := make([]domain.BabyAlbumItem, 0)
	for rows.Next() {
		it, err := scanAlbumItem(rows)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var nextCursor *string
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		tok := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s|%s", last.TakenAt.UTC().Format(time.RFC3339Nano), last.ID)))
		nextCursor = &tok
	}
	return items, nextCursor, nil
}

func (r *AlbumRepo) UpdateAlbumItem(ctx context.Context, familyID, babyID, itemID, editorID string, req domain.UpdateAlbumItemRequest, expectedVersion *int64) (domain.BabyAlbumItem, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		if IsCheckViolation(err) {
			return domain.BabyAlbumItem{}, domain.ErrValidation("相册条目字段或标签数量不符合约束")
		}
		return domain.BabyAlbumItem{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curVer int64
	var isDel bool
	err = tx.QueryRow(ctx, `
		SELECT version, is_deleted FROM baby_album_items
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 FOR UPDATE
	`, itemID, familyID, babyID).Scan(&curVer, &isDel)
	if IsNoRows(err) || IsInvalidTextRep(err) || isDel {
		return domain.BabyAlbumItem{}, domain.ErrNotFound("相册条目不存在")
	}
	if err != nil {
		if IsCheckViolation(err) {
			return domain.BabyAlbumItem{}, domain.ErrValidation("相册条目字段或标签数量不符合约束")
		}
		return domain.BabyAlbumItem{}, err
	}
	if expectedVersion != nil && curVer != *expectedVersion {
		return domain.BabyAlbumItem{}, domain.ErrPrecondition("相册条目已被家庭成员修改，请刷新后重试")
	}

	var tagSlice []string
	hasTags := false
	if req.Tags != nil {
		hasTags = true
		tagSlice = *req.Tags
		if tagSlice == nil {
			tagSlice = []string{}
		}
	}

	_, err = tx.Exec(ctx, `
		UPDATE baby_album_items
		SET taken_at = COALESCE($4, taken_at),
		    taken_offset_minutes = CASE WHEN $14 THEN NULL ELSE COALESCE($5, taken_offset_minutes) END,
		    location_city = CASE WHEN $15 THEN NULL ELSE COALESCE($6, location_city) END,
		    location_district = CASE WHEN $16 THEN NULL ELSE COALESCE($7, location_district) END,
		    location_source = COALESCE(NULLIF($8, ''), location_source),
		    metadata_source = COALESCE(NULLIF($9, ''), metadata_source),
		    title = CASE WHEN $17 THEN NULL ELSE COALESCE($10, title) END,
		    description = CASE WHEN $18 THEN NULL ELSE COALESCE($11, description) END,
		    message = CASE WHEN $19 THEN NULL ELSE COALESCE($12, message) END,
		    caption = COALESCE($13, caption),
		    tags = CASE WHEN $20 THEN $21 ELSE tags END,
		    is_favorite = COALESCE($22, is_favorite),
		    updated_by_id = $23
		WHERE id = $1 AND family_id = $2 AND baby_id = $3
	`, itemID, familyID, babyID,
		req.TakenAt, req.TakenOffsetMinutes, req.LocationCity, req.LocationDistrict,
		req.LocationSource, req.MetadataSource,
		req.Title, req.Description, req.Message, req.Caption,
		req.ClearTakenOffset, req.ClearLocationCity, req.ClearLocationDistrict,
		req.ClearTitle, req.ClearDescription, req.ClearMessage,
		hasTags, tagSlice, req.IsFavorite, editorID)
	if err != nil {
		if IsCheckViolation(err) {
			return domain.BabyAlbumItem{}, domain.ErrValidation("相册条目字段或标签数量不符合约束")
		}
		return domain.BabyAlbumItem{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.BabyAlbumItem{}, err
	}
	return r.GetAlbumItemByID(ctx, familyID, babyID, itemID)
}

// AlbumItemMeta is the lightweight ownership view used by batch operations so
// permission checks do not re-read the full joined item per ID.
type AlbumItemMeta struct {
	UploaderID string
	IsDeleted  bool
}

func (r *AlbumRepo) GetAlbumItemMetas(ctx context.Context, familyID, babyID string, itemIDs []string) (map[string]AlbumItemMeta, error) {
	out := make(map[string]AlbumItemMeta, len(itemIDs))
	if len(itemIDs) == 0 {
		return out, nil
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, uploader_id, is_deleted
		FROM baby_album_items
		WHERE family_id = $1 AND baby_id = $2 AND id = ANY($3::uuid[])
	`, familyID, babyID, itemIDs)
	if err != nil {
		if IsInvalidTextRep(err) {
			return out, domain.ErrValidation("item_ids 须为合法 UUID")
		}
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var meta AlbumItemMeta
		if err := rows.Scan(&id, &meta.UploaderID, &meta.IsDeleted); err != nil {
			return out, err
		}
		out[id] = meta
	}
	return out, rows.Err()
}

func (r *AlbumRepo) SoftDeleteAlbumItem(ctx context.Context, familyID, babyID, itemID, memberID string) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var objID string
	err = tx.QueryRow(ctx, `
		UPDATE baby_album_items
		SET is_deleted = TRUE, deleted_at = clock_timestamp(), updated_by_id = $4
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
		RETURNING storage_object_id
	`, itemID, familyID, babyID, memberID).Scan(&objID)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return domain.ErrNotFound("相册条目不存在")
	}
	if err != nil {
		return err
	}
	_, _ = tx.Exec(ctx, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1 AND family_id = $2 AND status = 'active'`, objID, familyID)
	if _, err := tx.Exec(ctx, `
		UPDATE growth_diary_entries
		SET album_refs = array_remove(album_refs, $1::uuid)
		WHERE family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
		  AND album_refs @> ARRAY[$1::uuid]
	`, itemID, familyID, babyID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// BatchSoftDeleteAlbumItems soft-deletes up to 50 active items and clears the
// diary album_refs that point at them. Missing or already-deleted IDs are
// treated as done (idempotent) and are not counted.
func (r *AlbumRepo) BatchSoftDeleteAlbumItems(ctx context.Context, familyID, babyID string, itemIDs []string, memberID string) ([]string, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		UPDATE baby_album_items
		SET is_deleted = TRUE, deleted_at = clock_timestamp(), updated_by_id = $4
		WHERE family_id = $1 AND baby_id = $2 AND id = ANY($3::uuid[]) AND is_deleted = FALSE
		RETURNING id, storage_object_id
	`, familyID, babyID, itemIDs, memberID)
	if err != nil {
		if IsInvalidTextRep(err) {
			return nil, domain.ErrValidation("item_ids 须为合法 UUID")
		}
		return nil, err
	}
	var deletedIDs, objectIDs []string
	for rows.Next() {
		var id, objID string
		if err := rows.Scan(&id, &objID); err != nil {
			rows.Close()
			return nil, err
		}
		deletedIDs = append(deletedIDs, id)
		objectIDs = append(objectIDs, objID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(objectIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE storage_objects SET status = 'orphan'
			WHERE family_id = $1 AND id = ANY($2::uuid[]) AND status = 'active'
		`, familyID, objectIDs); err != nil {
			return nil, err
		}
	}
	if len(deletedIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE growth_diary_entries
			SET album_refs = ARRAY(SELECT x FROM unnest(album_refs) AS x WHERE NOT x = ANY($3::uuid[]))
			WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
			  AND album_refs && $3::uuid[]
		`, familyID, babyID, deletedIDs); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return deletedIDs, nil
}

func (r *AlbumRepo) SyncAlbumItems(ctx context.Context, familyID, babyID string, since time.Time, sinceID string, limit int) (domain.AlbumSyncResponse, error) {
	if limit < 1 || limit > 200 {
		limit = 100
	}
	var serverTime time.Time
	_ = r.pg.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&serverTime)

	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+albumSelectCols+albumFromJoins+`
		WHERE ba.family_id = $1 AND ba.baby_id = $2
		  AND (ba.updated_at > $3 OR (ba.updated_at = $3 AND ba.id > $4::uuid))
		ORDER BY ba.updated_at ASC, ba.id ASC
		LIMIT $5
	`, familyID, babyID, since, sinceID, limit+1)
	if err != nil {
		return domain.AlbumSyncResponse{}, err
	}
	defer rows.Close()

	var all []domain.BabyAlbumItem
	for rows.Next() {
		it, err := scanAlbumItem(rows)
		if err != nil {
			return domain.AlbumSyncResponse{}, err
		}
		all = append(all, it)
	}
	if err := rows.Err(); err != nil {
		return domain.AlbumSyncResponse{}, err
	}

	hasMore := false
	if len(all) > limit {
		hasMore = true
		all = all[:limit]
	}

	res := domain.AlbumSyncResponse{
		ServerTime:     serverTime,
		NextSince:      since,
		NextSinceID:    sinceID,
		HasMore:        hasMore,
		UpsertedItems:  []domain.BabyAlbumItem{},
		DeletedItemIDs: []string{},
	}
	for _, it := range all {
		res.NextSince = it.UpdatedAt
		res.NextSinceID = it.ID
		if it.IsDeleted {
			res.DeletedItemIDs = append(res.DeletedItemIDs, it.ID)
		} else {
			res.UpsertedItems = append(res.UpsertedItems, it)
		}
	}
	return res, nil
}

// GetStorageObjectContentHash returns the stored SHA-256 for an object.
func (r *AlbumRepo) GetStorageObjectContentHash(ctx context.Context, objectID string) (string, error) {
	var hash *string
	if err := r.pg.Pool.QueryRow(ctx, `SELECT content_hash FROM storage_objects WHERE id = $1`, objectID).Scan(&hash); err != nil {
		if IsNoRows(err) {
			return "", domain.ErrNotFound("存储对象不存在")
		}
		return "", err
	}
	if hash == nil {
		return "", nil
	}
	return *hash, nil
}

// FindAlbumByContentHash returns an active album item with the same hash.
func (r *AlbumRepo) FindAlbumByContentHash(ctx context.Context, familyID, babyID, contentHash string) (string, bool, error) {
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

func derefStringPtr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// MarkStorageObjectOrphan flags a redundant object so orphan cleanup can reclaim it.
func (r *AlbumRepo) MarkStorageObjectOrphan(ctx context.Context, familyID, objectID string) {
	_, _ = r.pg.Pool.Exec(ctx, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1 AND family_id = $2 AND status = 'active'`, objectID, familyID)
}
