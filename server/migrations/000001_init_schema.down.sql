-- =============================================================================
-- Rollback 000001_init_schema
-- =============================================================================

BEGIN;

DROP TABLE IF EXISTS audit_logs CASCADE;
DROP TABLE IF EXISTS messaging_logs CASCADE;
DROP TABLE IF EXISTS ops_requests CASCADE;
DROP TABLE IF EXISTS db_backups CASCADE;
DROP TABLE IF EXISTS db_connection_configs CASCADE;
DROP TABLE IF EXISTS storage_configs CASCADE;
DROP TABLE IF EXISTS platform_settings CASCADE;
DROP TABLE IF EXISTS storage_objects CASCADE;
DROP TABLE IF EXISTS feedback_replies CASCADE;
DROP TABLE IF EXISTS feedback_tickets CASCADE;
DROP TABLE IF EXISTS vaccine_records CASCADE;
DROP TABLE IF EXISTS vaccine_catalog CASCADE;
DROP TABLE IF EXISTS care_records CASCADE;
DROP TABLE IF EXISTS babies CASCADE;
DROP TABLE IF EXISTS family_custom_tags CASCADE;
DROP TABLE IF EXISTS password_reset_links CASCADE;
DROP TABLE IF EXISTS invite_tokens CASCADE;
DROP TABLE IF EXISTS member_sessions CASCADE;
DROP TABLE IF EXISTS members CASCADE;
DROP TABLE IF EXISTS registration_invite_redemptions CASCADE;
DROP TABLE IF EXISTS families CASCADE;
DROP TABLE IF EXISTS registration_invites CASCADE;
DROP TABLE IF EXISTS admin_sessions CASCADE;
DROP TABLE IF EXISTS admin_users CASCADE;

DROP FUNCTION IF EXISTS set_updated_at() CASCADE;

COMMIT;
