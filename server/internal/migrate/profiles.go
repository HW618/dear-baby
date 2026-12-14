package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/jackc/pgx/v5"
)

func applyProfiles(ctx context.Context, tx repo.Tx, opts Options) error {
	if opts.ResetAdmin2FA || opts.Secrets == "strip" {
		if _, err := tx.Exec(ctx, `UPDATE admin_users SET twofa_enabled = $1, twofa_secret_enc = NULL, force_twofa_setup = $2`, false, false); err != nil {
			return fmt.Errorf("reset admin 2fa: %w", err)
		}
	}
	if opts.Secrets != "strip" {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE db_connection_configs SET password_enc = NULL`); err != nil {
		return fmt.Errorf("strip db password: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE storage_configs SET secret_key_enc = NULL, access_key = NULL`); err != nil {
		return fmt.Errorf("strip storage secret: %w", err)
	}
	for _, key := range []string{"messaging.smtp_config", "messaging.sms_config"} {
		if err := stripMessagingSetting(ctx, tx, key); err != nil {
			return err
		}
	}
	return nil
}

func stripMessagingSetting(ctx context.Context, tx repo.Tx, key string) error {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("parse %s: %w", key, err)
	}
	if value == nil {
		// The archived value may be the JSON literal null.
		value = map[string]any{}
	}
	delete(value, "password_enc")
	delete(value, "access_key_id")
	delete(value, "access_key_secret_enc")
	value["configured"] = false
	if key == "messaging.smtp_config" {
		value["secret_ref"] = "env:SMTP_PASSWORD"
	} else {
		value["secret_ref"] = "env:SMS_ACCESS_KEY"
	}
	out, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE platform_settings SET value = $1 WHERE key = $2`, json.RawMessage(out), key); err != nil {
		return fmt.Errorf("strip %s: %w", key, err)
	}
	return nil
}
