package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type AdminOpsRepo struct {
	pg               *Postgres
	defaultAdminPath string
}

func NewAdminOpsRepo(pg *Postgres) *AdminOpsRepo {
	return &AdminOpsRepo{pg: pg, defaultAdminPath: "/admin"}
}

func (r *AdminOpsRepo) SetDefaultAdminPath(p string) {
	if norm, err := domain.NormalizeAdminPath(p); err == nil {
		r.defaultAdminPath = norm
	}
}

func (r *AdminOpsRepo) fallbackAdminPath() string {
	if r.defaultAdminPath != "" {
		return r.defaultAdminPath
	}
	return "/admin"
}

func (r *AdminOpsRepo) ListFamilies(ctx context.Context, q, status string, page, pageSize int, now time.Time) (int, []domain.AdminFamilyListItem, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	babyNickExpr := "(SELECT nickname FROM babies WHERE family_id = f.id ORDER BY created_at ASC LIMIT 1)"
	babyBirthdayExpr := "(SELECT birthday FROM babies WHERE family_id = f.id ORDER BY created_at ASC LIMIT 1)"
	lateralJoin := ""
	if !r.pg.IsSQLite() {
		babyNickExpr = "b.nickname"
		babyBirthdayExpr = "b.birthday"
		lateralJoin = "LEFT JOIN LATERAL (SELECT nickname, birthday FROM babies WHERE family_id = f.id ORDER BY created_at ASC LIMIT 1) b ON TRUE"
	}
	var conds []string
	var args []any
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		p := len(args)
		conds = append(conds, fmt.Sprintf("(f.family_code ILIKE $%d OR f.name ILIKE $%d OR f.super_admin_email ILIKE $%d OR COALESCE(%s,'') ILIKE $%d)", p, p, p, babyNickExpr, p))
	}
	if status != "" && status != "all" {
		args = append(args, status)
		conds = append(conds, fmt.Sprintf("f.status = $%d", len(args)))
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	countQ := `
		SELECT count(*)::int
		FROM families f
		` + lateralJoin + `
	` + where
	var total int
	if err := r.pg.Pool.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return 0, nil, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	listQ := fmt.Sprintf(`
		SELECT
			f.family_code, f.name, %s, %s,
			(SELECT count(*)::int FROM members m WHERE m.family_id = f.id),
			(SELECT count(*)::int FROM care_records cr WHERE cr.family_id = f.id AND cr.is_deleted = FALSE),
			f.status, f.created_at, f.last_active_at
		FROM families f
		%s
		%s
		ORDER BY f.last_active_at DESC
		LIMIT $%d OFFSET $%d
	`, babyNickExpr, babyBirthdayExpr, lateralJoin, where, len(args)-1, len(args))

	rows, err := r.pg.Pool.Query(ctx, listQ, args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	items := make([]domain.AdminFamilyListItem, 0)
	for rows.Next() {
		var it domain.AdminFamilyListItem
		var bday *time.Time
		if err := rows.Scan(
			&it.FamilyCode, &it.Name, &it.BabyNickname, &bday,
			&it.MembersCount, &it.RecordsCount, &it.Status,
			&it.RegisteredAt, &it.LastActiveAt,
		); err != nil {
			return 0, nil, err
		}
		if bday != nil {
			_, lbl := domain.CalcBabyAge(*bday, now)
			it.BabyAgeLabel = &lbl
		}
		items = append(items, it)
	}
	return total, items, rows.Err()
}

func (r *AdminOpsRepo) GetFamilyDetail(ctx context.Context, familyCode string, now time.Time) (domain.AdminFamilyDetail, string, string, error) {
	var out domain.AdminFamilyDetail
	var familyID, superAdminEmail string
	var bday *time.Time

	detailNick := "(SELECT nickname FROM babies WHERE family_id = f.id ORDER BY created_at ASC LIMIT 1)"
	detailBirthday := "(SELECT birthday FROM babies WHERE family_id = f.id ORDER BY created_at ASC LIMIT 1)"
	detailJoin := ""
	if !r.pg.IsSQLite() {
		detailNick = "b.nickname"
		detailBirthday = "b.birthday"
		detailJoin = "LEFT JOIN LATERAL (SELECT nickname, birthday FROM babies WHERE family_id = f.id ORDER BY created_at ASC LIMIT 1) b ON TRUE"
	}
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			f.id, f.super_admin_email, f.family_code, f.name, `+detailNick+`, `+detailBirthday+`,
			(SELECT count(*)::int FROM members m WHERE m.family_id = f.id),
			(SELECT count(*)::int FROM care_records cr WHERE cr.family_id = f.id AND cr.is_deleted = FALSE),
			f.status, f.created_at, f.last_active_at
		FROM families f
		`+detailJoin+`
		WHERE LOWER(f.family_code) = LOWER($1)
	`, familyCode).Scan(
		&familyID, &superAdminEmail,
		&out.Summary.FamilyCode, &out.Summary.Name, &out.Summary.BabyNickname, &bday,
		&out.Summary.MembersCount, &out.Summary.RecordsCount, &out.Summary.Status,
		&out.Summary.RegisteredAt, &out.Summary.LastActiveAt,
	)
	if IsNoRows(err) {
		return out, "", "", domain.ErrNotFound("家庭不存在")
	}
	if err != nil {
		return out, "", "", err
	}
	if bday != nil {
		_, lbl := domain.CalcBabyAge(*bday, now)
		out.Summary.BabyAgeLabel = &lbl
	}

	b, err := scanBabyProfile(r.pg.Pool.QueryRow(ctx, `
		SELECT `+babySelectCols+`
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.family_id = $1 AND b.is_archived = FALSE
		ORDER BY b.is_default DESC, b.display_order ASC, b.created_at ASC LIMIT 1
	`, familyID), now)
	if err == nil {
		out.Baby = &b
	}

	mRows, err := r.pg.Pool.Query(ctx, `
		SELECT id, username, role, is_active, tone, last_active_at, version, updated_at
		FROM members WHERE family_id = $1 ORDER BY created_at ASC
	`, familyID)
	if err != nil {
		return out, "", "", err
	}
	out.Members = make([]domain.MemberSummary, 0)
	for mRows.Next() {
		m, err := scanMemberSummary(mRows, now)
		if err != nil {
			mRows.Close()
			return out, "", "", err
		}
		out.Members = append(out.Members, m)
	}
	mRows.Close()

	var sleepMin int
	_ = r.pg.Pool.QueryRow(ctx, `
		SELECT
			COALESCE(COUNT(*) FILTER (WHERE category = 'feeding'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE category = 'diaper'), 0)::int,
			COALESCE(SUM(CASE WHEN category = 'sleep' AND status = 'completed'
				THEN COALESCE((detail_payload->>'duration_min')::int, 0) ELSE 0 END), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE category = 'status_note' AND sub_type = 'temp'), 0)::int
		FROM care_records
		WHERE family_id = $1 AND is_deleted = FALSE AND start_time >= $2
	`, familyID, now.Add(-7*24*time.Hour)).Scan(
		&out.WeekStats.FeedCount, &out.WeekStats.DiaperCount, &sleepMin, &out.WeekStats.TempCount,
	)
	out.WeekStats.SleepHours = float64(int(float64(sleepMin)/6.0+0.5)) / 10.0

	var inv domain.AdminMemberInviteItem
	var usedAt *time.Time
	var isRevoked bool
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT it.id, it.token_preview, f.name, f.family_code, m.username, it.used_at, it.is_revoked, it.created_at, it.expires_at
		FROM invite_tokens it
		JOIN families f ON f.id = it.family_id
		JOIN members m ON m.id = it.member_id AND m.family_id = it.family_id
		WHERE it.family_id = $1
		ORDER BY it.created_at DESC
		LIMIT 1
	`, familyID).Scan(
		&inv.ID, &inv.TokenPreview, &inv.FamilyName, &inv.FamilyCode, &inv.MemberUsername,
		&usedAt, &isRevoked, &inv.CreatedAt, &inv.ExpiresAt,
	)
	if err == nil {
		inv.Status = domain.MemberInviteStatus(usedAt, isRevoked, inv.ExpiresAt, now)
		out.LatestMemberInvite = &inv
	}

	rRows, err := r.pg.Pool.Query(ctx, `
		SELECT p.id, p.reset_no, m.username, p.reason, p.status, a.name, p.expires_at, p.created_at
		FROM password_reset_links p
		JOIN members m ON m.id = p.member_id AND m.family_id = p.family_id
		JOIN admin_users a ON a.id = p.created_by
		WHERE p.family_id = $1
		ORDER BY p.created_at DESC
		LIMIT 10
	`, familyID)
	out.RecentResets = make([]domain.PasswordResetSummary, 0)
	if err == nil {
		for rRows.Next() {
			var pr domain.PasswordResetSummary
			if err := rRows.Scan(&pr.ID, &pr.ResetNo, &pr.MemberUsername, &pr.Reason, &pr.Status, &pr.CreatedByName, &pr.ExpiresAt, &pr.CreatedAt); err == nil {
				if pr.Status == "pending" && !pr.ExpiresAt.After(now) {
					pr.Status = "expired"
				}
				out.RecentResets = append(out.RecentResets, pr)
			}
		}
		rRows.Close()
	}

	return out, familyID, superAdminEmail, nil
}

