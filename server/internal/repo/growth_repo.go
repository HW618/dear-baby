package repo

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type GrowthRepo struct {
	pg *Postgres
}

func NewGrowthRepo(pg *Postgres) *GrowthRepo {
	return &GrowthRepo{pg: pg}
}

func (r *GrowthRepo) GetStorageLimits(ctx context.Context) (maxFileMB int, signedTTLMinutes int) {
	return getActiveStorageLimits(ctx, r.pg.Pool)
}

func (r *GrowthRepo) CreateStorageObject(ctx context.Context, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType string, sizeBytes int64, refType string, refID *string) (string, error) {
	return insertStorageObject(ctx, r.pg.Pool, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType, sizeBytes, refType, refID)
}

func (r *GrowthRepo) GetStorageObjectsByIDs(ctx context.Context, objectIDs []string) (map[string]StorageObjectMeta, error) {
	return getStorageObjectMetasByIDs(ctx, r.pg.Pool, objectIDs)
}

func (r *GrowthRepo) GetMeasurementByID(ctx context.Context, familyID, babyID, measurementID string) (domain.GrowthMeasurement, error) {
	var m domain.GrowthMeasurement
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT gm.id, gm.baby_id, gm.creator_id, c.username, gm.measured_at,
		       gm.weight_kg, gm.height_cm, gm.head_cm, gm.note, gm.version, gm.is_deleted, gm.updated_at
		FROM growth_measurements gm
		JOIN members c ON c.id = gm.creator_id AND c.family_id = gm.family_id
		WHERE gm.id = $1 AND gm.family_id = $2 AND gm.baby_id = $3
	`, measurementID, familyID, babyID).Scan(
		&m.ID, &m.BabyID, &m.CreatorID, &m.CreatorName, &m.MeasuredAt,
		&m.WeightKg, &m.HeightCm, &m.HeadCm, &m.Note, &m.Version, &m.IsDeleted, &m.UpdatedAt,
	)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return m, domain.ErrNotFound("生长测量记录不存在")
	}
	return m, err
}

func (r *GrowthRepo) CheckMeasurementConflictOrReplay(ctx context.Context, familyID, babyID, measurementID string) (replay *domain.GrowthMeasurement, conflict bool, err error) {
	var ownerFam, ownerBaby string
	err = r.pg.Pool.QueryRow(ctx, `SELECT family_id, baby_id FROM growth_measurements WHERE id = $1`, measurementID).Scan(&ownerFam, &ownerBaby)
	if IsNoRows(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if ownerFam != familyID || ownerBaby != babyID {
		return nil, true, nil
	}
	rec, err := r.GetMeasurementByID(ctx, familyID, babyID, measurementID)
	if err != nil {
		return nil, false, err
	}
	return &rec, false, nil
}

func (r *GrowthRepo) ListMeasurements(ctx context.Context, familyID, babyID string, limit int) ([]domain.GrowthMeasurement, error) {
	if limit < 1 || limit > 500 {
		limit = 200
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT gm.id, gm.baby_id, gm.creator_id, c.username, gm.measured_at,
		       gm.weight_kg, gm.height_cm, gm.head_cm, gm.note, gm.version, gm.is_deleted, gm.updated_at
		FROM growth_measurements gm
		JOIN members c ON c.id = gm.creator_id AND c.family_id = gm.family_id
		WHERE gm.family_id = $1 AND gm.baby_id = $2 AND gm.is_deleted = FALSE
		ORDER BY gm.measured_at DESC, gm.created_at DESC
		LIMIT $3
	`, familyID, babyID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.GrowthMeasurement, 0)
	for rows.Next() {
		var m domain.GrowthMeasurement
		if err := rows.Scan(
			&m.ID, &m.BabyID, &m.CreatorID, &m.CreatorName, &m.MeasuredAt,
			&m.WeightKg, &m.HeightCm, &m.HeadCm, &m.Note, &m.Version, &m.IsDeleted, &m.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *GrowthRepo) GetLatestMeasurement(ctx context.Context, familyID, babyID string) (*domain.GrowthMeasurement, error) {
	rows, err := r.ListMeasurements(ctx, familyID, babyID, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func (r *GrowthRepo) CreateMeasurement(ctx context.Context, familyID, babyID, memberID string, req domain.CreateGrowthMeasurementRequest) (domain.GrowthMeasurement, error) {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO growth_measurements (
			id, family_id, baby_id, creator_id, updated_by_id,
			measured_at, weight_kg, height_cm, head_cm, note, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $4, $5, $6, $7, $8, $9, clock_timestamp(), clock_timestamp())
	`, req.ID, familyID, babyID, memberID, req.MeasuredAt.UTC(), req.WeightKg, req.HeightCm, req.HeadCm, req.Note)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			existing, conflict, cErr := r.CheckMeasurementConflictOrReplay(ctx, familyID, babyID, req.ID)
			if cErr != nil {
				return domain.GrowthMeasurement{}, cErr
			}
			if conflict {
				return domain.GrowthMeasurement{}, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
			}
			if existing != nil {
				return *existing, nil
			}
		}
		if IsCheckViolation(err) {
			return domain.GrowthMeasurement{}, domain.ErrValidation("测量数据超出有效范围或时间无效")
		}
		return domain.GrowthMeasurement{}, err
	}
	_, _ = r.pg.Pool.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, familyID)
	return r.GetMeasurementByID(ctx, familyID, babyID, req.ID)
}

func (r *GrowthRepo) UpdateMeasurement(ctx context.Context, familyID, babyID, measurementID, editorID string, req domain.UpdateGrowthMeasurementRequest, expectedVersion *int64) (domain.GrowthMeasurement, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.GrowthMeasurement{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curVer int64
	var isDel bool
	err = tx.QueryRow(ctx, `
		SELECT version, is_deleted FROM growth_measurements
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 FOR UPDATE
	`, measurementID, familyID, babyID).Scan(&curVer, &isDel)
	if IsNoRows(err) || IsInvalidTextRep(err) || isDel {
		return domain.GrowthMeasurement{}, domain.ErrNotFound("生长测量记录不存在")
	}
	if err != nil {
		return domain.GrowthMeasurement{}, err
	}
	if expectedVersion != nil && curVer != *expectedVersion {
		return domain.GrowthMeasurement{}, domain.ErrPrecondition("测量记录已被家庭成员修改，请刷新后重试")
	}

	_, err = tx.Exec(ctx, `
		UPDATE growth_measurements
		SET measured_at = COALESCE($4, measured_at),
		    weight_kg = CASE WHEN $10 THEN NULL ELSE COALESCE($5, weight_kg) END,
		    height_cm = CASE WHEN $11 THEN NULL ELSE COALESCE($6, height_cm) END,
		    head_cm = CASE WHEN $12 THEN NULL ELSE COALESCE($7, head_cm) END,
		    note = CASE WHEN $13 THEN NULL ELSE COALESCE($8, note) END,
		    updated_by_id = $9
		WHERE id = $1 AND family_id = $2 AND baby_id = $3
	`, measurementID, familyID, babyID, req.MeasuredAt, req.WeightKg, req.HeightCm, req.HeadCm, req.Note, editorID,
		req.ClearWeight, req.ClearHeight, req.ClearHead, req.ClearNote)
	if err != nil {
		if IsCheckViolation(err) {
			return domain.GrowthMeasurement{}, domain.ErrValidation("测量数据超出有效范围或时间无效")
		}
		return domain.GrowthMeasurement{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.GrowthMeasurement{}, err
	}
	return r.GetMeasurementByID(ctx, familyID, babyID, measurementID)
}

func (r *GrowthRepo) SoftDeleteMeasurement(ctx context.Context, familyID, babyID, measurementID, memberID string) error {
	ct, err := r.pg.Pool.Exec(ctx, `
		UPDATE growth_measurements
		SET is_deleted = TRUE, deleted_at = clock_timestamp(), updated_by_id = $4
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
	`, measurementID, familyID, babyID, memberID)
	if IsInvalidTextRep(err) {
		return domain.ErrNotFound("生长测量记录不存在")
	}
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound("生长测量记录不存在")
	}
	return nil
}

func (r *GrowthRepo) ListMilestoneCatalogForBaby(ctx context.Context, familyID, babyID string) ([]domain.MilestoneCatalogItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT mc.id, mc.code, mc.title, mc.stage_label, mc.min_month, mc.max_month,
		       mc.description, mc.sort_order, mc.is_enabled,
		       ge.id, ge.entry_date
		FROM milestone_catalog mc
		LEFT JOIN growth_diary_entries ge
		  ON ge.catalog_code = mc.code
		 AND ge.family_id = $1
		 AND ge.baby_id = $2
		 AND ge.is_deleted = FALSE
		WHERE mc.is_enabled = TRUE
		ORDER BY mc.sort_order ASC, mc.min_month ASC
	`, familyID, babyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.MilestoneCatalogItem, 0)
	for rows.Next() {
		var it domain.MilestoneCatalogItem
		var achievedDate *time.Time
		if err := rows.Scan(
			&it.ID, &it.Code, &it.Title, &it.StageLabel, &it.MinMonth, &it.MaxMonth,
			&it.Description, &it.SortOrder, &it.IsEnabled, &it.AchievedEntryID, &achievedDate,
		); err != nil {
			return nil, err
		}
		if achievedDate != nil {
			s := achievedDate.Format("2006-01-02")
			it.AchievedDate = &s
		}
		it.Achieved = it.AchievedEntryID != nil
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *GrowthRepo) GetDiaryEntryByID(ctx context.Context, familyID, babyID, entryID string) (domain.GrowthDiaryEntry, error) {
	var e domain.GrowthDiaryEntry
	var entryDate time.Time
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT ge.id, ge.baby_id, ge.creator_id, c.username, ge.entry_type, ge.catalog_code,
		       ge.entry_date, ge.title, ge.content, ge.album_refs, ge.version, ge.is_deleted, ge.updated_at
		FROM growth_diary_entries ge
		JOIN members c ON c.id = ge.creator_id AND c.family_id = ge.family_id
		WHERE ge.id = $1 AND ge.family_id = $2 AND ge.baby_id = $3
	`, entryID, familyID, babyID).Scan(
		&e.ID, &e.BabyID, &e.CreatorID, &e.CreatorName, &e.EntryType, &e.CatalogCode,
		&entryDate, &e.Title, &e.Content, &e.AlbumRefs, &e.Version, &e.IsDeleted, &e.UpdatedAt,
	)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return e, domain.ErrNotFound("成长日记条目不存在")
	}
	if err != nil {
		return e, err
	}
	e.EntryDate = entryDate.Format("2006-01-02")
	if e.AlbumRefs == nil {
		e.AlbumRefs = []string{}
	}
	e.Photos = []domain.MediaAttachment{}
	if !e.IsDeleted {
		pm, err := r.loadDiaryPhotos(ctx, familyID, []string{e.ID})
		if err == nil {
			if list, ok := pm[e.ID]; ok {
				e.Photos = list
			}
		}
	}
	return e, nil
}

func (r *GrowthRepo) loadDiaryPhotos(ctx context.Context, familyID string, entryIDs []string) (map[string][]domain.MediaAttachment, error) {
	out := make(map[string][]domain.MediaAttachment, len(entryIDs))
	if len(entryIDs) == 0 {
		return out, nil
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT dp.entry_id, so.id, so.bucket, so.object_key, so.content_type, so.size_bytes, COALESCE(so.thumb_status, 'none'),
		       CASE WHEN so.content_type LIKE 'video/%' THEN 'video' ELSE 'image' END
		FROM diary_entry_photos dp
		JOIN storage_objects so ON so.id = dp.storage_object_id AND so.family_id = dp.family_id
		WHERE dp.family_id = $1 AND dp.entry_id = ANY($2::uuid[]) AND so.status = 'active'
		ORDER BY dp.entry_id, dp.sort_order ASC
	`, familyID, entryIDs)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var eid string
		var att domain.MediaAttachment
		if err := rows.Scan(&eid, &att.StorageObjectID, &att.Bucket, &att.ObjectKey, &att.ContentType, &att.SizeBytes, &att.ThumbStatus, &att.MediaType); err != nil {
			return out, err
		}
		out[eid] = append(out[eid], att)
	}
	return out, rows.Err()
}

// ValidateDiaryAlbumRefs checks that every referenced album item exists in the
// same family and baby, is active, and is not already linked to another entry.
func (r *GrowthRepo) ValidateDiaryAlbumRefs(ctx context.Context, familyID, babyID, excludeEntryID string, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	if len(refs) > 3 {
		return domain.ErrValidation("每条日记最多关联 3 个相册条目")
	}
	seen := make(map[string]struct{}, len(refs))
	for _, id := range refs {
		if _, err := uuid.Parse(id); err != nil {
			return domain.ErrValidation("album_refs 须为合法 UUID")
		}
		if _, ok := seen[id]; ok {
			return domain.ErrValidation("album_refs 不能重复")
		}
		seen[id] = struct{}{}
	}
	var cnt int
	if err := r.pg.Pool.QueryRow(ctx, `
		SELECT count(*) FROM baby_album_items
		WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
		  AND id = ANY($3::uuid[])
	`, familyID, babyID, refs).Scan(&cnt); err != nil {
		return err
	}
	if cnt != len(refs) {
		return domain.ErrUnprocessable("关联相册条目不存在、已删除或不属于当前宝宝")
	}
	if excludeEntryID == "" {
		excludeEntryID = "00000000-0000-0000-0000-000000000000"
	}
	var conflictEntryID string
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id::text FROM growth_diary_entries
		WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
		  AND id <> $3::uuid AND album_refs && $4::uuid[]
		LIMIT 1
	`, familyID, babyID, excludeEntryID, refs).Scan(&conflictEntryID)
	if err == nil {
		return domain.ErrConflict(domain.ErrCodeConflict, "照片已关联其他里程碑，请编辑原记录", map[string]any{
			"entry_id": conflictEntryID,
		})
	}
	if !IsNoRows(err) {
		return err
	}
	return nil
}

func (r *GrowthRepo) CheckDiaryConflictOrReplay(ctx context.Context, familyID, babyID, entryID string) (replay *domain.GrowthDiaryEntry, conflict bool, err error) {
	var ownerFam, ownerBaby string
	err = r.pg.Pool.QueryRow(ctx, `SELECT family_id, baby_id FROM growth_diary_entries WHERE id = $1`, entryID).Scan(&ownerFam, &ownerBaby)
	if IsNoRows(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if ownerFam != familyID || ownerBaby != babyID {
		return nil, true, nil
	}
	rec, err := r.GetDiaryEntryByID(ctx, familyID, babyID, entryID)
	if err != nil {
		return nil, false, err
	}
	return &rec, false, nil
}

func (r *GrowthRepo) ListDiaryEntries(ctx context.Context, familyID, babyID, entryType string, limit int, cursor string) ([]domain.GrowthDiaryEntry, *string, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	cond := `ge.family_id = $1 AND ge.baby_id = $2 AND ge.is_deleted = FALSE`
	args := []any{familyID, babyID}
	if entryType == "milestone" || entryType == "wish" {
		args = append(args, entryType)
		cond += fmt.Sprintf(" AND ge.entry_type = $%d", len(args))
	}
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err == nil {
			parts := strings.SplitN(string(raw), "|", 3)
			if len(parts) == 3 {
				if cDate, err1 := time.Parse("2006-01-02", parts[0]); err1 == nil {
					if cCreated, err2 := time.Parse(time.RFC3339Nano, parts[1]); err2 == nil {
						args = append(args, cDate, cCreated, parts[2])
						n := len(args)
						cond += fmt.Sprintf(" AND (ge.entry_date, ge.created_at, ge.id) < ($%d, $%d, $%d::uuid)", n-2, n-1, n)
					}
				}
			}
		}
	}
	args = append(args, limit+1)
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT ge.id, ge.baby_id, ge.creator_id, c.username, ge.entry_type, ge.catalog_code,
		       ge.entry_date, ge.title, ge.content, ge.album_refs, ge.version, ge.is_deleted, ge.updated_at, ge.created_at
		FROM growth_diary_entries ge
		JOIN members c ON c.id = ge.creator_id AND c.family_id = ge.family_id
		WHERE `+cond+`
		ORDER BY ge.entry_date DESC, ge.created_at DESC, ge.id DESC
		LIMIT $`+fmt.Sprintf("%d", len(args)), args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	entries := make([]domain.GrowthDiaryEntry, 0)
	createdTimes := make([]time.Time, 0)
	ids := make([]string, 0)
	for rows.Next() {
		var e domain.GrowthDiaryEntry
		var ed, cAt time.Time
		if err := rows.Scan(
			&e.ID, &e.BabyID, &e.CreatorID, &e.CreatorName, &e.EntryType, &e.CatalogCode,
			&ed, &e.Title, &e.Content, &e.AlbumRefs, &e.Version, &e.IsDeleted, &e.UpdatedAt, &cAt,
		); err != nil {
			return nil, nil, err
		}
		e.EntryDate = ed.Format("2006-01-02")
		if e.AlbumRefs == nil {
			e.AlbumRefs = []string{}
		}
		e.Photos = []domain.MediaAttachment{}
		entries = append(entries, e)
		createdTimes = append(createdTimes, cAt)
		ids = append(ids, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(entries) > limit {
		entries = entries[:limit]
		ids = ids[:limit]
		last := entries[limit-1]
		lastCreated := createdTimes[limit-1]
		tok := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s|%s|%s", last.EntryDate, lastCreated.UTC().Format(time.RFC3339Nano), last.ID)))
		nextCursor = &tok
	}

	photoMap, err := r.loadDiaryPhotos(ctx, familyID, ids)
	if err == nil {
		for i := range entries {
			if list, ok := photoMap[entries[i].ID]; ok {
				entries[i].Photos = list
			}
		}
	}
	return entries, nextCursor, nil
}

func (r *GrowthRepo) CreateDiaryEntry(ctx context.Context, familyID, babyID, memberID string, entryDate time.Time, req domain.CreateDiaryEntryRequest) (domain.GrowthDiaryEntry, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.GrowthDiaryEntry{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if req.CatalogCode != nil && strings.TrimSpace(*req.CatalogCode) != "" {
		code := strings.TrimSpace(*req.CatalogCode)
		var exists bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM milestone_catalog WHERE code = $1 AND is_enabled = TRUE)`, code).Scan(&exists)
		if !exists {
			return domain.GrowthDiaryEntry{}, domain.ErrValidation("里程碑参考编码不存在或已停用")
		}
		req.CatalogCode = &code
	} else {
		req.CatalogCode = nil
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO growth_diary_entries (
			id, family_id, baby_id, creator_id, updated_by_id,
			entry_type, catalog_code, entry_date, title, content, album_refs,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $4, $5, $6, $7, $8, $9, $10, clock_timestamp(), clock_timestamp())
	`, req.ID, familyID, babyID, memberID, req.EntryType, req.CatalogCode, entryDate, req.Title, req.Content, req.AlbumRefs)
	if err != nil {
		if c, ok := IsUniqueViolation(err); ok {
			if strings.Contains(c, "milestone_catalog") {
				return domain.GrowthDiaryEntry{}, domain.ErrConflict(domain.ErrCodeConflict, "该里程碑已记录过，请直接编辑现有记录")
			}
			// Same-UUID race: another request inserted this entry first.
			_ = tx.Rollback(ctx)
			existing, conflict, cErr := r.CheckDiaryConflictOrReplay(ctx, familyID, babyID, req.ID)
			if cErr != nil {
				return domain.GrowthDiaryEntry{}, cErr
			}
			if conflict {
				return domain.GrowthDiaryEntry{}, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
			}
			if existing != nil {
				return *existing, nil
			}
		}
		if IsCheckViolation(err) {
			return domain.GrowthDiaryEntry{}, domain.ErrValidation("日记内容不符合约束")
		}
		return domain.GrowthDiaryEntry{}, err
	}

	if err := bindDiaryPhotosTx(ctx, tx, familyID, req.ID, req.PhotoObjectIDs); err != nil {
		return domain.GrowthDiaryEntry{}, err
	}

	_, _ = tx.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, familyID)
	if err := tx.Commit(ctx); err != nil {
		return domain.GrowthDiaryEntry{}, err
	}
	return r.GetDiaryEntryByID(ctx, familyID, babyID, req.ID)
}

func (r *GrowthRepo) UpdateDiaryEntry(ctx context.Context, familyID, babyID, entryID, editorID string, entryDate *time.Time, title, content *string, photoObjectIDs, albumRefs *[]string, clearContent bool, expectedVersion *int64) (domain.GrowthDiaryEntry, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.GrowthDiaryEntry{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curVer int64
	var isDel bool
	err = tx.QueryRow(ctx, `
		SELECT version, is_deleted FROM growth_diary_entries
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 FOR UPDATE
	`, entryID, familyID, babyID).Scan(&curVer, &isDel)
	if IsNoRows(err) || IsInvalidTextRep(err) || isDel {
		return domain.GrowthDiaryEntry{}, domain.ErrNotFound("成长日记条目不存在")
	}
	if err != nil {
		return domain.GrowthDiaryEntry{}, err
	}
	if expectedVersion != nil && curVer != *expectedVersion {
		return domain.GrowthDiaryEntry{}, domain.ErrPrecondition("日记条目已被家庭成员修改，请刷新后重试")
	}

	_, err = tx.Exec(ctx, `
		UPDATE growth_diary_entries
		SET entry_date = COALESCE($4, entry_date),
		    title = COALESCE($5, title),
		    content = CASE WHEN $9 THEN NULL ELSE COALESCE($6, content) END,
		    album_refs = COALESCE($8::uuid[], album_refs),
		    updated_by_id = $7
		WHERE id = $1 AND family_id = $2 AND baby_id = $3
	`, entryID, familyID, babyID, entryDate, title, content, editorID, albumRefs, clearContent)
	if err != nil {
		return domain.GrowthDiaryEntry{}, err
	}

	if photoObjectIDs != nil {
		prevRows, err := tx.Query(ctx, `SELECT storage_object_id FROM diary_entry_photos WHERE entry_id = $1 AND family_id = $2`, entryID, familyID)
		if err != nil {
			return domain.GrowthDiaryEntry{}, err
		}
		var prevIDs []string
		for prevRows.Next() {
			var oid string
			if err := prevRows.Scan(&oid); err == nil {
				prevIDs = append(prevIDs, oid)
			}
		}
		prevRows.Close()

		if _, err := tx.Exec(ctx, `DELETE FROM diary_entry_photos WHERE entry_id = $1 AND family_id = $2`, entryID, familyID); err != nil {
			return domain.GrowthDiaryEntry{}, err
		}
		if err := bindDiaryPhotosTx(ctx, tx, familyID, entryID, *photoObjectIDs); err != nil {
			return domain.GrowthDiaryEntry{}, err
		}
		keep := make(map[string]struct{}, len(*photoObjectIDs))
		for _, id := range *photoObjectIDs {
			keep[id] = struct{}{}
		}
		for _, pid := range prevIDs {
			if _, ok := keep[pid]; !ok {
				_, _ = tx.Exec(ctx, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1 AND family_id = $2 AND status = 'active'`, pid, familyID)
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.GrowthDiaryEntry{}, err
	}
	return r.GetDiaryEntryByID(ctx, familyID, babyID, entryID)
}

func (r *GrowthRepo) SoftDeleteDiaryEntry(ctx context.Context, familyID, babyID, entryID, memberID string, deleteLinkedPhotos bool) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var albumRefs []string
	err = tx.QueryRow(ctx, `
		UPDATE growth_diary_entries
		SET is_deleted = TRUE, deleted_at = clock_timestamp(), updated_by_id = $4
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
		RETURNING album_refs
	`, entryID, familyID, babyID, memberID).Scan(&albumRefs)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return domain.ErrNotFound("成长日记条目不存在")
	}
	if err != nil {
		return err
	}

	if deleteLinkedPhotos && len(albumRefs) > 0 {
		// Orphan the storage objects before tombstoning their album rows so the
		// subquery still sees the active items.
		if _, err := tx.Exec(ctx, `
			UPDATE storage_objects
			SET status = 'orphan'
			WHERE family_id = $1 AND status = 'active'
			  AND id IN (
			      SELECT storage_object_id FROM baby_album_items
			      WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
			        AND id = ANY($3::uuid[])
			  )
		`, familyID, babyID, albumRefs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE baby_album_items
			SET is_deleted = TRUE, deleted_at = clock_timestamp(), updated_by_id = $4
			WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
			  AND id = ANY($3::uuid[])
		`, familyID, babyID, albumRefs, memberID); err != nil {
			return err
		}
		// Clear these refs from any other live entry (legacy data may share them).
		if _, err := tx.Exec(ctx, `
			UPDATE growth_diary_entries
			SET album_refs = ARRAY(SELECT x FROM unnest(album_refs) AS x WHERE NOT x = ANY($3::uuid[]))
			WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
			  AND album_refs && $3::uuid[]
		`, familyID, babyID, albumRefs); err != nil {
			return err
		}
	}

	_, _ = tx.Exec(ctx, `
		UPDATE storage_objects
		SET status = 'orphan'
		WHERE family_id = $1
		  AND id IN (SELECT storage_object_id FROM diary_entry_photos WHERE entry_id = $2 AND family_id = $1)
		  AND status = 'active'
	`, familyID, entryID)

	return tx.Commit(ctx)
}

func bindDiaryPhotosTx(ctx context.Context, tx Tx, familyID, entryID string, objectIDs []string) error {
	for i, oid := range objectIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO diary_entry_photos (entry_id, storage_object_id, family_id, sort_order)
			VALUES ($1, $2, $3, $4)
		`, entryID, oid, familyID, i); err != nil {
			return domain.ErrUnprocessable("日记配图绑定失败，请确认对象归属和数量上限")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE storage_objects SET ref_entity_type = 'growth_diary_entry', ref_entity_id = $1
			WHERE id = $2 AND family_id = $3
		`, entryID, oid, familyID); err != nil {
			return err
		}
	}
	return nil
}

func (r *GrowthRepo) SyncGrowth(ctx context.Context, familyID, babyID string, since time.Time, sinceID string, limit int, includeDiary bool) (domain.GrowthSyncResponse, error) {
	if limit < 1 || limit > 500 {
		limit = 200
	}
	var serverTime time.Time
	_ = r.pg.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&serverTime)

	type taggedRow = taggedGrowthRow
	var merged []taggedRow

	mRows, err := r.pg.Pool.Query(ctx, `
		SELECT gm.id, gm.baby_id, gm.creator_id, c.username, gm.measured_at,
		       gm.weight_kg, gm.height_cm, gm.head_cm, gm.note, gm.version, gm.is_deleted, gm.updated_at
		FROM growth_measurements gm
		JOIN members c ON c.id = gm.creator_id AND c.family_id = gm.family_id
		WHERE gm.family_id = $1 AND gm.baby_id = $2
		  AND (gm.updated_at > $3 OR (gm.updated_at = $3 AND gm.id > $4::uuid))
		ORDER BY gm.updated_at ASC, gm.id ASC
		LIMIT $5
	`, familyID, babyID, since, sinceID, limit+1)
	if err != nil {
		return domain.GrowthSyncResponse{}, err
	}
	for mRows.Next() {
		var m domain.GrowthMeasurement
		if err := mRows.Scan(
			&m.ID, &m.BabyID, &m.CreatorID, &m.CreatorName, &m.MeasuredAt,
			&m.WeightKg, &m.HeightCm, &m.HeadCm, &m.Note, &m.Version, &m.IsDeleted, &m.UpdatedAt,
		); err != nil {
			mRows.Close()
			return domain.GrowthSyncResponse{}, err
		}
		mc := m
		merged = append(merged, taggedRow{kind: "m", uAt: m.UpdatedAt, id: m.ID, m: &mc})
	}
	mRows.Close()

	if includeDiary {
		eRows, err := r.pg.Pool.Query(ctx, `
			SELECT ge.id, ge.baby_id, ge.creator_id, c.username, ge.entry_type, ge.catalog_code,
			       ge.entry_date, ge.title, ge.content, ge.album_refs, ge.version, ge.is_deleted, ge.updated_at
			FROM growth_diary_entries ge
			JOIN members c ON c.id = ge.creator_id AND c.family_id = ge.family_id
			WHERE ge.family_id = $1 AND ge.baby_id = $2
			  AND (ge.updated_at > $3 OR (ge.updated_at = $3 AND ge.id > $4::uuid))
			ORDER BY ge.updated_at ASC, ge.id ASC
			LIMIT $5
		`, familyID, babyID, since, sinceID, limit+1)
		if err != nil {
			return domain.GrowthSyncResponse{}, err
		}
		var entryIDs []string
		for eRows.Next() {
			var e domain.GrowthDiaryEntry
			var ed time.Time
			if err := eRows.Scan(
				&e.ID, &e.BabyID, &e.CreatorID, &e.CreatorName, &e.EntryType, &e.CatalogCode,
				&ed, &e.Title, &e.Content, &e.AlbumRefs, &e.Version, &e.IsDeleted, &e.UpdatedAt,
			); err != nil {
				eRows.Close()
				return domain.GrowthSyncResponse{}, err
			}
			e.EntryDate = ed.Format("2006-01-02")
			if e.AlbumRefs == nil {
				e.AlbumRefs = []string{}
			}
			e.Photos = []domain.MediaAttachment{}
			if !e.IsDeleted {
				entryIDs = append(entryIDs, e.ID)
			}
			ec := e
			merged = append(merged, taggedRow{kind: "e", uAt: e.UpdatedAt, id: e.ID, e: &ec})
		}
		eRows.Close()

		photoMap, _ := r.loadDiaryPhotos(ctx, familyID, entryIDs)
		for i := range merged {
			if merged[i].e != nil {
				if list, ok := photoMap[merged[i].e.ID]; ok {
					merged[i].e.Photos = list
				}
			}
		}
	}

	// Sort merged rows by (updated_at ASC, id ASC) so tuple cursor pagination across both tables never skips items
	sortTaggedGrowthRows(merged)
	hasMore := false
	if len(merged) > limit {
		hasMore = true
		merged = merged[:limit]
	}

	res := domain.GrowthSyncResponse{
		ServerTime:            serverTime,
		NextSince:             since,
		NextSinceID:           sinceID,
		HasMore:               hasMore,
		UpsertedMeasurements:  []domain.GrowthMeasurement{},
		DeletedMeasurementIDs: []string{},
		UpsertedDiaryEntries:  []domain.GrowthDiaryEntry{},
		DeletedDiaryEntryIDs:  []string{},
	}
	for _, row := range merged {
		res.NextSince = row.uAt
		res.NextSinceID = row.id
		if row.kind == "m" {
			if row.m.IsDeleted {
				res.DeletedMeasurementIDs = append(res.DeletedMeasurementIDs, row.m.ID)
			} else {
				res.UpsertedMeasurements = append(res.UpsertedMeasurements, *row.m)
			}
		} else {
			if row.e.IsDeleted {
				res.DeletedDiaryEntryIDs = append(res.DeletedDiaryEntryIDs, row.e.ID)
			} else {
				res.UpsertedDiaryEntries = append(res.UpsertedDiaryEntries, *row.e)
			}
		}
	}
	return res, nil
}

type taggedGrowthRow struct {
	kind string
	uAt  time.Time
	id   string
	m    *domain.GrowthMeasurement
	e    *domain.GrowthDiaryEntry
}

func sortTaggedGrowthRows(rows []taggedGrowthRow) {
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].uAt.Equal(rows[j].uAt) {
			return rows[i].uAt.Before(rows[j].uAt)
		}
		return rows[i].id < rows[j].id
	})
}
