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
		SELECT b.id, b.family_id, b.nickname, b.full_name, b.avatar_url, b.gender, b.birthday,
		       b.expected_birthday, b.blood_type, b.allergies, b.birth_weight_kg, b.birth_length_cm,
		       b.feeding_mode, b.note, b.version, b.updated_at,
		       COALESCE(so.bucket, ''), COALESCE(so.object_key, '')
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.id = $1 AND b.family_id = $2
	`, babyID, familyID), now)
	if IsNoRows(err) {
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
	if IsNoRows(err) {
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
			    full_name = COALESCE($4, full_name),
			    gender = COALESCE($5, gender),
			    birthday = COALESCE($6, birthday),
			    expected_birthday = COALESCE($7, expected_birthday),
			    blood_type = COALESCE($8, blood_type),
			    allergies = COALESCE($9, allergies),
			    birth_weight_kg = COALESCE($10, birth_weight_kg),
			    birth_length_cm = COALESCE($11, birth_length_cm),
			    feeding_mode = COALESCE($12, feeding_mode),
			    note = COALESCE($13, note)
			WHERE id = $1 AND family_id = $2
			RETURNING *
		)
		SELECT b.id, b.family_id, b.nickname, b.full_name, b.avatar_url, b.gender, b.birthday,
		       b.expected_birthday, b.blood_type, b.allergies, b.birth_weight_kg, b.birth_length_cm,
		       b.feeding_mode, b.note, b.version, b.updated_at,
		       COALESCE(so.bucket, ''), COALESCE(so.object_key, '')
		FROM upd b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
	`, babyID, familyID, req.Nickname, req.FullName, req.Gender, birthday, expectedBirthday,
		req.BloodType, req.Allergies, req.BirthWeightKg, req.BirthLengthCm, req.FeedingMode, req.Note), now)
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
func (r *BabyRepo) CreateStorageObject(ctx context.Context, familyID, memberID, bucket, objectKey, purpose, contentType string, sizeBytes int64, refType string, refID *string) (string, error) {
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
	ID          string
	FamilyID    string
	Bucket      string
	ObjectKey   string
	Purpose     string
	Status      string
	ContentType string
	SizeBytes   int64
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
	if IsNoRows(err) {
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

	out, err = scanBabyProfile(tx.QueryRow(ctx, `
		WITH upd AS (
			UPDATE babies
			SET avatar_object_id = $3,
			    avatar_url = NULL
			WHERE id = $1 AND family_id = $2
			RETURNING *
		)
		SELECT b.id, b.family_id, b.nickname, b.full_name, b.avatar_url, b.gender, b.birthday,
		       b.expected_birthday, b.blood_type, b.allergies, b.birth_weight_kg, b.birth_length_cm,
		       b.feeding_mode, b.note, b.version, b.updated_at,
		       COALESCE(so.bucket, ''), COALESCE(so.object_key, '')
		FROM upd b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
	`, babyID, familyID, newObjID), now)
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
