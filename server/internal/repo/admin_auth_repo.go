package repo

import (
	"context"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type AdminAuthRepo struct {
	pg *Postgres
}

func NewAdminAuthRepo(pg *Postgres) *AdminAuthRepo {
	return &AdminAuthRepo{pg: pg}
}

type AdminRecord struct {
	Item               domain.AdminUserItem
	PasswordHash       string
	TwoFASecretEnc     *string
	ForceTwoFASetup    bool
	TokenVersion       int64
	MustChangePassword bool
}

func (r *AdminAuthRepo) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM admin_users`).Scan(&n)
	return n, err
}

func (r *AdminAuthRepo) CreateBootstrapAdmin(ctx context.Context, name, email, passwordHash string, mustChange, forceTwoFA bool) error {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO admin_users (name, email, role, password_hash, twofa_enabled, force_twofa_setup, must_change_password, status)
		VALUES ($1, $2, 'platform_super', $3, FALSE, $4, $5, 'active')
		ON CONFLICT DO NOTHING
	`, name, email, passwordHash, forceTwoFA, mustChange)
	return err
}

func (r *AdminAuthRepo) FindAdminByEmail(ctx context.Context, email string) (AdminRecord, error) {
	var rec AdminRecord
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id, name, email, role, password_hash, twofa_enabled, twofa_secret_enc,
		       force_twofa_setup, must_change_password, status, token_version, last_login_at, host(last_login_ip)
		FROM admin_users
		WHERE lower(email) = lower($1)
	`, email).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.MustChangePassword, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
	rec.Item.MustChangePassword = rec.MustChangePassword
	if IsNoRows(err) {
		return rec, domain.ErrUnauthorized("账号或密码错误")
	}
	return rec, err
}

func (r *AdminAuthRepo) FindAdminByID(ctx context.Context, adminID string) (AdminRecord, error) {
	var rec AdminRecord
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id, name, email, role, password_hash, twofa_enabled, twofa_secret_enc,
		       force_twofa_setup, must_change_password, status, token_version, last_login_at, host(last_login_ip)
		FROM admin_users
		WHERE id = $1
	`, adminID).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.MustChangePassword, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
	rec.Item.MustChangePassword = rec.MustChangePassword
	if IsNoRows(err) {
		return rec, domain.ErrNotFound("管理员不存在")
	}
	return rec, err
}