func (r *AdminOpsRepo) UpdateFamilyStatus(ctx context.Context, familyCode, status string) (familyID string, familyName string, memberIDs []string, err error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", "", nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Maintain chk_families_disabled_at: (status = 'disabled') = (disabled_at IS NOT NULL)
	isDisabled := status == domain.FamilyStatusDisabled
	err = tx.QueryRow(ctx, `
		UPDATE families
		SET status = $2,
		    disabled_at = CASE WHEN $3 THEN COALESCE(disabled_at, clock_timestamp()) ELSE NULL END
		WHERE LOWER(family_code) = LOWER($1)
		RETURNING id, name
	`, familyCode, status, isDisabled).Scan(&familyID, &familyName)
	if IsNoRows(err) {
		return "", "", nil, domain.ErrNotFound("家庭不存在")
	}
	if err != nil {
		return "", "", nil, err
	}

	if status == domain.FamilyStatusDisabled {
		mRows, err := tx.Query(ctx, `SELECT id FROM members WHERE family_id = $1`, familyID)
		if err != nil {
			return "", "", nil, err
		}
		for mRows.Next() {
			var mid string
			if err := mRows.Scan(&mid); err == nil {
				memberIDs = append(memberIDs, mid)
			}
		}
		mRows.Close()

		_, _ = tx.Exec(ctx, `UPDATE members SET token_version = token_version + 1 WHERE family_id = $1`, familyID)
		_, _ = tx.Exec(ctx, `UPDATE member_sessions SET revoked_at = clock_timestamp() WHERE family_id = $1 AND revoked_at IS NULL`, familyID)
	}
	return familyID, familyName, memberIDs, tx.Commit(ctx)
}

func (r *AdminOpsRepo) CreateSuperAdminPasswordReset(
	ctx context.Context,
	familyCode, adminID, adminName, tempHash, tokenHash, reason string,
	reasonDetail *string,
	expiresAt, now time.Time,
) (summary domain.PasswordResetSummary, familyID, superAdminID string, newTokenVer int64, err error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return summary, "", "", 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var famName string
	err = tx.QueryRow(ctx, `SELECT id, name FROM families WHERE LOWER(family_code) = LOWER($1)`, familyCode).Scan(&familyID, &famName)
	if IsNoRows(err) {
		return summary, "", "", 0, domain.ErrNotFound("家庭不存在")
	}
	if err != nil {
		return summary, "", "", 0, err
	}

	var memberUsername string
	err = tx.QueryRow(ctx, `
		UPDATE members
		SET password_hash = $2,
		    must_change_password = TRUE,
		    token_version = token_version + 1
		WHERE family_id = $1 AND role = 'super_admin'
		RETURNING id, username, token_version
	`, familyID, tempHash).Scan(&superAdminID, &memberUsername, &newTokenVer)
	if IsNoRows(err) {
		return summary, "", "", 0, domain.ErrNotFound("家庭超级管理员不存在")
	}
	if err != nil {
		return summary, "", "", 0, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE member_sessions SET revoked_at = clock_timestamp()
		WHERE family_id = $1 AND member_id = $2 AND revoked_at IS NULL
	`, familyID, superAdminID); err != nil {
		return summary, "", "", 0, err
	}

	// Revoke previous pending reset links for this super admin
	_, _ = tx.Exec(ctx, `
		UPDATE password_reset_links SET status = 'revoked'
		WHERE family_id = $1 AND member_id = $2 AND status = 'pending'
	`, familyID, superAdminID)

	var seq int64
	if seq, err = r.pg.NextSequence(ctx, tx, "pwd_reset_no_seq"); err != nil {
		return summary, "", "", 0, err
	}
	resetNo := fmt.Sprintf("RST-%04d", seq)

	err = tx.QueryRow(ctx, `
		INSERT INTO password_reset_links (
			reset_no, family_id, member_id, temp_password_hash, token_hash,
			expires_at, reason, reason_detail, status, created_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'pending', $9)
		RETURNING id, created_at
	`, resetNo, familyID, superAdminID, tempHash, tokenHash, expiresAt, reason, reasonDetail, adminID).Scan(
		&summary.ID, &summary.CreatedAt,
	)
	if err != nil {
		return summary, "", "", 0, err
	}
	summary.ResetNo = resetNo
	summary.MemberUsername = memberUsername
	summary.Reason = reason
	summary.Status = "pending"
	summary.CreatedByName = adminName
	summary.ExpiresAt = expiresAt

	return summary, familyID, superAdminID, newTokenVer, tx.Commit(ctx)
}

func (r *AdminOpsRepo) GetResetEmailTarget(ctx context.Context, resetID string) (resetNo, familyName, familyCode, superAdminEmail string, err error) {
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT prl.reset_no, f.name, f.family_code, f.super_admin_email
		FROM password_reset_links prl
		JOIN families f ON f.id = prl.family_id
		WHERE prl.id = $1
	`, resetID).Scan(&resetNo, &familyName, &familyCode, &superAdminEmail)
	if IsNoRows(err) {
		return "", "", "", "", domain.ErrNotFound("密码重置记录不存在")
	}
	return
}

