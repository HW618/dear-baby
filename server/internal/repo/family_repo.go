package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type FamilyRepo struct {
	pg *Postgres
}

func NewFamilyRepo(pg *Postgres) *FamilyRepo {
	return &FamilyRepo{pg: pg}
}

func (r *FamilyRepo) GetFamilyDetail(ctx context.Context, familyID, memberID string, now time.Time) (domain.FamilyDetail, error) {
	var out domain.FamilyDetail
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id, family_code, name, status, allow_mutual_edit, created_at
		FROM families WHERE id = $1
	`, familyID).Scan(
		&out.Family.ID, &out.Family.FamilyCode, &out.Family.Name,
		&out.Family.Status, &out.Family.AllowMutualEdit, &out.Family.CreatedAt,
	)
	if IsNoRows(err) {
		return out, domain.ErrNotFound("家庭不存在")
	}
	if err != nil {
		return out, err
	}

	out.CurrentMember, err = scanMemberSummary(r.pg.Pool.QueryRow(ctx, `
		SELECT id, username, role, is_active, tone, last_active_at, version, updated_at
		FROM members WHERE id = $1 AND family_id = $2
	`, memberID, familyID), now)
	if err != nil {
		return out, err
	}

	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+babySelectCols+`
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.family_id = $1 AND b.is_archived = FALSE
		ORDER BY b.is_default DESC, b.display_order ASC, b.created_at ASC
	`, familyID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	out.Babies = make([]domain.BabyProfile, 0, 1)
	for rows.Next() {
		b, err := scanBabyProfile(rows, now)
		if err != nil {
			return out, err
		}
		out.Babies = append(out.Babies, b)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	_ = r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM members WHERE family_id = $1`, familyID).Scan(&out.MembersCount)
	return out, nil
}

func (r *FamilyRepo) UpdateFamily(ctx context.Context, familyID string, name *string, allowMutualEdit *bool) (domain.FamilySummary, error) {
	var out domain.FamilySummary
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE families
		SET name = COALESCE($2, name),
		    allow_mutual_edit = COALESCE($3, allow_mutual_edit)
		WHERE id = $1
		RETURNING id, family_code, name, status, allow_mutual_edit, created_at
	`, familyID, name, allowMutualEdit).Scan(
		&out.ID, &out.FamilyCode, &out.Name, &out.Status, &out.AllowMutualEdit, &out.CreatedAt,
	)
	if IsNoRows(err) {
		return out, domain.ErrNotFound("家庭不存在")
	}
	return out, err
}

// StorageObjectRef is returned when purging a family so MinIO objects can be deleted post-commit.
type StorageObjectRef struct {
	Bucket         string
	ObjectKey      string
	ThumbObjectKey *string
}

// PurgeFamily hard-deletes the family (cascading all family rows), writes an audit log (without FK),
// and returns all member IDs + storage objects for token revocation & async object cleanup.
func (r *FamilyRepo) PurgeFamily(ctx context.Context, familyID, actorID, actorLabel, clientIP string) ([]string, []StorageObjectRef, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	memberIDs, objs, _, _, err := purgeFamilyTx(ctx, tx, familyID, "member", actorID, actorLabel,
		"超级管理员注销并硬删除家庭", "", clientIP)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return memberIDs, objs, nil
}

// purgeFamilyTx deletes a family and everything that cascades from it inside an
// existing transaction, returning member IDs and S3 objects for post-commit
// cleanup. actorType is "member", "admin", or "system".
func purgeFamilyTx(
	ctx context.Context,
	tx Tx,
	familyID, actorType, actorID, actorLabel, action, reason, clientIP string,
) ([]string, []StorageObjectRef, string, string, error) {
	var famName, famCode string
	err := tx.QueryRow(ctx, `SELECT name, family_code FROM families WHERE id = $1 FOR UPDATE`, familyID).Scan(&famName, &famCode)
	if IsNoRows(err) {
		return nil, nil, "", "", domain.ErrNotFound("家庭不存在")
	}
	if err != nil {
		return nil, nil, "", "", err
	}

	memberIDs := make([]string, 0)
	mRows, err := tx.Query(ctx, `SELECT id FROM members WHERE family_id = $1`, familyID)
	if err != nil {
		return nil, nil, "", "", err
	}
	for mRows.Next() {
		var mid string
		if err := mRows.Scan(&mid); err == nil {
			memberIDs = append(memberIDs, mid)
		}
	}
	mRows.Close()

	objs := make([]StorageObjectRef, 0)
	oRows, err := tx.Query(ctx, `SELECT bucket, object_key, thumb_object_key FROM storage_objects WHERE family_id = $1 AND status <> 'deleted'`, familyID)
	if err != nil {
		return nil, nil, "", "", err
	}
	for oRows.Next() {
		var o StorageObjectRef
		if err := oRows.Scan(&o.Bucket, &o.ObjectKey, &o.ThumbObjectKey); err == nil {
			objs = append(objs, o)
		}
	}
	oRows.Close()

	if _, err := tx.Exec(ctx, `DELETE FROM families WHERE id = $1`, familyID); err != nil {
		return nil, nil, "", "", err
	}

	var actorPtr *string
	if strings.TrimSpace(actorID) != "" {
		actorPtr = &actorID
	}
	var reasonPtr *string
	if strings.TrimSpace(reason) != "" {
		reasonPtr = &reason
	}
	if err := InsertAuditLog(ctx, tx, AuditEntry{
		ActorType:   actorType,
		ActorID:     actorPtr,
		ActorLabel:  actorLabel,
		Module:      domain.AuditModuleFamily,
		TargetType:  "family",
		TargetID:    familyID,
		TargetLabel: fmt.Sprintf("%s (%s)", famName, famCode),
		Action:      action,
		RiskLevel:   domain.RiskHigh,
		Reason:      reasonPtr,
		IPAddress:   clientIP,
	}); err != nil {
		return nil, nil, "", "", err
	}

	return memberIDs, objs, famName, famCode, nil
}

func (r *FamilyRepo) ListMembers(ctx context.Context, familyID string, now time.Time) ([]domain.MemberSummary, []string, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, username, role, is_active, tone, last_active_at, version, updated_at
		FROM members
		WHERE family_id = $1
		ORDER BY created_at ASC
	`, familyID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	items := make([]domain.MemberSummary, 0)
	taken := make([]string, 0)
	for rows.Next() {
		m, err := scanMemberSummary(rows, now)
		if err != nil {
			return nil, nil, err
		}
		items = append(items, m)
		taken = append(taken, m.Username)
	}
	return items, taken, rows.Err()
}