func (r *AdminAuthRepo) CreateAdminSession(ctx context.Context, adminID, refreshHash, userAgent, clientIP string, expiresAt time.Time) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ipVal any
	if addr := parseClientIP(clientIP); addr != nil {
		ipVal = addr.String()
	}
	var ua any
	if userAgent != "" {
		ua = truncateRunes(userAgent, 255)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE admin_users
		SET last_login_at = clock_timestamp(),
		    last_login_ip = COALESCE($2::inet, last_login_ip)
		WHERE id = $1
	`, adminID, ipVal); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO admin_sessions (admin_user_id, refresh_token_hash, user_agent, ip_address, expires_at)
		VALUES ($1, $2, $3, $4::inet, $5)
	`, adminID, refreshHash, ua, ipVal, expiresAt); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *AdminAuthRepo) RotateAdminRefreshToken(ctx context.Context, oldHash, newHash, userAgent, clientIP string, newExpiresAt time.Time) (AdminRecord, error) {
	var rec AdminRecord
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rec, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var adminID string
	err = tx.QueryRow(ctx, `
		UPDATE admin_sessions
		SET revoked_at = clock_timestamp()
		WHERE refresh_token_hash = $1
		  AND revoked_at IS NULL
		  AND expires_at > clock_timestamp()
		RETURNING admin_user_id
	`, oldHash).Scan(&adminID)
	if IsNoRows(err) {
		return rec, domain.ErrUnauthorized("管理员刷新令牌无效或已过期")
	}
	if err != nil {
		return rec, err
	}

	err = tx.QueryRow(ctx, `
		SELECT id, name, email, role, password_hash, twofa_enabled, twofa_secret_enc,
		       force_twofa_setup, must_change_password, status, token_version, last_login_at, host(last_login_ip)
		FROM admin_users WHERE id = $1
	`, adminID).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.MustChangePassword, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
	rec.Item.MustChangePassword = rec.MustChangePassword
	if err != nil {
		return rec, err
	}
	if rec.Item.Status != domain.AdminStatusActive {
		return rec, domain.ErrForbidden("管理员账号已停用")
	}

	var ipVal any
	if addr := parseClientIP(clientIP); addr != nil {
		ipVal = addr.String()
	}
	var ua any
	if userAgent != "" {
		ua = truncateRunes(userAgent, 255)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO admin_sessions (admin_user_id, refresh_token_hash, user_agent, ip_address, expires_at)
		VALUES ($1, $2, $3, $4::inet, $5)
	`, adminID, newHash, ua, ipVal, newExpiresAt); err != nil {
		return rec, err
	}
	if err := tx.Commit(ctx); err != nil {
		return rec, err
	}
	return rec, nil
}

func (r *AdminAuthRepo) CompleteAdminSetup(ctx context.Context, adminID, newPasswordHash, refreshHash, userAgent, clientIP string, expiresAt time.Time) (AdminRecord, error) {
	var rec AdminRecord
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return rec, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ipVal any
	if addr := parseClientIP(clientIP); addr != nil {
		ipVal = addr.String()
	}
	err = tx.QueryRow(ctx, `
		UPDATE admin_users
		SET password_hash = $2,
		    must_change_password = FALSE,
		    password_updated_at = clock_timestamp(),
		    token_version = token_version + 1,
		    last_login_at = clock_timestamp(),
		    last_login_ip = COALESCE($3::inet, last_login_ip)
		WHERE id = $1 AND status = 'active'
		RETURNING id, name, email, role, password_hash, twofa_enabled, twofa_secret_enc,
		          force_twofa_setup, must_change_password, status, token_version, last_login_at, host(last_login_ip)
	`, adminID, newPasswordHash, ipVal).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.MustChangePassword, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
	rec.Item.MustChangePassword = rec.MustChangePassword
	if IsNoRows(err) {
		return rec, domain.ErrGone("管理员账号不存在或已停用")
	}
	if err != nil {
		return rec, err
	}

	var ua any
	if userAgent != "" {
		ua = truncateRunes(userAgent, 255)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO admin_sessions (admin_user_id, refresh_token_hash, user_agent, ip_address, expires_at)
		VALUES ($1, $2, $3, $4::inet, $5)
	`, adminID, refreshHash, ua, ipVal, expiresAt); err != nil {
		return rec, err
	}
	if err := tx.Commit(ctx); err != nil {
		return rec, err
	}
	return rec, nil
}

func (r *AdminAuthRepo) RevokeAllAdminSessions(ctx context.Context, adminID string) (int64, error) {
	var ver int64
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		UPDATE admin_users
		SET token_version = token_version + 1
		WHERE id = $1
		RETURNING token_version
	`, adminID).Scan(&ver)
	if IsNoRows(err) {
		return 0, domain.ErrNotFound("管理员不存在")
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id = $1 AND revoked_at IS NULL`, adminID); err != nil {
		return 0, err
	}
	return ver, tx.Commit(ctx)
}

