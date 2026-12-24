-- 000019: V1.5 private reliability & backup (PostgreSQL)
-- Adds encrypted database/config archive bookkeeping, editable backup
-- destination + wrapped backup key state, incremental media-sync manifest,
-- async full-archive export jobs, admin notifications and storage_objects
-- archive_month (入档年月). Legacy backup_jobs rows keep working: new columns
-- are nullable and archive_path retains the server-local staging path.
BEGIN;

-- 1) storage_objects.archive_month ------------------------------------------
ALTER TABLE storage_objects
    ADD COLUMN IF NOT EXISTS archive_month CHAR(7);

UPDATE storage_objects
SET archive_month = to_char((created_at AT TIME ZONE 'Asia/Shanghai'), 'YYYY-MM')
WHERE archive_month IS NULL;

ALTER TABLE storage_objects
    ALTER COLUMN archive_month SET DEFAULT to_char(now() AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM'),
    ALTER COLUMN archive_month SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_storage_objects_archive_month
    ON storage_objects (family_id, archive_month)
    WHERE status = 'active';

-- 2) Backup destination configuration (singleton row id=1) ------------------
CREATE TABLE IF NOT EXISTS backup_configs (
    id                  INT          PRIMARY KEY CHECK (id = 1),
    destination_type    VARCHAR(16)  NOT NULL DEFAULT 'local_mount'
                        CHECK (destination_type IN ('local_mount', 'webdav')),
    db_config_path      TEXT         NOT NULL DEFAULT '',
    media_path          TEXT         NOT NULL DEFAULT '',
    webdav_url          TEXT         NULL,
    webdav_username     TEXT         NULL,
    webdav_password_enc TEXT         NULL,
    webdav_skip_tls     BOOLEAN      NOT NULL DEFAULT FALSE,
    sync_thumbnails     BOOLEAN      NOT NULL DEFAULT FALSE,
    schedule_cron       VARCHAR(64)  NULL,
    retention_keep      INT          NOT NULL DEFAULT 14 CHECK (retention_keep >= 1),
    enabled             BOOLEAN      NOT NULL DEFAULT FALSE,
    last_schedule_key   VARCHAR(32)  NULL,
    updated_by          UUID         NULL REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

DROP TRIGGER IF EXISTS trg_backup_configs_updated_at ON backup_configs;
CREATE TRIGGER trg_backup_configs_updated_at
    BEFORE UPDATE ON backup_configs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 3) Backup encryption key state (singleton row id=1, wrapped key only) -----
CREATE TABLE IF NOT EXISTS backup_key_state (
    id           INT          PRIMARY KEY CHECK (id = 1),
    key_id       VARCHAR(32)  NOT NULL,
    wrapped_key  TEXT         NOT NULL,
    updated_by   UUID         NULL REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

DROP TRIGGER IF EXISTS trg_backup_key_state_updated_at ON backup_key_state;
CREATE TRIGGER trg_backup_key_state_updated_at
    BEFORE UPDATE ON backup_key_state
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- 4) backup_jobs V1.5 extensions --------------------------------------------
ALTER TABLE backup_jobs
    ADD COLUMN IF NOT EXISTS key_id          VARCHAR(32) NULL,
    ADD COLUMN IF NOT EXISTS archive_filename TEXT        NULL,
    ADD COLUMN IF NOT EXISTS destination_type VARCHAR(16) NULL
        CHECK (destination_type IS NULL OR destination_type IN ('local_mount', 'webdav')),
    ADD COLUMN IF NOT EXISTS media_added     INT NOT NULL DEFAULT 0 CHECK (media_added >= 0),
    ADD COLUMN IF NOT EXISTS media_changed   INT NOT NULL DEFAULT 0 CHECK (media_changed >= 0),
    ADD COLUMN IF NOT EXISTS media_skipped   INT NOT NULL DEFAULT 0 CHECK (media_skipped >= 0),
    ADD COLUMN IF NOT EXISTS media_failed    INT NOT NULL DEFAULT 0 CHECK (media_failed >= 0);

UPDATE backup_jobs
SET archive_filename = substring(archive_path FROM '[^/]*$')
WHERE archive_filename IS NULL;

ALTER TABLE backup_jobs
    DROP CONSTRAINT IF EXISTS backup_jobs_status_check;
ALTER TABLE backup_jobs
    ADD CONSTRAINT backup_jobs_status_check
    CHECK (status IN ('running', 'success', 'partial', 'failed'));

