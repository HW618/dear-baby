-- =============================================================================
-- 000003 Tenant Integrity, Domain Constraints & Sync Cursor Hardening
-- 目标：
--   1. 用组合外键保证 family_id / baby_id / member_id 永不跨租户
--   2. 用数据库约束封死 category/sub_type/status/end_time 非法组合
--   3. 修正增量同步游标：clock_timestamp() + (updated_at, id) 并列键
--   4. 补邮箱大小写唯一、疫苗剂次唯一、自定义标签上限、连接池边界等
--   5. 家庭注销策略确定为「立即硬删除」，移除 deleted_at/archived_at 歧义
-- =============================================================================

BEGIN;

-- -----------------------------------------------------------------------------
-- 1. 时间与乐观锁
--    NOW() 是事务开始时间，长事务下会导致 updated_at 倒退、增量同步漏行；
--    统一改用 clock_timestamp()。
-- -----------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = clock_timestamp();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION bump_version_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = clock_timestamp();
    NEW.version = OLD.version + 1;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- -----------------------------------------------------------------------------
-- 2. 家庭生命周期：立即硬删除
--    注销 = DELETE FROM families，依赖 ON DELETE CASCADE 清空家庭业务数据。
--    status='disabled' 仍表示后台停用（可恢复），与注销不同。
-- -----------------------------------------------------------------------------
DROP INDEX IF EXISTS idx_families_status_active;
ALTER TABLE families DROP COLUMN IF EXISTS deleted_at;
ALTER TABLE families DROP COLUMN IF EXISTS archived_at;
CREATE INDEX idx_families_status_active
    ON families(status, last_active_at DESC);

-- status 与 disabled_at 必须一致，避免生命周期字段漂移
ALTER TABLE families
    ADD CONSTRAINT chk_families_disabled_at
    CHECK ((status = 'disabled') = (disabled_at IS NOT NULL));

ALTER TABLE members
    ADD CONSTRAINT chk_members_active_disabled
    CHECK (is_active = (disabled_at IS NULL));

ALTER TABLE care_records
    ADD CONSTRAINT chk_care_records_deleted_at
    CHECK (is_deleted = (deleted_at IS NOT NULL));

ALTER TABLE storage_objects
    ADD CONSTRAINT chk_storage_objects_deleted_at
    CHECK ((status = 'deleted') = (deleted_at IS NOT NULL));

-- 邮箱大小写不敏感唯一
ALTER TABLE families DROP CONSTRAINT families_super_admin_email_key;
CREATE UNIQUE INDEX uq_families_super_admin_email_lower
    ON families (lower(super_admin_email));

ALTER TABLE admin_users DROP CONSTRAINT admin_users_email_key;
CREATE UNIQUE INDEX uq_admin_users_email_lower
    ON admin_users (lower(email));

-- -----------------------------------------------------------------------------
-- 3. 乐观并发版本号（PATCH 使用 If-Match -> version）
-- -----------------------------------------------------------------------------
ALTER TABLE members      ADD COLUMN version BIGINT NOT NULL DEFAULT 1;
ALTER TABLE babies       ADD COLUMN version BIGINT NOT NULL DEFAULT 1;
ALTER TABLE care_records ADD COLUMN version BIGINT NOT NULL DEFAULT 1;

DROP TRIGGER trg_members_updated_at ON members;
CREATE TRIGGER trg_members_updated_at
    BEFORE UPDATE ON members
    FOR EACH ROW EXECUTE FUNCTION bump_version_updated_at();

DROP TRIGGER trg_babies_updated_at ON babies;
CREATE TRIGGER trg_babies_updated_at
    BEFORE UPDATE ON babies
    FOR EACH ROW EXECUTE FUNCTION bump_version_updated_at();

DROP TRIGGER trg_care_records_updated_at ON care_records;
CREATE TRIGGER trg_care_records_updated_at
    BEFORE UPDATE ON care_records
    FOR EACH ROW EXECUTE FUNCTION bump_version_updated_at();

