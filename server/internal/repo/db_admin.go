package repo

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CountAdmins reports how many administrator rows exist and whether the table
// is present. It works on both database backends and is used by the setup
// wizard to decide whether the first administrator must be created.
func (p *Postgres) CountAdmins(ctx context.Context) (count int, hasTable bool, err error) {
	if p.IsSQLite() {
		if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'admin_users'`).Scan(&count); err != nil {
			return 0, false, err
		}
		if count == 0 {
			return 0, false, nil
		}
		if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&count); err != nil {
			return 0, true, err
		}
		return count, true, nil
	}
	if err := p.Pool.QueryRow(ctx, `SELECT to_regclass('public.admin_users') IS NOT NULL`).Scan(&hasTable); err != nil {
		return 0, false, err
	}
	if !hasTable {
		return 0, false, nil
	}
	if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&count); err != nil {
		return 0, true, err
	}
	return count, true, nil
}

// InsertAdminIfMissing creates the first administrator when the target database
// has none. Existing rows are left untouched.
func (p *Postgres) InsertAdminIfMissing(ctx context.Context, name, email, passwordHash string, forceTwoFA bool) error {
	_, err := p.Pool.Exec(ctx, `
		INSERT INTO admin_users (name, email, role, password_hash, twofa_enabled, force_twofa_setup, must_change_password, status)
		VALUES ($1, $2, 'platform_super', $3, FALSE, $4, FALSE, 'active')
		ON CONFLICT DO NOTHING`,
		name, email, passwordHash, forceTwoFA)
	return err
}

// UpsertAppMeta writes a key/value pair into app_meta on either backend.
func (p *Postgres) UpsertAppMeta(ctx context.Context, key, value string) error {
	_, err := p.Pool.Exec(ctx, `
		INSERT INTO app_meta (key, value, updated_at) VALUES ($1, $2, clock_timestamp())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = clock_timestamp()`,
		key, value)
	return err
}

// ProbeSQLiteAdminCount inspects an existing SQLite file without applying
// migrations. A missing file yields (0, false, nil).
func ProbeSQLiteAdminCount(ctx context.Context, path string) (count int, hasTable bool, err error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return 0, false, nil
	}
	if _, statErr := os.Stat(path); statErr != nil {
		if os.IsNotExist(statErr) {
			return 0, false, nil
		}
		return 0, false, statErr
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return 0, false, err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return 0, false, fmt.Errorf("open sqlite: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'admin_users'`).Scan(&count); err != nil {
		return 0, false, err
	}
	if count == 0 {
		return 0, false, nil
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM admin_users`).Scan(&count); err != nil {
		return 0, true, err
	}
	return count, true, nil
}

// NextSequence allocates the next value of a named runtime sequence on either
// backend. Only the fixed internal sequence names are accepted.
func (p *Postgres) NextSequence(ctx context.Context, db DBTX, name string) (int64, error) {
	switch name {
	case "family_code_seq", "feedback_ticket_no_seq", "reg_invite_no_seq", "pwd_reset_no_seq":
	default:
		return 0, fmt.Errorf("unknown sequence %q", name)
	}
	var value int64
	if p.IsSQLite() {
		err := db.QueryRow(ctx, `UPDATE sequences SET current_value = current_value + 1 WHERE name = $1 RETURNING current_value`, name).Scan(&value)
		return value, err
	}
	err := db.QueryRow(ctx, `SELECT nextval('`+name+`')`).Scan(&value)
	return value, err
}