func (r *AdminAuthRepo) GetAdminRuntimeStatus(ctx context.Context, adminID string) (tokenVer int64, status string, role string, twoFAEnabled bool, forceTwoFA bool, mustChange bool, err error) {
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT token_version, status, role, twofa_enabled, force_twofa_setup, must_change_password
		FROM admin_users WHERE id = $1
	`, adminID).Scan(&tokenVer, &status, &role, &twoFAEnabled, &forceTwoFA, &mustChange)
	return
}

func (r *AdminAuthRepo) SetAdminTwoFASecret(ctx context.Context, adminID, encSecret string) error {
	_, err := r.pg.Pool.Exec(ctx, `UPDATE admin_users SET twofa_secret_enc = $2 WHERE id = $1`, adminID, encSecret)
	return err
}

func (r *AdminAuthRepo) SetAdminTwoFAEnabled(ctx context.Context, adminID string, enabled bool) error {
	if enabled {
		_, err := r.pg.Pool.Exec(ctx, `UPDATE admin_users SET twofa_enabled = TRUE WHERE id = $1`, adminID)
		return err
	}
	_, err := r.pg.Pool.Exec(ctx, `UPDATE admin_users SET twofa_enabled = FALSE, twofa_secret_enc = NULL WHERE id = $1`, adminID)
	return err
}

func (r *AdminAuthRepo) ListAdmins(ctx context.Context, currentAdminID string) ([]domain.AdminUserItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT a.id, a.name, a.email, a.role, a.twofa_enabled, a.status,
		       a.last_login_at, host(a.last_login_ip),
		       a.must_change_password, a.password_updated_at,
		       (EXISTS(SELECT 1 FROM registration_invites i WHERE i.created_by = a.id)
		        OR EXISTS(SELECT 1 FROM password_reset_links p WHERE p.created_by = a.id)
		        OR EXISTS(SELECT 1 FROM ops_requests o WHERE o.requested_by = a.id)) AS has_history
		FROM admin_users a
		ORDER BY a.created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.AdminUserItem, 0)
	for rows.Next() {
		var it domain.AdminUserItem
		if err := rows.Scan(&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status,
			&it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt,
			&it.HasBusinessHistory); err != nil {
			return nil, err
		}
		it.CanDelete = !it.HasBusinessHistory && it.ID != currentAdminID && it.Role != domain.AdminRolePlatformSuper
		items = append(items, it)
	}
	return items, rows.Err()
}

func (r *AdminAuthRepo) CreateAdmin(ctx context.Context, name, email, role, tempHash string, forceTwoFA bool) (domain.AdminUserItem, error) {
	var it domain.AdminUserItem
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO admin_users (name, email, role, password_hash, force_twofa_setup, must_change_password, status)
		VALUES ($1, $2, $3, $4, $5, TRUE, 'active')
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at
	`, name, email, role, tempHash, forceTwoFA).Scan(
		&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status,
		&it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt,
	)
	if err != nil {
		if _, ok := IsUniqueViolation(err); ok {
			return it, domain.ErrConflict(domain.ErrCodeEmailAlreadyExists, "该管理员邮箱已存在")
		}
		return it, err
	}
	return it, nil
}

func (r *AdminAuthRepo) UpdateAdminRole(ctx context.Context, adminID, role string) (domain.AdminUserItem, int64, error) {
	var it domain.AdminUserItem
	var ver int64
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE admin_users
		SET role = $2,
		    token_version = token_version + 1
		WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, adminID, role).Scan(
		&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status,
		&it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt, &ver,
	)
	if IsNoRows(err) {
		return it, 0, domain.ErrNotFound("管理员不存在")
	}
	if _, ok := IsUniqueViolation(err); ok {
		return it, 0, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "平台超级管理员唯一，请使用转让超管")
	}
	return it, ver, err
}