-- -----------------------------------------------------------------------------
-- 4. 组合租户外键
--    先为父表建立 (family_id, id) 唯一键，再让子表以 (family_id, 引用列) 引用。
-- -----------------------------------------------------------------------------
ALTER TABLE members
    ADD CONSTRAINT uq_members_family_id UNIQUE (family_id, id);
ALTER TABLE babies
    ADD CONSTRAINT uq_babies_family_id UNIQUE (family_id, id);
ALTER TABLE feedback_tickets
    ADD CONSTRAINT uq_feedback_tickets_family_id UNIQUE (family_id, id);
ALTER TABLE storage_objects
    ADD CONSTRAINT uq_storage_objects_family_id UNIQUE (family_id, id);

-- care_records ---------------------------------------------------------------
ALTER TABLE care_records
    DROP CONSTRAINT care_records_baby_id_fkey,
    DROP CONSTRAINT care_records_creator_id_fkey,
    DROP CONSTRAINT care_records_ended_by_id_fkey,
    DROP CONSTRAINT care_records_updated_by_id_fkey,
    ADD CONSTRAINT fk_care_records_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id)
        ON DELETE CASCADE,
    ADD CONSTRAINT fk_care_records_creator_family
        FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id)
        ON DELETE RESTRICT,
    ADD CONSTRAINT fk_care_records_ended_by_family
        FOREIGN KEY (family_id, ended_by_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (ended_by_id),
    ADD CONSTRAINT fk_care_records_updated_by_family
        FOREIGN KEY (family_id, updated_by_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (updated_by_id);

-- vaccine_records ------------------------------------------------------------
ALTER TABLE vaccine_records
    DROP CONSTRAINT vaccine_records_baby_id_fkey,
    DROP CONSTRAINT vaccine_records_updated_by_id_fkey,
    ADD CONSTRAINT fk_vaccine_records_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id)
        ON DELETE CASCADE,
    ADD CONSTRAINT fk_vaccine_records_updated_by_family
        FOREIGN KEY (family_id, updated_by_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (updated_by_id);

-- invite_tokens --------------------------------------------------------------
ALTER TABLE invite_tokens
    DROP CONSTRAINT invite_tokens_member_id_fkey,
    DROP CONSTRAINT invite_tokens_created_by_id_fkey,
    ADD CONSTRAINT fk_invite_tokens_member_family
        FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id)
        ON DELETE CASCADE,
    ADD CONSTRAINT fk_invite_tokens_created_by_family
        FOREIGN KEY (family_id, created_by_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (created_by_id),
    ADD CONSTRAINT chk_invite_tokens_revoked
        CHECK (is_revoked = (revoked_at IS NOT NULL));

-- member_sessions ------------------------------------------------------------
ALTER TABLE member_sessions
    DROP CONSTRAINT member_sessions_member_id_fkey,
    ADD CONSTRAINT fk_member_sessions_member_family
        FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id)
        ON DELETE CASCADE;

-- password_reset_links -------------------------------------------------------
ALTER TABLE password_reset_links
    DROP CONSTRAINT password_reset_links_member_id_fkey,
    ADD CONSTRAINT fk_password_reset_links_member_family
        FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id)
        ON DELETE CASCADE,
    ADD CONSTRAINT chk_password_reset_links_used_at
        CHECK ((status = 'used') = (used_at IS NOT NULL));

