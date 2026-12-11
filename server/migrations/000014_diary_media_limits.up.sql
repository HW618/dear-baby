-- 000014: diary media limits (up to 3 images + 1 video, 4 total)
--
-- Diary entries may attach images and videos through the same diary_photo
-- purpose. The old schema capped rows at 3 and sort_order at 0..2.
BEGIN;

ALTER TABLE diary_entry_photos
    DROP CONSTRAINT IF EXISTS diary_entry_photos_sort_order_check;

ALTER TABLE diary_entry_photos
    ADD CONSTRAINT diary_entry_photos_sort_order_check
    CHECK (sort_order >= 0 AND sort_order <= 3);

CREATE OR REPLACE FUNCTION enforce_diary_entry_photo_limit()
RETURNS TRIGGER AS $$
DECLARE
    v_content_type TEXT;
    v_is_video     BOOLEAN;
    v_images       INT := 0;
    v_videos       INT := 0;
BEGIN
    SELECT so.content_type INTO v_content_type
    FROM storage_objects so
    WHERE so.id = NEW.storage_object_id;

    -- A missing object is treated as non-video; the validate trigger rejects
    -- the missing object afterwards.
    v_is_video := COALESCE(v_content_type, '') LIKE 'video/%';

    SELECT
        count(*) FILTER (WHERE so.content_type LIKE 'image/%'),
        count(*) FILTER (WHERE so.content_type LIKE 'video/%')
    INTO v_images, v_videos
    FROM diary_entry_photos dep
    JOIN storage_objects so ON so.id = dep.storage_object_id
    WHERE dep.entry_id = NEW.entry_id;

    IF v_is_video AND v_videos >= 1 THEN
        RAISE EXCEPTION 'diary entry allows at most 1 video'
            USING ERRCODE = 'check_violation';
    END IF;
    IF NOT v_is_video AND v_images >= 3 THEN
        RAISE EXCEPTION 'diary entry allows at most 3 images'
            USING ERRCODE = 'check_violation';
    END IF;
    IF v_images + v_videos + 1 > 4 THEN
        RAISE EXCEPTION 'diary entry allows at most 4 media (3 images + 1 video)'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

COMMIT;
