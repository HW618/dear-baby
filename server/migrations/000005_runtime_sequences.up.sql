-- =============================================================================
-- 000005 Runtime Sequences for Feistel 6-digit family codes & human-readable numbers
-- =============================================================================

BEGIN;

CREATE SEQUENCE IF NOT EXISTS family_code_seq AS BIGINT START WITH 1 INCREMENT BY 1 MINVALUE 1;
CREATE SEQUENCE IF NOT EXISTS feedback_ticket_no_seq AS BIGINT START WITH 1 INCREMENT BY 1 MINVALUE 1;
CREATE SEQUENCE IF NOT EXISTS reg_invite_no_seq AS BIGINT START WITH 1 INCREMENT BY 1 MINVALUE 1;
CREATE SEQUENCE IF NOT EXISTS pwd_reset_no_seq AS BIGINT START WITH 1 INCREMENT BY 1 MINVALUE 1;

COMMIT;
