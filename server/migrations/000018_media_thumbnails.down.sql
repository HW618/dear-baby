-- 000018 down: revert V1.4 media thumbnail metadata on storage_objects

DROP INDEX IF EXISTS idx_storage_objects_thumb_pending;

ALTER TABLE storage_objects
    DROP COLUMN IF EXISTS thumb_updated_at,
    DROP COLUMN IF EXISTS thumb_height,
    DROP COLUMN IF EXISTS thumb_width,
    DROP COLUMN IF EXISTS thumb_size_bytes,
    DROP COLUMN IF EXISTS thumb_content_type,
    DROP COLUMN IF EXISTS thumb_object_key,
    DROP COLUMN IF EXISTS thumb_status;
