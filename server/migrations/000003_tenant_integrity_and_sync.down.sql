-- =============================================================================
-- Rollback 000003_tenant_integrity_and_sync
-- =============================================================================

BEGIN;

-- 11. 同步索引
DROP INDEX IF EXISTS idx_feedback_tickets_family_created;
DROP INDEX IF EXISTS idx_vaccine_records_sync;
CREATE INDEX idx_vaccine_records_sync
    ON vaccine_records(family_id, updated_at ASC);
DROP INDEX IF EXISTS idx_care_records_sync;
CREATE INDEX idx_care_records_sync
    ON care_records(family_id, updated_at ASC);

-- 10. 生日约束
ALTER TABLE babies DROP CONSTRAINT IF EXISTS chk_babies_birthday_not_future;

-- 9. 运维申请
ALTER TABLE ops_requests
    DROP CONSTRAINT IF EXISTS chk_ops_requests_timeline,
    DROP CONSTRAINT IF EXISTS chk_ops_requests_no_self_approval,
    DROP COLUMN IF EXISTS completed_at,
    DROP COLUMN IF EXISTS approved_at;

-- 8. 受控配置
DROP TRIGGER IF EXISTS trg_db_connection_configs_updated_at ON db_connection_configs;
DROP TRIGGER IF EXISTS trg_storage_configs_updated_at ON storage_configs;
DROP TRIGGER IF EXISTS trg_platform_settings_updated_at ON platform_settings;
DROP INDEX IF EXISTS uq_storage_configs_single_active;
DROP INDEX IF EXISTS uq_db_connection_configs_single_active;
ALTER TABLE db_connection_configs
    DROP CONSTRAINT IF EXISTS chk_db_connection_pool,
    DROP COLUMN IF EXISTS is_active;

-- 7. 自定义标签
DROP TRIGGER IF EXISTS trg_family_custom_tags_limit ON family_custom_tags;
DROP FUNCTION IF EXISTS enforce_family_custom_tag_limit();

-- 6. 疫苗
DROP INDEX IF EXISTS uq_vaccine_records_client_ref;
DROP INDEX IF EXISTS uq_vaccine_records_catalog_dose;
ALTER TABLE vaccine_records DROP COLUMN IF EXISTS client_ref;
ALTER TABLE vaccine_catalog DROP CONSTRAINT IF EXISTS chk_vaccine_catalog_code_format;
ALTER TABLE vaccine_catalog ALTER COLUMN code DROP NOT NULL;

-- 5. care_records 约束
ALTER TABLE care_records
    DROP CONSTRAINT IF EXISTS chk_care_records_start_not_future,
    DROP CONSTRAINT IF EXISTS chk_care_records_sleep_state,
    DROP CONSTRAINT IF EXISTS chk_care_records_category_subtype,
    DROP COLUMN IF EXISTS detail_schema_version;

-- 4. 组合外键回退为单列外键
ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS chk_storage_objects_family_for_member,
    DROP CONSTRAINT IF EXISTS fk_storage_objects_uploaded_by_family,
    ADD CONSTRAINT storage_objects_uploaded_by_member_id_fkey
        FOREIGN KEY (uploaded_by_member_id) REFERENCES members(id) ON DELETE SET NULL;
ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS fk_storage_objects_family,
    ADD CONSTRAINT storage_objects_family_id_fkey
        FOREIGN KEY (family_id) REFERENCES families(id) ON DELETE SET NULL;

ALTER TABLE babies
    DROP CONSTRAINT IF EXISTS fk_babies_privacy_consent_member_family,
    ADD CONSTRAINT babies_privacy_consent_member_id_fkey
        FOREIGN KEY (privacy_consent_member_id) REFERENCES members(id) ON DELETE SET NULL;

ALTER TABLE feedback_tickets
    DROP CONSTRAINT IF EXISTS fk_feedback_tickets_member_family,
    ADD CONSTRAINT feedback_tickets_member_id_fkey
        FOREIGN KEY (member_id) REFERENCES members(id) ON DELETE SET NULL;

ALTER TABLE family_custom_tags
    DROP CONSTRAINT IF EXISTS chk_family_custom_tags_not_preset,
    DROP CONSTRAINT IF EXISTS fk_family_custom_tags_created_by_family,
    ADD CONSTRAINT family_custom_tags_created_by_id_fkey
        FOREIGN KEY (created_by_id) REFERENCES members(id) ON DELETE SET NULL;

ALTER TABLE password_reset_links
    DROP CONSTRAINT IF EXISTS chk_password_reset_links_used_at,
    DROP CONSTRAINT IF EXISTS fk_password_reset_links_member_family,
    ADD CONSTRAINT password_reset_links_member_id_fkey
        FOREIGN KEY (member_id) REFERENCES members(id) ON DELETE CASCADE;