func (r *AdminOpsRepo) ListMemberInvites(ctx context.Context, q, status string, page, pageSize int, now time.Time) (int, []domain.AdminMemberInviteItem, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var conds []string
	var args []any
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		p := len(args)
		conds = append(conds, fmt.Sprintf("(f.name ILIKE $%d OR f.family_code ILIKE $%d OR m.username ILIKE $%d OR it.token_preview ILIKE $%d)", p, p, p, p))
	}
	switch status {
	case "unused":
		conds = append(conds, "it.used_at IS NULL AND it.is_revoked = FALSE AND it.expires_at > clock_timestamp()")
	case "used":
		conds = append(conds, "it.used_at IS NOT NULL")
	case "revoked":
		conds = append(conds, "it.is_revoked = TRUE AND it.used_at IS NULL")
	case "expired":
		conds = append(conds, "it.used_at IS NULL AND it.is_revoked = FALSE AND it.expires_at <= clock_timestamp()")
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT count(*)::int
		FROM invite_tokens it
		JOIN families f ON f.id = it.family_id
		JOIN members m ON m.id = it.member_id AND m.family_id = it.family_id
	`+where, args...).Scan(&total)
	if err != nil {
		return 0, nil, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT it.id, it.token_preview, f.name, f.family_code, m.username, it.used_at, it.is_revoked, it.created_at, it.expires_at
		FROM invite_tokens it
		JOIN families f ON f.id = it.family_id
		JOIN members m ON m.id = it.member_id AND m.family_id = it.family_id
		%s
		ORDER BY it.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()

	items := make([]domain.AdminMemberInviteItem, 0)
	for rows.Next() {
		var it domain.AdminMemberInviteItem
		var usedAt *time.Time
		var isRevoked bool
		if err := rows.Scan(&it.ID, &it.TokenPreview, &it.FamilyName, &it.FamilyCode, &it.MemberUsername, &usedAt, &isRevoked, &it.CreatedAt, &it.ExpiresAt); err != nil {
			return 0, nil, err
		}
		it.Status = domain.MemberInviteStatus(usedAt, isRevoked, it.ExpiresAt, now)
		items = append(items, it)
	}
	return total, items, rows.Err()
}

func (r *AdminOpsRepo) GetAdminRegistrationPolicy(ctx context.Context) (domain.AdminRegistrationPolicy, error) {
	base, err := GetPlatformPolicy(ctx, r.pg.Pool)
	if err != nil {
		return domain.AdminRegistrationPolicy{}, err
	}
	rl, err := GetRegistrationRateLimit(ctx, r.pg.Pool)
	if err != nil {
		return domain.AdminRegistrationPolicy{}, err
	}
	res := domain.AdminRegistrationPolicy{
		OpenRegistration:     base.OpenRegistration,
		ClosedTip:            base.ClosedTip,
		KeepIssuedInvites:    base.KeepIssuedInvites,
		KeepJoinEntry:        base.KeepJoinEntry,
		EmailVerifyEnabled:   base.EmailVerifyEnabled,
		SMSVerifyEnabled:     base.SMSVerifyEnabled,
		RateLimitEnabled:     rl.Enabled,
		RateLimitWindowHours: rl.WindowHours,
		RateLimitMaxPerIP:    rl.MaxPerIP,
		RateLimitMaxPerEmail: rl.MaxPerEmail,
		RecentLogs:           []domain.AuditLogItem{},
	}
	_, logs, err := r.ListAuditLogs(ctx, "", domain.AuditModuleInvite, "", 1, 10)
	if err == nil {
		res.RecentLogs = logs
	}
	return res, nil
}

func (r *AdminOpsRepo) PatchRegistrationPolicy(
	ctx context.Context,
	openReg *bool, closedTip *string, keepInvites, keepJoin, emailVerify, smsVerify *bool,
	rateLimit *domain.RegistrationRateLimitPolicy,
	adminID string,
) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if openReg != nil {
		if err := upsertPlatformSetting(ctx, tx, domain.SettingRegistrationOpen, *openReg, &adminID); err != nil {
			return err
		}
	}
	if closedTip != nil {
		if err := upsertPlatformSetting(ctx, tx, domain.SettingRegistrationClosedTip, *closedTip, &adminID); err != nil {
			return err
		}
	}
	if keepInvites != nil {
		if err := upsertPlatformSetting(ctx, tx, domain.SettingRegistrationKeepInvites, *keepInvites, &adminID); err != nil {
			return err
		}
	}
	if keepJoin != nil {
		if err := upsertPlatformSetting(ctx, tx, domain.SettingRegistrationKeepJoinEntry, *keepJoin, &adminID); err != nil {
			return err
		}
	}
	if emailVerify != nil {
		if err := upsertPlatformSetting(ctx, tx, domain.SettingRegistrationEmailVerify, *emailVerify, &adminID); err != nil {
			return err
		}
	}
	if smsVerify != nil {
		if err := upsertPlatformSetting(ctx, tx, domain.SettingRegistrationSMSVerify, *smsVerify, &adminID); err != nil {
			return err
		}
	}
	if rateLimit != nil {
		if err := upsertPlatformSetting(ctx, tx, domain.SettingRegistrationRateLimit, *rateLimit, &adminID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *AdminOpsRepo) GetRegistrationInviteByCode(ctx context.Context, code string) (inviteNo string, maxUses, usedCount int, state string, expiresAt time.Time, err error) {
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT invite_no, max_uses, used_count, state, expires_at
		FROM registration_invites WHERE code = $1
	`, code).Scan(&inviteNo, &maxUses, &usedCount, &state, &expiresAt)
	return
}

