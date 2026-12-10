-- 000012 rollback
BEGIN;

DROP INDEX IF EXISTS idx_growth_diary_album_refs;
ALTER TABLE growth_diary_entries
    DROP CONSTRAINT IF EXISTS chk_growth_diary_album_refs;
ALTER TABLE growth_diary_entries
    DROP COLUMN IF EXISTS album_refs;

ALTER TABLE baby_album_items
    DROP CONSTRAINT IF EXISTS chk_baby_album_message;
ALTER TABLE baby_album_items
    DROP CONSTRAINT IF EXISTS chk_baby_album_description;
ALTER TABLE baby_album_items
    DROP CONSTRAINT IF EXISTS chk_baby_album_title;
ALTER TABLE baby_album_items
    DROP COLUMN IF EXISTS message;
ALTER TABLE baby_album_items
    DROP COLUMN IF EXISTS description;
ALTER TABLE baby_album_items
    DROP COLUMN IF EXISTS title;

COMMIT;
