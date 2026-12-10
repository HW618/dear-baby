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

type AuthRepo struct {
	pg *Postgres
}

func NewAuthRepo(pg *Postgres) *AuthRepo {
	return &AuthRepo{pg: pg}
}

type MemberAuthRecord struct {
	Member             domain.MemberSummary
	Family             domain.FamilySummary
	PasswordHash       string
	MustChangePassword bool
	TokenVersion       int64
}

type RegisterFamilyParams struct {
	Email                  string
	PasswordHash           string
	FamilyCode             string
	FamilyName             string
	AdminUsername          string
	RegistrationInviteCode *string
	BabyNickname           string
	BabyFullName           *string
	BabyGender             string
	BabyBirthday           time.Time
	BabyExpectedBirthday   *time.Time
	BabyAllergies          *string
	RefreshTokenHash       string
	RefreshExpiresAt       time.Time
	DeviceName             string
	Platform               string
	ClientIP               string
}

type RegisterFamilyResult struct {
	Family domain.FamilySummary
	Member domain.MemberSummary
	Baby   domain.BabyProfile
	Ver    int64
}

func (r *AuthRepo) GetRegistrationPolicy(ctx context.Context) (domain.PublicRegistrationPolicy, error) {
	return GetPlatformPolicy(ctx, r.pg.Pool)
}

func (r *AuthRepo) GetRegistrationRateLimit(ctx context.Context) (domain.RegistrationRateLimitPolicy, error) {
	return GetRegistrationRateLimit(ctx, r.pg.Pool)
}

// GetPublicInvitePreview fetches read-only preview info for a member invite token.
func (r *AuthRepo) GetPublicInvitePreview(ctx context.Context, tokenHash string, now time.Time) (domain.PublicInvitePreview, error) {
	var res domain.PublicInvitePreview
	var usedAt *time.Time
	var isRevoked bool
	var famStatus string
	var memberActive bool
	var babyBirthday *time.Time
	var babyNickname *string
	var inviterName *string
	var memberUsername string
	var memberRole string

	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			f.name,
			f.status,
			COALESCE(inv.username, '家庭管理员'),
			m.username,
			m.role,
			m.is_active,
			it.expires_at,
			it.used_at,
			it.is_revoked,
			b.nickname,
			b.birthday
		FROM invite_tokens it
		JOIN families f ON f.id = it.family_id
		JOIN members m ON m.id = it.member_id AND m.family_id = it.family_id
		LEFT JOIN members inv ON inv.id = it.created_by_id AND inv.family_id = it.family_id
		LEFT JOIN LATERAL (
			SELECT nickname, birthday FROM babies WHERE family_id = f.id ORDER BY created_at ASC LIMIT 1
		) b ON TRUE
		WHERE it.token_hash = $1
	`, tokenHash).Scan(
		&res.FamilyName, &famStatus, &inviterName, &memberUsername, &memberRole, &memberActive,
		&res.ExpiresAt, &usedAt, &isRevoked, &babyNickname, &babyBirthday,
	)
	if IsNoRows(err) {
		return res, domain.ErrNotFound("邀请链接不存在")
	}
	if err != nil {
		return res, err
	}
	if usedAt != nil || isRevoked || !res.ExpiresAt.After(now) || !memberActive || famStatus == domain.FamilyStatusDisabled {
		return res, domain.ErrGone("邀请链接已失效或已使用")
	}
	if inviterName != nil {
		res.InviterLabel = *inviterName
	}
	res.MemberUsername = &memberUsername
	res.MemberRole = &memberRole
	if babyNickname != nil {
		res.BabyNickname = *babyNickname
	}
	if babyBirthday != nil {
		_, res.BabyAgeLabel = domain.CalcBabyAge(*babyBirthday, now)
	}
	return res, nil
}

// GetPublicPasswordResetInfo performs zero-side-effect read-only inspection of a reset token.
func (r *AuthRepo) GetPublicPasswordResetInfo(ctx context.Context, tokenHash string, now time.Time) (domain.PublicPasswordResetInfo, error) {
	var res domain.PublicPasswordResetInfo
	var status string
	var viewCount int
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT f.name, m.username, prl.expires_at, prl.view_count, prl.status
		FROM password_reset_links prl
		JOIN families f ON f.id = prl.family_id
		JOIN members m ON m.id = prl.member_id AND m.family_id = prl.family_id
		WHERE prl.token_hash = $1
	`, tokenHash).Scan(&res.FamilyName, &res.MemberUsername, &res.ExpiresAt, &viewCount, &status)
	if IsNoRows(err) {
		return res, domain.ErrNotFound("重置链接不存在")
	}
	if err != nil {
		return res, err
	}
	if status != "pending" || !res.ExpiresAt.After(now) || viewCount >= 3 {
		return res, domain.ErrGone("重置链接已使用、已失效或超过最大查看次数")
	}
	res.RemainingViews = 3 - viewCount
	return res, nil
}