func (r *FamilyRepo) GetMember(ctx context.Context, familyID, memberID string, now time.Time) (domain.MemberSummary, error) {
	m, err := scanMemberSummary(r.pg.Pool.QueryRow(ctx, `
		SELECT id, username, role, is_active, tone, last_active_at, version, updated_at
		FROM members WHERE id = $1 AND family_id = $2
	`, memberID, familyID), now)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return m, domain.ErrNotFound("成员不存在")
	}
	return m, err
}

func (r *FamilyRepo) CreateMemberWithInvite(
	ctx context.Context,
	familyID, createdByID, username, role, passwordHash, tone string,
	tokenHash, tokenPreview string,
	expiresAt, now time.Time,
) (domain.MemberSummary, error) {
	var m domain.MemberSummary
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return m, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	m, err = scanMemberSummary(tx.QueryRow(ctx, `
		INSERT INTO members (family_id, username, role, password_hash, must_change_password, tone)
		VALUES ($1, $2, $3, $4, TRUE, $5)
		RETURNING id, username, role, is_active, tone, last_active_at, version, updated_at
	`, familyID, username, role, passwordHash, tone), now)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			return m, domain.ErrConflict(domain.ErrCodeConflict, "该身份称呼在家庭内已被占用")
		}
		return m, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO invite_tokens (token_hash, token_preview, family_id, member_id, created_by_id, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, tokenHash, tokenPreview, familyID, m.ID, createdByID, expiresAt); err != nil {
		return m, err
	}

	if err := tx.Commit(ctx); err != nil {
		return m, err
	}
	return m, nil
}

