package repo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type CareRepo struct {
	pg *Postgres
}

func NewCareRepo(pg *Postgres) *CareRepo {
	return &CareRepo{pg: pg}
}

const careSelectCols = `
	cr.id, cr.baby_id, cr.creator_id, c.username, c.is_active,
	cr.ended_by_id, e.username, cr.updated_by_id,
	cr.category, cr.sub_type, cr.start_time, cr.end_time, cr.status,
	cr.detail_payload, cr.detail_schema_version, cr.note, cr.tags,
	cr.is_backfill, cr.source, cr.is_deleted, cr.version, cr.updated_at
`

const careFromJoins = `
	FROM care_records cr
	JOIN members c ON c.id = cr.creator_id AND c.family_id = cr.family_id
	LEFT JOIN members e ON e.id = cr.ended_by_id AND e.family_id = cr.family_id
`

func (r *CareRepo) GetStorageLimits(ctx context.Context) (maxFileMB int, signedTTLMinutes int) {
	return getActiveStorageLimits(ctx, r.pg.Pool)
}

func (r *CareRepo) CreateStorageObject(ctx context.Context, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType string, sizeBytes int64, refType string, refID *string) (string, error) {
	return insertStorageObject(ctx, r.pg.Pool, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType, sizeBytes, refType, refID)
}

func (r *CareRepo) GetStorageObjectByID(ctx context.Context, objectID string) (StorageObjectMeta, error) {
	return getStorageObjectMetaByID(ctx, r.pg.Pool, objectID)
}

func (r *CareRepo) VerifyBabyInFamily(ctx context.Context, familyID, babyID string) error {
	var exists bool
	err := r.pg.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM babies WHERE id = $1 AND family_id = $2)`, babyID, familyID).Scan(&exists)
	if IsInvalidTextRep(err) {
		return domain.ErrNotFound("宝宝档案不存在")
	}
	if err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound("宝宝档案不存在")
	}
	return nil
}

func (r *CareRepo) GetBabyBirthday(ctx context.Context, familyID, babyID string) (time.Time, error) {
	var birthday time.Time
	err := r.pg.Pool.QueryRow(ctx, `SELECT birthday FROM babies WHERE id = $1 AND family_id = $2`, babyID, familyID).Scan(&birthday)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return time.Time{}, domain.ErrNotFound("宝宝档案不存在")
	}
	if err != nil {
		return time.Time{}, err
	}
	return birthday, nil
}

func (r *CareRepo) GetCareRecordByID(ctx context.Context, familyID, babyID, recordID string) (domain.CareRecord, error) {
	rec, err := scanCareRecord(r.pg.Pool.QueryRow(ctx, `
		SELECT `+careSelectCols+careFromJoins+`
		WHERE cr.id = $1 AND cr.family_id = $2 AND cr.baby_id = $3
	`, recordID, familyID, babyID))
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return rec, domain.ErrNotFound("护理记录不存在")
	}
	if err != nil {
		return rec, err
	}
	if !rec.IsDeleted {
		if pm, pErr := r.loadCarePhotos(ctx, familyID, []string{rec.ID}); pErr == nil {
			if list, ok := pm[rec.ID]; ok {
				rec.Photos = list
			}
		}
	}
	return rec, nil
}

func (r *CareRepo) loadCarePhotos(ctx context.Context, familyID string, recordIDs []string) (map[string][]domain.MediaAttachment, error) {
	out := make(map[string][]domain.MediaAttachment, len(recordIDs))
	if len(recordIDs) == 0 {
		return out, nil
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT cp.record_id, so.id, so.bucket, so.object_key, so.content_type, so.size_bytes
		FROM care_record_photos cp
		JOIN storage_objects so ON so.id = cp.storage_object_id AND so.family_id = cp.family_id
		WHERE cp.family_id = $1 AND cp.record_id = ANY($2::uuid[]) AND so.status = 'active'
		ORDER BY cp.record_id, cp.sort_order ASC
	`, familyID, recordIDs)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var rid string
		var att domain.MediaAttachment
		if err := rows.Scan(&rid, &att.StorageObjectID, &att.Bucket, &att.ObjectKey, &att.ContentType, &att.SizeBytes); err != nil {
			return out, err
		}
		out[rid] = append(out[rid], att)
	}
	return out, rows.Err()
}

type DuplicateCheckResult struct {
	Found       bool
	RecordID    string
	CreatorID   string
	CreatorName string
	SubType     string
	StartTime   time.Time
}

