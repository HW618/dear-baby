package repo

import (
	"context"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type BabyRepo struct {
	pg *Postgres
}

func NewBabyRepo(pg *Postgres) *BabyRepo {
	return &BabyRepo{pg: pg}
}

func (r *BabyRepo) GetStorageLimits(ctx context.Context) (maxFileMB int, signedTTLMinutes int) {
	return getActiveStorageLimits(ctx, r.pg.Pool)
}

func (r *BabyRepo) GetBaby(ctx context.Context, familyID, babyID string, now time.Time) (domain.BabyProfile, error) {
	b, err := scanBabyProfile(r.pg.Pool.QueryRow(ctx, `
		SELECT `+babySelectCols+`
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.id = $1 AND b.family_id = $2
	`, babyID, familyID), now)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return b, domain.ErrNotFound("宝宝档案不存在")
	}
	return b, err
}

func (r *BabyRepo) UpdateBaby(
	ctx context.Context,
	familyID, babyID string,
	req domain.UpdateBabyRequest,
	birthday *time.Time,
	expectedBirthday *time.Time,
	expectedVersion *int64,
	now time.Time,
) (domain.BabyProfile, error) {
	var out domain.BabyProfile
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curVer int64
	err = tx.QueryRow(ctx, `SELECT version FROM babies WHERE id = $1 AND family_id = $2 FOR UPDATE`, babyID, familyID).Scan(&curVer)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return out, domain.ErrNotFound("宝宝档案不存在")
	}
	if err != nil {
		return out, err
	}
	if expectedVersion != nil && curVer != *expectedVersion {
		return out, domain.ErrPrecondition("宝宝档案已被他人修改，请刷新后重试")
	}

	out, err = scanBabyProfile(tx.QueryRow(ctx, `
		WITH upd AS (
			UPDATE babies
			SET nickname = COALESCE($3, nickname),
			    full_name = CASE WHEN $16 THEN NULL ELSE COALESCE($4, full_name) END,
			    gender = COALESCE($5, gender),
			    birthday = COALESCE($6, birthday),
			    expected_birthday = CASE WHEN $17 THEN NULL ELSE COALESCE($7, expected_birthday) END,
			    blood_type = CASE WHEN $18 THEN NULL ELSE COALESCE($8, blood_type) END,
			    allergies = CASE WHEN $19 THEN NULL ELSE COALESCE($9, allergies) END,
			    birth_weight_kg = CASE WHEN $14 THEN NULL ELSE COALESCE($10, birth_weight_kg) END,
			    birth_length_cm = CASE WHEN $15 THEN NULL ELSE COALESCE($11, birth_length_cm) END,
			    feeding_mode = CASE WHEN $20 THEN NULL ELSE COALESCE($12, feeding_mode) END,
			    note = CASE WHEN $21 THEN NULL ELSE COALESCE($13, note) END
			WHERE id = $1 AND family_id = $2
			RETURNING *
		)
		SELECT `+babySelectCols+`
		FROM upd b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
	`, babyID, familyID, req.Nickname, req.FullName, req.Gender, birthday, expectedBirthday,
		req.BloodType, req.Allergies, req.BirthWeightKg, req.BirthLengthCm, req.FeedingMode, req.Note,
		req.ClearBirthWeight, req.ClearBirthLength,
		req.ClearFullName, req.ClearExpectedBirthday, req.ClearBloodType, req.ClearAllergies,
		req.ClearFeedingMode, req.ClearNote), now)
	if err != nil {
		if IsCheckViolation(err) {
			return out, domain.ErrValidation("宝宝档案字段不符合约束（如出生日期不能晚于今天）")
		}
		return out, err
	}

	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

// CreateStorageObject registers an uploaded object metadata row (avatar or screenshot).
func (r *BabyRepo) CreateStorageObject(ctx context.Context, familyID, memberID, bucket, storageBackend, objectKey, purpose, contentType string, sizeBytes int64, refType string, refID *string) (string, error) {
	var id string
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO storage_objects (
			family_id, object_key, bucket, purpose, content_type, size_bytes,
			ref_entity_type, ref_entity_id, status, uploaded_by_member_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'active', $9)
		RETURNING id
	`, familyID, objectKey, bucket, purpose, contentType, sizeBytes, refType, refID, memberID).Scan(&id)
	return id, err
}

type StorageObjectMeta struct {
	ID            string
	FamilyID      string
	Bucket        string
	ObjectKey     string
	Purpose       string
	Status        string
	ContentType   string
	SizeBytes     int64
	ThumbStatus   string
	RefEntityType *string
	RefEntityID   *string
}

func (r *BabyRepo) GetStorageObjectByKey(ctx context.Context, objectKey string) (StorageObjectMeta, error) {
	var m StorageObjectMeta
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id, COALESCE(family_id::text, ''), bucket, object_key, purpose, status, content_type, size_bytes
		FROM storage_objects
		WHERE object_key = $1
		ORDER BY created_at DESC
		LIMIT 1
	`, objectKey).Scan(&m.ID, &m.FamilyID, &m.Bucket, &m.ObjectKey, &m.Purpose, &m.Status, &m.ContentType, &m.SizeBytes)
	if IsNoRows(err) {
		return m, domain.ErrUnprocessable("头像文件元数据不存在")
	}
	return m, err
}

