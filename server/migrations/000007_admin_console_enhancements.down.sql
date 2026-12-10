-- =============================================================================
-- 000007 Down Migration
-- =============================================================================

BEGIN;

DELETE FROM platform_settings WHERE key = 'registration.rate_limit';

ALTER TABLE storage_configs
    DROP COLUMN IF EXISTS secret_key_enc,
    DROP COLUMN IF EXISTS access_key,
    DROP COLUMN IF EXISTS use_path_style,
    DROP COLUMN IF EXISTS public_endpoint;

ALTER TABLE db_connection_configs
    DROP COLUMN IF EXISTS password_enc,
    DROP COLUMN IF EXISTS ssl_mode;

ALTER TABLE registration_invites
    DROP CONSTRAINT IF EXISTS registration_invites_max_uses_check;
ALTER TABLE registration_invites
    ADD CONSTRAINT registration_invites_max_uses_check
    CHECK (max_uses BETWEEN 1 AND 20);

COMMIT;
