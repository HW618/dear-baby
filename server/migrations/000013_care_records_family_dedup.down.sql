-- 000013: family-wide 5-minute duplicate probe index
BEGIN;

DROP INDEX IF EXISTS idx_care_records_family_dedup;

COMMIT;
