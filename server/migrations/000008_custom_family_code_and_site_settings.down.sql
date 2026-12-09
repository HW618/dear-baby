-- =============================================================================
-- Rollback 000008 Custom Family Code & Public Homepage / Dynamic Admin Path Settings
-- =============================================================================

BEGIN;

-- Refuse a destructive rollback while custom (non 6-digit numeric) family codes
-- exist: narrowing to CHAR(6) would truncate them and then fail the old check.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM families WHERE family_code !~ '^[1-9][0-9]{5}$') THEN
        RAISE EXCEPTION 'cannot rollback 000008: custom family codes exist; convert them to 6-digit numeric codes first';
    END IF;
END $$;

DELETE FROM platform_settings
WHERE key IN (
    'site.admin_path',
    'site.brand_title',
    'site.hero_subtitle',
    'site.ios_download_url',
    'site.android_download_url',
    'site.app_version',
    'site.release_notes',
    'site.wechat_miniapp_tip',
    'site.icp_record',
    'site.police_record',
    'site.contact_email'
);

DROP INDEX IF EXISTS uq_families_family_code_lower;

ALTER TABLE families
    DROP CONSTRAINT IF EXISTS families_family_code_check;

ALTER TABLE families
    ALTER COLUMN family_code TYPE CHAR(6);

ALTER TABLE families
    ADD CONSTRAINT families_family_code_check
    CHECK (family_code ~ '^[1-9][0-9]{5}$');

COMMENT ON COLUMN families.family_code IS '6位全局唯一数字家庭ID（100000-999999，由Feistel混淆序列生成）';

COMMIT;