func (r *AdminAuthRepo) UpdateAdminStatus(ctx context.Context, adminID, status, reason string) (domain.AdminUserItem, int64, error) {
	var it domain.AdminUserItem
	var ver int64
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return it, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		UPDATE admin_users
		SET status = $2,
		    disabled_reason = CASE WHEN $3 = 'disabled' THEN NULLIF($4, '') ELSE NULL END,
		    token_version = token_version + 1
		WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, adminID, status, status, reason).Scan(
		&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status,
		&it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt, &ver,
	)
	if IsNoRows(err) {
		return it, 0, domain.ErrNotFound("管理员不存在")
	}
	if _, ok := IsUniqueViolation(err); ok {
		return it, 0, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "平台超级管理员唯一")
	}
	if err != nil {
		return it, 0, err
	}
	if status == domain.AdminStatusDisabled {
		_, _ = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id = $1 AND revoked_at IS NULL`, adminID)
	}
	return it, ver, tx.Commit(ctx)
}

func (r *AdminAuthRepo) ChangeAdminPassword(ctx context.Context, adminID, newHash string) (int64, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ver int64
	err = tx.QueryRow(ctx, `
		UPDATE admin_users
		SET password_hash = $2,
		    must_change_password = FALSE,
		    password_updated_at = clock_timestamp(),
		    token_version = token_version + 1
		WHERE id = $1 AND status = 'active'
		RETURNING token_version
	`, adminID, newHash).Scan(&ver)
	if IsNoRows(err) {
		return 0, domain.ErrNotFound("管理员不存在或已停用")
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id = $1 AND revoked_at IS NULL`, adminID); err != nil {
		return 0, err
	}
	return ver, tx.Commit(ctx)
}

func (r *AdminAuthRepo) SetAdminMustChangePassword(ctx context.Context, adminID string, must bool) error {
	_, err := r.pg.Pool.Exec(ctx, `UPDATE admin_users SET must_change_password = $2 WHERE id = $1`, adminID, must)
	return err
}

func (r *AdminAuthRepo) UpdateAdminName(ctx context.Context, adminID, name string) (domain.AdminUserItem, error) {
	var it domain.AdminUserItem
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE admin_users SET name = $2 WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at
	`, adminID, name).Scan(&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled,
		&it.Status, &it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt)
	if IsNoRows(err) {
		return it, domain.ErrNotFound("管理员不存在")
	}
	return it, err
}

func (r *AdminAuthRepo) UpdateAdminEmail(ctx context.Context, adminID, email string) (domain.AdminUserItem, int64, error) {
	var it domain.AdminUserItem
	var ver int64
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE admin_users
		SET email = $2, token_version = token_version + 1
		WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, adminID, email).Scan(&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled,
		&it.Status, &it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt, &ver)
	if IsNoRows(err) {
		return it, 0, domain.ErrNotFound("管理员不存在")
	}
	if _, ok := IsUniqueViolation(err); ok {
		return it, 0, domain.ErrConflict(domain.ErrCodeEmailAlreadyExists, "该管理员邮箱已存在")
	}
	return it, ver, err
}

func (r *AdminAuthRepo) AdminHasBusinessHistory(ctx context.Context, adminID string) (bool, error) {
	var has bool
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM registration_invites WHERE created_by = $1)
		    OR EXISTS(SELECT 1 FROM password_reset_links WHERE created_by = $1)
		    OR EXISTS(SELECT 1 FROM ops_requests WHERE requested_by = $1)
	`, adminID).Scan(&has)
	return has, err
}

func (r *AdminAuthRepo) DeleteAdmin(ctx context.Context, adminID string) error {
	cmd, err := r.pg.Pool.Exec(ctx, `DELETE FROM admin_users WHERE id = $1`, adminID)
	if IsForeignKeyViolation(err) {
		return domain.ErrConflict(domain.ErrCodeAdminHasHistory, "该管理员已产生业务记录，只能停用")
	}
	if err != nil {
		return err
	}
	if cmd.RowsAffected() == 0 {
		return domain.ErrNotFound("管理员不存在")
	}
	return nil
}

