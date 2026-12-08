-- =============================================================================
-- Rollback 000004_storage_audit_hardening
-- =============================================================================

BEGIN;

DROP INDEX IF EXISTS idx_messaging_logs_channel_created;

-- 4. 审计日志
DROP TRIGGER IF EXISTS trg_audit_logs_append_only ON audit_logs;
DROP FUNCTION IF EXISTS purge_audit_logs_before(TIMESTAMPTZ);
DROP FUNCTION IF EXISTS forbid_audit_log_mutation();

-- 3. 反馈截图
DROP INDEX IF EXISTS idx_feedback_screenshots_ticket;
DROP TRIGGER IF EXISTS trg_feedback_screenshots_object ON feedback_screenshots;
DROP FUNCTION IF EXISTS validate_feedback_screenshot_object();
DROP TRIGGER IF EXISTS trg_feedback_screenshots_limit ON feedback_screenshots;
DROP FUNCTION IF EXISTS enforce_feedback_screenshot_limit();

ALTER TABLE feedback_tickets
    ADD COLUMN screenshot_object_keys TEXT[] NOT NULL DEFAULT '{}';

UPDATE feedback_tickets t
SET screenshot_object_keys = COALESCE((
    SELECT array_agg(so.object_key ORDER BY fs.sort_order)
    FROM feedback_screenshots fs
    JOIN storage_objects so ON so.id = fs.storage_object_id
    WHERE fs.ticket_id = t.id
), '{}');

DROP TABLE IF EXISTS feedback_screenshots;

-- 2. 宝宝头像
DROP TRIGGER IF EXISTS trg_babies_avatar_object ON babies;
DROP FUNCTION IF EXISTS validate_baby_avatar_object();

ALTER TABLE babies ADD COLUMN avatar_object_key TEXT;

UPDATE babies b
SET avatar_object_key = so.object_key
FROM storage_objects so
WHERE so.id = b.avatar_object_id;

ALTER TABLE babies
    DROP CONSTRAINT IF EXISTS fk_babies_avatar_object_family,
    DROP COLUMN IF EXISTS avatar_object_id;

-- 1. 对象存储
DROP INDEX IF EXISTS idx_storage_objects_family_created;
DROP INDEX IF EXISTS idx_storage_objects_ref;
ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS chk_storage_objects_scope,
    DROP CONSTRAINT IF EXISTS uq_storage_objects_bucket_key,
    ADD CONSTRAINT storage_objects_object_key_key UNIQUE (object_key);

COMMIT;
