-- =============================================================================
-- Rollback 000002_seed_defaults
-- =============================================================================

BEGIN;

DELETE FROM platform_settings
WHERE key IN (
    'registration.open',
    'registration.closed_tip',
    'registration.keep_issued_invites',
    'registration.keep_join_entry',
    'registration.email_verify_enabled',
    'registration.sms_verify_enabled',
    'messaging.smtp_config',
    'messaging.sms_config',
    'audit.disabled_family_retention_days',
    'admin.notification_prefs'
);

DELETE FROM vaccine_catalog
WHERE code IN (
    'hepb', 'bcg', 'ipv', 'opv', 'dtap', 'dt', 'mmr', 'je_l',
    'mena', 'menac', 'hepa_l', 'varicella', 'pcv13', 'rotavirus', 'ev71', 'flu'
);

COMMIT;