// IncrementPasswordResetViews increments view_count atomically (max 3 views).
func (r *AuthRepo) IncrementPasswordResetViews(ctx context.Context, tokenHash string, now time.Time) (int, error) {
	var viewCount int
	var familyID, resetNo string
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE password_reset_links
		SET view_count = view_count + 1
		WHERE token_hash = $1
		  AND status = 'pending'
		  AND expires_at > $2
		  AND view_count < 3
		RETURNING view_count, family_id, reset_no
	`, tokenHash, now).Scan(&viewCount, &familyID, &resetNo)
	if IsNoRows(err) {
		// Distinguish 404 vs 410
		var exists bool
		_ = r.pg.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM password_reset_links WHERE token_hash = $1)`, tokenHash).Scan(&exists)
		if !exists {
			return 0, domain.ErrNotFound("重置链接不存在")
		}
		return 0, domain.ErrGone("重置链接已失效或超过最大查看次数")
	}
	if err != nil {
		return 0, err
	}
	_ = InsertAuditLog(ctx, r.pg.Pool, AuditEntry{
		ActorType:   "member",
		ActorLabel:  "家庭超管(重置页)",
		Module:      domain.AuditModuleAccount,
		TargetType:  "password_reset_link",
		TargetID:    familyID,
		TargetLabel: resetNo,
		Action:      fmt.Sprintf("打开超管密码重置链接 (第 %d/3 次)", viewCount),
		RiskLevel:   domain.RiskHigh,
	})
	return 3 - viewCount, nil
}

// ConfirmPasswordReset atomically marks reset token used and updates super admin password.
func (r *AuthRepo) ConfirmPasswordReset(ctx context.Context, tokenHash, newPasswordHash, clientIP string, now time.Time) (string, int64, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var resetID, familyID, memberID, resetNo string
	err = tx.QueryRow(ctx, `
		UPDATE password_reset_links
		SET status = 'used',
		    used_at = clock_timestamp()
		WHERE token_hash = $1
		  AND status = 'pending'
		  AND expires_at > $2
		RETURNING id, family_id, member_id, reset_no
	`, tokenHash, now).Scan(&resetID, &familyID, &memberID, &resetNo)
	if IsNoRows(err) {
		var exists bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM password_reset_links WHERE token_hash = $1)`, tokenHash).Scan(&exists)
		if !exists {
			return "", 0, domain.ErrNotFound("重置链接不存在")
		}
		return "", 0, domain.ErrGone("重置链接已使用或已过期")
	}
	if err != nil {
		return "", 0, err
	}

	var newVer int64
	var username string
	err = tx.QueryRow(ctx, `
		UPDATE members
		SET password_hash = $1,
		    must_change_password = FALSE,
		    token_version = token_version + 1
		WHERE id = $2 AND family_id = $3
		RETURNING token_version, username
	`, newPasswordHash, memberID, familyID).Scan(&newVer, &username)
	if err != nil {
		return "", 0, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE member_sessions
		SET revoked_at = clock_timestamp()
		WHERE member_id = $1 AND family_id = $2 AND revoked_at IS NULL
	`, memberID, familyID); err != nil {
		return "", 0, err
	}

	if err := InsertAuditLog(ctx, tx, AuditEntry{
		ActorType:   "member",
		ActorID:     &memberID,
		ActorLabel:  username,
		Module:      domain.AuditModuleAccount,
		TargetType:  "password_reset_link",
		TargetID:    resetID,
		TargetLabel: resetNo,
		Action:      "完成超管密码重置链接确认",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	}); err != nil {
		return "", 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", 0, err
	}
	return memberID, newVer, nil
}

// IsFamilyCodeTaken reports whether a normalized family_code already exists (case-insensitive).
func (r *AuthRepo) IsFamilyCodeTaken(ctx context.Context, normalizedCode string) (bool, error) {
	var exists bool
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM families WHERE LOWER(family_code) = LOWER($1))
	`, normalizedCode).Scan(&exists)
	return exists, err
}

// FilterTakenFamilyCodes returns a lowercase set of candidate codes that already exist in DB.
func (r *AuthRepo) FilterTakenFamilyCodes(ctx context.Context, candidates []string) (map[string]struct{}, error) {
	taken := make(map[string]struct{})
	if len(candidates) == 0 {
		return taken, nil
	}
	lowered := make([]string, len(candidates))
	for i, c := range candidates {
		lowered[i] = strings.ToLower(strings.TrimSpace(c))
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT LOWER(family_code)
		FROM families
		WHERE LOWER(family_code) = ANY($1)
	`, lowered)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err == nil {
			taken[code] = struct{}{}
		}
	}
	return taken, rows.Err()
}