// GetStorageObjectByID resolves a storage object by its V1.3 identifier.
func (r *BabyRepo) GetStorageObjectByID(ctx context.Context, objectID string) (StorageObjectMeta, error) {
	return getStorageObjectMetaByID(ctx, r.pg.Pool, objectID)
}

func (r *BabyRepo) MarkStorageObjectOrphan(ctx context.Context, objectID string) {
	_, _ = r.pg.Pool.Exec(ctx, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1 AND status = 'active'`, objectID)
}

// BindBabyAvatar binds an active baby_avatar storage object in the same family,
// or resets avatar to NULL when objectKey is nil. Marks any previous avatar object as orphan.
func (r *BabyRepo) BindBabyAvatar(ctx context.Context, familyID, babyID string, objectKey *string, actualSize *int64, now time.Time) (domain.BabyProfile, error) {
	var out domain.BabyProfile
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevObjID *string
	err = tx.QueryRow(ctx, `SELECT avatar_object_id FROM babies WHERE id = $1 AND family_id = $2 FOR UPDATE`, babyID, familyID).Scan(&prevObjID)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return out, domain.ErrNotFound("宝宝档案不存在")
	}
	if err != nil {
		return out, err
	}

	var newObjID *string
	if objectKey != nil && *objectKey != "" {
		var oid, oFam, oPurpose, oStatus string
		err := tx.QueryRow(ctx, `
			SELECT id, COALESCE(family_id::text, ''), purpose, status
			FROM storage_objects
			WHERE object_key = $1
			ORDER BY created_at DESC
			LIMIT 1
		`, *objectKey).Scan(&oid, &oFam, &oPurpose, &oStatus)
		if IsNoRows(err) {
			return out, domain.ErrUnprocessable("头像文件元数据不存在")
		}
		if err != nil {
			return out, err
		}
		if oFam != familyID {
			return out, domain.ErrForbidden("无权绑定其他家庭的存储对象")
		}
		if oPurpose != domain.StoragePurposeBabyAvatar || oStatus != domain.StorageStatusActive {
			return out, domain.ErrUnprocessable("对象用途或状态不符合头像绑定要求")
		}
		newObjID = &oid
		if actualSize != nil && *actualSize > 0 {
			if _, err := tx.Exec(ctx, `UPDATE storage_objects SET ref_entity_type = 'baby', ref_entity_id = $1, size_bytes = $3 WHERE id = $2`, babyID, oid, *actualSize); err != nil {
				return out, err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE storage_objects SET ref_entity_type = 'baby', ref_entity_id = $1 WHERE id = $2`, babyID, oid); err != nil {
				return out, err
			}
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE babies
		SET avatar_object_id = $3,
		    avatar_url = NULL
		WHERE id = $1 AND family_id = $2
	`, babyID, familyID, newObjID); err != nil {
		return out, err
	}
	out, err = scanBabyProfile(tx.QueryRow(ctx, `
		SELECT `+babySelectCols+`
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.id = $1 AND b.family_id = $2
	`, babyID, familyID), now)
	if err != nil {
		return out, err
	}

	if prevObjID != nil && (newObjID == nil || *prevObjID != *newObjID) {
		if _, err := tx.Exec(ctx, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1 AND family_id = $2`, *prevObjID, familyID); err != nil {
			return out, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func (r *BabyRepo) ListBabies(ctx context.Context, familyID string, includeArchived bool, now time.Time) ([]domain.BabyProfile, error) {
	q := `SELECT ` + babySelectCols + `
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.family_id = $1`
	if !includeArchived {
		q += ` AND b.is_archived = FALSE`
	}
	q += ` ORDER BY b.is_archived ASC, b.is_default DESC, b.display_order ASC, b.created_at ASC`

	rows, err := r.pg.Pool.Query(ctx, q, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.BabyProfile, 0)
	for rows.Next() {
		b, err := scanBabyProfile(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r *BabyRepo) CreateBaby(
	ctx context.Context,
	familyID, memberID string,
	req domain.CreateBabyRequest,
	birthday time.Time,
	expectedBirthday *time.Time,
	now time.Time,
) (domain.BabyProfile, error) {
	var out domain.BabyProfile
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT 1 FROM families WHERE id = $1 FOR UPDATE`, familyID); err != nil {
		return out, err
	}
	var activeCnt int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM babies WHERE family_id = $1 AND is_archived = FALSE`, familyID).Scan(&activeCnt); err != nil {
		return out, err
	}
	if activeCnt >= domain.MaxBabiesPerFamily {
		return out, domain.ErrConflict(domain.ErrCodeConflict, "每个家庭最多添加 10 个活跃宝宝档案")
	}

	isDefault := req.SetDefault || activeCnt == 0
	if isDefault {
		if _, err := tx.Exec(ctx, `UPDATE babies SET is_default = FALSE WHERE family_id = $1 AND is_default = TRUE`, familyID); err != nil {
			return out, err
		}
	}

	var babyID string
	err = tx.QueryRow(ctx, `
		INSERT INTO babies (
			family_id, nickname, full_name, gender, birthday, expected_birthday,
			blood_type, allergies, birth_weight_kg, birth_length_cm, feeding_mode, note,
			is_default, display_order, privacy_consent_at, privacy_consent_member_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, clock_timestamp(), $15)
		RETURNING id
	`, familyID, req.Nickname, req.FullName, req.Gender, birthday, expectedBirthday,
		req.BloodType, req.Allergies, req.BirthWeightKg, req.BirthLengthCm, req.FeedingMode, req.Note,
		isDefault, activeCnt, memberID,
	).Scan(&babyID)
	if err != nil {
		if IsCheckViolation(err) {
			return out, domain.ErrValidation("宝宝出生日期或档案字段不符合约束")
		}
		return out, err
	}

	if err := generateInitialVaccinesTx(ctx, tx, familyID, babyID, birthday, memberID); err != nil {
		return out, err
	}

	out, err = scanBabyProfile(tx.QueryRow(ctx, `
		SELECT `+babySelectCols+`
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.id = $1 AND b.family_id = $2
	`, babyID, familyID), now)
	if err != nil {
		return out, err
	}

	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func (r *BabyRepo) SetDefaultBaby(ctx context.Context, familyID, babyID string, now time.Time) (domain.BabyProfile, error) {
	var out domain.BabyProfile
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var archived bool
	err = tx.QueryRow(ctx, `SELECT is_archived FROM babies WHERE id = $1 AND family_id = $2 FOR UPDATE`, babyID, familyID).Scan(&archived)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return out, domain.ErrNotFound("宝宝档案不存在")
	}
	if err != nil {
		return out, err
	}
	if archived {
		return out, domain.ErrConflict(domain.ErrCodeConflict, "已归档的宝宝不能设为默认")
	}

	if _, err := tx.Exec(ctx, `UPDATE babies SET is_default = FALSE WHERE family_id = $1 AND is_default = TRUE AND id <> $2`, familyID, babyID); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `UPDATE babies SET is_default = TRUE WHERE family_id = $1 AND id = $2`, familyID, babyID); err != nil {
		return out, err
	}

	out, err = scanBabyProfile(tx.QueryRow(ctx, `
		SELECT `+babySelectCols+`
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.id = $1 AND b.family_id = $2
	`, babyID, familyID), now)
	if err != nil {
		return out, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func (r *BabyRepo) ArchiveBaby(ctx context.Context, familyID, babyID string) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT 1 FROM families WHERE id = $1 FOR UPDATE`, familyID); err != nil {
		return err
	}
	var isArchived, wasDefault bool
	err = tx.QueryRow(ctx, `SELECT is_archived, is_default FROM babies WHERE id = $1 AND family_id = $2 FOR UPDATE`, babyID, familyID).Scan(&isArchived, &wasDefault)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return domain.ErrNotFound("宝宝档案不存在")
	}
	if err != nil {
		return err
	}
	if isArchived {
		return domain.ErrNotFound("宝宝档案已归档")
	}

	var activeCnt int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM babies WHERE family_id = $1 AND is_archived = FALSE`, familyID).Scan(&activeCnt); err != nil {
		return err
	}
	if activeCnt <= 1 {
		return domain.ErrConflict(domain.ErrCodeConflict, "家庭至少保留 1 个未归档宝宝档案")
	}

	if _, err := tx.Exec(ctx, `UPDATE babies SET is_archived = TRUE, is_default = FALSE WHERE id = $1 AND family_id = $2`, babyID, familyID); err != nil {
		return err
	}
	if wasDefault {
		_, _ = tx.Exec(ctx, `
			UPDATE babies SET is_default = TRUE
			WHERE id = (
				SELECT id FROM babies
				WHERE family_id = $1 AND is_archived = FALSE
				ORDER BY display_order ASC, created_at ASC
				LIMIT 1
			)
		`, familyID)
	}
	return tx.Commit(ctx)
}
