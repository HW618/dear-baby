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
	Item            domain.AdminUserItem
	PasswordHash    string
	TwoFASecretEnc  *string
	ForceTwoFASetup bool
	TokenVersion    int64
}

func (r *AdminAuthRepo) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM admin_users`).Scan(&n)
	return n, err
}

func (r *AdminAuthRepo) CreateBootstrapAdmin(ctx context.Context, name, email, passwordHash string) error {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO admin_users (name, email, role, password_hash, twofa_enabled, force_twofa_setup, status)
		VALUES ($1, $2, 'platform_super', $3, FALSE, FALSE, 'active')
		ON CONFLICT DO NOTHING
	`, name, email, passwordHash)
	return err
}

func (r *AdminAuthRepo) FindAdminByEmail(ctx context.Context, email string) (AdminRecord, error) {
	var rec AdminRecord
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id, name, email, role, password_hash, twofa_enabled, twofa_secret_enc,
		       force_twofa_setup, status, token_version, last_login_at, host(last_login_ip)
		FROM admin_users
		WHERE lower(email) = lower($1)
	`, email).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
	if IsNoRows(err) {
		return rec, domain.ErrUnauthorized("账号或密码错误")
	}
	return rec, err
}

func (r *AdminAuthRepo) FindAdminByID(ctx context.Context, adminID string) (AdminRecord, error) {
	var rec AdminRecord
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT id, name, email, role, password_hash, twofa_enabled, twofa_secret_enc,
		       force_twofa_setup, status, token_version, last_login_at, host(last_login_ip)
		FROM admin_users
		WHERE id = $1
	`, adminID).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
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
		       force_twofa_setup, status, token_version, last_login_at, host(last_login_ip)
		FROM admin_users WHERE id = $1
	`, adminID).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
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
		    token_version = token_version + 1,
		    last_login_at = clock_timestamp(),
		    last_login_ip = COALESCE($3::inet, last_login_ip)
		WHERE id = $1 AND status = 'active'
		RETURNING id, name, email, role, password_hash, twofa_enabled, twofa_secret_enc,
		          force_twofa_setup, status, token_version, last_login_at, host(last_login_ip)
	`, adminID, newPasswordHash, ipVal).Scan(
		&rec.Item.ID, &rec.Item.Name, &rec.Item.Email, &rec.Item.Role,
		&rec.PasswordHash, &rec.Item.TwoFAEnabled, &rec.TwoFASecretEnc,
		&rec.ForceTwoFASetup, &rec.Item.Status, &rec.TokenVersion,
		&rec.Item.LastLoginAt, &rec.Item.LastLoginIP,
	)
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

func (r *AdminAuthRepo) GetAdminRuntimeStatus(ctx context.Context, adminID string) (tokenVer int64, status string, role string, twoFAEnabled bool, forceTwoFA bool, err error) {
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT token_version, status, role, twofa_enabled, force_twofa_setup FROM admin_users WHERE id = $1
	`, adminID).Scan(&tokenVer, &status, &role, &twoFAEnabled, &forceTwoFA)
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

func (r *AdminAuthRepo) ListAdmins(ctx context.Context) ([]domain.AdminUserItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip)
		FROM admin_users
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.AdminUserItem, 0)
	for rows.Next() {
		var it domain.AdminUserItem
		if err := rows.Scan(&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status, &it.LastLoginAt, &it.LastLoginIP); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func (r *AdminAuthRepo) CreateAdmin(ctx context.Context, name, email, role, tempHash string, forceTwoFA bool) (domain.AdminUserItem, error) {
	var it domain.AdminUserItem
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO admin_users (name, email, role, password_hash, force_twofa_setup, status)
		VALUES ($1, $2, $3, $4, $5, 'active')
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip)
	`, name, email, role, tempHash, forceTwoFA).Scan(
		&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status, &it.LastLoginAt, &it.LastLoginIP,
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
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip), token_version
	`, adminID, role).Scan(
		&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status, &it.LastLoginAt, &it.LastLoginIP, &ver,
	)
	if IsNoRows(err) {
		return it, 0, domain.ErrNotFound("管理员不存在")
	}
	return it, ver, err
}

func (r *AdminAuthRepo) UpdateAdminStatus(ctx context.Context, adminID, status string) (domain.AdminUserItem, int64, error) {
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
		    token_version = token_version + 1
		WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip), token_version
	`, adminID, status).Scan(
		&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled, &it.Status, &it.LastLoginAt, &it.LastLoginIP, &ver,
	)
	if IsNoRows(err) {
		return it, 0, domain.ErrNotFound("管理员不存在")
	}
	if err != nil {
		return it, 0, err
	}
	if status == domain.AdminStatusDisabled {
		_, _ = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id = $1 AND revoked_at IS NULL`, adminID)
	}
	return it, ver, tx.Commit(ctx)
}
