BEGIN;

ALTER TABLE admin_users
    ADD COLUMN IF NOT EXISTS must_change_password BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS password_updated_at  TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS disabled_reason      VARCHAR(200);

CREATE UNIQUE INDEX IF NOT EXISTS uq_admin_users_single_active_super
    ON admin_users (role)
    WHERE role = 'platform_super' AND status = 'active';

COMMIT;