func (r *AdminOpsRepo) ListRegistrationInvites(ctx context.Context, q, status, publicBaseURL string, page, pageSize int, now time.Time) (domain.RegInviteStats, int, []domain.RegistrationInviteItem, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var stats domain.RegInviteStats
	_ = r.pg.Pool.QueryRow(ctx, `
		SELECT
			COALESCE(COUNT(*) FILTER (WHERE state = 'active' AND used_count < max_uses AND expires_at > clock_timestamp()), 0)::int,
			COALESCE(SUM(used_count), 0)::int,
			COALESCE(SUM(GREATEST(0, max_uses - used_count)) FILTER (WHERE state = 'active' AND expires_at > clock_timestamp()), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE state = 'active' AND used_count < max_uses AND expires_at > clock_timestamp() AND expires_at <= clock_timestamp() + interval '24 hours'), 0)::int
		FROM registration_invites
	`).Scan(&stats.UsableCount, &stats.RedeemedFamilies, &stats.RemainingUses, &stats.Expiring24h)

	var conds []string
	var args []any
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		p := len(args)
		conds = append(conds, fmt.Sprintf("(ri.invite_no ILIKE $%d OR ri.code ILIKE $%d OR ri.note ILIKE $%d)", p, p, p))
	}
	switch status {
	case "active":
		conds = append(conds, "ri.state = 'active' AND ri.used_count < ri.max_uses AND ri.expires_at > clock_timestamp()")
	case "exhausted":
		conds = append(conds, "ri.state = 'active' AND ri.used_count >= ri.max_uses")
	case "expired":
		conds = append(conds, "ri.state = 'active' AND ri.used_count < ri.max_uses AND ri.expires_at <= clock_timestamp()")
	case "revoked":
		conds = append(conds, "ri.state = 'revoked'")
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := r.pg.Pool.QueryRow(ctx, "SELECT count(*)::int FROM registration_invites ri "+where, args...).Scan(&total); err != nil {
		return stats, 0, nil, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT
			ri.id, ri.invite_no, ri.code, ri.note, ri.max_uses, ri.used_count,
			ri.state, a.name, ri.expires_at, ri.created_at,
			COALESCE((
				SELECT array_agg(f.name || ' (' || f.family_code || ')' ORDER BY rir.redeemed_at ASC)
				FROM registration_invite_redemptions rir
				JOIN families f ON f.id = rir.family_id
				WHERE rir.invite_id = ri.id
			), '{}')
		FROM registration_invites ri
		JOIN admin_users a ON a.id = ri.created_by
		%s
		ORDER BY ri.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return stats, 0, nil, err
	}
	defer rows.Close()

	items := make([]domain.RegistrationInviteItem, 0)
	for rows.Next() {
		var it domain.RegistrationInviteItem
		var fams []string
		if err := rows.Scan(
			&it.ID, &it.InviteNo, &it.Code, &it.Note, &it.MaxUses, &it.UsedCount,
			&it.State, &it.CreatedByName, &it.ExpiresAt, &it.CreatedAt, &fams,
		); err != nil {
			return stats, 0, nil, err
		}
		it.InviteURL = fmt.Sprintf("%s/join/%s", publicBaseURL, it.Code)
		it.RemainingUses = max(0, it.MaxUses-it.UsedCount)
		it.DisplayStatus = domain.RegInviteDisplayStatus(it.State, it.UsedCount, it.MaxUses, it.ExpiresAt, now)
		if fams == nil {
			it.RedeemedFamilies = []string{}
		} else {
			it.RedeemedFamilies = fams
		}
		items = append(items, it)
	}
	return stats, total, items, rows.Err()
}

func (r *AdminOpsRepo) CreateRegistrationInvite(ctx context.Context, code, note string, maxUses int, expiresAt time.Time, adminID, publicBaseURL string, now time.Time) (domain.RegistrationInviteItem, error) {
	seq, err := r.pg.NextSequence(ctx, r.pg.Pool, "reg_invite_no_seq")
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	inviteNo := fmt.Sprintf("REG-%04d", seq)
	var id string
	err = r.pg.Pool.QueryRow(ctx, `
		INSERT INTO registration_invites (invite_no, code, note, max_uses, expires_at, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`, inviteNo, code, note, maxUses, expiresAt, adminID).Scan(&id)
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	return r.GetRegistrationInvite(ctx, id, publicBaseURL, now)
}

func (r *AdminOpsRepo) GetRegistrationInvite(ctx context.Context, inviteID, publicBaseURL string, now time.Time) (domain.RegistrationInviteItem, error) {
	var it domain.RegistrationInviteItem
	var fams []string
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			ri.id, ri.invite_no, ri.code, ri.note, ri.max_uses, ri.used_count,
			ri.state, a.name, ri.expires_at, ri.created_at,
			COALESCE((
				SELECT array_agg(f.name || ' (' || f.family_code || ')' ORDER BY rir.redeemed_at ASC)
				FROM registration_invite_redemptions rir
				JOIN families f ON f.id = rir.family_id
				WHERE rir.invite_id = ri.id
			), '{}')
		FROM registration_invites ri
		JOIN admin_users a ON a.id = ri.created_by
		WHERE ri.id = $1
	`, inviteID).Scan(
		&it.ID, &it.InviteNo, &it.Code, &it.Note, &it.MaxUses, &it.UsedCount,
		&it.State, &it.CreatedByName, &it.ExpiresAt, &it.CreatedAt, &fams,
	)
	if IsNoRows(err) {
		return it, domain.ErrNotFound("注册邀请不存在")
	}
	if err != nil {
		return it, err
	}
	it.InviteURL = fmt.Sprintf("%s/join/%s", publicBaseURL, it.Code)
	it.RemainingUses = max(0, it.MaxUses-it.UsedCount)
	it.DisplayStatus = domain.RegInviteDisplayStatus(it.State, it.UsedCount, it.MaxUses, it.ExpiresAt, now)
	if fams == nil {
		it.RedeemedFamilies = []string{}
	} else {
		it.RedeemedFamilies = fams
	}
	return it, nil
}

func (r *AdminOpsRepo) ExtendRegistrationInvite(ctx context.Context, inviteID string, extendHours int, publicBaseURL string, now time.Time) (domain.RegistrationInviteItem, error) {
	tag, err := r.pg.Pool.Exec(ctx, `
		UPDATE registration_invites
		SET expires_at = GREATEST(expires_at, clock_timestamp()) + make_interval(hours => $2)
		WHERE id = $1 AND state = 'active'
	`, inviteID, extendHours)
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.RegistrationInviteItem{}, domain.ErrNotFound("注册邀请不存在或已撤销")
	}
	return r.GetRegistrationInvite(ctx, inviteID, publicBaseURL, now)
}

func (r *AdminOpsRepo) RevokeRegistrationInvite(ctx context.Context, inviteID, adminID, publicBaseURL string, now time.Time) (domain.RegistrationInviteItem, error) {
	tag, err := r.pg.Pool.Exec(ctx, `
		UPDATE registration_invites
		SET state = 'revoked', revoked_by = $2, revoked_at = clock_timestamp()
		WHERE id = $1
	`, inviteID, adminID)
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.RegistrationInviteItem{}, domain.ErrNotFound("注册邀请不存在")
	}
	return r.GetRegistrationInvite(ctx, inviteID, publicBaseURL, now)
}

func (r *AdminOpsRepo) ListVaccineCatalog(ctx context.Context, q, category, enabled string, page, pageSize int) (int, []domain.VaccineCatalogItem, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	var conds []string
	var args []any
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		p := len(args)
		conds = append(conds, fmt.Sprintf("(name ILIKE $%d OR code ILIKE $%d OR recommended_age_desc ILIKE $%d)", p, p, p))
	}
	switch category {
	case "free":
		conds = append(conds, "is_free = TRUE")
	case "paid":
		conds = append(conds, "is_free = FALSE")
	}
	switch enabled {
	case "enabled":
		conds = append(conds, "is_enabled = TRUE")
	case "disabled":
		conds = append(conds, "is_enabled = FALSE")
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := r.pg.Pool.QueryRow(ctx, "SELECT count(*)::int FROM vaccine_catalog "+where, args...).Scan(&total); err != nil {
		return 0, nil, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT id, code, name, is_free, total_doses, recommended_age_desc,
		       dose_schedule_months, applicable_population, is_enabled, note, special_reminder
		FROM vaccine_catalog
		%s
		ORDER BY sort_order ASC, created_at ASC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()

	items := make([]domain.VaccineCatalogItem, 0)
	for rows.Next() {
		var it domain.VaccineCatalogItem
		var monthsRaw []byte
		if err := rows.Scan(
			&it.ID, &it.Code, &it.Name, &it.IsFree, &it.TotalDoses, &it.RecommendedAgeDesc,
			&monthsRaw, &it.ApplicablePopulation, &it.IsEnabled, &it.Note, &it.SpecialReminder,
		); err != nil {
			return 0, nil, err
		}
		_ = json.Unmarshal(monthsRaw, &it.DoseScheduleMonths)
		if it.DoseScheduleMonths == nil {
			it.DoseScheduleMonths = []int{}
		}
		items = append(items, it)
	}
	return total, items, rows.Err()
}

func (r *AdminOpsRepo) CreateVaccineCatalog(ctx context.Context, req domain.CreateVaccineCatalogRequest) (domain.VaccineCatalogItem, error) {
	isEnabled := true
	if req.IsEnabled != nil {
		isEnabled = *req.IsEnabled
	}
	pop := strings.TrimSpace(req.ApplicablePopulation)
	if pop == "" {
		pop = "全部儿童"
	}
	months := req.DoseScheduleMonths
	if months == nil {
		months = []int{}
	}
	monthsBytes, _ := json.Marshal(months)

	var it domain.VaccineCatalogItem
	var mRaw []byte
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO vaccine_catalog (
			code, name, is_free, total_doses, recommended_age_desc,
			dose_schedule_months, applicable_population, is_enabled, note, special_reminder
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10)
		RETURNING id, code, name, is_free, total_doses, recommended_age_desc,
		          dose_schedule_months, applicable_population, is_enabled, note, special_reminder
	`, req.Code, req.Name, req.IsFree, req.TotalDoses, req.RecommendedAgeDesc,
		string(monthsBytes), pop, isEnabled, req.Note, req.SpecialReminder).Scan(
		&it.ID, &it.Code, &it.Name, &it.IsFree, &it.TotalDoses, &it.RecommendedAgeDesc,
		&mRaw, &it.ApplicablePopulation, &it.IsEnabled, &it.Note, &it.SpecialReminder,
	)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			return it, domain.ErrConflict(domain.ErrCodeConflict, "疫苗编码已存在")
		}
		if IsCheckViolation(err) {
			return it, domain.ErrValidation("疫苗编码或剂次不符合规范")
		}
		return it, err
	}
	_ = json.Unmarshal(mRaw, &it.DoseScheduleMonths)
	if it.DoseScheduleMonths == nil {
		it.DoseScheduleMonths = []int{}
	}
	return it, nil
}

