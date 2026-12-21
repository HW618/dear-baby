-- 0005: V1.4 media thumbnail metadata on storage_objects (SQLite)
-- Down semantic: drop idx_storage_objects_thumb_pending and the 7 thumb_* columns.

ALTER TABLE storage_objects ADD COLUMN thumb_status       TEXT NOT NULL DEFAULT 'none' CHECK (thumb_status IN ('none', 'pending', 'ready', 'failed', 'unavailable'));
ALTER TABLE storage_objects ADD COLUMN thumb_object_key   TEXT;
ALTER TABLE storage_objects ADD COLUMN thumb_content_type TEXT;
ALTER TABLE storage_objects ADD COLUMN thumb_size_bytes   INTEGER CHECK (thumb_size_bytes IS NULL OR thumb_size_bytes >= 0);
ALTER TABLE storage_objects ADD COLUMN thumb_width        INTEGER CHECK (thumb_width IS NULL OR thumb_width > 0);
ALTER TABLE storage_objects ADD COLUMN thumb_height       INTEGER CHECK (thumb_height IS NULL OR thumb_height > 0);
ALTER TABLE storage_objects ADD COLUMN thumb_updated_at   TIMESTAMP;

CREATE INDEX IF NOT EXISTS idx_storage_objects_thumb_pending
    ON storage_objects (status, thumb_status)
    WHERE status = 'active';
