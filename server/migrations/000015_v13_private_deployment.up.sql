-- 000015: V1.3 pluggable private deployment
-- Adds migration bookkeeping, app metadata/flags, ephemeral key-value storage,
-- TUS upload sessions, backup jobs and the album/storage columns required by
-- the V1.3 contract. Existing V1.2 business tables are extended in place.
BEGIN;

-- 1) Migration bookkeeping ---------------------------------------------------
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INT          PRIMARY KEY,
    name        VARCHAR(120) NOT NULL,
    checksum    CHAR(64)     NOT NULL,
    applied_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

-- 2) Application metadata and flags -----------------------------------------
CREATE TABLE IF NOT EXISTS app_meta (
    key         VARCHAR(64)  PRIMARY KEY,
    value       TEXT         NOT NULL,
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE IF NOT EXISTS app_flags (
    key         VARCHAR(64)  PRIMARY KEY,
    value       TEXT         NOT NULL,
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

INSERT INTO app_flags (key, value)
VALUES ('audit_retention_purge', 'off')
ON CONFLICT (key) DO NOTHING;

-- 3) Ephemeral key-value store for cache=none -------------------------------
CREATE TABLE IF NOT EXISTS ephemeral_kv (
    key         VARCHAR(200) PRIMARY KEY,
    value       TEXT         NOT NULL,
    expires_at  TIMESTAMPTZ  NOT NULL,
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_ephemeral_kv_expires
    ON ephemeral_kv(expires_at);

-- 4) TUS upload sessions -----------------------------------------------------
CREATE TABLE IF NOT EXISTS upload_sessions (
    id                  UUID         PRIMARY KEY,
    family_id           UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id             UUID         NULL,
    member_id           UUID         NOT NULL,
    purpose             VARCHAR(32)  NOT NULL
                        CHECK (purpose IN (
                            'baby_avatar', 'diaper_photo', 'health_photo', 'diary_photo',
                            'baby_album', 'health_document', 'feedback_screenshot'
                        )),
    filename            VARCHAR(255) NOT NULL,
    content_type        VARCHAR(64)  NOT NULL,
    size_bytes          BIGINT       NOT NULL CHECK (size_bytes > 0),
    sha256              CHAR(64)     NULL,
    upload_token_hash   CHAR(64)     NOT NULL UNIQUE,
    offset_bytes        BIGINT       NOT NULL DEFAULT 0 CHECK (offset_bytes >= 0),
    status              VARCHAR(16)  NOT NULL DEFAULT 'created'
                        CHECK (status IN ('created', 'uploading', 'completed', 'expired', 'cancelled')),
    staging_path        TEXT         NOT NULL,
    storage_backend     VARCHAR(16)  NULL CHECK (storage_backend IN ('local', 's3')),
    storage_key         TEXT         NULL,
    storage_object_id   UUID         NULL,
    expires_at          TIMESTAMPTZ  NOT NULL,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT fk_upload_sessions_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_upload_sessions_member_family
        FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_upload_sessions_object
        FOREIGN KEY (storage_object_id) REFERENCES storage_objects(id) ON DELETE SET NULL,
    CONSTRAINT chk_upload_sessions_baby_purpose
        CHECK (
            (purpose = 'feedback_screenshot' AND baby_id IS NULL)
            OR (purpose <> 'feedback_screenshot' AND baby_id IS NOT NULL)
        ),
    CONSTRAINT chk_upload_sessions_completed_object
        CHECK (status <> 'completed' OR storage_object_id IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS idx_upload_sessions_member
    ON upload_sessions(family_id, member_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_upload_sessions_expiry
    ON upload_sessions(status, expires_at);

DROP TRIGGER IF EXISTS trg_upload_sessions_updated_at ON upload_sessions;
CREATE TRIGGER trg_upload_sessions_updated_at
    BEFORE UPDATE ON upload_sessions
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 5) Backup jobs -------------------------------------------------------------
CREATE TABLE IF NOT EXISTS backup_jobs (
    id                  UUID         PRIMARY KEY,
    backup_type         VARCHAR(20)  NOT NULL CHECK (backup_type IN ('full', 'manual')),
    database_backend    VARCHAR(16)  NOT NULL CHECK (database_backend IN ('sqlite', 'postgres')),
    storage_backend     VARCHAR(16)  NOT NULL CHECK (storage_backend IN ('local', 's3')),
    include_media       BOOLEAN      NOT NULL DEFAULT TRUE,
    archive_path        TEXT         NOT NULL,
    manifest_sha256     CHAR(64)     NULL,
    size_bytes          BIGINT       NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    duration_ms         INT          NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    status              VARCHAR(20)  NOT NULL DEFAULT 'running'
                        CHECK (status IN ('running', 'success', 'failed')),
    error_message       TEXT         NULL,
    created_by          UUID         NULL REFERENCES admin_users(id) ON DELETE SET NULL,
    started_at          TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    completed_at        TIMESTAMPTZ  NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_backup_jobs_one_running
    ON backup_jobs(status)
    WHERE status = 'running';
CREATE INDEX IF NOT EXISTS idx_backup_jobs_started
    ON backup_jobs(started_at DESC);

-- 6) storage_objects: storage backend and content hash -----------------------
ALTER TABLE storage_objects
    ADD COLUMN IF NOT EXISTS storage_backend VARCHAR(16) NOT NULL DEFAULT 's3'
        CHECK (storage_backend IN ('local', 's3')),
    ADD COLUMN IF NOT EXISTS content_hash CHAR(64) NULL;

ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS uq_storage_objects_bucket_key;
ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS uq_storage_objects_backend_bucket_key;
ALTER TABLE storage_objects
    ADD CONSTRAINT uq_storage_objects_backend_bucket_key
        UNIQUE (storage_backend, bucket, object_key);

CREATE INDEX IF NOT EXISTS idx_storage_objects_content_hash
    ON storage_objects(content_hash)
    WHERE content_hash IS NOT NULL;

-- 7) baby_album_items: capture metadata, month grouping and dedup ------------
ALTER TABLE baby_album_items
    ADD COLUMN IF NOT EXISTS taken_offset_minutes SMALLINT NULL
        CHECK (taken_offset_minutes IS NULL OR (taken_offset_minutes >= -720 AND taken_offset_minutes <= 840)),
    ADD COLUMN IF NOT EXISTS taken_month CHAR(7) NULL,
    ADD COLUMN IF NOT EXISTS taken_latitude DOUBLE PRECISION NULL
        CHECK (taken_latitude IS NULL OR (taken_latitude >= -90 AND taken_latitude <= 90)),
    ADD COLUMN IF NOT EXISTS taken_longitude DOUBLE PRECISION NULL
        CHECK (taken_longitude IS NULL OR (taken_longitude >= -180 AND taken_longitude <= 180)),
    ADD COLUMN IF NOT EXISTS location_city VARCHAR(40) NULL,
    ADD COLUMN IF NOT EXISTS location_district VARCHAR(40) NULL,
    ADD COLUMN IF NOT EXISTS location_source VARCHAR(16) NOT NULL DEFAULT 'none'
        CHECK (location_source IN ('exif_gps', 'offline_geo', 'manual', 'none')),
    ADD COLUMN IF NOT EXISTS metadata_source VARCHAR(16) NOT NULL DEFAULT 'none'
        CHECK (metadata_source IN ('exif', 'file', 'manual', 'none')),
    ADD COLUMN IF NOT EXISTS content_hash CHAR(64) NULL;

UPDATE baby_album_items
SET taken_month = to_char((taken_at AT TIME ZONE 'Asia/Shanghai'), 'YYYY-MM')
WHERE taken_month IS NULL;

-- Compatibility for V1.2 code paths that do not yet supply taken_month:
-- derive it from the capture time and offset before the NOT NULL check.
CREATE OR REPLACE FUNCTION set_baby_album_taken_month()
RETURNS TRIGGER AS $$
BEGIN
    IF NEW.taken_month IS NULL THEN
        NEW.taken_month := to_char(
            (NEW.taken_at + make_interval(mins => COALESCE(NEW.taken_offset_minutes, 0))) AT TIME ZONE 'UTC',
            'YYYY-MM'
        );
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_baby_album_taken_month ON baby_album_items;
CREATE TRIGGER trg_baby_album_taken_month
    BEFORE INSERT OR UPDATE OF taken_at, taken_offset_minutes, taken_month ON baby_album_items
    FOR EACH ROW EXECUTE FUNCTION set_baby_album_taken_month();

ALTER TABLE baby_album_items
    ALTER COLUMN taken_month SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_baby_album_month
    ON baby_album_items(family_id, baby_id, taken_month, taken_at DESC, id DESC)
    WHERE is_deleted = FALSE;
CREATE INDEX IF NOT EXISTS idx_baby_album_content_hash
    ON baby_album_items(family_id, baby_id, content_hash)
    WHERE content_hash IS NOT NULL AND is_deleted = FALSE;
CREATE UNIQUE INDEX IF NOT EXISTS uq_baby_album_dedup
    ON baby_album_items(family_id, baby_id, content_hash)
    WHERE content_hash IS NOT NULL AND is_deleted = FALSE;

COMMIT;