func (r *AdminOpsRepo) UpdateVaccineCatalog(ctx context.Context, vaccineID string, req domain.UpdateVaccineCatalogRequest) (domain.VaccineCatalogItem, error) {
	var monthsParam any
	if req.DoseScheduleMonths != nil {
		b, _ := json.Marshal(*req.DoseScheduleMonths)
		monthsParam = string(b)
	}
	var it domain.VaccineCatalogItem
	var mRaw []byte
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE vaccine_catalog
		SET name = COALESCE($2, name),
		    is_free = COALESCE($3, is_free),
		    total_doses = COALESCE($4, total_doses),
		    recommended_age_desc = COALESCE($5, recommended_age_desc),
		    dose_schedule_months = COALESCE($6::jsonb, dose_schedule_months),
		    applicable_population = COALESCE($7, applicable_population),
		    is_enabled = COALESCE($8, is_enabled),
		    note = COALESCE($9, note),
		    special_reminder = COALESCE($10, special_reminder)
		WHERE id = $1
		RETURNING id, code, name, is_free, total_doses, recommended_age_desc,
		          dose_schedule_months, applicable_population, is_enabled, note, special_reminder
	`, vaccineID, req.Name, req.IsFree, req.TotalDoses, req.RecommendedAgeDesc,
		monthsParam, req.ApplicablePopulation, req.IsEnabled, req.Note, req.SpecialReminder).Scan(
		&it.ID, &it.Code, &it.Name, &it.IsFree, &it.TotalDoses, &it.RecommendedAgeDesc,
		&mRaw, &it.ApplicablePopulation, &it.IsEnabled, &it.Note, &it.SpecialReminder,
	)
	if IsNoRows(err) {
		return it, domain.ErrNotFound("疫苗目录条目不存在")
	}
	if err != nil {
		return it, err
	}
	_ = json.Unmarshal(mRaw, &it.DoseScheduleMonths)
	if it.DoseScheduleMonths == nil {
		it.DoseScheduleMonths = []int{}
	}
	return it, nil
}

func (r *AdminOpsRepo) ImportVaccineCatalogRows(ctx context.Context, rows []domain.CreateVaccineCatalogRequest) (imported, skipped int, err error) {
	for _, row := range rows {
		var exists bool
		_ = r.pg.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM vaccine_catalog WHERE code = $1 OR name = $2)`, row.Code, row.Name).Scan(&exists)
		if exists {
			skipped++
			continue
		}
		if _, err := r.CreateVaccineCatalog(ctx, row); err != nil {
			skipped++
			continue
		}
		imported++
	}
	return imported, skipped, nil
}

