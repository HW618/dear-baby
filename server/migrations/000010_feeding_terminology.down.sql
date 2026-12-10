-- =============================================================================
-- Rollback 000010_feeding_terminology
-- 仅当内容仍为本次写入的默认文案时回滚，避免覆盖后台自定义。
-- =============================================================================

BEGIN;

UPDATE platform_settings
SET value = to_jsonb('为家人设计的极简私密育儿记录：喂奶、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。'::text)
WHERE key = 'site.hero_subtitle'
  AND value = to_jsonb('为家人设计的极简私密育儿记录：喂养、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。'::text);

UPDATE vaccine_catalog
SET note = '口服疫苗，注意与喂奶间隔'
WHERE code = 'rotavirus'
  AND note = '口服疫苗，注意与喂养间隔';

COMMIT;
