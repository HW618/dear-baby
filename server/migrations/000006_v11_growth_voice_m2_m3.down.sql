-- =============================================================================
-- 000006 Down Migration
-- =============================================================================

BEGIN;

DROP TABLE IF EXISTS baby_album_items CASCADE;
DROP FUNCTION IF EXISTS validate_baby_album_object();

DELETE FROM platform_settings WHERE key IN ('voice.enabled', 'voice.daily_quota_per_family');
DROP TABLE IF EXISTS voice_parse_logs CASCADE;

DROP TABLE IF EXISTS diary_entry_photos CASCADE;
DROP FUNCTION IF EXISTS validate_diary_entry_photo();
DROP FUNCTION IF EXISTS enforce_diary_entry_photo_limit();
DROP TABLE IF EXISTS growth_diary_entries CASCADE;
DROP TABLE IF EXISTS milestone_catalog CASCADE;
DROP TABLE IF EXISTS growth_measurements CASCADE;

DROP TABLE IF EXISTS care_record_photos CASCADE;
DROP FUNCTION IF EXISTS validate_care_record_photo();
DROP FUNCTION IF EXISTS enforce_care_record_photo_limit();
ALTER TABLE care_records DROP CONSTRAINT IF EXISTS uq_care_records_family_id;

ALTER TABLE storage_objects DROP CONSTRAINT IF EXISTS storage_objects_purpose_check;
ALTER TABLE storage_objects ADD CONSTRAINT storage_objects_purpose_check
    CHECK (purpose IN ('baby_avatar', 'medical_export', 'feedback_screenshot', 'db_backup'));

DROP TABLE IF EXISTS member_oauth_bindings CASCADE;

ALTER TABLE member_sessions DROP CONSTRAINT IF EXISTS member_sessions_platform_check;
ALTER TABLE member_sessions ADD CONSTRAINT member_sessions_platform_check
    CHECK (platform IN ('ios', 'android', 'web'));

DROP INDEX IF EXISTS idx_babies_family_order;
DROP INDEX IF EXISTS uq_babies_one_default;
ALTER TABLE babies
    DROP COLUMN IF EXISTS display_order,
    DROP COLUMN IF EXISTS is_archived,
    DROP COLUMN IF EXISTS is_default;

COMMIT;
