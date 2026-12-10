-- 000012: V1.2.1 album title/description/message + diary album references
BEGIN;

-- Album items gain the three-layer copy: title -> description -> message.
-- caption stays as the deprecated compatibility field.
ALTER TABLE baby_album_items
    ADD COLUMN title       VARCHAR(40),
    ADD COLUMN description VARCHAR(500),
    ADD COLUMN message     VARCHAR(200),
    ADD CONSTRAINT chk_baby_album_title
        CHECK (title IS NULL OR char_length(btrim(title)) BETWEEN 1 AND 40),
    ADD CONSTRAINT chk_baby_album_description
        CHECK (description IS NULL OR char_length(btrim(description)) BETWEEN 1 AND 500),
    ADD CONSTRAINT chk_baby_album_message
        CHECK (message IS NULL OR char_length(btrim(message)) BETWEEN 1 AND 200);

-- A diary entry references up to three album items. Same-baby/same-family and
-- not-deleted checks live in the service layer; the array cannot carry FKs.
ALTER TABLE growth_diary_entries
    ADD COLUMN album_refs UUID[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT chk_growth_diary_album_refs
        CHECK (cardinality(album_refs) <= 3);

CREATE INDEX idx_growth_diary_album_refs
    ON growth_diary_entries USING GIN (album_refs);

-- V1.2.1 adds the "生病" (illness) status-note sub-type.
ALTER TABLE care_records
    DROP CONSTRAINT care_records_sub_type_check;
ALTER TABLE care_records
    ADD CONSTRAINT care_records_sub_type_check CHECK (
        sub_type IN ('formula', 'breast_direct', 'bottle', 'food',
                     'dry', 'pee', 'poop', 'both',
                     'nap', 'night_sleep',
                     'temp', 'med', 'spit_up', 'mood', 'skin', 'illness', 'other')
    );

ALTER TABLE care_records
    DROP CONSTRAINT chk_care_records_category_subtype;
ALTER TABLE care_records
    ADD CONSTRAINT chk_care_records_category_subtype CHECK (
        (category = 'feeding' AND sub_type IN ('formula', 'breast_direct', 'bottle', 'food'))
        OR (category = 'diaper' AND sub_type IN ('dry', 'pee', 'poop', 'both'))
        OR (category = 'sleep' AND sub_type IN ('nap', 'night_sleep'))
        OR (category = 'status_note' AND sub_type IN ('temp', 'med', 'spit_up', 'mood', 'skin', 'illness', 'other'))
    );

COMMIT;
