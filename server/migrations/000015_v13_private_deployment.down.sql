-- 000015 down: remove V1.3 additions.
BEGIN;

DROP TRIGGER IF EXISTS trg_baby_album_taken_month ON baby_album_items;
DROP FUNCTION IF EXISTS set_baby_album_taken_month();
DROP INDEX IF EXISTS uq_baby_album_dedup;
DROP INDEX IF EXISTS idx_baby_album_content_hash;
DROP INDEX IF EXISTS idx_baby_album_month;

ALTER TABLE baby_album_items
    DROP COLUMN IF EXISTS content_hash,
    DROP COLUMN IF EXISTS metadata_source,
    DROP COLUMN IF EXISTS location_source,
    DROP COLUMN IF EXISTS location_district,
    DROP COLUMN IF EXISTS location_city,
    DROP COLUMN IF EXISTS taken_longitude,
    DROP COLUMN IF EXISTS taken_latitude,
    DROP COLUMN IF EXISTS taken_month,
    DROP COLUMN IF EXISTS taken_offset_minutes;

DROP INDEX IF EXISTS idx_storage_objects_content_hash;
ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS uq_storage_objects_backend_bucket_key;
ALTER TABLE storage_objects
    ADD CONSTRAINT uq_storage_objects_bucket_key UNIQUE (bucket, object_key);
ALTER TABLE storage_objects
    DROP COLUMN IF EXISTS content_hash,
    DROP COLUMN IF EXISTS storage_backend;

DROP TABLE IF EXISTS backup_jobs;
DROP TABLE IF EXISTS upload_sessions;
DROP TABLE IF EXISTS ephemeral_kv;
DROP TABLE IF EXISTS app_flags;
DROP TABLE IF EXISTS app_meta;
DROP TABLE IF EXISTS schema_migrations;

COMMIT;
