-- 0004: V1.3.1 App OTA release management (SQLite)
CREATE TABLE IF NOT EXISTS app_releases (
    id                TEXT PRIMARY KEY DEFAULT (gen_random_uuid()),
    platform          TEXT NOT NULL CHECK (platform IN ('android', 'ios')),
    channel           TEXT NOT NULL DEFAULT 'stable' CHECK (channel IN ('stable')),
    version           TEXT NOT NULL,
    build_number      INTEGER NOT NULL CHECK (build_number > 0),
    release_notes     TEXT NOT NULL DEFAULT '',
    file_name         TEXT,
    size_bytes        INTEGER,
    sha256            TEXT,
    storage_object_id TEXT,
    external_url      TEXT,
    is_current        INTEGER NOT NULL DEFAULT 0 CHECK (is_current IN (0, 1)),
    published_at      TIMESTAMP,
    created_by        TEXT REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at        TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at        TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    deleted_at        TIMESTAMP,
    CONSTRAINT chk_app_releases_payload CHECK (
        (platform = 'android'
            AND storage_object_id IS NOT NULL
            AND file_name IS NOT NULL
            AND size_bytes IS NOT NULL
            AND size_bytes > 0
            AND sha256 IS NOT NULL
            AND length(sha256) = 64
            AND sha256 NOT GLOB '*[^0-9a-f]*'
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

CREATE TRIGGER IF NOT EXISTS trg_app_releases_updated_at AFTER UPDATE ON app_releases FOR EACH ROW
BEGIN UPDATE app_releases SET updated_at = clock_timestamp() WHERE id = NEW.id; END;

INSERT INTO platform_settings (key, value, description)
VALUES (
    'app_update.policy',
    '{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}',
    'V1.3.1 App OTA 升级策略'
)
ON CONFLICT (key) DO NOTHING;