// CheckRecordIDConflictOrReplay inspects whether a client UUID is already used by another family
// or belongs to the current family (idempotent replay).
func (r *CareRepo) CheckRecordIDConflictOrReplay(ctx context.Context, familyID, babyID, recordID string) (replay *domain.CareRecord, conflict bool, err error) {
	var ownerFamily, ownerBaby string
	err = r.pg.Pool.QueryRow(ctx, `SELECT family_id, baby_id FROM care_records WHERE id = $1`, recordID).Scan(&ownerFamily, &ownerBaby)
	if IsNoRows(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if ownerFamily != familyID || ownerBaby != babyID {
		return nil, true, nil
	}
	rec, err := r.GetCareRecordByID(ctx, familyID, babyID, recordID)
	if err != nil {
		return nil, false, err
	}
	return &rec, false, nil
}

// FindRecentDuplicate checks 5-minute family-wide same-category duplication (API-SPEC.md §4.3).
func (r *CareRepo) FindRecentDuplicate(ctx context.Context, familyID, category string, startTime time.Time) (DuplicateCheckResult, error) {
	var res DuplicateCheckResult
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT cr.id, cr.creator_id, c.username, cr.sub_type, cr.start_time
		FROM care_records cr
		JOIN members c ON c.id = cr.creator_id AND c.family_id = cr.family_id
		WHERE cr.family_id = $1
		  AND cr.category = $2
		  AND cr.is_deleted = FALSE
		  AND cr.start_time >= ($3::timestamptz - INTERVAL '5 minutes')
		ORDER BY cr.start_time DESC
		LIMIT 1
	`, familyID, category, startTime).Scan(&res.RecordID, &res.CreatorID, &res.CreatorName, &res.SubType, &res.StartTime)
	if IsNoRows(err) {
		return res, nil
	}
	if err != nil {
		return res, err
	}
	res.Found = true
	return res, nil
}

type CreateCareParams struct {
	ID                  string
	FamilyID            string
	BabyID              string
	CreatorID           string
	Category            string
	SubType             string
	StartTime           time.Time
	EndTime             *time.Time
	Status              string
	DetailPayload       map[string]any
	DetailSchemaVersion int
	Note                *string
	Tags                []string
	IsBackfill          bool
	Source              string
	PhotoObjectIDs      []string
}

func bindCarePhotosTx(ctx context.Context, tx Tx, familyID, recordID string, objectIDs []string) error {
	for i, oid := range objectIDs {
		if _, err := tx.Exec(ctx, `
			INSERT INTO care_record_photos (record_id, storage_object_id, family_id, sort_order)
			VALUES ($1, $2, $3, $4)
		`, recordID, oid, familyID, i); err != nil {
			return domain.ErrUnprocessable("记录照片绑定失败，请确认记录类型与图片归属")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE storage_objects SET ref_entity_type = 'care_record', ref_entity_id = $1
			WHERE id = $2 AND family_id = $3
		`, recordID, oid, familyID); err != nil {
			return err
		}
	}
	return nil
}