// RegisterFamily creates family, super_admin member, initial baby, initial 0~6y vaccine plan, and initial session atomically.
func (r *AuthRepo) RegisterFamily(ctx context.Context, p RegisterFamilyParams) (RegisterFamilyResult, error) {
	var out RegisterFamilyResult
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var regInviteID *string
	if p.RegistrationInviteCode != nil && strings.TrimSpace(*p.RegistrationInviteCode) != "" {
		code := strings.TrimSpace(*p.RegistrationInviteCode)
		var invID string
		err = tx.QueryRow(ctx, `
			UPDATE registration_invites
			SET used_count = used_count + 1
			WHERE code = $1
			  AND state = 'active'
			  AND expires_at > clock_timestamp()
			  AND used_count < max_uses
			RETURNING id
		`, code).Scan(&invID)
		if IsNoRows(err) {
			return out, domain.ErrGone("注册邀请码无效、已过期或已用尽")
		}
		if err != nil {
			return out, err
		}
		regInviteID = &invID
	}

	familyCode := domain.NormalizeFamilyCode(p.FamilyCode)

	err = tx.QueryRow(ctx, `
		INSERT INTO families (family_code, name, super_admin_email, registered_via_invite_id)
		VALUES ($1, $2, $3, $4)
		RETURNING id, family_code, name, status, allow_mutual_edit, created_at
	`, familyCode, p.FamilyName, p.Email, regInviteID).Scan(
		&out.Family.ID, &out.Family.FamilyCode, &out.Family.Name,
		&out.Family.Status, &out.Family.AllowMutualEdit, &out.Family.CreatedAt,
	)
	if err != nil {
		if constraint, ok := domainOrPgUnique(err); ok {
			if strings.Contains(constraint, "email") {
				return out, domain.ErrConflict(domain.ErrCodeEmailAlreadyExists, "该邮箱已注册家庭")
			}
			if strings.Contains(constraint, "family_code") {
				return out, domain.ErrConflict(domain.ErrCodeFamilyCodeConflict, "该家庭 ID 已被使用")
			}
		}
		return out, err
	}

	if regInviteID != nil {
		var ipVal any
		if addr := parseClientIP(p.ClientIP); addr != nil {
			ipVal = addr.String()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO registration_invite_redemptions (invite_id, family_id, redeemed_ip)
			VALUES ($1, $2, $3::inet)
		`, *regInviteID, out.Family.ID, ipVal); err != nil {
			return out, err
		}
	}

	now := time.Now().UTC()
	var mLastActive *time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO members (family_id, username, role, password_hash, tone, last_active_at)
		VALUES ($1, $2, 'super_admin', $3, 'coral', clock_timestamp())
		RETURNING id, username, role, is_active, tone, last_active_at, version, updated_at, token_version
	`, out.Family.ID, p.AdminUsername, p.PasswordHash).Scan(
		&out.Member.ID, &out.Member.Username, &out.Member.Role, &out.Member.IsActive,
		&out.Member.Tone, &mLastActive, &out.Member.Version, &out.Member.UpdatedAt, &out.Ver,
	)
	if err != nil {
		return out, err
	}
	out.Member.LastActiveAt = mLastActive
	out.Member.StatusLabel = domain.MemberStatusLabel(out.Member.IsActive, out.Member.LastActiveAt, now)

	err = tx.QueryRow(ctx, `
		INSERT INTO babies (
			family_id, nickname, full_name, gender, birthday, expected_birthday,
			allergies, is_default, privacy_consent_at, privacy_consent_member_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, clock_timestamp(), $8)
		RETURNING id, family_id, nickname, full_name, avatar_url, gender, birthday,
		          expected_birthday, blood_type, allergies, birth_weight_kg, birth_length_cm,
		          feeding_mode, note, is_default, is_archived, display_order, version, updated_at
	`, out.Family.ID, p.BabyNickname, p.BabyFullName, p.BabyGender, p.BabyBirthday,
		p.BabyExpectedBirthday, p.BabyAllergies, out.Member.ID,
	).Scan(
		&out.Baby.ID, &out.Baby.FamilyID, &out.Baby.Nickname, &out.Baby.FullName, &out.Baby.AvatarURL,
		&out.Baby.Gender, &p.BabyBirthday, &p.BabyExpectedBirthday, &out.Baby.BloodType, &out.Baby.Allergies,
		&out.Baby.BirthWeightKg, &out.Baby.BirthLengthCm, &out.Baby.FeedingMode, &out.Baby.Note,
		&out.Baby.IsDefault, &out.Baby.IsArchived, &out.Baby.DisplayOrder,
		&out.Baby.Version, &out.Baby.UpdatedAt,
	)
	if err != nil {
		return out, err
	}
	out.Baby.Birthday = p.BabyBirthday.Format("2006-01-02")
	if p.BabyExpectedBirthday != nil {
		s := p.BabyExpectedBirthday.Format("2006-01-02")
		out.Baby.ExpectedBirthday = &s
	}
	out.Baby.AgeMonths, out.Baby.AgeLabel = domain.CalcBabyAge(p.BabyBirthday, now)

	// Generate initial 0~6y vaccine plan from enabled catalog items.
	if err := generateInitialVaccinesTx(ctx, tx, out.Family.ID, out.Baby.ID, p.BabyBirthday, out.Member.ID); err != nil {
		return out, err
	}

	if err := insertMemberSessionTx(ctx, tx, out.Member.ID, out.Family.ID, p.RefreshTokenHash, p.DeviceName, p.Platform, p.ClientIP, p.RefreshExpiresAt); err != nil {
		return out, err
	}

	_ = InsertAuditLog(ctx, tx, AuditEntry{
		ActorType:   "member",
		ActorID:     &out.Member.ID,
		ActorLabel:  p.AdminUsername,
		Module:      domain.AuditModuleFamily,
		TargetType:  "family",
		TargetID:    out.Family.ID,
		TargetLabel: fmt.Sprintf("%s (%s)", out.Family.Name, out.Family.FamilyCode),
		Action:      "注册创建家庭",
		RiskLevel:   domain.RiskLow,
		IPAddress:   p.ClientIP,
	})

	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func generateInitialVaccinesTx(ctx context.Context, tx pgx.Tx, familyID, babyID string, birthday time.Time, memberID string) error {
	rows, err := tx.Query(ctx, `
		SELECT id, name, is_free, total_doses, dose_schedule_months
		FROM vaccine_catalog
		WHERE is_enabled = TRUE
		ORDER BY sort_order ASC
	`)
	if err != nil {
		return err
	}
	type catRow struct {
		ID         string
		Name       string
		IsFree     bool
		TotalDoses int
		Months     []int
	}
	var catalogs []catRow
	for rows.Next() {
		var c catRow
		var raw []byte
		if err := rows.Scan(&c.ID, &c.Name, &c.IsFree, &c.TotalDoses, &raw); err != nil {
			rows.Close()
			return err
		}
		_ = json.Unmarshal(raw, &c.Months)
		catalogs = append(catalogs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, c := range catalogs {
		for dose := 1; dose <= c.TotalDoses; dose++ {
			monthOffset := 0
			if dose-1 < len(c.Months) {
				monthOffset = c.Months[dose-1]
			} else if len(c.Months) > 0 {
				monthOffset = c.Months[len(c.Months)-1] + (dose-len(c.Months))*6
			}
			schedDate := birthday.AddDate(0, monthOffset, 0)
			if _, err := tx.Exec(ctx, `
				INSERT INTO vaccine_records (
					family_id, baby_id, catalog_id, vaccine_name, is_free,
					dose_number, total_doses, is_custom, status, scheduled_date, updated_by_id
				) VALUES ($1, $2, $3, $4, $5, $6, $7, FALSE, 'pending', $8, $9)
			`, familyID, babyID, c.ID, c.Name, c.IsFree, dose, c.TotalDoses, schedDate, memberID); err != nil {
				return err
			}
		}
	}
	return nil
}

func domainOrPgUnique(err error) (string, bool) {
	return IsUniqueViolation(err)
}

func insertMemberSessionTx(ctx context.Context, db DBTX, memberID, familyID, refreshHash, deviceName, platform, clientIP string, expiresAt time.Time) error {
	if platform == "" {
		platform = "ios"
	}
	var dev any
	if strings.TrimSpace(deviceName) != "" {
		dev = truncateRunes(strings.TrimSpace(deviceName), 80)
	}
	var ipVal any
	if addr := parseClientIP(clientIP); addr != nil {
		ipVal = addr.String()
	}
	_, err := db.Exec(ctx, `
		INSERT INTO member_sessions (member_id, family_id, refresh_token_hash, device_name, platform, ip_address, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6::inet, $7)
	`, memberID, familyID, refreshHash, dev, platform, ipVal, expiresAt)
	return err
}

// FindMemberForLogin looks up a member by family_code + username.
func (r *AuthRepo) FindMemberForLogin(ctx context.Context, familyCode, username string, now time.Time) (MemberAuthRecord, error) {
	var rec MemberAuthRecord
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			m.id, m.username, m.role, m.is_active, m.tone, m.last_active_at, m.version, m.updated_at,
			m.password_hash, m.must_change_password, m.token_version,
			f.id, f.family_code, f.name, f.status, f.allow_mutual_edit, f.created_at
		FROM members m
		JOIN families f ON f.id = m.family_id
		WHERE LOWER(f.family_code) = LOWER($1) AND m.username = $2
	`, familyCode, username).Scan(
		&rec.Member.ID, &rec.Member.Username, &rec.Member.Role, &rec.Member.IsActive,
		&rec.Member.Tone, &rec.Member.LastActiveAt, &rec.Member.Version, &rec.Member.UpdatedAt,
		&rec.PasswordHash, &rec.MustChangePassword, &rec.TokenVersion,
		&rec.Family.ID, &rec.Family.FamilyCode, &rec.Family.Name,
		&rec.Family.Status, &rec.Family.AllowMutualEdit, &rec.Family.CreatedAt,
	)
	if err != nil {
		return rec, err
	}
	rec.Member.StatusLabel = domain.MemberStatusLabel(rec.Member.IsActive, rec.Member.LastActiveAt, now)
	return rec, nil
}

// FindSuperAdminForEmailLogin looks up a family's super_admin by email (supports dual-track login).
func (r *AuthRepo) FindSuperAdminForEmailLogin(ctx context.Context, email string, now time.Time) (MemberAuthRecord, error) {
	var rec MemberAuthRecord
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			m.id, m.username, m.role, m.is_active, m.tone, m.last_active_at, m.version, m.updated_at,
			m.password_hash, m.must_change_password, m.token_version,
			f.id, f.family_code, f.name, f.status, f.allow_mutual_edit, f.created_at
		FROM families f
		JOIN members m ON m.family_id = f.id AND m.role = 'super_admin'
		WHERE lower(f.super_admin_email) = lower($1)
	`, email).Scan(
		&rec.Member.ID, &rec.Member.Username, &rec.Member.Role, &rec.Member.IsActive,
		&rec.Member.Tone, &rec.Member.LastActiveAt, &rec.Member.Version, &rec.Member.UpdatedAt,
		&rec.PasswordHash, &rec.MustChangePassword, &rec.TokenVersion,
		&rec.Family.ID, &rec.Family.FamilyCode, &rec.Family.Name,
		&rec.Family.Status, &rec.Family.AllowMutualEdit, &rec.Family.CreatedAt,
	)
	if err != nil {
		return rec, err
	}
	rec.Member.StatusLabel = domain.MemberStatusLabel(rec.Member.IsActive, rec.Member.LastActiveAt, now)
	return rec, nil
}

// CreateLoginSession updates last_active_at and inserts a member_session row.
func (r *AuthRepo) CreateLoginSession(ctx context.Context, memberID, familyID, refreshHash, deviceName, platform, clientIP string, expiresAt time.Time) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `UPDATE members SET last_active_at = clock_timestamp() WHERE id = $1 AND family_id = $2`, memberID, familyID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, familyID); err != nil {
		return err
	}
	if err := insertMemberSessionTx(ctx, tx, memberID, familyID, refreshHash, deviceName, platform, clientIP, expiresAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ConsumeInviteAndLogin atomically consumes a one-time invite token and issues a session.
func (r *AuthRepo) ConsumeInviteAndLogin(ctx context.Context, tokenHash, refreshHash, deviceName, platform, clientIP string, expiresAt, now time.Time) (MemberAuthRecord, error) {
	var rec MemberAuthRecord
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rec, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var familyID, memberID string
	err = tx.QueryRow(ctx, `
		UPDATE invite_tokens
		SET used_at = clock_timestamp()
		WHERE token_hash = $1
		  AND used_at IS NULL
		  AND is_revoked = FALSE
		  AND expires_at > clock_timestamp()
		RETURNING family_id, member_id
	`, tokenHash).Scan(&familyID, &memberID)
	if IsNoRows(err) {
		return rec, domain.ErrGone("邀请链接已使用、已撤销或已过期")
	}
	if err != nil {
		return rec, err
	}

	err = tx.QueryRow(ctx, `
		SELECT
			m.id, m.username, m.role, m.is_active, m.tone, m.last_active_at, m.version, m.updated_at,
			m.must_change_password, m.token_version,
			f.id, f.family_code, f.name, f.status, f.allow_mutual_edit, f.created_at
		FROM members m
		JOIN families f ON f.id = m.family_id
		WHERE m.id = $1 AND m.family_id = $2
	`, memberID, familyID).Scan(
		&rec.Member.ID, &rec.Member.Username, &rec.Member.Role, &rec.Member.IsActive,
		&rec.Member.Tone, &rec.Member.LastActiveAt, &rec.Member.Version, &rec.Member.UpdatedAt,
		&rec.MustChangePassword, &rec.TokenVersion,
		&rec.Family.ID, &rec.Family.FamilyCode, &rec.Family.Name,
		&rec.Family.Status, &rec.Family.AllowMutualEdit, &rec.Family.CreatedAt,
	)
	if err != nil {
		return rec, err
	}
	if !rec.Member.IsActive || rec.Family.Status == domain.FamilyStatusDisabled {
		return rec, domain.ErrForbidden("成员或家庭已被停用")
	}

	if _, err := tx.Exec(ctx, `UPDATE members SET last_active_at = clock_timestamp() WHERE id = $1 AND family_id = $2`, memberID, familyID); err != nil {
		return rec, err
	}
	if _, err := tx.Exec(ctx, `UPDATE families SET last_active_at = clock_timestamp() WHERE id = $1`, familyID); err != nil {
		return rec, err
	}
	if err := insertMemberSessionTx(ctx, tx, memberID, familyID, refreshHash, deviceName, platform, clientIP, expiresAt); err != nil {
		return rec, err
	}
	if err := tx.Commit(ctx); err != nil {
		return rec, err
	}

	rec.Member.LastActiveAt = &now
	rec.Member.StatusLabel = domain.MemberStatusLabel(rec.Member.IsActive, rec.Member.LastActiveAt, now)
	return rec, nil
}

// RotateMemberRefreshToken revokes old refresh token and inserts a new one atomically.
func (r *AuthRepo) RotateMemberRefreshToken(ctx context.Context, oldHash, newHash, clientIP string, newExpiresAt, now time.Time) (MemberAuthRecord, error) {
	var rec MemberAuthRecord
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rec, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var memberID, familyID, platform string
	var deviceName *string
	err = tx.QueryRow(ctx, `
		UPDATE member_sessions
		SET revoked_at = clock_timestamp()
		WHERE refresh_token_hash = $1
		  AND revoked_at IS NULL
		  AND expires_at > clock_timestamp()
		RETURNING member_id, family_id, device_name, platform
	`, oldHash).Scan(&memberID, &familyID, &deviceName, &platform)
	if IsNoRows(err) {
		return rec, domain.ErrUnauthorized("刷新令牌无效或已过期")
	}
	if err != nil {
		return rec, err
	}

	err = tx.QueryRow(ctx, `
		SELECT
			m.id, m.username, m.role, m.is_active, m.tone, m.last_active_at, m.version, m.updated_at,
			m.must_change_password, m.token_version,
			f.id, f.family_code, f.name, f.status, f.allow_mutual_edit, f.created_at
		FROM members m
		JOIN families f ON f.id = m.family_id
		WHERE m.id = $1 AND m.family_id = $2
	`, memberID, familyID).Scan(
		&rec.Member.ID, &rec.Member.Username, &rec.Member.Role, &rec.Member.IsActive,
		&rec.Member.Tone, &rec.Member.LastActiveAt, &rec.Member.Version, &rec.Member.UpdatedAt,
		&rec.MustChangePassword, &rec.TokenVersion,
		&rec.Family.ID, &rec.Family.FamilyCode, &rec.Family.Name,
		&rec.Family.Status, &rec.Family.AllowMutualEdit, &rec.Family.CreatedAt,
	)
	if err != nil {
		return rec, err
	}
	if !rec.Member.IsActive || rec.Family.Status == domain.FamilyStatusDisabled {
		return rec, domain.ErrForbidden("成员或家庭已被停用")
	}
	dev := ""
	if deviceName != nil {
		dev = *deviceName
	}
	if err := insertMemberSessionTx(ctx, tx, memberID, familyID, newHash, dev, platform, clientIP, newExpiresAt); err != nil {
		return rec, err
	}
	if _, err := tx.Exec(ctx, `UPDATE members SET last_active_at = clock_timestamp() WHERE id = $1 AND family_id = $2`, memberID, familyID); err != nil {
		return rec, err
	}
	if err := tx.Commit(ctx); err != nil {
		return rec, err
	}
	rec.Member.StatusLabel = domain.MemberStatusLabel(rec.Member.IsActive, rec.Member.LastActiveAt, now)
	return rec, nil
}

// RevokeMemberSession revokes either one refresh token or all active sessions for memberID,
// and increments members.token_version so existing access tokens are invalidated immediately.
func (r *AuthRepo) RevokeMemberSession(ctx context.Context, familyID, memberID, refreshHash string) (int64, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if refreshHash != "" {
		_, err = tx.Exec(ctx, `
			UPDATE member_sessions SET revoked_at = clock_timestamp()
			WHERE family_id = $1 AND member_id = $2 AND refresh_token_hash = $3 AND revoked_at IS NULL
		`, familyID, memberID, refreshHash)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE member_sessions SET revoked_at = clock_timestamp()
			WHERE family_id = $1 AND member_id = $2 AND revoked_at IS NULL
		`, familyID, memberID)
	}
	if err != nil {
		return 0, err
	}

	var newVer int64
	err = tx.QueryRow(ctx, `
		UPDATE members
		SET token_version = token_version + 1
		WHERE id = $1 AND family_id = $2
		RETURNING token_version
	`, memberID, familyID).Scan(&newVer)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return newVer, nil
}

// GetMemberCredentials fetches password_hash and must_change_password for a member.
func (r *AuthRepo) GetMemberCredentials(ctx context.Context, familyID, memberID string) (passwordHash string, mustChange bool, err error) {
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT password_hash, must_change_password
		FROM members
		WHERE id = $1 AND family_id = $2
	`, memberID, familyID).Scan(&passwordHash, &mustChange)
	return
}

// ChangeMemberPassword updates password, clears must_change_password, increments token_version, and revokes old sessions.
func (r *AuthRepo) ChangeMemberPassword(ctx context.Context, familyID, memberID, newHash string) (int64, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var newVer int64
	err = tx.QueryRow(ctx, `
		UPDATE members
		SET password_hash = $1,
		    must_change_password = FALSE,
		    token_version = token_version + 1
		WHERE id = $2 AND family_id = $3
		RETURNING token_version
	`, newHash, memberID, familyID).Scan(&newVer)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE member_sessions SET revoked_at = clock_timestamp()
		WHERE family_id = $1 AND member_id = $2 AND revoked_at IS NULL
	`, familyID, memberID); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return newVer, nil
}

// GetMemberRuntimeStatus checks active flags and token_version for JWT middleware fallback.
func (r *AuthRepo) GetMemberRuntimeStatus(ctx context.Context, familyID, memberID string) (tokenVer int64, isActive bool, famStatus string, err error) {
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT m.token_version, m.is_active, f.status
		FROM members m
		JOIN families f ON f.id = m.family_id
		WHERE m.id = $1 AND m.family_id = $2
	`, memberID, familyID).Scan(&tokenVer, &isActive, &famStatus)
	return
}

// ListBabiesByFamily fetches all babies in a family.
func (r *AuthRepo) ListBabiesByFamily(ctx context.Context, familyID string, now time.Time) ([]domain.BabyProfile, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+babySelectCols+`
		FROM babies b
		LEFT JOIN storage_objects so ON so.id = b.avatar_object_id AND so.family_id = b.family_id AND so.status = 'active'
		WHERE b.family_id = $1 AND b.is_archived = FALSE
		ORDER BY b.is_default DESC, b.display_order ASC, b.created_at ASC
	`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	babies := make([]domain.BabyProfile, 0, 1)
	for rows.Next() {
		b, err := scanBabyProfile(rows, now)
		if err != nil {
			return nil, err
		}
		babies = append(babies, b)
	}
	return babies, rows.Err()
}

type PublicJoinPreview struct {
	Code             string
	InviteNo         string
	MaxUses          int
	UsedCount        int
	RemainingUses    int
	ExpiresAt        time.Time
	IsUsable         bool
	UnavailableCause string
}

// GetPublicJoinPreview inspects a registration invite code for GET /join/{code} SSR page.
func (r *AuthRepo) GetPublicJoinPreview(ctx context.Context, code string, now time.Time) (PublicJoinPreview, error) {
	var out PublicJoinPreview
	var state string
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT invite_no, code, max_uses, used_count, state, expires_at
		FROM registration_invites
		WHERE code = $1
	`, code).Scan(&out.InviteNo, &out.Code, &out.MaxUses, &out.UsedCount, &state, &out.ExpiresAt)
	if IsNoRows(err) {
		return out, domain.ErrNotFound("注册邀请不存在")
	}
	if err != nil {
		return out, err
	}
	out.RemainingUses = max(0, out.MaxUses-out.UsedCount)
	status := domain.RegInviteDisplayStatus(state, out.UsedCount, out.MaxUses, out.ExpiresAt, now)
	switch status {
	case "active":
		pol, _ := GetPlatformPolicy(ctx, r.pg.Pool)
		if !pol.OpenRegistration && !pol.KeepIssuedInvites {
			out.IsUsable = false
			out.UnavailableCause = pol.ClosedTip
		} else {
			out.IsUsable = true
		}
	case "exhausted":
		out.UnavailableCause = "该注册邀请名额已用尽"
	case "expired":
		out.UnavailableCause = "该注册邀请已过期"
	case "revoked":
		out.UnavailableCause = "该注册邀请已被撤销"
	}
	return out, nil
}

// GetMemberAuthRecordByID fetches active member + family record for QR/WeChat login issuance.
func (r *AuthRepo) GetMemberAuthRecordByID(ctx context.Context, familyID, memberID string, now time.Time) (MemberAuthRecord, error) {
	var rec MemberAuthRecord
	var famStatus string
	var isActive bool
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			m.id, m.username, m.role, m.is_active, m.tone, m.last_active_at, m.version, m.updated_at,
			m.token_version, m.must_change_password,
			f.id, f.family_code, f.name, f.status, f.allow_mutual_edit, f.created_at
		FROM members m
		JOIN families f ON f.id = m.family_id
		WHERE m.family_id = $1 AND m.id = $2
	`, familyID, memberID).Scan(
		&rec.Member.ID, &rec.Member.Username, &rec.Member.Role, &isActive,
		&rec.Member.Tone, &rec.Member.LastActiveAt, &rec.Member.Version, &rec.Member.UpdatedAt,
		&rec.TokenVersion, &rec.MustChangePassword,
		&rec.Family.ID, &rec.Family.FamilyCode, &rec.Family.Name, &famStatus, &rec.Family.AllowMutualEdit, &rec.Family.CreatedAt,
	)
	if IsNoRows(err) || IsInvalidTextRep(err) {
		return rec, domain.ErrNotFound("成员账号不存在")
	}
	if err != nil {
		return rec, err
	}
	rec.Member.IsActive = isActive
	rec.Family.Status = famStatus
	rec.Member.StatusLabel = domain.MemberStatusLabel(isActive, rec.Member.LastActiveAt, now)
	if !isActive || famStatus == domain.FamilyStatusDisabled {
		return rec, domain.ErrForbidden("账号或家庭已被停用")
	}
	return rec, nil
}

func (r *AuthRepo) ListActiveFamilyMembers(ctx context.Context, familyID string, now time.Time) ([]domain.MemberSummary, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, username, role, is_active, tone, last_active_at, version, updated_at
		FROM members
		WHERE family_id = $1 AND is_active = TRUE
		ORDER BY created_at ASC
	`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.MemberSummary, 0)
	for rows.Next() {
		m, err := scanMemberSummary(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type WeChatMatchRow struct {
	FamilyID   string
	FamilyCode string
	FamilyName string
	MemberID   string
	Username   string
	Role       string
}

func (r *AuthRepo) FindWeChatBindings(ctx context.Context, provider, openID, unionID string) ([]WeChatMatchRow, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT f.id, f.family_code, f.name, m.id, m.username, m.role
		FROM member_oauth_bindings ob
		JOIN members m ON m.id = ob.member_id AND m.family_id = ob.family_id
		JOIN families f ON f.id = ob.family_id
		WHERE ob.provider = $1
		  AND (ob.open_id = $2 OR ($3 <> '' AND ob.union_id = $3))
		  AND m.is_active = TRUE
		  AND f.status <> 'disabled'
		ORDER BY ob.created_at ASC
	`, provider, openID, unionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WeChatMatchRow, 0)
	for rows.Next() {
		var m WeChatMatchRow
		if err := rows.Scan(&m.FamilyID, &m.FamilyCode, &m.FamilyName, &m.MemberID, &m.Username, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *AuthRepo) ListMemberOAuthBindings(ctx context.Context, familyID, memberID string) ([]domain.WechatBindingItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, provider, open_id, nickname, created_at
		FROM member_oauth_bindings
		WHERE family_id = $1 AND member_id = $2
		ORDER BY created_at DESC
	`, familyID, memberID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.WechatBindingItem, 0)
	for rows.Next() {
		var it domain.WechatBindingItem
		var openID string
		if err := rows.Scan(&it.ID, &it.Provider, &openID, &it.Nickname, &it.CreatedAt); err != nil {
			return nil, err
		}
		it.OpenIDMasked = maskOpenID(openID)
		out = append(out, it)
	}
	return out, rows.Err()
}

func (r *AuthRepo) BindMemberOAuth(ctx context.Context, familyID, memberID, provider, appID, openID, unionID string) (domain.WechatBindingItem, error) {
	var it domain.WechatBindingItem
	var existingFam, existingMem string
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT family_id, member_id FROM member_oauth_bindings
		WHERE provider = $1 AND open_id = $2
	`, provider, openID).Scan(&existingFam, &existingMem)
	if err == nil && (existingFam != familyID || existingMem != memberID) {
		return it, domain.ErrConflict(domain.ErrCodeConflict, "该微信号已绑定其他家庭成员账号")
	}

	var uPtr *string
	if strings.TrimSpace(unionID) != "" {
		u := strings.TrimSpace(unionID)
		uPtr = &u
	}
	var retOpenID string
	err = r.pg.Pool.QueryRow(ctx, `
		INSERT INTO member_oauth_bindings (family_id, member_id, provider, app_id, open_id, union_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (family_id, member_id, provider)
		DO UPDATE SET app_id = EXCLUDED.app_id, open_id = EXCLUDED.open_id, union_id = EXCLUDED.union_id, updated_at = clock_timestamp()
		RETURNING id, provider, open_id, nickname, created_at
	`, familyID, memberID, provider, appID, openID, uPtr).Scan(&it.ID, &it.Provider, &retOpenID, &it.Nickname, &it.CreatedAt)
	if err != nil {
		return it, err
	}
	it.OpenIDMasked = maskOpenID(retOpenID)
	return it, nil
}

func (r *AuthRepo) UnbindMemberOAuth(ctx context.Context, familyID, memberID, provider string) error {
	_, err := r.pg.Pool.Exec(ctx, `
		DELETE FROM member_oauth_bindings
		WHERE family_id = $1 AND member_id = $2 AND provider = $3
	`, familyID, memberID, provider)
	return err
}

func maskOpenID(s string) string {
	if len(s) <= 8 {
		return "****"
	}
	return s[:4] + "****" + s[len(s)-4:]
}
