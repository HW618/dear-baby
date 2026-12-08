-- =============================================================================
-- 亲亲宝贝 (Qinqin Baby / dear-baby) PostgreSQL 16.2 Initial Schema
-- Based on PRD v3.0 & ARCHITECTURE.md
-- =============================================================================

BEGIN;

-- -----------------------------------------------------------------------------
-- Helper trigger for automatic updated_at maintenance
-- -----------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- =============================================================================
-- 1. Platform Admin & Access Governance (v3.0)
-- =============================================================================

CREATE TABLE admin_users (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                VARCHAR(20)  NOT NULL,
    email               VARCHAR(255) NOT NULL UNIQUE,
    role                VARCHAR(24)  NOT NULL
                        CHECK (role IN ('platform_super', 'ops', 'support')),
    password_hash       TEXT         NOT NULL,
    twofa_enabled       BOOLEAN      NOT NULL DEFAULT FALSE,
    twofa_secret_enc    TEXT,
    force_twofa_setup   BOOLEAN      NOT NULL DEFAULT TRUE,
    status              VARCHAR(20)  NOT NULL DEFAULT 'active'
                        CHECK (status IN ('active', 'disabled')),
    token_version       BIGINT       NOT NULL DEFAULT 1,
    last_login_at       TIMESTAMPTZ,
    last_login_ip       INET,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE admin_users IS '管理后台平台员工账号（平台超级管理员 / 运维 / 客服）';

CREATE TRIGGER trg_admin_users_updated_at
    BEFORE UPDATE ON admin_users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE admin_sessions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_user_id       UUID         NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    refresh_token_hash  CHAR(64)     NOT NULL UNIQUE,
    user_agent          VARCHAR(255),
    ip_address          INET,
    expires_at          TIMESTAMPTZ  NOT NULL,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_admin_sessions_active
    ON admin_sessions(admin_user_id)
    WHERE revoked_at IS NULL;

CREATE TABLE registration_invites (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    invite_no       VARCHAR(20)  NOT NULL UNIQUE,
    code            VARCHAR(24)  NOT NULL UNIQUE,
    note            VARCHAR(60)  NOT NULL,
    max_uses        SMALLINT     NOT NULL DEFAULT 1
                    CHECK (max_uses BETWEEN 1 AND 20),
    used_count      SMALLINT     NOT NULL DEFAULT 0
                    CHECK (used_count >= 0 AND used_count <= max_uses),
    expires_at      TIMESTAMPTZ  NOT NULL,
    state           VARCHAR(20)  NOT NULL DEFAULT 'active'
                    CHECK (state IN ('active', 'revoked')),
    created_by      UUID         NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
    revoked_by      UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    revoked_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE registration_invites IS '平台级注册邀请（用于创建新家庭，最多20次，不可追溯改次或减有效期）';

CREATE INDEX idx_registration_invites_state_expires
    ON registration_invites(state, expires_at DESC);

CREATE TRIGGER trg_registration_invites_updated_at
    BEFORE UPDATE ON registration_invites
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- =============================================================================
-- 2. Family, Member, Session & Invite Domain (V1.0)
-- =============================================================================

CREATE TABLE families (
    id                          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_code                 CHAR(6)      NOT NULL UNIQUE
                                CHECK (family_code ~ '^[1-9][0-9]{5}$'),
    name                        VARCHAR(40)  NOT NULL,
    super_admin_email           VARCHAR(255) NOT NULL UNIQUE,
    status                      VARCHAR(20)  NOT NULL DEFAULT 'active'
                                CHECK (status IN ('active', 'attention', 'disabled')),
    allow_mutual_edit           BOOLEAN      NOT NULL DEFAULT FALSE,
    city                        VARCHAR(40),
    registered_via_invite_id    UUID         REFERENCES registration_invites(id) ON DELETE SET NULL,
    disabled_at                 TIMESTAMPTZ,
    archived_at                 TIMESTAMPTZ,
    last_active_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    created_at                  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at                  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deleted_at                  TIMESTAMPTZ
);

COMMENT ON TABLE families IS '家庭空间主表（V1.0 全部按免费用户处理，不加套餐字段）';
COMMENT ON COLUMN families.family_code IS '6位全局唯一数字家庭ID（100000-999999，由Feistel混淆序列生成）';
COMMENT ON COLUMN families.allow_mutual_edit IS '协同记录者是否允许互改他人记录（默认FALSE仅改本人）';

CREATE INDEX idx_families_status_active
    ON families(status, last_active_at DESC)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_families_updated_at
    BEFORE UPDATE ON families
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE registration_invite_redemptions (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    invite_id       UUID         NOT NULL REFERENCES registration_invites(id) ON DELETE CASCADE,
    family_id       UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    redeemed_ip     INET,
    redeemed_at     TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (invite_id, family_id)
);

CREATE TABLE members (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id               UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    username                VARCHAR(12)  NOT NULL
                            CHECK (char_length(btrim(username)) BETWEEN 2 AND 12),
    role                    VARCHAR(20)  NOT NULL
                            CHECK (role IN ('super_admin', 'admin', 'editor', 'viewer')),
    password_hash           TEXT         NOT NULL,
    must_change_password    BOOLEAN      NOT NULL DEFAULT FALSE,
    is_active               BOOLEAN      NOT NULL DEFAULT TRUE,
    tone                    VARCHAR(16)  NOT NULL DEFAULT 'coral'
                            CHECK (tone IN ('coral', 'blue', 'sage', 'amber', 'muted')),
    token_version           BIGINT       NOT NULL DEFAULT 1,
    last_active_at          TIMESTAMPTZ,
    disabled_at             TIMESTAMPTZ,
    created_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    UNIQUE (family_id, username)
);

COMMENT ON TABLE members IS '家庭成员表（V1 支持预设称呼及 2-12 字自定义称呼，家庭内唯一，不可修改已有身份）';
COMMENT ON COLUMN members.last_active_at IS 'NULL 表示未登录过（pending）';
COMMENT ON COLUMN members.token_version IS '停用/改密/重置时自增，配合 Redis 黑名单立即吊销全部设备登录态';

CREATE INDEX idx_members_family_active
    ON members(family_id, is_active);

CREATE TRIGGER trg_members_updated_at
    BEFORE UPDATE ON members
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE member_sessions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    member_id           UUID         NOT NULL REFERENCES members(id) ON DELETE CASCADE,
    family_id           UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    refresh_token_hash  CHAR(64)     NOT NULL UNIQUE,
    device_name         VARCHAR(80),
    platform            VARCHAR(20)  NOT NULL DEFAULT 'ios'
                        CHECK (platform IN ('ios', 'android', 'web')),
    ip_address          INET,
    last_seen_at        TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    expires_at          TIMESTAMPTZ  NOT NULL,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE member_sessions IS '家庭成员多端并发登录会话（互不踢出，停用/密码重置时全量吊销）';

CREATE INDEX idx_member_sessions_active
    ON member_sessions(member_id)
    WHERE revoked_at IS NULL;

CREATE TABLE invite_tokens (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash          CHAR(64)     NOT NULL UNIQUE,
    token_preview       VARCHAR(24)  NOT NULL,
    family_id           UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    member_id           UUID         NOT NULL REFERENCES members(id) ON DELETE CASCADE,
    created_by_id       UUID         REFERENCES members(id) ON DELETE SET NULL,
    expires_at          TIMESTAMPTZ  NOT NULL,
    used_at             TIMESTAMPTZ,
    is_revoked          BOOLEAN      NOT NULL DEFAULT FALSE,
    revoked_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE invite_tokens IS '家庭成员一次性加密邀请链接/口令（72h有效，严格一次性原子消费）';

CREATE INDEX idx_invite_tokens_family_created
    ON invite_tokens(family_id, created_at DESC);
CREATE INDEX idx_invite_tokens_member
    ON invite_tokens(member_id)
    WHERE used_at IS NULL AND is_revoked = FALSE;

CREATE TABLE password_reset_links (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reset_no            VARCHAR(20)  NOT NULL UNIQUE,
    family_id           UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    member_id           UUID         NOT NULL REFERENCES members(id) ON DELETE CASCADE,
    temp_password_hash  TEXT         NOT NULL,
    token_hash          CHAR(64)     NOT NULL UNIQUE,
    view_count          SMALLINT     NOT NULL DEFAULT 0
                        CHECK (view_count >= 0 AND view_count <= 3),
    expires_at          TIMESTAMPTZ  NOT NULL,
    reason              VARCHAR(40)  NOT NULL
                        CHECK (reason IN ('forgot_password', 'phone_or_email_changed', 'suspected_compromise', 'other')),
    reason_detail       VARCHAR(200),
    status              VARCHAR(20)  NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending', 'used', 'expired', 'revoked')),
    used_at             TIMESTAMPTZ,
    created_by          UUID         NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE password_reset_links IS '后台为家庭超级管理员生成的临时密码与24h一次性重置链接（最多查看3次）';

CREATE INDEX idx_password_reset_links_family
    ON password_reset_links(family_id, created_at DESC);

CREATE TABLE family_custom_tags (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id       UUID        NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    name            VARCHAR(8)  NOT NULL
                    CHECK (char_length(btrim(name)) BETWEEN 1 AND 8),
    created_by_id   UUID        REFERENCES members(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (family_id, name)
);

COMMENT ON TABLE family_custom_tags IS '全家共用自定义标签（最长8字，每家庭最多20个，不得与7个预设标签重名）';

-- =============================================================================
-- 3. Baby Profile & Care Records Domain (V1.0)
-- =============================================================================

CREATE TABLE babies (
    id                          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id                   UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    nickname                    VARCHAR(12)  NOT NULL,
    full_name                   VARCHAR(20),
    avatar_object_key           TEXT,
    avatar_url                  TEXT,
    gender                      VARCHAR(16)  NOT NULL DEFAULT 'unknown'
                                CHECK (gender IN ('boy', 'girl', 'unknown')),
    birthday                    DATE         NOT NULL,
    expected_birthday           DATE,
    blood_type                  VARCHAR(16),
    allergies                   VARCHAR(120),
    birth_weight_kg             NUMERIC(4,2),
    birth_length_cm             NUMERIC(4,1),
    feeding_mode                VARCHAR(32)
                                CHECK (feeding_mode IS NULL OR feeding_mode IN ('mixed', 'breast', 'formula', 'solid_milk')),
    note                        VARCHAR(200),
    privacy_consent_at          TIMESTAMPTZ  NOT NULL,
    privacy_consent_member_id   UUID         REFERENCES members(id) ON DELETE SET NULL,
    created_at                  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at                  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE babies IS '宝宝档案表（V1.0单宝宝，已按多宝宝表结构预留 baby_id）';

CREATE INDEX idx_babies_family ON babies(family_id);

CREATE TRIGGER trg_babies_updated_at
    BEFORE UPDATE ON babies
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE care_records (
    id              UUID PRIMARY KEY,
    family_id       UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id         UUID         NOT NULL REFERENCES babies(id) ON DELETE CASCADE,
    creator_id      UUID         NOT NULL REFERENCES members(id) ON DELETE RESTRICT,
    ended_by_id     UUID         REFERENCES members(id) ON DELETE SET NULL,
    updated_by_id   UUID         REFERENCES members(id) ON DELETE SET NULL,
    category        VARCHAR(20)  NOT NULL
                    CHECK (category IN ('feeding', 'diaper', 'sleep', 'status_note')),
    sub_type        VARCHAR(32)  NOT NULL
                    CHECK (sub_type IN (
                        'formula', 'breast_direct', 'bottle', 'food',
                        'dry', 'pee', 'poop', 'both',
                        'nap', 'night_sleep',
                        'temp', 'med', 'spit_up', 'mood', 'skin', 'other'
                    )),
    start_time      TIMESTAMPTZ  NOT NULL,
    end_time        TIMESTAMPTZ,
    status          VARCHAR(20)  NOT NULL DEFAULT 'completed'
                    CHECK (status IN ('completed', 'in_progress')),
    detail_payload  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    note            VARCHAR(500),
    tags            TEXT[]       NOT NULL DEFAULT '{}'
                    CHECK (cardinality(tags) <= 3),
    is_backfill     BOOLEAN      NOT NULL DEFAULT FALSE,
    source          VARCHAR(20)  NOT NULL DEFAULT 'manual'
                    CHECK (source IN ('manual', 'voice_v11')),
    is_deleted      BOOLEAN      NOT NULL DEFAULT FALSE,
    deleted_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_care_records_time_order
        CHECK (end_time IS NULL OR end_time >= start_time),
    CONSTRAINT chk_care_records_sleep_max_24h
        CHECK (
            category <> 'sleep'
            OR end_time IS NULL
            OR end_time - start_time <= INTERVAL '24 hours'
        )
);

COMMENT ON TABLE care_records IS '喂养/尿布/睡眠/日常状况核心记录表（客户端UUID幂等主键 + 墓碑增量同步）';
COMMENT ON COLUMN care_records.end_time IS '睡眠结束时间；跨夜睡眠整段归属到 end_time 所在日历日';

-- 核心查询与同步索引
CREATE INDEX idx_care_records_sync
    ON care_records(family_id, updated_at ASC);
CREATE INDEX idx_care_records_timeline
    ON care_records(baby_id, start_time DESC)
    WHERE is_deleted = FALSE;
CREATE INDEX idx_care_records_sleep_end
    ON care_records(baby_id, end_time DESC)
    WHERE category = 'sleep' AND is_deleted = FALSE;
CREATE INDEX idx_care_records_dedup
    ON care_records(baby_id, category, start_time DESC)
    WHERE is_deleted = FALSE;
CREATE INDEX idx_care_records_payload_gin
    ON care_records USING GIN (detail_payload);
CREATE INDEX idx_care_records_tags_gin
    ON care_records USING GIN (tags);

-- 全家庭同一宝宝同一时刻最多一条进行中的实时睡眠
CREATE UNIQUE INDEX uq_care_records_one_active_sleep
    ON care_records(baby_id)
    WHERE category = 'sleep' AND status = 'in_progress' AND is_deleted = FALSE;

CREATE TRIGGER trg_care_records_updated_at
    BEFORE UPDATE ON care_records
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- =============================================================================
-- 4. Vaccine Catalog & Individual Records Domain
-- =============================================================================

CREATE TABLE vaccine_catalog (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code                    VARCHAR(40)  UNIQUE,
    name                    VARCHAR(40)  NOT NULL,
    is_free                 BOOLEAN      NOT NULL DEFAULT TRUE,
    total_doses             SMALLINT     NOT NULL CHECK (total_doses BETWEEN 1 AND 12),
    recommended_age_desc    VARCHAR(40)  NOT NULL,
    dose_schedule_months    JSONB        NOT NULL DEFAULT '[]'::jsonb,
    applicable_population   VARCHAR(40)  NOT NULL DEFAULT '全部儿童',
    is_enabled              BOOLEAN      NOT NULL DEFAULT TRUE,
    note                    VARCHAR(120),
    special_reminder        TEXT,
    sort_order              INT          NOT NULL DEFAULT 100,
    created_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE vaccine_catalog IS '0~6岁标准疫苗目录（后台疫苗库维护；V1 注意事项主要为内置标准文案）';

CREATE TRIGGER trg_vaccine_catalog_updated_at
    BEFORE UPDATE ON vaccine_catalog
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE vaccine_records (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id       UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id         UUID         NOT NULL REFERENCES babies(id) ON DELETE CASCADE,
    catalog_id      UUID         REFERENCES vaccine_catalog(id) ON DELETE SET NULL,
    vaccine_name    VARCHAR(40)  NOT NULL,
    is_free         BOOLEAN      NOT NULL DEFAULT TRUE,
    dose_number     SMALLINT     NOT NULL CHECK (dose_number >= 1),
    total_doses     SMALLINT     NOT NULL CHECK (total_doses >= dose_number AND total_doses <= 12),
    is_custom       BOOLEAN      NOT NULL DEFAULT FALSE,
    status          VARCHAR(20)  NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'scheduled', 'completed', 'skipped')),
    scheduled_date  DATE         NOT NULL,
    actual_date     DATE,
    clinic_name     VARCHAR(80),
    batch_number    VARCHAR(64),
    reaction_note   VARCHAR(255),
    detail_payload  JSONB        NOT NULL DEFAULT '{}'::jsonb,
    updated_by_id   UUID         REFERENCES members(id) ON DELETE SET NULL,
    is_deleted      BOOLEAN      NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE vaccine_records IS '宝宝疫苗接种计划与登记记录（overdue 由 pending 且 scheduled_date < 当日动态计算）';

CREATE INDEX idx_vaccine_records_baby
    ON vaccine_records(baby_id, scheduled_date ASC)
    WHERE is_deleted = FALSE;
CREATE INDEX idx_vaccine_records_sync
    ON vaccine_records(family_id, updated_at ASC);

CREATE TRIGGER trg_vaccine_records_updated_at
    BEFORE UPDATE ON vaccine_records
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- =============================================================================
-- 5. Feedback, Storage Governance, Infrastructure & Audit Domain
-- =============================================================================

CREATE TABLE feedback_tickets (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_no               VARCHAR(20)  NOT NULL UNIQUE,
    family_id               UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    member_id               UUID         REFERENCES members(id) ON DELETE SET NULL,
    contact_name            VARCHAR(40),
    category                VARCHAR(24)  NOT NULL
                            CHECK (category IN (
                                'record_bug', 'feature_request', 'usage_question',
                                'vaccine_reminder', 'data_export', 'account_issue', 'other'
                            )),
    content                 TEXT         NOT NULL,
    screenshot_object_keys  TEXT[]       NOT NULL DEFAULT '{}',
    status                  VARCHAR(20)  NOT NULL DEFAULT 'pending'
                            CHECK (status IN ('pending', 'in_progress', 'resolved')),
    internal_note           TEXT,
    created_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_feedback_tickets_status
    ON feedback_tickets(status, created_at DESC);

CREATE TRIGGER trg_feedback_tickets_updated_at
    BEFORE UPDATE ON feedback_tickets
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE feedback_replies (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id       UUID         NOT NULL REFERENCES feedback_tickets(id) ON DELETE CASCADE,
    admin_user_id   UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    author_label    VARCHAR(40)  NOT NULL,
    content         TEXT         NOT NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_feedback_replies_ticket
    ON feedback_replies(ticket_id, created_at ASC);

CREATE TABLE storage_objects (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id               UUID         REFERENCES families(id) ON DELETE SET NULL,
    object_key              TEXT         NOT NULL UNIQUE,
    bucket                  VARCHAR(120) NOT NULL,
    purpose                 VARCHAR(32)  NOT NULL
                            CHECK (purpose IN ('baby_avatar', 'medical_export', 'feedback_screenshot', 'db_backup')),
    content_type            VARCHAR(64)  NOT NULL,
    size_bytes              BIGINT       NOT NULL CHECK (size_bytes >= 0),
    ref_entity_type         VARCHAR(32),
    ref_entity_id           UUID,
    status                  VARCHAR(20)  NOT NULL DEFAULT 'active'
                            CHECK (status IN ('active', 'orphan', 'deleted')),
    uploaded_by_member_id   UUID         REFERENCES members(id) ON DELETE SET NULL,
    created_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deleted_at              TIMESTAMPTZ
);

COMMENT ON TABLE storage_objects IS '对象存储元数据与孤儿文件扫描清单（后台不提供文件内容预览）';

CREATE INDEX idx_storage_objects_status
    ON storage_objects(status, purpose);
CREATE INDEX idx_storage_objects_family
    ON storage_objects(family_id)
    WHERE status = 'active';

CREATE TABLE platform_settings (
    key             VARCHAR(80)  PRIMARY KEY,
    value           JSONB        NOT NULL,
    description     VARCHAR(200),
    updated_by      UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE platform_settings IS '平台配置键值表（开放注册开关、验证开关、邮件/短信非密钥配置、留存策略等）';

CREATE TABLE storage_configs (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    vendor                  VARCHAR(32)  NOT NULL DEFAULT 's3_minio'
                            CHECK (vendor IN ('s3_minio', 'aliyun_oss', 'tencent_cos')),
    bucket                  VARCHAR(120) NOT NULL,
    endpoint                VARCHAR(255) NOT NULL,
    region                  VARCHAR(64)  NOT NULL,
    cdn_domain              VARCHAR(255),
    signed_url_ttl_minutes  INT          NOT NULL DEFAULT 15,
    max_file_mb             SMALLINT     NOT NULL DEFAULT 5,
    allowed_types           VARCHAR(120) NOT NULL DEFAULT 'JPG / PNG / WebP',
    secret_ref              VARCHAR(120) NOT NULL,
    is_active               BOOLEAN      NOT NULL DEFAULT TRUE,
    last_test_status        VARCHAR(20),
    last_tested_at          TIMESTAMPTZ,
    updated_by              UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE storage_configs IS '对象存储受控配置（密钥通过 secret_ref 引用外部密钥管理，永不回显）';

CREATE TABLE db_connection_configs (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    engine                  VARCHAR(32)  NOT NULL DEFAULT 'postgresql'
                            CHECK (engine = 'postgresql'),
    engine_version          VARCHAR(20)  NOT NULL DEFAULT '16.2',
    host                    VARCHAR(255) NOT NULL,
    port                    INT          NOT NULL DEFAULT 5432 CHECK (port BETWEEN 1 AND 65535),
    db_name                 VARCHAR(80)  NOT NULL,
    db_user                 VARCHAR(80)  NOT NULL,
    pool_min                INT          NOT NULL DEFAULT 20,
    pool_max                INT          NOT NULL DEFAULT 100,
    secret_ref              VARCHAR(120) NOT NULL,
    pending_restart         BOOLEAN      NOT NULL DEFAULT FALSE,
    last_test_status        VARCHAR(20),
    last_test_latency_ms    INT,
    last_tested_at          TIMESTAMPTZ,
    updated_by              UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    updated_at              TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE db_connection_configs IS '数据库受控连接配置（不支持在线切换数据库类型，修改后标记待重启）';

CREATE TABLE db_backups (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    backup_type     VARCHAR(20)  NOT NULL CHECK (backup_type IN ('full', 'manual')),
    object_key      TEXT         NOT NULL,
    size_bytes      BIGINT       NOT NULL DEFAULT 0,
    duration_ms     INT          NOT NULL DEFAULT 0,
    status          VARCHAR(20)  NOT NULL
                    CHECK (status IN ('running', 'success', 'failed_retried', 'failed')),
    started_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    completed_at    TIMESTAMPTZ
);

CREATE TABLE ops_requests (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    request_type    VARCHAR(32)  NOT NULL
                    CHECK (request_type IN ('service_restart', 'backup_download', 'family_export', 'manual_backup')),
    target_id       VARCHAR(80),
    reason          TEXT         NOT NULL,
    status          VARCHAR(20)  NOT NULL DEFAULT 'pending'
                    CHECK (status IN ('pending', 'approved', 'rejected', 'completed')),
    requested_by    UUID         NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
    approved_by     UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE TRIGGER trg_ops_requests_updated_at
    BEFORE UPDATE ON ops_requests
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE messaging_logs (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    channel             VARCHAR(16)  NOT NULL CHECK (channel IN ('email', 'sms')),
    recipient_masked    VARCHAR(120) NOT NULL,
    template_code       VARCHAR(40)  NOT NULL
                        CHECK (template_code IN (
                            'password_reset', 'registration_invite',
                            'member_invite', 'verification_code', 'test_message'
                        )),
    status              VARCHAR(24)  NOT NULL
                        CHECK (status IN ('queued', 'delivered', 'bounced_retried', 'failed')),
    latency_ms          INT,
    error_summary       VARCHAR(200),
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE messaging_logs IS '邮件与短信脱敏发送日志（不存正文、验证码与一次性链接）';

CREATE INDEX idx_messaging_logs_created
    ON messaging_logs(created_at DESC);

CREATE TABLE audit_logs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_type      VARCHAR(16)  NOT NULL CHECK (actor_type IN ('admin', 'member', 'system')),
    actor_id        UUID,
    actor_label     VARCHAR(60)  NOT NULL,
    module          VARCHAR(24)  NOT NULL
                    CHECK (module IN ('account', 'family', 'invite', 'config', 'content')),
    target_type     VARCHAR(40),
    target_id       VARCHAR(80),
    target_label    VARCHAR(120) NOT NULL,
    action          VARCHAR(120) NOT NULL,
    risk_level      VARCHAR(16)  NOT NULL CHECK (risk_level IN ('low', 'medium', 'high')),
    reason          TEXT,
    metadata        JSONB        NOT NULL DEFAULT '{}'::jsonb,
    ip_address      INET,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE audit_logs IS '全量审计操作日志（保留180天，支持按模块、风险等级和关键词筛选导出）';

CREATE INDEX idx_audit_logs_filter
    ON audit_logs(module, risk_level, created_at DESC);
CREATE INDEX idx_audit_logs_created
    ON audit_logs(created_at DESC);

COMMIT;
