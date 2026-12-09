-- =============================================================================
-- 000007 Admin Console Enhancements:
--   1. Allow custom registration invite max_uses (1..10000)
--   2. Persist encrypted credentials & advanced options for DB & Storage configs
--   3. Seed configurable registration rate limit policy in platform_settings
-- =============================================================================

BEGIN;

-- 1. Relax registration_invites.max_uses upper bound to 10000 for custom counts
ALTER TABLE registration_invites
    DROP CONSTRAINT IF EXISTS registration_invites_max_uses_check;
ALTER TABLE registration_invites
    ADD CONSTRAINT registration_invites_max_uses_check
    CHECK (max_uses BETWEEN 1 AND 10000);

-- 2. Database connection config: ssl_mode & encrypted password
ALTER TABLE db_connection_configs
    ADD COLUMN IF NOT EXISTS ssl_mode VARCHAR(20) NOT NULL DEFAULT 'disable'
        CHECK (ssl_mode IN ('disable', 'require', 'verify-ca', 'verify-full')),
    ADD COLUMN IF NOT EXISTS password_enc TEXT;

-- 3. Storage config: public_endpoint, use_path_style, access_key & encrypted secret
ALTER TABLE storage_configs
    ADD COLUMN IF NOT EXISTS public_endpoint VARCHAR(255),
    ADD COLUMN IF NOT EXISTS use_path_style BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS access_key VARCHAR(255),
    ADD COLUMN IF NOT EXISTS secret_key_enc TEXT;

-- 4. Default configurable registration rate limit policy
INSERT INTO platform_settings (key, value, description) VALUES
    ('registration.rate_limit', '{"enabled":true,"window_hours":24,"max_per_ip":3,"max_per_email":3}'::jsonb, '注册频率限制策略（可配置开关、时间窗与 IP/邮箱次数上限）')
ON CONFLICT (key) DO NOTHING;

COMMIT;