func (r *AdminAuthRepo) TransferSuper(ctx context.Context, currentID, targetID string) (domain.AdminUserItem, domain.AdminUserItem, int64, int64, error) {
	var cur, tgt domain.AdminUserItem
	var curVer, tgtVer int64
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return cur, tgt, 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var targetRole, targetStatus string
	err = tx.QueryRow(ctx, `SELECT role, status FROM admin_users WHERE id = $1 FOR UPDATE`, targetID).Scan(&targetRole, &targetStatus)
	if IsNoRows(err) {
		return cur, tgt, 0, 0, domain.ErrNotFound("目标管理员不存在")
	}
	if err != nil {
		return cur, tgt, 0, 0, err
	}
	if targetStatus != domain.AdminStatusActive {
		return cur, tgt, 0, 0, domain.ErrConflict(domain.ErrCodeConflict, "目标管理员已停用")
	}
	if targetRole == domain.AdminRolePlatformSuper {
		return cur, tgt, 0, 0, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "目标管理员已是平台超级管理员")
	}

	err = tx.QueryRow(ctx, `
		UPDATE admin_users SET role = $2, token_version = token_version + 1
		WHERE id = $1 AND role = 'platform_super' AND status = 'active'
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, currentID, domain.AdminRoleOps).Scan(&cur.ID, &cur.Name, &cur.Email, &cur.Role, &cur.TwoFAEnabled,
		&cur.Status, &cur.LastLoginAt, &cur.LastLoginIP, &cur.MustChangePassword, &cur.PasswordUpdatedAt, &curVer)
	if IsNoRows(err) {
		return cur, tgt, 0, 0, domain.ErrForbidden("当前账号不是平台超级管理员")
	}
	if err != nil {
		return cur, tgt, 0, 0, err
	}

	err = tx.QueryRow(ctx, `
		UPDATE admin_users SET role = $2, token_version = token_version + 1
		WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, targetID, domain.AdminRolePlatformSuper).Scan(&tgt.ID, &tgt.Name, &tgt.Email, &tgt.Role, &tgt.TwoFAEnabled,
		&tgt.Status, &tgt.LastLoginAt, &tgt.LastLoginIP, &tgt.MustChangePassword, &tgt.PasswordUpdatedAt, &tgtVer)
	if err != nil {
		return cur, tgt, 0, 0, err
	}

	if _, err := tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id IN ($1,$2) AND revoked_at IS NULL`, currentID, targetID); err != nil {
		return cur, tgt, 0, 0, err
	}
	return cur, tgt, curVer, tgtVer, tx.Commit(ctx)
}

// EnsureSuperAdmin is the break-glass primitive: it creates the target as an
// ops account when missing, demotes any existing active super, and promotes the
// target. Callers must print a one-time setup URL afterwards.
func (r *AdminAuthRepo) EnsureSuperAdmin(ctx context.Context, email, name string) (string, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var targetID string
	err = tx.QueryRow(ctx, `SELECT id FROM admin_users WHERE lower(email) = lower($1) FOR UPDATE`, email).Scan(&targetID)
	if IsNoRows(err) {
		hash, herr := domain.HashPassword("unusable-" + time.Now().UTC().Format(time.RFC3339Nano))
		if herr != nil {
			return "", herr
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO admin_users (name, email, role, password_hash, force_twofa_setup, must_change_password, status)
			VALUES ($1, $2, 'ops', $3, TRUE, TRUE, 'active')
			RETURNING id
		`, name, email, hash).Scan(&targetID)
	}
	if err != nil {
		return "", err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE admin_users
		SET role = 'ops', token_version = token_version + 1
		WHERE role = 'platform_super' AND status = 'active' AND id <> $1
	`, targetID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE admin_users
		SET role = 'platform_super', status = 'active', disabled_reason = NULL,
		    must_change_password = TRUE, force_twofa_setup = TRUE,
		    token_version = token_version + 1
		WHERE id = $1
	`, targetID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id = $1 AND revoked_at IS NULL`, targetID); err != nil {
		return "", err
	}
	if err := InsertAuditLog(ctx, tx, AuditEntry{
		ActorType:   "system",
		ActorLabel:  "adminctl:break-glass",
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    targetID,
		TargetLabel: email,
		Action:      "应急重置平台超级管理员（break-glass）",
		RiskLevel:   domain.RiskHigh,
	}); err != nil {
		return "", err
	}
	return targetID, tx.Commit(ctx)
}