func (r *AdminOpsRepo) ListAdminFeedback(ctx context.Context, q, status string, page, pageSize int) (domain.FeedbackStatusCounts, int, []domain.AdminFeedbackTicket, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var counts domain.FeedbackStatusCounts
	_ = r.pg.Pool.QueryRow(ctx, `
		SELECT
			count(*)::int,
			count(*) FILTER (WHERE status = 'pending')::int,
			count(*) FILTER (WHERE status = 'in_progress')::int,
			count(*) FILTER (WHERE status = 'resolved')::int
		FROM feedback_tickets
	`).Scan(&counts.All, &counts.Pending, &counts.InProgress, &counts.Resolved)

	var conds []string
	var args []any
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		p := len(args)
		conds = append(conds, fmt.Sprintf("(ft.ticket_no ILIKE $%d OR f.name ILIKE $%d OR f.family_code ILIKE $%d OR ft.content ILIKE $%d OR COALESCE(ft.contact_name,'') ILIKE $%d)", p, p, p, p, p))
	}
	if status != "" && status != "all" {
		args = append(args, status)
		conds = append(conds, fmt.Sprintf("ft.status = $%d", len(args)))
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT count(*)::int FROM feedback_tickets ft JOIN families f ON f.id = ft.family_id
	`+where, args...).Scan(&total)
	if err != nil {
		return counts, 0, nil, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT
			ft.id, ft.ticket_no, ft.contact_name, f.name, f.family_code,
			ft.category, ft.content, ft.status, ft.internal_note, ft.created_at,
			COALESCE((SELECT array_agg(fs.storage_object_id::text ORDER BY fs.sort_order ASC)
			          FROM feedback_screenshots fs WHERE fs.ticket_id = ft.id), '{}')
		FROM feedback_tickets ft
		JOIN families f ON f.id = ft.family_id
		%s
		ORDER BY ft.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return counts, 0, nil, err
	}
	defer rows.Close()

	items := make([]domain.AdminFeedbackTicket, 0)
	idxMap := map[string]int{}
	var ids []string
	for rows.Next() {
		var t domain.AdminFeedbackTicket
		var shots []string
		if err := rows.Scan(
			&t.ID, &t.TicketNo, &t.ContactName, &t.FamilyName, &t.FamilyCode,
			&t.Category, &t.Content, &t.Status, &t.InternalNote, &t.CreatedAt, &shots,
		); err != nil {
			return counts, 0, nil, err
		}
		if shots == nil {
			t.ScreenshotObjectIDs = []string{}
		} else {
			t.ScreenshotObjectIDs = shots
		}
		t.HasScreenshots = len(t.ScreenshotObjectIDs) > 0
		t.Replies = []domain.FeedbackReplyItem{}
		idxMap[t.ID] = len(items)
		ids = append(ids, t.ID)
		items = append(items, t)
	}
	if err := rows.Err(); err != nil {
		return counts, 0, nil, err
	}

	if len(ids) > 0 {
		rRows, err := r.pg.Pool.Query(ctx, `
			SELECT id, ticket_id, author_label, content, created_at
			FROM feedback_replies WHERE ticket_id = ANY($1::uuid[])
			ORDER BY created_at ASC
		`, ids)
		if err == nil {
			for rRows.Next() {
				var rep domain.FeedbackReplyItem
				var tid string
				if err := rRows.Scan(&rep.ID, &tid, &rep.AuthorLabel, &rep.Content, &rep.CreatedAt); err == nil {
					if idx, ok := idxMap[tid]; ok {
						items[idx].Replies = append(items[idx].Replies, rep)
					}
				}
			}
			rRows.Close()
		}
	}
	return counts, total, items, nil
}

func (r *AdminOpsRepo) GetAdminFeedbackTicket(ctx context.Context, ticketID string) (domain.AdminFeedbackTicket, error) {
	var t domain.AdminFeedbackTicket
	var shots []string
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			ft.id, ft.ticket_no, ft.contact_name, f.name, f.family_code,
			ft.category, ft.content, ft.status, ft.internal_note, ft.created_at,
			COALESCE((SELECT array_agg(fs.storage_object_id::text ORDER BY fs.sort_order ASC)
			          FROM feedback_screenshots fs WHERE fs.ticket_id = ft.id), '{}')
		FROM feedback_tickets ft
		JOIN families f ON f.id = ft.family_id
		WHERE ft.id = $1
	`, ticketID).Scan(
		&t.ID, &t.TicketNo, &t.ContactName, &t.FamilyName, &t.FamilyCode,
		&t.Category, &t.Content, &t.Status, &t.InternalNote, &t.CreatedAt, &shots,
	)
	if IsNoRows(err) {
		return t, domain.ErrNotFound("反馈工单不存在")
	}
	if err != nil {
		return t, err
	}
	if shots == nil {
		t.ScreenshotObjectIDs = []string{}
	} else {
		t.ScreenshotObjectIDs = shots
	}
	t.HasScreenshots = len(t.ScreenshotObjectIDs) > 0
	t.Replies = []domain.FeedbackReplyItem{}

	rRows, err := r.pg.Pool.Query(ctx, `
		SELECT id, author_label, content, created_at
		FROM feedback_replies WHERE ticket_id = $1 ORDER BY created_at ASC
	`, ticketID)
	if err == nil {
		for rRows.Next() {
			var rep domain.FeedbackReplyItem
			if err := rRows.Scan(&rep.ID, &rep.AuthorLabel, &rep.Content, &rep.CreatedAt); err == nil {
				t.Replies = append(t.Replies, rep)
			}
		}
		rRows.Close()
	}
	return t, nil
}

func (r *AdminOpsRepo) PatchFeedbackTicket(ctx context.Context, ticketID string, status, internalNote *string) (domain.AdminFeedbackTicket, error) {
	tag, err := r.pg.Pool.Exec(ctx, `
		UPDATE feedback_tickets
		SET status = COALESCE($2, status),
		    internal_note = COALESCE($3, internal_note)
		WHERE id = $1
	`, ticketID, status, internalNote)
	if err != nil {
		return domain.AdminFeedbackTicket{}, err
	}
	if tag.RowsAffected() == 0 {
		return domain.AdminFeedbackTicket{}, domain.ErrNotFound("反馈工单不存在")
	}
	return r.GetAdminFeedbackTicket(ctx, ticketID)
}

func (r *AdminOpsRepo) AddFeedbackReply(ctx context.Context, ticketID, adminID, authorLabel, content string) (domain.AdminFeedbackTicket, error) {
	var exists bool
	if err := r.pg.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM feedback_tickets WHERE id = $1)`, ticketID).Scan(&exists); err != nil {
		return domain.AdminFeedbackTicket{}, err
	}
	if !exists {
		return domain.AdminFeedbackTicket{}, domain.ErrNotFound("反馈工单不存在")
	}

	if _, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO feedback_replies (ticket_id, admin_user_id, author_label, content)
		VALUES ($1, $2, $3, $4)
	`, ticketID, adminID, authorLabel, content); err != nil {
		return domain.AdminFeedbackTicket{}, err
	}
	_, _ = r.pg.Pool.Exec(ctx, `UPDATE feedback_tickets SET status = 'in_progress' WHERE id = $1 AND status = 'pending'`, ticketID)
	return r.GetAdminFeedbackTicket(ctx, ticketID)
}

