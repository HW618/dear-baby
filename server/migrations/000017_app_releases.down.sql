BEGIN;
DROP TABLE IF EXISTS app_releases;
DELETE FROM platform_settings WHERE key = 'app_update.policy';
COMMIT;