ALTER TABLE member_sessions
    DROP CONSTRAINT IF EXISTS fk_member_sessions_member_family,
    ADD CONSTRAINT member_sessions_member_id_fkey
        FOREIGN KEY (member_id) REFERENCES members(id) ON DELETE CASCADE;

ALTER TABLE invite_tokens
    DROP CONSTRAINT IF EXISTS chk_invite_tokens_revoked,
    DROP CONSTRAINT IF EXISTS fk_invite_tokens_created_by_family,
    DROP CONSTRAINT IF EXISTS fk_invite_tokens_member_family,
    ADD CONSTRAINT invite_tokens_member_id_fkey
        FOREIGN KEY (member_id) REFERENCES members(id) ON DELETE CASCADE,
    ADD CONSTRAINT invite_tokens_created_by_id_fkey
        FOREIGN KEY (created_by_id) REFERENCES members(id) ON DELETE SET NULL;

ALTER TABLE vaccine_records
    DROP CONSTRAINT IF EXISTS fk_vaccine_records_updated_by_family,
    DROP CONSTRAINT IF EXISTS fk_vaccine_records_baby_family,
    ADD CONSTRAINT vaccine_records_baby_id_fkey
        FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
    ADD CONSTRAINT vaccine_records_updated_by_id_fkey
        FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL;

ALTER TABLE care_records
    DROP CONSTRAINT IF EXISTS fk_care_records_updated_by_family,
    DROP CONSTRAINT IF EXISTS fk_care_records_ended_by_family,
    DROP CONSTRAINT IF EXISTS fk_care_records_creator_family,
    DROP CONSTRAINT IF EXISTS fk_care_records_baby_family,
    ADD CONSTRAINT care_records_baby_id_fkey
        FOREIGN KEY (baby_id) REFERENCES babies(id) ON DELETE CASCADE,
    ADD CONSTRAINT care_records_creator_id_fkey
        FOREIGN KEY (creator_id) REFERENCES members(id) ON DELETE RESTRICT,
    ADD CONSTRAINT care_records_ended_by_id_fkey
        FOREIGN KEY (ended_by_id) REFERENCES members(id) ON DELETE SET NULL,
    ADD CONSTRAINT care_records_updated_by_id_fkey
        FOREIGN KEY (updated_by_id) REFERENCES members(id) ON DELETE SET NULL;

ALTER TABLE storage_objects DROP CONSTRAINT IF EXISTS uq_storage_objects_family_id;
ALTER TABLE feedback_tickets DROP CONSTRAINT IF EXISTS uq_feedback_tickets_family_id;
ALTER TABLE babies DROP CONSTRAINT IF EXISTS uq_babies_family_id;
ALTER TABLE members DROP CONSTRAINT IF EXISTS uq_members_family_id;

-- 3. 版本号
DROP TRIGGER trg_care_records_updated_at ON care_records;
CREATE TRIGGER trg_care_records_updated_at
    BEFORE UPDATE ON care_records
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
DROP TRIGGER trg_babies_updated_at ON babies;
CREATE TRIGGER trg_babies_updated_at
    BEFORE UPDATE ON babies
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
DROP TRIGGER trg_members_updated_at ON members;
CREATE TRIGGER trg_members_updated_at
    BEFORE UPDATE ON members
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE care_records DROP COLUMN IF EXISTS version;
ALTER TABLE babies DROP COLUMN IF EXISTS version;
ALTER TABLE members DROP COLUMN IF EXISTS version;

-- 2. 家庭生命周期
DROP INDEX IF EXISTS uq_admin_users_email_lower;
ALTER TABLE admin_users ADD CONSTRAINT admin_users_email_key UNIQUE (email);
DROP INDEX IF EXISTS uq_families_super_admin_email_lower;
ALTER TABLE families ADD CONSTRAINT families_super_admin_email_key UNIQUE (super_admin_email);
ALTER TABLE families DROP CONSTRAINT IF EXISTS chk_families_disabled_at;
ALTER TABLE members DROP CONSTRAINT IF EXISTS chk_members_active_disabled;
ALTER TABLE care_records DROP CONSTRAINT IF EXISTS chk_care_records_deleted_at;
ALTER TABLE storage_objects DROP CONSTRAINT IF EXISTS chk_storage_objects_deleted_at;
ALTER TABLE families ADD COLUMN archived_at TIMESTAMPTZ;
ALTER TABLE families ADD COLUMN deleted_at TIMESTAMPTZ;
DROP INDEX IF EXISTS idx_families_status_active;
CREATE INDEX idx_families_status_active
    ON families(status, last_active_at DESC)
    WHERE deleted_at IS NULL;

-- 1. 时间函数
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP FUNCTION IF EXISTS bump_version_updated_at();

COMMIT;
