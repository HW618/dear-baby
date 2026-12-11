-- 000014: diary media limits (up to 3 images + 1 video, 4 total)
BEGIN;

ALTER TABLE diary_entry_photos
    DROP CONSTRAINT IF EXISTS diary_entry_photos_sort_order_check;

-- The old 0..2 schema cannot represent rows at sort_order 3.
DELETE FROM diary_entry_photos WHERE sort_order > 2;

ALTER TABLE diary_entry_photos
    ADD CONSTRAINT diary_entry_photos_sort_order_check
    CHECK (sort_order BETWEEN 0 AND 2);

CREATE OR REPLACE FUNCTION enforce_diary_entry_photo_limit()
RETURNS TRIGGER AS $$
DECLARE
    cnt INT;
BEGIN
    SELECT count(*) INTO cnt
    FROM diary_entry_photos
    WHERE entry_id = NEW.entry_id;
    IF cnt >= 3 THEN
        RAISE EXCEPTION 'diary entry photos max 3 per entry'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

COMMIT;
