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

COMMIT;
