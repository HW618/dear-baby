BEGIN;
DROP TABLE IF EXISTS app_releases;
DELETE FROM platform_settings
WHERE key = 'app_update.policy'
  AND value = '{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}'::jsonb;
COMMIT;
