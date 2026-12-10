-- =============================================================================
-- 000004 Storage Ownership, Feedback Attachments & Audit Append-Only
-- 目标：
--   1. 对象 Key 唯一性改为 (bucket, object_key)，避免换 bucket 冲突
--   2. 宝宝头像与反馈截图改存 storage_objects.id，并校验同家庭/用途/状态
--   3. 反馈截图改为关联表，数据库层限制最多 4 张
--   4. 审计日志 append-only，保留 180 天通过受控 purge 函数完成
-- =============================================================================

BEGIN;

-- -----------------------------------------------------------------------------
-- 1. storage_objects
-- -----------------------------------------------------------------------------
ALTER TABLE storage_objects DROP CONSTRAINT storage_objects_object_key_key;
ALTER TABLE storage_objects
    ADD CONSTRAINT uq_storage_objects_bucket_key UNIQUE (bucket, object_key),
    ADD CONSTRAINT chk_storage_objects_scope
        CHECK (family_id IS NOT NULL OR purpose = 'db_backup');

CREATE INDEX idx_storage_objects_ref
    ON storage_objects(ref_entity_type, ref_entity_id);
CREATE INDEX idx_storage_objects_family_created
    ON storage_objects(family_id, created_at DESC)
    WHERE status = 'active';

-- -----------------------------------------------------------------------------
-- 2. babies 头像改为对象 ID（同家庭 + baby_avatar + active）
-- -----------------------------------------------------------------------------
ALTER TABLE babies ADD COLUMN avatar_object_id UUID;

UPDATE babies b
SET avatar_object_id = so.id
FROM storage_objects so
WHERE so.object_key = b.avatar_object_key
  AND so.family_id = b.family_id
  AND so.purpose = 'baby_avatar'
  AND so.status = 'active';

ALTER TABLE babies
    ADD CONSTRAINT fk_babies_avatar_object_family
        FOREIGN KEY (family_id, avatar_object_id) REFERENCES storage_objects(family_id, id)
        ON DELETE SET NULL (avatar_object_id);

ALTER TABLE babies DROP COLUMN avatar_object_key;

CREATE OR REPLACE FUNCTION validate_baby_avatar_object()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose VARCHAR(32);
    v_family  UUID;
    v_status  VARCHAR(20);
BEGIN
    IF NEW.avatar_object_id IS NULL THEN
        RETURN NEW;
    END IF;
    SELECT purpose, family_id, status
    INTO v_purpose, v_family, v_status
    FROM storage_objects
    WHERE id = NEW.avatar_object_id;

    IF v_purpose IS DISTINCT FROM 'baby_avatar'
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'avatar_object_id must reference an active baby_avatar object in the same family'
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_babies_avatar_object
    BEFORE INSERT OR UPDATE OF avatar_object_id ON babies
    FOR EACH ROW EXECUTE FUNCTION validate_baby_avatar_object();

-- -----------------------------------------------------------------------------
-- 3. 反馈截图关联表
-- -----------------------------------------------------------------------------
CREATE TABLE feedback_screenshots (
    ticket_id           UUID     NOT NULL,
    storage_object_id   UUID     NOT NULL,
    family_id           UUID     NOT NULL,
    sort_order          SMALLINT NOT NULL DEFAULT 0
                        CHECK (sort_order BETWEEN 0 AND 3),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (ticket_id, storage_object_id),
    CONSTRAINT fk_feedback_screenshots_ticket_family
        FOREIGN KEY (family_id, ticket_id) REFERENCES feedback_tickets(family_id, id)
        ON DELETE CASCADE,
    CONSTRAINT fk_feedback_screenshots_object_family
        FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id)
        ON DELETE CASCADE
);

CREATE UNIQUE INDEX uq_feedback_screenshots_sort
    ON feedback_screenshots(ticket_id, sort_order);

INSERT INTO feedback_screenshots (ticket_id, storage_object_id, family_id, sort_order)
SELECT t.id, so.id, t.family_id, (u.ord - 1)::smallint
FROM feedback_tickets t
CROSS JOIN LATERAL unnest(t.screenshot_object_keys) WITH ORDINALITY AS u(key, ord)
JOIN storage_objects so
  ON so.object_key = u.key
 AND so.family_id = t.family_id
 AND so.purpose = 'feedback_screenshot'
 AND so.status = 'active'
WHERE u.ord <= 4
ON CONFLICT DO NOTHING;

ALTER TABLE feedback_tickets DROP COLUMN screenshot_object_keys;

CREATE OR REPLACE FUNCTION enforce_feedback_screenshot_limit()
RETURNS TRIGGER AS $$
DECLARE
    cnt INT;
BEGIN
    SELECT count(*) INTO cnt
    FROM feedback_screenshots
    WHERE ticket_id = NEW.ticket_id;
    IF cnt >= 4 THEN
        RAISE EXCEPTION 'feedback screenshots max 4 per ticket'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_feedback_screenshots_limit
    BEFORE INSERT ON feedback_screenshots
    FOR EACH ROW EXECUTE FUNCTION enforce_feedback_screenshot_limit();

CREATE OR REPLACE FUNCTION validate_feedback_screenshot_object()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose VARCHAR(32);
    v_family  UUID;
    v_status  VARCHAR(20);
BEGIN
    SELECT purpose, family_id, status
    INTO v_purpose, v_family, v_status
    FROM storage_objects
    WHERE id = NEW.storage_object_id;

    IF v_purpose IS DISTINCT FROM 'feedback_screenshot'
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'feedback screenshot must reference an active feedback_screenshot object in the same family'
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_feedback_screenshots_object
    BEFORE INSERT OR UPDATE OF storage_object_id ON feedback_screenshots
    FOR EACH ROW EXECUTE FUNCTION validate_feedback_screenshot_object();

CREATE INDEX idx_feedback_screenshots_ticket
    ON feedback_screenshots(ticket_id, sort_order);

-- -----------------------------------------------------------------------------
-- 4. 审计日志 append-only（保留 180 天，仅允许受控 purge）
-- -----------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION forbid_audit_log_mutation()
RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'DELETE'
       AND current_setting('app.audit_retention_purge', true) = 'on' THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'audit_logs is append-only (op=%)', TG_OP
        USING ERRCODE = 'insufficient_privilege';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_audit_logs_append_only
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION forbid_audit_log_mutation();

CREATE OR REPLACE FUNCTION purge_audit_logs_before(cutoff TIMESTAMPTZ)
RETURNS BIGINT
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
    deleted_rows BIGINT;
BEGIN
    IF cutoff > clock_timestamp() - INTERVAL '30 days' THEN
        RAISE EXCEPTION 'audit retention cutoff must be at least 30 days in the past';
    END IF;
    PERFORM set_config('app.audit_retention_purge', 'on', true);
    DELETE FROM audit_logs WHERE created_at < cutoff;
    GET DIAGNOSTICS deleted_rows = ROW_COUNT;
    PERFORM set_config('app.audit_retention_purge', 'off', true);
    RETURN deleted_rows;
END;
$$;

COMMENT ON FUNCTION purge_audit_logs_before(TIMESTAMPTZ)
    IS '按 180 天保留策略清理审计日志；仅此函数可绕过 append-only 触发器';

-- 邮件/短信日志按通道查询
CREATE INDEX idx_messaging_logs_channel_created
    ON messaging_logs(channel, created_at DESC);

COMMIT;
