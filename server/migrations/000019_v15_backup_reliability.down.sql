-- 000019 down: V1.5 backup reliability rollback (PostgreSQL)
BEGIN;

DROP TABLE IF EXISTS admin_notifications;
DROP TABLE IF EXISTS backup_export_jobs;
DROP TABLE IF EXISTS backup_media_failures;
DROP TABLE IF EXISTS backup_media_runs;
DROP TABLE IF EXISTS backup_media_manifest;
DROP TABLE IF EXISTS backup_key_state;
DROP TABLE IF EXISTS backup_configs;

ALTER TABLE backup_jobs
    DROP CONSTRAINT IF EXISTS backup_jobs_status_check;
UPDATE backup_jobs SET status = 'failed' WHERE status = 'partial';
ALTER TABLE backup_jobs
    ADD CONSTRAINT backup_jobs_status_check
    CHECK (status IN ('running', 'success', 'failed'));
ALTER TABLE backup_jobs
    DROP COLUMN IF EXISTS media_failed,
    DROP COLUMN IF EXISTS media_skipped,
    DROP COLUMN IF EXISTS media_changed,
    DROP COLUMN IF EXISTS media_added,
    DROP COLUMN IF EXISTS destination_type,
    DROP COLUMN IF EXISTS archive_filename,
    DROP COLUMN IF EXISTS key_id;

DROP INDEX IF EXISTS idx_storage_objects_archive_month;
ALTER TABLE storage_objects
    DROP COLUMN IF EXISTS archive_month;

COMMIT;
