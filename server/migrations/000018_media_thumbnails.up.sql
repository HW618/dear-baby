-- 000018: V1.4 media thumbnail metadata on storage_objects (PostgreSQL)

ALTER TABLE storage_objects
    ADD COLUMN IF NOT EXISTS thumb_status       VARCHAR(12) NOT NULL DEFAULT 'none'
        CHECK (thumb_status IN ('none', 'pending', 'ready', 'failed', 'unavailable')),
    ADD COLUMN IF NOT EXISTS thumb_object_key   TEXT,
    ADD COLUMN IF NOT EXISTS thumb_content_type VARCHAR(64),
    ADD COLUMN IF NOT EXISTS thumb_size_bytes   BIGINT CHECK (thumb_size_bytes IS NULL OR thumb_size_bytes >= 0),
    ADD COLUMN IF NOT EXISTS thumb_width        INT    CHECK (thumb_width IS NULL OR thumb_width > 0),
    ADD COLUMN IF NOT EXISTS thumb_height       INT    CHECK (thumb_height IS NULL OR thumb_height > 0),
    ADD COLUMN IF NOT EXISTS thumb_updated_at   TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_storage_objects_thumb_pending
    ON storage_objects (status, thumb_status)
    WHERE status = 'active';