func (r *AdminOpsRepo) ListAuditLogs(ctx context.Context, q, module, riskLevel string, page, pageSize int) (int, []domain.AuditLogItem, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var conds []string
	var args []any
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		p := len(args)
		conds = append(conds, fmt.Sprintf("(actor_label ILIKE $%d OR target_label ILIKE $%d OR action ILIKE $%d OR COALESCE(host(ip_address),'') ILIKE $%d)", p, p, p, p))
	}
	if module != "" && module != "all" {
		args = append(args, module)
		conds = append(conds, fmt.Sprintf("module = $%d", len(args)))
	}
	if riskLevel != "" && riskLevel != "all" {
		args = append(args, riskLevel)
		conds = append(conds, fmt.Sprintf("risk_level = $%d", len(args)))
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := r.pg.Pool.QueryRow(ctx, "SELECT count(*)::int FROM audit_logs "+where, args...).Scan(&total); err != nil {
		return 0, nil, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT id, actor_label, module, target_label, action, risk_level, reason, host(ip_address), created_at
		FROM audit_logs
		%s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()

	items := make([]domain.AuditLogItem, 0)
	for rows.Next() {
		var it domain.AuditLogItem
		if err := rows.Scan(&it.ID, &it.ActorLabel, &it.Module, &it.TargetLabel, &it.Action, &it.RiskLevel, &it.Reason, &it.IPAddress, &it.CreatedAt); err != nil {
			return 0, nil, err
		}
		items = append(items, it)
	}
	return total, items, rows.Err()
}

func (r *AdminOpsRepo) ExportAuditLogs(ctx context.Context, q, module, riskLevel string, startDate, endDate *time.Time, limit int) ([]domain.AuditLogItem, error) {
	if limit < 1 || limit > 10000 {
		limit = 2000
	}
	var conds []string
	var args []any
	if strings.TrimSpace(q) != "" {
		args = append(args, "%"+strings.TrimSpace(q)+"%")
		p := len(args)
		conds = append(conds, fmt.Sprintf("(actor_label ILIKE $%d OR target_label ILIKE $%d OR action ILIKE $%d OR COALESCE(host(ip_address),'') ILIKE $%d)", p, p, p, p))
	}
	if module != "" && module != "all" {
		args = append(args, module)
		conds = append(conds, fmt.Sprintf("module = $%d", len(args)))
	}
	if riskLevel != "" && riskLevel != "all" {
		args = append(args, riskLevel)
		conds = append(conds, fmt.Sprintf("risk_level = $%d", len(args)))
	}
	if startDate != nil {
		args = append(args, *startDate)
		conds = append(conds, fmt.Sprintf("created_at >= $%d", len(args)))
	}
	if endDate != nil {
		args = append(args, *endDate)
		conds = append(conds, fmt.Sprintf("created_at < $%d", len(args)))
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, limit)
	rows, err := r.pg.Pool.Query(ctx, fmt.Sprintf(`
		SELECT id, actor_label, module, target_label, action, risk_level, reason, host(ip_address), created_at
		FROM audit_logs
		%s
		ORDER BY created_at DESC
		LIMIT $%d
	`, where, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]domain.AuditLogItem, 0)
	for rows.Next() {
		var it domain.AuditLogItem
		if err := rows.Scan(&it.ID, &it.ActorLabel, &it.Module, &it.TargetLabel, &it.Action, &it.RiskLevel, &it.Reason, &it.IPAddress, &it.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func (r *AdminOpsRepo) GetSitePublicSettings(ctx context.Context) (domain.SitePublicSettings, error) {
	res := domain.SitePublicSettings{
		AdminPath:        r.fallbackAdminPath(),
		BrandTitle:       "亲亲宝贝",
		HeroSubtitle:     "为家人设计的极简私密育儿记录：喂养、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。",
		AppVersion:       "v1.2.1",
		ReleaseNotes:     "成长中心与宝贝相册上线；支持语音快记、记录拍照、健康报告照片、健康档案与本地提醒。",
		WeChatMiniappTip: "微信小程序端同步开发中，现可直接使用 iOS / Android 客户端。",
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT key, value, (updated_by IS NOT NULL) AS has_updater
		FROM platform_settings
		WHERE key LIKE 'site.%'
	`)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var raw []byte
		var hasUpdater bool
		if err := rows.Scan(&k, &raw, &hasUpdater); err == nil {
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				continue
			}
			switch k {
			case domain.SettingSiteAdminPath:
				if norm, err := domain.NormalizeAdminPath(v); err == nil {
					if hasUpdater || res.AdminPath == "/admin" {
						res.AdminPath = norm
					}
				}
			case domain.SettingSiteBrandTitle:
				if strings.TrimSpace(v) != "" {
					res.BrandTitle = v
				}
			case domain.SettingSiteHeroSubtitle:
				if strings.TrimSpace(v) != "" {
					res.HeroSubtitle = v
				}
			case domain.SettingSiteIOSDownloadURL:
				res.IOSDownloadURL = v
			case domain.SettingSiteAndroidDownloadURL:
				res.AndroidDownloadURL = v
			case domain.SettingSiteAppVersion:
				if strings.TrimSpace(v) != "" {
					res.AppVersion = v
				}
			case domain.SettingSiteReleaseNotes:
				res.ReleaseNotes = v
			case domain.SettingSiteWeChatMiniappTip:
				res.WeChatMiniappTip = v
			case domain.SettingSiteICPRecord:
				res.ICPRecord = v
			case domain.SettingSitePoliceRecord:
				res.PoliceRecord = v
			case domain.SettingSiteContactEmail:
				res.ContactEmail = v
			}
		}
	}
	return res, rows.Err()
}

func (r *AdminOpsRepo) GetSystemSettings(ctx context.Context) (domain.AdminSystemSettings, error) {
	site, err := r.GetSitePublicSettings(ctx)
	if err != nil {
		return domain.AdminSystemSettings{}, err
	}
	res := domain.AdminSystemSettings{
		NotifyFeedback:              true,
		NotifyInvite:                true,
		NotifyFamily:                false,
		DisabledFamilyRetentionDays: 180,
		AdminPath:                   site.AdminPath,
		SiteBrandTitle:              site.BrandTitle,
		SiteHeroSubtitle:            site.HeroSubtitle,
		SiteIOSDownloadURL:          site.IOSDownloadURL,
		SiteAndroidDownloadURL:      site.AndroidDownloadURL,
		SiteAppVersion:              site.AppVersion,
		SiteReleaseNotes:            site.ReleaseNotes,
		SiteWeChatMiniappTip:        site.WeChatMiniappTip,
		SiteICPRecord:               site.ICPRecord,
		SitePoliceRecord:            site.PoliceRecord,
		SiteContactEmail:            site.ContactEmail,
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT key, value FROM platform_settings
		WHERE key IN ('admin.notification_prefs', 'audit.disabled_family_retention_days')
	`)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var raw []byte
		if err := rows.Scan(&k, &raw); err == nil {
			switch k {
			case domain.SettingAdminNotificationPrefs:
				_ = json.Unmarshal(raw, &res)
			case domain.SettingDisabledFamilyRetention:
				_ = json.Unmarshal(raw, &res.DisabledFamilyRetentionDays)
			}
		}
	}
	return res, rows.Err()
}

func (r *AdminOpsRepo) UpdateSystemSettings(ctx context.Context, req domain.UpdateAdminSystemSettingsRequest, adminID string) (domain.AdminSystemSettings, error) {
	cur, err := r.GetSystemSettings(ctx)
	if err != nil {
		return cur, err
	}
	if req.NotifyFeedback != nil {
		cur.NotifyFeedback = *req.NotifyFeedback
	}
	if req.NotifyInvite != nil {
		cur.NotifyInvite = *req.NotifyInvite
	}
	if req.NotifyFamily != nil {
		cur.NotifyFamily = *req.NotifyFamily
	}
	if req.DisabledFamilyRetentionDays != nil {
		cur.DisabledFamilyRetentionDays = *req.DisabledFamilyRetentionDays
	}

	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return cur, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	notifPayload := map[string]bool{
		"notify_feedback": cur.NotifyFeedback,
		"notify_invite":   cur.NotifyInvite,
		"notify_family":   cur.NotifyFamily,
	}
	if err := upsertPlatformSetting(ctx, tx, domain.SettingAdminNotificationPrefs, notifPayload, &adminID); err != nil {
		return cur, err
	}
	if err := upsertPlatformSetting(ctx, tx, domain.SettingDisabledFamilyRetention, cur.DisabledFamilyRetentionDays, &adminID); err != nil {
		return cur, err
	}

	siteUpdates := []struct {
		key string
		val *string
		dst *string
	}{
		{domain.SettingSiteAdminPath, req.AdminPath, &cur.AdminPath},
		{domain.SettingSiteBrandTitle, req.SiteBrandTitle, &cur.SiteBrandTitle},
		{domain.SettingSiteHeroSubtitle, req.SiteHeroSubtitle, &cur.SiteHeroSubtitle},
		{domain.SettingSiteIOSDownloadURL, req.SiteIOSDownloadURL, &cur.SiteIOSDownloadURL},
		{domain.SettingSiteAndroidDownloadURL, req.SiteAndroidDownloadURL, &cur.SiteAndroidDownloadURL},
		{domain.SettingSiteAppVersion, req.SiteAppVersion, &cur.SiteAppVersion},
		{domain.SettingSiteReleaseNotes, req.SiteReleaseNotes, &cur.SiteReleaseNotes},
		{domain.SettingSiteWeChatMiniappTip, req.SiteWeChatMiniappTip, &cur.SiteWeChatMiniappTip},
		{domain.SettingSiteICPRecord, req.SiteICPRecord, &cur.SiteICPRecord},
		{domain.SettingSitePoliceRecord, req.SitePoliceRecord, &cur.SitePoliceRecord},
		{domain.SettingSiteContactEmail, req.SiteContactEmail, &cur.SiteContactEmail},
	}
	for _, su := range siteUpdates {
		if su.val != nil {
			*su.dst = *su.val
			if err := upsertPlatformSetting(ctx, tx, su.key, *su.val, &adminID); err != nil {
				return cur, err
			}
		}
	}
	return cur, tx.Commit(ctx)
}

func (r *AdminOpsRepo) ListMilestoneCatalog(ctx context.Context) ([]domain.MilestoneCatalogItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, code, title, stage_label, min_month, max_month, description, sort_order, is_enabled
		FROM milestone_catalog
		ORDER BY sort_order ASC, min_month ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.MilestoneCatalogItem, 0)
	for rows.Next() {
		var it domain.MilestoneCatalogItem
		if err := rows.Scan(&it.ID, &it.Code, &it.Title, &it.StageLabel, &it.MinMonth, &it.MaxMonth, &it.Description, &it.SortOrder, &it.IsEnabled); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *AdminOpsRepo) CreateMilestoneCatalog(ctx context.Context, code, title, stageLabel string, minMonth, maxMonth int, desc *string, sortOrder int, isEnabled bool) (domain.MilestoneCatalogItem, error) {
	var it domain.MilestoneCatalogItem
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO milestone_catalog (code, title, stage_label, min_month, max_month, description, sort_order, is_enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, code, title, stage_label, min_month, max_month, description, sort_order, is_enabled
	`, code, title, stageLabel, minMonth, maxMonth, desc, sortOrder, isEnabled).Scan(
		&it.ID, &it.Code, &it.Title, &it.StageLabel, &it.MinMonth, &it.MaxMonth, &it.Description, &it.SortOrder, &it.IsEnabled,
	)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			return it, domain.ErrConflict(domain.ErrCodeConflict, "里程碑编码已存在")
		}
		if IsCheckViolation(err) {
			return it, domain.ErrValidation("里程碑参数不符合约束")
		}
		return it, err
	}
	return it, nil
}

func (r *AdminOpsRepo) UpdateMilestoneCatalog(ctx context.Context, id string, title, stageLabel *string, minMonth, maxMonth *int, desc *string, sortOrder *int, isEnabled *bool) (domain.MilestoneCatalogItem, error) {
	var it domain.MilestoneCatalogItem
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE milestone_catalog
		SET title = COALESCE($2, title),
		    stage_label = COALESCE($3, stage_label),
		    min_month = COALESCE($4, min_month),
		    max_month = COALESCE($5, max_month),
		    description = COALESCE($6, description),
		    sort_order = COALESCE($7, sort_order),
		    is_enabled = COALESCE($8, is_enabled)
		WHERE id = $1
		RETURNING id, code, title, stage_label, min_month, max_month, description, sort_order, is_enabled
	`, id, title, stageLabel, minMonth, maxMonth, desc, sortOrder, isEnabled).Scan(
		&it.ID, &it.Code, &it.Title, &it.StageLabel, &it.MinMonth, &it.MaxMonth, &it.Description, &it.SortOrder, &it.IsEnabled,
	)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return it, domain.ErrNotFound("里程碑参考项不存在")
	}
	if err != nil && IsCheckViolation(err) {
		return it, domain.ErrValidation("里程碑月龄范围或字段不符合约束")
	}
	return it, err
}

// PurgeFamilyByCode hard-deletes a family selected by its public family_code.
func (r *AdminOpsRepo) PurgeFamilyByCode(ctx context.Context, familyCode, actorID, actorLabel, reason, clientIP string) ([]string, []StorageObjectRef, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var familyID string
	err = tx.QueryRow(ctx, `SELECT id FROM families WHERE lower(family_code) = lower($1) FOR UPDATE`, familyCode).Scan(&familyID)
	if IsNoRows(err) {
		return nil, nil, domain.ErrNotFound("家庭不存在")
	}
	if err != nil {
		return nil, nil, err
	}

	members, objs, _, _, err := purgeFamilyTx(ctx, tx, familyID, "admin", actorID, actorLabel,
		"平台超管紧急硬删除家庭", reason, clientIP)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return members, objs, nil
}

// PurgeFamilyByID is used by the retention job with actor_type=system.
func (r *AdminOpsRepo) PurgeFamilyByID(ctx context.Context, familyID, actorLabel, reason, clientIP string) ([]string, []StorageObjectRef, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	members, objs, _, _, err := purgeFamilyTx(ctx, tx, familyID, "system", "", actorLabel,
		"停用家庭保留期到期自动清理", reason, clientIP)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return members, objs, nil
}

// ListExpiredDisabledFamilies returns families whose disabled_at is older than
// retentionDays. The retention runner purges them one by one.
func (r *AdminOpsRepo) ListExpiredDisabledFamilies(ctx context.Context, retentionDays int) ([]struct {
	ID   string
	Code string
}, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, family_code
		FROM families
		WHERE status = 'disabled' AND disabled_at IS NOT NULL
		  AND disabled_at < clock_timestamp() - make_interval(days => $1)
		ORDER BY disabled_at ASC
		LIMIT 100
	`, retentionDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]struct {
		ID   string
		Code string
	}, 0)
	for rows.Next() {
		var item struct {
			ID   string
			Code string
		}
		if err := rows.Scan(&item.ID, &item.Code); err == nil {
			out = append(out, item)
		}
	}
	return out, rows.Err()
}
