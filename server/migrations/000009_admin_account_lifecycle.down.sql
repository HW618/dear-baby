BEGIN;

DROP INDEX IF EXISTS uq_admin_users_single_active_super;

ALTER TABLE admin_users
    DROP COLUMN IF EXISTS disabled_reason,
    DROP COLUMN IF EXISTS password_updated_at,
    DROP COLUMN IF EXISTS must_change_password;

COMMIT;