// UpdateMember updates role and/or is_active with optional OCC expectedVersion.
// Returns (updatedMember, newTokenVersion, deactivatedOrRoleChanged, error).
func (r *FamilyRepo) UpdateMember(
	ctx context.Context,
	familyID, targetMemberID string,
	role *string,
	isActive *bool,
	expectedVersion *int64,
	now time.Time,
) (domain.MemberSummary, int64, bool, error) {
	var out domain.MemberSummary
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return out, 0, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curRole string
	var curActive bool
	var curVer, curTokenVer int64
	err = tx.QueryRow(ctx, `
		SELECT role, is_active, version, token_version
		FROM members
		WHERE id = $1 AND family_id = $2
		FOR UPDATE
	`, targetMemberID, familyID).Scan(&curRole, &curActive, &curVer, &curTokenVer)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return out, 0, false, domain.ErrNotFound("成员不存在")
	}
	if err != nil {
		return out, 0, false, err
	}
	if expectedVersion != nil && curVer != *expectedVersion {
		return out, 0, false, domain.ErrPrecondition("成员信息已被他人修改，请刷新后重试")
	}

	newRole := curRole
	if role != nil {
		newRole = *role
	}
	newActive := curActive
	if isActive != nil {
		newActive = *isActive
	}

	revoked := !newActive || newRole != curRole
	bumpVer := 0
	if revoked {
		bumpVer = 1
	}

	// Enforce chk_members_active_disabled: is_active = (disabled_at IS NULL)
	out, err = scanMemberSummary(tx.QueryRow(ctx, `
		UPDATE members
		SET role = $3,
		    is_active = $4,
		    disabled_at = CASE WHEN $4 THEN NULL ELSE COALESCE(disabled_at, clock_timestamp()) END,
		    token_version = token_version + $5
		WHERE id = $1 AND family_id = $2
		RETURNING id, username, role, is_active, tone, last_active_at, version, updated_at
	`, targetMemberID, familyID, newRole, newActive, bumpVer), now)
	if err != nil {
		return out, 0, false, err
	}

	if !newActive {
		if _, err := tx.Exec(ctx, `
			UPDATE member_sessions SET revoked_at = clock_timestamp()
			WHERE family_id = $1 AND member_id = $2 AND revoked_at IS NULL
		`, familyID, targetMemberID); err != nil {
			return out, 0, false, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE invite_tokens SET is_revoked = TRUE, revoked_at = clock_timestamp()
			WHERE family_id = $1 AND member_id = $2 AND used_at IS NULL AND is_revoked = FALSE
		`, familyID, targetMemberID); err != nil {
			return out, 0, false, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return out, 0, false, err
	}
	return out, curTokenVer + int64(bumpVer), revoked, nil
}

// DeleteOrDeactivateMember removes a member if they have no care_records; otherwise deactivates them
// so historical care_records remain intact (due to ON DELETE RESTRICT) and marks timeline as disabled.
func (r *FamilyRepo) DeleteOrDeactivateMember(ctx context.Context, familyID, targetMemberID string) (newTokenVer int64, hardDeleted bool, err error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var role string
	var tokVer int64
	err = tx.QueryRow(ctx, `
		SELECT role, token_version FROM members
		WHERE id = $1 AND family_id = $2 FOR UPDATE
	`, targetMemberID, familyID).Scan(&role, &tokVer)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return 0, false, domain.ErrNotFound("成员不存在")
	}
	if err != nil {
		return 0, false, err
	}
	if role == domain.MemberRoleSuperAdmin {
		return 0, false, domain.ErrForbidden("不能移除家庭超级管理员")
	}

	var hasRecords bool
	if err := tx.QueryRow(ctx, `
		SELECT (
			EXISTS (SELECT 1 FROM care_records WHERE family_id = $1 AND creator_id = $2)
			OR EXISTS (SELECT 1 FROM growth_measurements WHERE family_id = $1 AND creator_id = $2)
			OR EXISTS (SELECT 1 FROM growth_diary_entries WHERE family_id = $1 AND creator_id = $2)
			OR EXISTS (SELECT 1 FROM baby_album_items WHERE family_id = $1 AND uploader_id = $2)
			OR EXISTS (SELECT 1 FROM health_documents WHERE family_id = $1 AND creator_id = $2)
		)
	`, familyID, targetMemberID).Scan(&hasRecords); err != nil {
		return 0, false, err
	}

	if hasRecords {
		err = tx.QueryRow(ctx, `
			UPDATE members
			SET is_active = FALSE,
			    disabled_at = COALESCE(disabled_at, clock_timestamp()),
			    token_version = token_version + 1
			WHERE id = $1 AND family_id = $2
			RETURNING token_version
		`, targetMemberID, familyID).Scan(&newTokenVer)
		if err != nil {
			return 0, false, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE member_sessions SET revoked_at = clock_timestamp()
			WHERE family_id = $1 AND member_id = $2 AND revoked_at IS NULL
		`, familyID, targetMemberID); err != nil {
			return 0, false, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE invite_tokens SET is_revoked = TRUE, revoked_at = clock_timestamp()
			WHERE family_id = $1 AND member_id = $2 AND used_at IS NULL AND is_revoked = FALSE
		`, familyID, targetMemberID); err != nil {
			return 0, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return 0, false, err
		}
		return newTokenVer, false, nil
	}

	if _, err := tx.Exec(ctx, `DELETE FROM members WHERE id = $1 AND family_id = $2`, targetMemberID, familyID); err != nil {
		return 0, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, false, err
	}
	return tokVer + 1000, true, nil
}

// CreateMemberInviteToken revokes any active unused invite tokens for the member and issues a new 72h token.
func (r *FamilyRepo) CreateMemberInviteToken(ctx context.Context, familyID, targetMemberID, createdByID, callerRole, tokenHash, tokenPreview string, expiresAt time.Time) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var targetRole string
	var isActive bool
	err = tx.QueryRow(ctx, `SELECT role, is_active FROM members WHERE id = $1 AND family_id = $2 FOR UPDATE`, targetMemberID, familyID).Scan(&targetRole, &isActive)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return domain.ErrNotFound("成员不存在")
	}
	if err != nil {
		return err
	}
	if targetRole == domain.MemberRoleSuperAdmin && callerRole != domain.MemberRoleSuperAdmin {
		return domain.ErrForbidden("普通管理员不可为超级管理员签发邀请链接")
	}
	if !isActive {
		return domain.ErrForbidden("已停用成员无法生成邀请链接")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE invite_tokens
		SET is_revoked = TRUE,
		    revoked_at = clock_timestamp()
		WHERE family_id = $1 AND member_id = $2 AND used_at IS NULL AND is_revoked = FALSE
	`, familyID, targetMemberID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO invite_tokens (token_hash, token_preview, family_id, member_id, created_by_id, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, tokenHash, tokenPreview, familyID, targetMemberID, createdByID, expiresAt); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// ResetMemberPassword resets a member's password, enforces must_change_password=true, revokes sessions.
func (r *FamilyRepo) ResetMemberPassword(ctx context.Context, familyID, targetMemberID, passwordHash string) (int64, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var newVer int64
	err = tx.QueryRow(ctx, `
		UPDATE members
		SET password_hash = $3,
		    must_change_password = TRUE,
		    token_version = token_version + 1
		WHERE id = $1 AND family_id = $2
		RETURNING token_version
	`, targetMemberID, familyID, passwordHash).Scan(&newVer)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return 0, domain.ErrNotFound("成员不存在")
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE member_sessions SET revoked_at = clock_timestamp()
		WHERE family_id = $1 AND member_id = $2 AND revoked_at IS NULL
	`, familyID, targetMemberID); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return newVer, nil
}

func (r *FamilyRepo) ListCustomTags(ctx context.Context, familyID string) ([]domain.CustomTag, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, name, created_at
		FROM family_custom_tags
		WHERE family_id = $1
		ORDER BY created_at ASC
	`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := make([]domain.CustomTag, 0)
	for rows.Next() {
		var t domain.CustomTag
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

func (r *FamilyRepo) CreateCustomTag(ctx context.Context, familyID, memberID, name string) (domain.CustomTag, error) {
	var t domain.CustomTag
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO family_custom_tags (family_id, name, created_by_id)
		VALUES ($1, $2, $3)
		RETURNING id, name, created_at
	`, familyID, strings.TrimSpace(name), memberID).Scan(&t.ID, &t.Name, &t.CreatedAt)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			return t, domain.ErrConflict(domain.ErrCodeConflict, "自定义标签名称已存在")
		}
		if IsCheckViolation(err) {
			return t, domain.NewAppError(409, domain.ErrCodeTagLimitReached, "标签数量已达上限（20个）或与预设标签重名")
		}
		return t, err
	}
	return t, nil
}

func (r *FamilyRepo) DeleteCustomTag(ctx context.Context, familyID, tagID string) error {
	tag, err := r.pg.Pool.Exec(ctx, `DELETE FROM family_custom_tags WHERE id = $1 AND family_id = $2`, tagID, familyID)
	if IsInvalidTextRep(err) {
		return domain.ErrNotFound("标签不存在")
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound("标签不存在")
	}
	return nil
}
