-- =============================================================================
-- Rollback 000005_runtime_sequences
-- =============================================================================

BEGIN;

DROP SEQUENCE IF EXISTS pwd_reset_no_seq;
DROP SEQUENCE IF EXISTS reg_invite_no_seq;
DROP SEQUENCE IF EXISTS feedback_ticket_no_seq;
DROP SEQUENCE IF EXISTS family_code_seq;

COMMIT;