-- 5) Incremental media-sync manifest & runs ---------------------------------
CREATE TABLE IF NOT EXISTS backup_media_manifest (
    relative_path TEXT        PRIMARY KEY,
    size_bytes    BIGINT      NOT NULL CHECK (size_bytes >= 0),
    mtime_unix    BIGINT      NOT NULL,
    sha256        CHAR(64)    NOT NULL,
    synced_at     TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE IF NOT EXISTS backup_media_runs (
    id             UUID         PRIMARY KEY,
    status         VARCHAR(16)  NOT NULL DEFAULT 'running'
                   CHECK (status IN ('running', 'success', 'partial', 'failed')),
    trigger_type   VARCHAR(16)  NOT NULL DEFAULT 'manual'
                   CHECK (trigger_type IN ('manual', 'scheduled', 'retry_failed')),
    added_count    INT          NOT NULL DEFAULT 0 CHECK (added_count >= 0),
    changed_count  INT          NOT NULL DEFAULT 0 CHECK (changed_count >= 0),
    skipped_count  INT          NOT NULL DEFAULT 0 CHECK (skipped_count >= 0),
    failed_count   INT          NOT NULL DEFAULT 0 CHECK (failed_count >= 0),
    uploaded_bytes BIGINT       NOT NULL DEFAULT 0 CHECK (uploaded_bytes >= 0),
    error_message  TEXT         NULL,
    created_by     UUID         NULL REFERENCES admin_users(id) ON DELETE SET NULL,
    started_at     TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    completed_at   TIMESTAMPTZ  NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_backup_media_runs_one_running
    ON backup_media_runs(status) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS idx_backup_media_runs_started
    ON backup_media_runs(started_at DESC);

CREATE TABLE IF NOT EXISTS backup_media_failures (
    id            UUID         PRIMARY KEY DEFAULT gen_random_uuid(),
    run_id        UUID         NOT NULL REFERENCES backup_media_runs(id) ON DELETE CASCADE,
    relative_path TEXT         NOT NULL,
    status_code   INT          NULL,
    message       TEXT         NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_backup_media_failures_run
    ON backup_media_failures(run_id);

-- 6) Async full-archive export jobs ------------------------------------------
CREATE TABLE IF NOT EXISTS backup_export_jobs (
    id               UUID         PRIMARY KEY,
    status           VARCHAR(16)  NOT NULL DEFAULT 'queued'
                     CHECK (status IN ('queued', 'running', 'success', 'failed', 'cancelled')),
    output_location  VARCHAR(16)  NOT NULL DEFAULT 'host'
                     CHECK (output_location IN ('host', 'destination')),
    output_path      TEXT         NOT NULL DEFAULT '',
    key_id           VARCHAR(32)  NULL,
    total_objects    INT          NOT NULL DEFAULT 0 CHECK (total_objects >= 0),
    done_objects     INT          NOT NULL DEFAULT 0 CHECK (done_objects >= 0),
    bytes_written    BIGINT       NOT NULL DEFAULT 0 CHECK (bytes_written >= 0),
    sha256           CHAR(64)     NULL,
    error_message    TEXT         NULL,
    expires_at       TIMESTAMPTZ  NULL,
    created_by       UUID         NULL REFERENCES admin_users(id) ON DELETE SET NULL,
    started_at       TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    completed_at     TIMESTAMPTZ  NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_backup_export_jobs_one_running
    ON backup_export_jobs(status) WHERE status = 'running';
CREATE INDEX IF NOT EXISTS idx_backup_export_jobs_started
    ON backup_export_jobs(started_at DESC);
CREATE INDEX IF NOT EXISTS idx_backup_export_jobs_expiry
    ON backup_export_jobs(expires_at) WHERE status = 'success' AND expires_at IS NOT NULL;

-- 7) Admin notifications (bell) ----------------------------------------------
CREATE TABLE IF NOT EXISTS admin_notifications (
    id         UUID         PRIMARY KEY,
    kind       VARCHAR(32)  NOT NULL CHECK (kind IN ('backup_failure', 'cert_expiring', 'cert_expired')),
    title      VARCHAR(200) NOT NULL,
    body       TEXT         NOT NULL,
    dedup_key  VARCHAR(200) NOT NULL UNIQUE,
    is_read    BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS idx_admin_notifications_unread
    ON admin_notifications(is_read, created_at DESC);

COMMIT;