func (r *CareRepo) CreateCareRecord(ctx context.Context, p CreateCareParams) (domain.CareRecord, error) {
	var rec domain.CareRecord
	payloadBytes, err := json.Marshal(p.DetailPayload)
	if err != nil {
		return rec, err
	}
	tags := p.Tags
	if tags == nil {
		tags = []string{}
	}
	var endedByID *string
	if p.Category == domain.CareCategorySleep && p.Status == domain.CareStatusCompleted {
		endedByID = &p.CreatorID
	}

	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rec, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO care_records (
			id, family_id, baby_id, creator_id, ended_by_id, updated_by_id,
			category, sub_type, start_time, end_time, status,
			detail_payload, detail_schema_version, note, tags,
			is_backfill, source, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $4,
			$6, $7, $8, $9, $10,
			$11::jsonb, $12, $13, $14,
			$15, $16, clock_timestamp(), clock_timestamp()
		)
	`, p.ID, p.FamilyID, p.BabyID, p.CreatorID, endedByID,
		p.Category, p.SubType, p.StartTime, p.EndTime, p.Status,
		string(payloadBytes), p.DetailSchemaVersion, p.Note, tags,
		p.IsBackfill, p.Source)
	if err != nil {
		// Concurrent retries of the same client UUID can lose the INSERT race; map the
		// unique violation to the documented idempotent replay / cross-family conflict.
		if _, ok := IsUniqueViolation(err); ok {
			_ = tx.Rollback(ctx)
			existing, conflict, cErr := r.CheckRecordIDConflictOrReplay(ctx, p.FamilyID, p.BabyID, p.ID)
			if cErr != nil {
				return rec, cErr
			}
			if conflict {
				return rec, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
			}
			if existing != nil {
				return *existing, nil
			}
		}
		if IsCheckViolation(err) {
			return rec, domain.ErrValidation("护理记录时间或状态不符合约束")
		}
		return rec, err
	}
	if len(p.PhotoObjectIDs) > 0 {
		if err := bindCarePhotosTx(ctx, tx, p.FamilyID, p.ID, p.PhotoObjectIDs); err != nil {
			return rec, err
		}
	}
	_, _ = tx.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, p.FamilyID)
	if err := tx.Commit(ctx); err != nil {
		return rec, err
	}
	return r.GetCareRecordByID(ctx, p.FamilyID, p.BabyID, p.ID)
}

func (r *CareRepo) UpdateCareRecord(
	ctx context.Context,
	familyID, babyID, recordID, editorID string,
	subType string,
	startTime time.Time,
	endTime *time.Time,
	detailPayload map[string]any,
	schemaVer int,
	note *string,
	tags []string,
	photoObjectIDs *[]string,
	expectedVersion *int64,
) (domain.CareRecord, error) {
	var rec domain.CareRecord
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rec, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curVer int64
	var curStatus string
	var isDeleted bool
	err = tx.QueryRow(ctx, `
		SELECT version, status, is_deleted
		FROM care_records
		WHERE id = $1 AND family_id = $2 AND baby_id = $3
		FOR UPDATE
	`, recordID, familyID, babyID).Scan(&curVer, &curStatus, &isDeleted)
	if IsNoRows(err) || IsInvalidTextRep(err) || isDeleted {
		return rec, domain.ErrNotFound("护理记录不存在或已删除")
	}
	if err != nil {
		return rec, err
	}
	if expectedVersion != nil && curVer != *expectedVersion {
		return rec, domain.ErrPrecondition("记录已被家庭成员修改，请刷新后重试")
	}
	if curStatus == domain.CareStatusInProgress && endTime != nil {
		return rec, domain.ErrConflict(domain.ErrCodeConflict, "进行中的睡眠记录不能直接设置 end_time，请调用 /sleep/stop 结束计时")
	}

	payloadBytes, err := json.Marshal(detailPayload)
	if err != nil {
		return rec, err
	}
	if tags == nil {
		tags = []string{}
	}

	_, err = tx.Exec(ctx, `
		UPDATE care_records
		SET sub_type = $4,
		    start_time = $5,
		    end_time = $6,
		    detail_payload = $7::jsonb,
		    detail_schema_version = $8,
		    note = $9,
		    tags = $10,
		    updated_by_id = $11
		WHERE id = $1 AND family_id = $2 AND baby_id = $3
	`, recordID, familyID, babyID, subType, startTime, endTime, string(payloadBytes), schemaVer, note, tags, editorID)
	if err != nil {
		if IsCheckViolation(err) {
			return rec, domain.ErrValidation("护理记录时间或状态不符合约束")
		}
		return rec, err
	}
	if photoObjectIDs != nil {
		prevRows, err := tx.Query(ctx, `SELECT storage_object_id FROM care_record_photos WHERE record_id = $1 AND family_id = $2`, recordID, familyID)
		if err != nil {
			return rec, err
		}
		var prevIDs []string
		for prevRows.Next() {
			var oid string
			if err := prevRows.Scan(&oid); err == nil {
				prevIDs = append(prevIDs, oid)
			}
		}
		prevRows.Close()

		if _, err := tx.Exec(ctx, `DELETE FROM care_record_photos WHERE record_id = $1 AND family_id = $2`, recordID, familyID); err != nil {
			return rec, err
		}
		if err := bindCarePhotosTx(ctx, tx, familyID, recordID, *photoObjectIDs); err != nil {
			return rec, err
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
		return rec, err
	}
	return r.GetCareRecordByID(ctx, familyID, babyID, recordID)
}

func (r *CareRepo) SoftDeleteCareRecord(ctx context.Context, familyID, babyID, recordID, memberID string) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE care_records
		SET is_deleted = TRUE,
		    deleted_at = clock_timestamp(),
		    updated_by_id = $4
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND is_deleted = FALSE
	`, recordID, familyID, babyID, memberID)
	if IsInvalidTextRep(err) {
		return domain.ErrNotFound("护理记录不存在")
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound("护理记录不存在")
	}
	_, _ = tx.Exec(ctx, `
		UPDATE storage_objects
		SET status = 'orphan'
		WHERE family_id = $1
		  AND id IN (SELECT storage_object_id FROM care_record_photos WHERE record_id = $2 AND family_id = $1)
		  AND status = 'active'
	`, familyID, recordID)
	return tx.Commit(ctx)
}

