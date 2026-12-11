-- 000013: family-wide 5-minute duplicate probe index
--
-- FindRecentDuplicate filters (family_id, category, start_time) without
-- baby_id, so idx_care_records_dedup (baby_id, category, start_time) cannot
-- serve it. This partial index matches the probe exactly.
BEGIN;

CREATE INDEX idx_care_records_family_dedup
    ON care_records(family_id, category, start_time DESC)
    WHERE is_deleted = FALSE;

COMMIT;