-- family_custom_tags ---------------------------------------------------------
ALTER TABLE family_custom_tags
    DROP CONSTRAINT family_custom_tags_created_by_id_fkey,
    ADD CONSTRAINT fk_family_custom_tags_created_by_family
        FOREIGN KEY (family_id, created_by_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (created_by_id),
    ADD CONSTRAINT chk_family_custom_tags_not_preset
        CHECK (btrim(name) NOT IN ('随手记', '吐奶', '体温', '吃药', '情绪', '皮肤', '其他'));

-- feedback_tickets -----------------------------------------------------------
ALTER TABLE feedback_tickets
    DROP CONSTRAINT feedback_tickets_member_id_fkey,
    ADD CONSTRAINT fk_feedback_tickets_member_family
        FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (member_id);

-- babies.privacy_consent_member_id -------------------------------------------
ALTER TABLE babies
    DROP CONSTRAINT babies_privacy_consent_member_id_fkey,
    ADD CONSTRAINT fk_babies_privacy_consent_member_family
        FOREIGN KEY (family_id, privacy_consent_member_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (privacy_consent_member_id);

-- storage_objects.uploaded_by_member_id --------------------------------------
-- 家庭硬删除时 storage_objects 元数据随家庭级联删除；对象文件由异步任务清理。
-- 不能使用 ON DELETE SET NULL，否则 family_id 被置空会违反 chk_storage_objects_scope。
ALTER TABLE storage_objects
    DROP CONSTRAINT storage_objects_family_id_fkey,
    DROP CONSTRAINT storage_objects_uploaded_by_member_id_fkey,
    ADD CONSTRAINT fk_storage_objects_family
        FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_storage_objects_uploaded_by_family
        FOREIGN KEY (family_id, uploaded_by_member_id) REFERENCES members(family_id, id)
        ON DELETE SET NULL (uploaded_by_member_id),
    ADD CONSTRAINT chk_storage_objects_family_for_member
        CHECK (uploaded_by_member_id IS NULL OR family_id IS NOT NULL);

-- -----------------------------------------------------------------------------
-- 5. care_records 业务状态约束
-- -----------------------------------------------------------------------------
ALTER TABLE care_records
    ADD COLUMN detail_schema_version SMALLINT NOT NULL DEFAULT 1
        CHECK (detail_schema_version >= 1),
    ADD CONSTRAINT chk_care_records_category_subtype CHECK (
        (category = 'feeding'     AND sub_type IN ('formula', 'breast_direct', 'bottle', 'food')) OR
        (category = 'diaper'      AND sub_type IN ('dry', 'pee', 'poop', 'both')) OR
        (category = 'sleep'       AND sub_type IN ('nap', 'night_sleep')) OR
        (category = 'status_note' AND sub_type IN ('temp', 'med', 'spit_up', 'mood', 'skin', 'other'))
    ),
    ADD CONSTRAINT chk_care_records_sleep_state CHECK (
        (category <> 'sleep' AND status = 'completed' AND end_time IS NULL) OR
        (category = 'sleep' AND (
            (status = 'in_progress' AND end_time IS NULL) OR
            (status = 'completed'   AND end_time IS NOT NULL)
        ))
    );

-- 进行中睡眠超过 24h 无法用 CHECK 表达（随时间推移），由定时任务兜底；
-- 这里补一个创建时的上界，避免明显错误的未来/过旧记录。
ALTER TABLE care_records
    ADD CONSTRAINT chk_care_records_start_not_future
    CHECK (start_time <= clock_timestamp() + INTERVAL '5 minutes');

-- -----------------------------------------------------------------------------
-- 6. 疫苗：目录编码非空、名称唯一、剂次幂等、自定义疫苗 client_ref
-- -----------------------------------------------------------------------------
-- 历史 NULL code 先回填，保证 SET NOT NULL 在存量库也可执行
UPDATE vaccine_catalog
SET code = 'legacy_' || substr(replace(id::text, '-', ''), 1, 12)
WHERE code IS NULL;

ALTER TABLE vaccine_catalog ALTER COLUMN code SET NOT NULL;
ALTER TABLE vaccine_catalog
    ADD CONSTRAINT chk_vaccine_catalog_code_format
    CHECK (code ~ '^[a-z0-9_]{2,40}$');
-- 以 code 作为目录天然幂等键；name 允许同名不同厂家/不同编码，不额外做唯一约束。

ALTER TABLE vaccine_records
    ADD COLUMN client_ref VARCHAR(64);
CREATE UNIQUE INDEX uq_vaccine_records_catalog_dose
    ON vaccine_records(baby_id, catalog_id, dose_number)
    WHERE catalog_id IS NOT NULL AND is_deleted = FALSE;
CREATE UNIQUE INDEX uq_vaccine_records_client_ref
    ON vaccine_records(baby_id, client_ref)
    WHERE client_ref IS NOT NULL AND is_deleted = FALSE;

-- -----------------------------------------------------------------------------
-- 7. 自定义标签每家庭最多 20 个（锁家庭行做串行化）
-- -----------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION enforce_family_custom_tag_limit()
RETURNS TRIGGER AS $$
DECLARE
    cnt INT;
BEGIN
    PERFORM 1 FROM families WHERE id = NEW.family_id FOR UPDATE;
    SELECT count(*) INTO cnt
    FROM family_custom_tags
    WHERE family_id = NEW.family_id;
    IF cnt >= 20 THEN
        RAISE EXCEPTION 'family_custom_tags limit reached (max 20) for family %', NEW.family_id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_family_custom_tags_limit
    BEFORE INSERT ON family_custom_tags
    FOR EACH ROW EXECUTE FUNCTION enforce_family_custom_tag_limit();

-- -----------------------------------------------------------------------------
-- 8. 受控配置：连接池边界、单活配置、updated_at 触发器
-- -----------------------------------------------------------------------------
ALTER TABLE db_connection_configs
    ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT TRUE,
    ADD CONSTRAINT chk_db_connection_pool
        CHECK (pool_min >= 1 AND pool_max >= pool_min AND pool_max <= 1000);

-- 迁移前收敛历史多行，保证单活唯一索引可创建
UPDATE db_connection_configs
SET is_active = FALSE
WHERE is_active
  AND id <> (
      SELECT id FROM db_connection_configs WHERE is_active
      ORDER BY updated_at DESC NULLS LAST, id DESC LIMIT 1
  );
UPDATE storage_configs
SET is_active = FALSE
WHERE is_active
  AND id <> (
      SELECT id FROM storage_configs WHERE is_active
      ORDER BY updated_at DESC NULLS LAST, id DESC LIMIT 1
  );

CREATE UNIQUE INDEX uq_db_connection_configs_single_active
    ON db_connection_configs ((true)) WHERE is_active;
CREATE UNIQUE INDEX uq_storage_configs_single_active
    ON storage_configs ((true)) WHERE is_active;

CREATE TRIGGER trg_platform_settings_updated_at
    BEFORE UPDATE ON platform_settings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_storage_configs_updated_at
    BEFORE UPDATE ON storage_configs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER trg_db_connection_configs_updated_at
    BEFORE UPDATE ON db_connection_configs
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- -----------------------------------------------------------------------------
-- 9. 运维申请：禁止自批、时间线一致
-- -----------------------------------------------------------------------------
ALTER TABLE ops_requests
    ADD COLUMN approved_at TIMESTAMPTZ,
    ADD COLUMN completed_at TIMESTAMPTZ,
    ADD CONSTRAINT chk_ops_requests_no_self_approval
        CHECK (approved_by IS NULL OR approved_by <> requested_by),
    ADD CONSTRAINT chk_ops_requests_timeline CHECK (
        (status = 'pending'
            AND approved_by IS NULL AND approved_at IS NULL AND completed_at IS NULL) OR
        (status IN ('approved', 'rejected')
            AND approved_at IS NOT NULL AND completed_at IS NULL) OR
        (status = 'completed'
            AND completed_at IS NOT NULL)
    );

-- -----------------------------------------------------------------------------
-- 10. 宝宝生日不得晚于今天（按产品默认时区 Asia/Shanghai）
-- -----------------------------------------------------------------------------
ALTER TABLE babies
    ADD CONSTRAINT chk_babies_birthday_not_future
    CHECK (birthday <= ((now() AT TIME ZONE 'Asia/Shanghai')::date));

-- -----------------------------------------------------------------------------
-- 11. 增量同步索引补并列排序键
-- -----------------------------------------------------------------------------
DROP INDEX idx_care_records_sync;
CREATE INDEX idx_care_records_sync
    ON care_records(family_id, updated_at, id);

DROP INDEX idx_vaccine_records_sync;
CREATE INDEX idx_vaccine_records_sync
    ON vaccine_records(family_id, updated_at, id);

-- 反馈按家庭查询
CREATE INDEX idx_feedback_tickets_family_created
    ON feedback_tickets(family_id, created_at DESC);

COMMIT;