// GetDayCareStats calculates normalized daily stats for a baby on [dayStartUTC, dayEndUTC).
func (r *CareRepo) GetDayCareStats(ctx context.Context, familyID, babyID, dateStr string, dayStartUTC, dayEndUTC time.Time) (domain.DayCareStats, error) {
	stats := domain.DayCareStats{Date: dateStr}
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE
				WHEN category = 'feeding' AND sub_type IN ('formula', 'bottle')
				 AND start_time >= $3 AND start_time < $4
				THEN COALESCE((detail_payload->>'amount_ml')::int, 0)
				ELSE 0 END), 0)::int AS total_milk_ml,
			COALESCE(COUNT(*) FILTER (
				WHERE category = 'diaper' AND sub_type IN ('pee', 'both')
				  AND start_time >= $3 AND start_time < $4
			), 0)::int AS pee_count,
			COALESCE(COUNT(*) FILTER (
				WHERE category = 'diaper' AND sub_type IN ('poop', 'both')
				  AND start_time >= $3 AND start_time < $4
			), 0)::int AS poop_count,
			COALESCE(SUM(CASE
				WHEN category = 'sleep' AND status = 'completed'
				 AND end_time >= $3 AND end_time < $4
				THEN COALESCE((detail_payload->>'duration_min')::int,
				              GREATEST(0, ROUND(EXTRACT(EPOCH FROM (end_time - start_time)) / 60.0)::int))
				ELSE 0 END), 0)::int AS total_sleep_minutes,
			COALESCE(COUNT(*) FILTER (
				WHERE (category <> 'sleep' AND start_time >= $3 AND start_time < $4)
				   OR (category = 'sleep' AND status = 'completed' AND end_time >= $3 AND end_time < $4)
			), 0)::int AS record_count
		FROM care_records
		WHERE family_id = $1
		  AND baby_id = $2
		  AND is_deleted = FALSE
		  -- Bound the scan to rows that can contribute to the day. Every
		  -- aggregate above is zero for rows outside this predicate, so this
		  -- only lets the timeline/sleep-end indexes skip unrelated history.
		  AND ((category <> 'sleep' AND start_time >= $3 AND start_time < $4)
		    OR (category = 'sleep' AND status = 'completed' AND end_time >= $3 AND end_time < $4))
	`, familyID, babyID, dayStartUTC, dayEndUTC).Scan(
		&stats.TotalMilkMl, &stats.PeeCount, &stats.PoopCount, &stats.TotalSleepMinutes, &stats.RecordCount,
	)
	return stats, err
}

func (r *CareRepo) GetActiveSleep(ctx context.Context, familyID, babyID string) (*domain.CareRecord, error) {
	rec, err := scanCareRecord(r.pg.Pool.QueryRow(ctx, `
		SELECT `+careSelectCols+careFromJoins+`
		WHERE cr.family_id = $1 AND cr.baby_id = $2
		  AND cr.category = 'sleep' AND cr.status = 'in_progress' AND cr.is_deleted = FALSE
		LIMIT 1
	`, familyID, babyID))
	if IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *CareRepo) GetHomeSummary(ctx context.Context, familyID, babyID, dateStr string, isToday bool, dayStartUTC, dayEndUTC, now time.Time) (domain.HomeSummaryResponse, error) {
	out := domain.HomeSummaryResponse{
		SelectedDate:  dateStr,
		IsToday:       isToday,
		Reminders:     []domain.HomeReminder{},
		RecentRecords: []domain.CareRecord{},
	}

	stats, err := r.GetDayCareStats(ctx, familyID, babyID, dateStr, dayStartUTC, dayEndUTC)
	if err != nil {
		return out, err
	}
	out.Stats = stats

	// Last feed (for today: latest overall; for past day: latest on that day)
	feedQuery := `SELECT ` + careSelectCols + careFromJoins + `
		WHERE cr.family_id = $1 AND cr.baby_id = $2 AND cr.category = 'feeding' AND cr.is_deleted = FALSE`
	var feedArgs []any
	if isToday {
		feedQuery += ` ORDER BY cr.start_time DESC LIMIT 1`
		feedArgs = []any{familyID, babyID}
	} else {
		feedQuery += ` AND cr.start_time >= $3 AND cr.start_time < $4 ORDER BY cr.start_time DESC LIMIT 1`
		feedArgs = []any{familyID, babyID, dayStartUTC, dayEndUTC}
	}
	lf, err := scanCareRecord(r.pg.Pool.QueryRow(ctx, feedQuery, feedArgs...))
	if err == nil {
		out.LastFeed = &lf
	} else if !IsNoRows(err) {
		return out, err
	}

	if isToday {
		activeSleep, err := r.GetActiveSleep(ctx, familyID, babyID)
		if err != nil {
			return out, err
		}
		out.ActiveSleep = activeSleep
	}

	sleepQuery := `SELECT ` + careSelectCols + careFromJoins + `
		WHERE cr.family_id = $1 AND cr.baby_id = $2 AND cr.category = 'sleep' AND cr.status = 'completed' AND cr.is_deleted = FALSE`
	var sleepArgs []any
	if isToday {
		sleepQuery += ` ORDER BY cr.end_time DESC LIMIT 1`
		sleepArgs = []any{familyID, babyID}
	} else {
		sleepQuery += ` AND cr.end_time >= $3 AND cr.end_time < $4 ORDER BY cr.end_time DESC LIMIT 1`
		sleepArgs = []any{familyID, babyID, dayStartUTC, dayEndUTC}
	}
	ls, err := scanCareRecord(r.pg.Pool.QueryRow(ctx, sleepQuery, sleepArgs...))
	if err == nil {
		out.LastCompletedSleep = &ls
		if out.ActiveSleep == nil && ls.EndTime != nil {
			out.LastWakeAt = ls.EndTime
		}
	} else if !IsNoRows(err) {
		return out, err
	}

	// Recent timeline records for selected date (max 20)
	recs, _, err := r.ListCareRecords(ctx, familyID, babyID, dateStr, dayStartUTC, dayEndUTC, "all", 20, "")
	if err != nil {
		return out, err
	}
	out.RecentRecords = recs

	// Conditional reminders only for today (PRD §5.1)
	if isToday {
		loc := domain.LoadLocation(domain.DefaultTimeZone)
		todayDate := now.In(loc).Format("2006-01-02")
		cutoffDate := now.In(loc).AddDate(0, 0, 3).Format("2006-01-02")
		vRows, err := r.pg.Pool.Query(ctx, `
			SELECT id, vaccine_name, dose_number, scheduled_date
			FROM vaccine_records
			WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
			  AND status IN ('pending', 'scheduled')
			  AND scheduled_date <= $3::date
			ORDER BY scheduled_date ASC
			LIMIT 2
		`, familyID, babyID, cutoffDate)
		if err == nil {
			for vRows.Next() {
				var vid, vname string
				var dose int
				var sched time.Time
				if err := vRows.Scan(&vid, &vname, &dose, &sched); err == nil {
					schedStr := sched.Format("2006-01-02")
					title := fmt.Sprintf("疫苗提醒 · %s 第%d针", vname, dose)
					copyStr := fmt.Sprintf("建议接种日期：%s", schedStr)
					if schedStr < todayDate {
						title = fmt.Sprintf("疫苗已逾期 · %s 第%d针", vname, dose)
					}
					idCopy := vid
					out.Reminders = append(out.Reminders, domain.HomeReminder{
						Kind:     "vaccine",
						Title:    title,
						Copy:     copyStr,
						TargetID: &idCopy,
					})
				}
			}
			vRows.Close()
		}

		// Food 72h allergy watch reminders
		fRows, err := r.pg.Pool.Query(ctx, `
			SELECT id, detail_payload->>'food_name', detail_payload->>'allergy_watch_until'
			FROM care_records
			WHERE family_id = $1 AND baby_id = $2 AND is_deleted = FALSE
			  AND category = 'feeding' AND sub_type = 'food'
			  AND detail_payload @> '{"is_first_try": true}'::jsonb
			  AND detail_payload->>'allergy_watch_until' IS NOT NULL
			ORDER BY start_time DESC
			LIMIT 3
		`, familyID, babyID)
		if err == nil {
			for fRows.Next() {
				var fid, foodName, untilStr string
				if err := fRows.Scan(&fid, &foodName, &untilStr); err == nil {
					if untilT, err := time.Parse(time.RFC3339, untilStr); err == nil && untilT.After(now) {
						idCopy := fid
						out.Reminders = append(out.Reminders, domain.HomeReminder{
							Kind:     "food",
							Title:    fmt.Sprintf("新辅食观察 · %s", foodName),
							Copy:     fmt.Sprintf("72小时过敏观察至 %s", untilT.In(loc).Format("01-02 15:04")),
							TargetID: &idCopy,
						})
					}
				}
			}
			fRows.Close()
		}
	}

	return out, nil
}

func encodeTimeIDCursor(ts time.Time, id string) string {
	raw := ts.UTC().Format(time.RFC3339Nano) + "|" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeTimeIDCursor(cursor string) (time.Time, string, bool) {
	if strings.TrimSpace(cursor) == "" {
		return time.Time{}, "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", false
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", false
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", false
	}
	if _, err := uuid.Parse(parts[1]); err != nil {
		return time.Time{}, "", false
	}
	return ts, parts[1], true
}

func (r *CareRepo) ListCareRecords(ctx context.Context, familyID, babyID, dateStr string, dayStartUTC, dayEndUTC time.Time, view string, limit int, cursor string) ([]domain.CareRecord, *string, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var conds []string
	conds = append(conds, "cr.family_id = $1", "cr.baby_id = $2", "cr.is_deleted = FALSE")
	args := []any{familyID, babyID, dayStartUTC, dayEndUTC}

	switch view {
	case "milk":
		conds = append(conds, "cr.category = 'feeding' AND cr.sub_type IN ('formula', 'bottle', 'breast_direct') AND cr.start_time >= $3 AND cr.start_time < $4")
	case "pee":
		conds = append(conds, "cr.category = 'diaper' AND cr.sub_type IN ('pee', 'both') AND cr.start_time >= $3 AND cr.start_time < $4")
	case "poop":
		conds = append(conds, "cr.category = 'diaper' AND cr.sub_type IN ('poop', 'both') AND cr.start_time >= $3 AND cr.start_time < $4")
	case "sleep":
		conds = append(conds, "cr.category = 'sleep' AND cr.status = 'completed' AND cr.end_time >= $3 AND cr.end_time < $4")
	case "daily":
		conds = append(conds, "cr.category = 'status_note' AND cr.start_time >= $3 AND cr.start_time < $4")
	default: // "all"
		conds = append(conds, "((cr.category <> 'sleep' AND cr.start_time >= $3 AND cr.start_time < $4) OR (cr.category = 'sleep' AND cr.status = 'completed' AND cr.end_time >= $3 AND cr.end_time < $4))")
	}

	sortExpr := "COALESCE(cr.end_time, cr.start_time)"
	if curTS, curID, ok := decodeTimeIDCursor(cursor); ok {
		args = append(args, curTS, curID)
		p1 := len(args) - 1
		p2 := len(args)
		conds = append(conds, fmt.Sprintf("(%s < $%d OR (%s = $%d AND cr.id < $%d::uuid))", sortExpr, p1, sortExpr, p1, p2))
	}

	args = append(args, limit+1)
	limitParam := len(args)

	query := fmt.Sprintf(`
		SELECT %s %s
		WHERE %s
		ORDER BY %s DESC, cr.id DESC
		LIMIT $%d
	`, careSelectCols, careFromJoins, strings.Join(conds, " AND "), sortExpr, limitParam)

	rows, err := r.pg.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	items := make([]domain.CareRecord, 0, limit)
	for rows.Next() {
		rec, err := scanCareRecord(rows)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		ts := last.StartTime
		if last.EndTime != nil {
			ts = *last.EndTime
		}
		c := encodeTimeIDCursor(ts, last.ID)
		nextCursor = &c
	}
	if len(items) > 0 {
		ids := make([]string, len(items))
		for i := range items {
			ids[i] = items[i].ID
		}
		if pm, err := r.loadCarePhotos(ctx, familyID, ids); err == nil {
			for i := range items {
				if list, ok := pm[items[i].ID]; ok {
					items[i].Photos = list
				}
			}
		}
	}
	return items, nextCursor, nil
}

// SyncRecords executes (updated_at, id) tuple cursor sync returning upserted records + deleted tombstones.
func (r *CareRepo) SyncRecords(ctx context.Context, familyID, babyID string, since time.Time, sinceID string, limit int) (domain.SyncResponse, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	if sinceID == "" {
		sinceID = uuid.Nil.String()
	}

	var serverTime time.Time
	_ = r.pg.Pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&serverTime)

	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+careSelectCols+careFromJoins+`
		WHERE cr.family_id = $1 AND cr.baby_id = $2
		  AND (cr.updated_at > $3 OR (cr.updated_at = $3 AND cr.id > $4::uuid))
		ORDER BY cr.updated_at ASC, cr.id ASC
		LIMIT $5
	`, familyID, babyID, since, sinceID, limit+1)
	if err != nil {
		return domain.SyncResponse{}, err
	}
	defer rows.Close()

	all := make([]domain.CareRecord, 0)
	for rows.Next() {
		rec, err := scanCareRecord(rows)
		if err != nil {
			return domain.SyncResponse{}, err
		}
		all = append(all, rec)
	}
	if err := rows.Err(); err != nil {
		return domain.SyncResponse{}, err
	}

	hasMore := false
	if len(all) > limit {
		hasMore = true
		all = all[:limit]
	}

	upserted := make([]domain.CareRecord, 0, len(all))
	deletedIDs := make([]string, 0)
	nextSince := since
	nextSinceID := sinceID
	for _, rec := range all {
		nextSince = rec.UpdatedAt
		nextSinceID = rec.ID
		if rec.IsDeleted {
			deletedIDs = append(deletedIDs, rec.ID)
		} else {
			upserted = append(upserted, rec)
		}
	}
	if len(upserted) > 0 {
		ids := make([]string, len(upserted))
		for i := range upserted {
			ids[i] = upserted[i].ID
		}
		if pm, err := r.loadCarePhotos(ctx, familyID, ids); err == nil {
			for i := range upserted {
				if list, ok := pm[upserted[i].ID]; ok {
					upserted[i].Photos = list
				}
			}
		}
	}

	activeSleep, err := r.GetActiveSleep(ctx, familyID, babyID)
	if err != nil {
		return domain.SyncResponse{}, err
	}

	tagRows, err := r.pg.Pool.Query(ctx, `SELECT id, name, created_at FROM family_custom_tags WHERE family_id = $1 ORDER BY created_at ASC`, familyID)
	if err != nil {
		return domain.SyncResponse{}, err
	}
	defer tagRows.Close()
	customTags := make([]domain.CustomTag, 0)
	for tagRows.Next() {
		var t domain.CustomTag
		if err := tagRows.Scan(&t.ID, &t.Name, &t.CreatedAt); err != nil {
			return domain.SyncResponse{}, err
		}
		customTags = append(customTags, t)
	}

	return domain.SyncResponse{
		ServerTime:       serverTime,
		NextSince:        nextSince,
		NextSinceID:      nextSinceID,
		HasMore:          hasMore,
		UpsertedRecords:  upserted,
		DeletedRecordIDs: deletedIDs,
		ActiveSleep:      activeSleep,
		CustomTags:       customTags,
	}, nil
}

// StartSleep starts a family-wide synced sleep session; detects idempotency and active sleep conflict.
func (r *CareRepo) StartSleep(ctx context.Context, familyID, babyID, memberID, recordID, subType string, startTime time.Time, note *string) (rec domain.CareRecord, replayed bool, activeConflict *domain.CareRecord, err error) {
	return r.StartSleepWithSource(ctx, familyID, babyID, memberID, recordID, subType, startTime, note, domain.CareSourceManual)
}

// StartSleepWithSource starts a synced sleep session with explicit source ('manual' or 'voice_v11').
func (r *CareRepo) StartSleepWithSource(ctx context.Context, familyID, babyID, memberID, recordID, subType string, startTime time.Time, note *string, source string) (rec domain.CareRecord, replayed bool, activeConflict *domain.CareRecord, err error) {
	if source == "" {
		source = domain.CareSourceManual
	}
	existing, idConflict, err := r.CheckRecordIDConflictOrReplay(ctx, familyID, babyID, recordID)
	if err != nil {
		return rec, false, nil, err
	}
	if idConflict {
		return rec, false, nil, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
	}
	if existing != nil {
		return *existing, true, nil, nil
	}

	_, err = r.pg.Pool.Exec(ctx, `
		INSERT INTO care_records (
			id, family_id, baby_id, creator_id, updated_by_id,
			category, sub_type, start_time, end_time, status,
			detail_payload, detail_schema_version, note, tags, is_backfill, source,
			created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $4,
			'sleep', $5, $6, NULL, 'in_progress',
			'{}'::jsonb, 1, $7, '{}', FALSE, $8,
			clock_timestamp(), clock_timestamp()
		)
	`, recordID, familyID, babyID, memberID, subType, startTime, note, source)
	if err != nil {
		if constraint, ok := IsUniqueViolation(err); ok {
			if strings.Contains(constraint, "one_active_sleep") {
				active, _ := r.GetActiveSleep(ctx, familyID, babyID)
				return rec, false, active, nil
			}
			// Same-UUID race: another request inserted this record first.
			existing, conflict, cErr := r.CheckRecordIDConflictOrReplay(ctx, familyID, babyID, recordID)
			if cErr != nil {
				return rec, false, nil, cErr
			}
			if conflict {
				return rec, false, nil, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "记录 ID 冲突")
			}
			if existing != nil {
				return *existing, true, nil, nil
			}
		}
		return rec, false, nil, err
	}
	_, _ = r.pg.Pool.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, familyID)
	created, err := r.GetCareRecordByID(ctx, familyID, babyID, recordID)
	return created, false, nil, err
}

// StopSleep completes or discards an in_progress sleep session.
func (r *CareRepo) StopSleep(ctx context.Context, familyID, babyID, memberID, recordID string, endTime time.Time, discard bool, note *string) (bool, *domain.CareRecord, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return false, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var startTime time.Time
	var status string
	var isDeleted bool
	var curNote *string
	err = tx.QueryRow(ctx, `
		SELECT start_time, status, is_deleted, note
		FROM care_records
		WHERE id = $1 AND family_id = $2 AND baby_id = $3 AND category = 'sleep'
		FOR UPDATE
	`, recordID, familyID, babyID).Scan(&startTime, &status, &isDeleted, &curNote)
	if IsNoRows(err) || IsInvalidTextRep(err) || isDeleted {
		return false, nil, domain.ErrNotFound("进行中的睡眠记录不存在")
	}
	if err != nil {
		return false, nil, err
	}
	if status != domain.CareStatusInProgress {
		return false, nil, domain.ErrConflict(domain.ErrCodeConflict, "该睡眠记录已结束")
	}

	if discard {
		if _, err := tx.Exec(ctx, `
			UPDATE care_records
			SET is_deleted = TRUE,
			    deleted_at = clock_timestamp(),
			    updated_by_id = $4
			WHERE id = $1 AND family_id = $2 AND baby_id = $3
		`, recordID, familyID, babyID, memberID); err != nil {
			return false, nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return false, nil, err
		}
		return true, nil, nil
	}

	if endTime.Before(startTime) {
		return false, nil, domain.ErrValidation("醒来时间不能早于入睡时间")
	}
	if endTime.Sub(startTime) > 24*time.Hour {
		return false, nil, domain.ErrValidation("单段睡眠时长不能超过 24 小时")
	}
	durationMin := int(math.Round(endTime.Sub(startTime).Minutes()))
	if durationMin < 0 {
		durationMin = 0
	}
	payloadBytes, _ := json.Marshal(map[string]any{"duration_min": durationMin})
	finalNote := curNote
	if note != nil {
		finalNote = note
	}

	if _, err := tx.Exec(ctx, `
		UPDATE care_records
		SET status = 'completed',
		    end_time = $4,
		    ended_by_id = $5,
		    updated_by_id = $5,
		    detail_payload = $6::jsonb,
		    note = $7
		WHERE id = $1 AND family_id = $2 AND baby_id = $3
	`, recordID, familyID, babyID, endTime, memberID, string(payloadBytes), finalNote); err != nil {
		if IsCheckViolation(err) {
			return false, nil, domain.ErrValidation("睡眠结束时间不符合约束")
		}
		return false, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, nil, err
	}
	rec, err := r.GetCareRecordByID(ctx, familyID, babyID, recordID)
	if err != nil {
		return false, nil, err
	}
	return false, &rec, nil
}

// GetMedicalReport aggregates normalized feeding, sleep, stool, temperature, and skin records across a date range.
func (r *CareRepo) GetMedicalReport(ctx context.Context, familyID string, baby domain.BabyProfile, startDateStr, endDateStr, tz string, rangeStartUTC, rangeEndUTC, now time.Time) (domain.MedicalReportResponse, error) {
	loc := domain.LoadLocation(tz)
	out := domain.MedicalReportResponse{
		Baby:               baby,
		StartDate:          startDateStr,
		EndDate:            endDateStr,
		GeneratedAt:        now,
		RecorderNames:      []string{},
		DailyMilk:          []domain.DailyMilkItem{},
		DailySleep:         []domain.DailySleepItem{},
		StoolColorSummary:  []domain.StoolColorItem{},
		TemperatureRecords: []domain.TempReportItem{},
		SkinRecords:        []domain.SkinReportItem{},
	}

	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+careSelectCols+careFromJoins+`
		WHERE cr.family_id = $1 AND cr.baby_id = $2 AND cr.is_deleted = FALSE
		  AND (
		    (cr.category <> 'sleep' AND cr.start_time >= $3 AND cr.start_time < $4)
		    OR
		    (cr.category = 'sleep' AND cr.status = 'completed' AND cr.end_time >= $3 AND cr.end_time < $4)
		  )
		ORDER BY cr.start_time ASC
	`, familyID, baby.ID, rangeStartUTC, rangeEndUTC)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	recorderSet := map[string]struct{}{}
	milkByDay := map[string]*domain.DailyMilkItem{}
	sleepByDay := map[string]*domain.DailySleepItem{}
	stoolCount := map[string]int{}

	// Pre-populate each calendar date in [startDate, endDate]
	sDay, err := time.ParseInLocation("2006-01-02", startDateStr, loc)
	if err != nil {
		return out, domain.ErrValidation("start_date 须为 YYYY-MM-DD")
	}
	eDay, err := time.ParseInLocation("2006-01-02", endDateStr, loc)
	if err != nil {
		return out, domain.ErrValidation("end_date 须为 YYYY-MM-DD")
	}
	if eDay.Before(sDay) || !eDay.Before(sDay.AddDate(0, 0, 14)) {
		return out, domain.ErrValidation("就医报告日期范围须为 1–14 天")
	}
	var dayKeys []string
	for d := sDay; !d.After(eDay); d = d.AddDate(0, 0, 1) {
		dk := d.Format("2006-01-02")
		dayKeys = append(dayKeys, dk)
		milkByDay[dk] = &domain.DailyMilkItem{Date: dk}
		sleepByDay[dk] = &domain.DailySleepItem{Date: dk}
	}

	for rows.Next() {
		rec, err := scanCareRecord(rows)
		if err != nil {
			return out, err
		}
		recorderSet[rec.CreatorName] = struct{}{}

		switch rec.Category {
		case domain.CareCategoryFeeding:
			dk := rec.StartTime.In(loc).Format("2006-01-02")
			if item, ok := milkByDay[dk]; ok {
				if rec.SubType == domain.SubTypeFormula || rec.SubType == domain.SubTypeBottle {
					if v, ok := rec.DetailPayload["amount_ml"].(float64); ok {
						item.TotalMl += int(v)
					}
				} else if rec.SubType == domain.SubTypeBreastDirect {
					if v, ok := rec.DetailPayload["duration_min"].(float64); ok {
						item.BreastMinutes += int(v)
					}
				}
			}
		case domain.CareCategorySleep:
			if rec.EndTime != nil {
				dk := rec.EndTime.In(loc).Format("2006-01-02")
				if item, ok := sleepByDay[dk]; ok {
					dur := int(math.Round(rec.EndTime.Sub(rec.StartTime).Minutes()))
					if v, ok := rec.DetailPayload["duration_min"].(float64); ok {
						dur = int(v)
					}
					item.TotalMinutes += dur
				}
			}
		case domain.CareCategoryDiaper:
			if rec.SubType == domain.SubTypePoop || rec.SubType == domain.SubTypeBoth {
				if color, ok := rec.DetailPayload["stool_color"].(string); ok && color != "" {
					stoolCount[color]++
				}
			}
		case domain.CareCategoryStatusNote:
			if rec.SubType == domain.SubTypeTemp {
				if tc, ok := rec.DetailPayload["temp_c"].(float64); ok {
					out.TemperatureRecords = append(out.TemperatureRecords, domain.TempReportItem{
						At:    rec.StartTime,
						TempC: tc,
						Note:  rec.Note,
					})
				}
			} else if rec.SubType == domain.SubTypeSkin {
				if txt, ok := rec.DetailPayload["skin_status"].(string); ok {
					isCust, _ := rec.DetailPayload["is_custom"].(bool)
					out.SkinRecords = append(out.SkinRecords, domain.SkinReportItem{
						At:       rec.StartTime,
						Text:     txt,
						IsCustom: isCust,
					})
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	for name := range recorderSet {
		out.RecorderNames = append(out.RecorderNames, name)
	}
	sort.Strings(out.RecorderNames)

	for _, dk := range dayKeys {
		out.DailyMilk = append(out.DailyMilk, *milkByDay[dk])
		out.DailySleep = append(out.DailySleep, *sleepByDay[dk])
	}

	for color, cnt := range stoolCount {
		out.StoolColorSummary = append(out.StoolColorSummary, domain.StoolColorItem{
			Color:      color,
			Count:      cnt,
			IsAbnormal: domain.IsAbnormalStoolColor(color),
		})
	}
	sort.Slice(out.StoolColorSummary, func(i, j int) bool {
		return out.StoolColorSummary[i].Count > out.StoolColorSummary[j].Count
	})

	return out, nil
}
