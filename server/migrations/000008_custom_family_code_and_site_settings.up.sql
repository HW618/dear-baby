-- =============================================================================
-- 000008 Custom Family Code & Public Homepage / Dynamic Admin Path Settings
-- =============================================================================

BEGIN;

-- 1. Expand families.family_code to 6~20 chars (alphanumeric + underscore, >=1 alphanumeric, lowercase normalized)
ALTER TABLE families
    DROP CONSTRAINT IF EXISTS families_family_code_check;

ALTER TABLE families
    ALTER COLUMN family_code TYPE VARCHAR(20) USING BTRIM(LOWER(family_code));

UPDATE families
SET family_code = BTRIM(LOWER(family_code))
WHERE family_code <> BTRIM(LOWER(family_code));

ALTER TABLE families
    ADD CONSTRAINT families_family_code_check
    CHECK (family_code ~ '^[a-z0-9_]{6,20}$' AND family_code ~ '[a-z0-9]');

CREATE UNIQUE INDEX IF NOT EXISTS uq_families_family_code_lower
    ON families (LOWER(family_code));

COMMENT ON COLUMN families.family_code IS '6~20位全局唯一自定义家庭ID（字母、数字、下划线组合，至少含1位字母或数字，小写归一存储）';

-- 2. Seed site.* & dynamic admin_path defaults in platform_settings
INSERT INTO platform_settings (key, value, description) VALUES
    ('site.admin_path', '"/admin"'::jsonb, '自定义管理后台入口路径（默认 /admin）'),
    ('site.brand_title', '"亲亲宝贝"'::jsonb, '官网首页品牌标题'),
    ('site.hero_subtitle', '"为家人设计的极简私密育儿记录：喂奶、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。"'::jsonb, '官网首页主视觉副标题'),
    ('site.ios_download_url', '""'::jsonb, 'iOS App Store 或 TestFlight 下载链接'),
    ('site.android_download_url', '""'::jsonb, 'Android APK 或应用商店下载链接'),
    ('site.app_version', '"v1.0.0"'::jsonb, '官网展示的客户端当前版本号'),
    ('site.release_notes', '"支持单手速记、跨夜睡眠计时、身高体重趋势与一键生成就医报告。"'::jsonb, '官网展示的客户端更新摘要'),
    ('site.wechat_miniapp_tip', '"微信小程序端同步开发中，现可直接使用 iOS / Android 客户端。"'::jsonb, '官网小程序入口提示文案'),
    ('site.icp_record', '""'::jsonb, '网站 ICP 备案号（留空则首页不展示）'),
    ('site.police_record', '""'::jsonb, '公安网备号（留空则首页不展示）'),
    ('site.contact_email', '""'::jsonb, '官网底部联系邮箱（留空则不展示）')
ON CONFLICT (key) DO NOTHING;

COMMIT;
