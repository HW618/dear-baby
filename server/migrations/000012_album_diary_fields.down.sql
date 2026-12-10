-- 000012 rollback
BEGIN;

ALTER TABLE care_records
    DROP CONSTRAINT care_records_sub_type_check;
ALTER TABLE care_records
    ADD CONSTRAINT care_records_sub_type_check CHECK (
        sub_type IN ('formula', 'breast_direct', 'bottle', 'food',
                     'dry', 'pee', 'poop', 'both',
                     'nap', 'night_sleep',
                     'temp', 'med', 'spit_up', 'mood', 'skin', 'other')
    );

ALTER TABLE care_records
    DROP CONSTRAINT chk_care_records_category_subtype;
ALTER TABLE care_records
    ADD CONSTRAINT chk_care_records_category_subtype CHECK (
        (category = 'feeding' AND sub_type IN ('formula', 'breast_direct', 'bottle', 'food'))
        OR (category = 'diaper' AND sub_type IN ('dry', 'pee', 'poop', 'both'))
        OR (category = 'sleep' AND sub_type IN ('nap', 'night_sleep'))
        OR (category = 'status_note' AND sub_type IN ('temp', 'med', 'spit_up', 'mood', 'skin', 'other'))
    );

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
