-- 000017: V1.3.1 App OTA release management
BEGIN;

CREATE TABLE IF NOT EXISTS app_releases (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    platform          VARCHAR(16)  NOT NULL CHECK (platform IN ('android', 'ios')),
    channel           VARCHAR(16)  NOT NULL DEFAULT 'stable' CHECK (channel IN ('stable')),
    version           VARCHAR(32)  NOT NULL,
    build_number      BIGINT       NOT NULL CHECK (build_number > 0),
    release_notes     TEXT         NOT NULL DEFAULT '',
    file_name         VARCHAR(255),
    size_bytes        BIGINT,
    sha256            CHAR(64),
    storage_object_id TEXT,
    external_url      TEXT,
    is_current        BOOLEAN      NOT NULL DEFAULT FALSE,
    published_at      TIMESTAMPTZ,
    created_by        UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    deleted_at        TIMESTAMPTZ,
    CONSTRAINT chk_app_releases_payload CHECK (
        (platform = 'android'
            AND storage_object_id IS NOT NULL
            AND file_name IS NOT NULL
            AND size_bytes IS NOT NULL
            AND size_bytes > 0
            AND sha256 IS NOT NULL
            AND sha256 ~ '^[0-9a-f]{64}$'
            AND external_url IS NULL)
        OR
        (platform = 'ios'
            AND external_url IS NOT NULL
            AND storage_object_id IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_app_releases_version
    ON app_releases (platform, channel, version, build_number)
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_app_releases_current
    ON app_releases (platform, channel)
    WHERE is_current AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_app_releases_list
    ON app_releases (platform, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_app_releases_updated_at
    BEFORE UPDATE ON app_releases
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO platform_settings (key, value, description)
VALUES (
    'app_update.policy',
    '{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}'::jsonb,
    'V1.3.1 App OTA 升级策略'
)
ON CONFLICT (key) DO NOTHING;

COMMIT;
