-- =============================================================================
-- 000006 V1.1 (Voice + Growth Diary), M2 (QR Login + Diaper Photos),
--        M3 (WeChat Ecosystem + Multi-Baby + Baby Album)
-- =============================================================================

BEGIN;

-- -----------------------------------------------------------------------------
-- 1. Multi-Baby Support (M3)
-- -----------------------------------------------------------------------------
ALTER TABLE babies
    ADD COLUMN is_default BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN is_archived BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN display_order INT NOT NULL DEFAULT 0;

WITH first_baby AS (
    SELECT DISTINCT ON (family_id) id
    FROM babies
    ORDER BY family_id, created_at ASC, id ASC
)
UPDATE babies b
SET is_default = TRUE
FROM first_baby fb
WHERE b.id = fb.id;

CREATE UNIQUE INDEX uq_babies_one_default
    ON babies(family_id)
    WHERE is_default = TRUE AND is_archived = FALSE;

CREATE INDEX idx_babies_family_order
    ON babies(family_id, is_archived, is_default DESC, display_order ASC, created_at ASC);

-- -----------------------------------------------------------------------------
-- 2. WeChat Miniapp Session & OAuth Bindings (M3)
-- -----------------------------------------------------------------------------
ALTER TABLE member_sessions
    DROP CONSTRAINT IF EXISTS member_sessions_platform_check;
ALTER TABLE member_sessions
    ADD CONSTRAINT member_sessions_platform_check
    CHECK (platform IN ('ios', 'android', 'web', 'wechat_miniapp'));

CREATE TABLE member_oauth_bindings (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id   UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    member_id   UUID         NOT NULL,
    provider    VARCHAR(32)  NOT NULL CHECK (provider IN ('wechat_miniapp', 'wechat_open')),
    app_id      VARCHAR(64)  NOT NULL DEFAULT '',
    open_id     VARCHAR(128) NOT NULL,
    union_id    VARCHAR(128),
    nickname    VARCHAR(80),
    avatar_url  TEXT,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (provider, open_id),
    UNIQUE (family_id, member_id, provider),
    CONSTRAINT fk_member_oauth_member_family
        FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_member_oauth_union
    ON member_oauth_bindings(union_id)
    WHERE union_id IS NOT NULL;

CREATE TRIGGER trg_member_oauth_updated_at
    BEFORE UPDATE ON member_oauth_bindings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- -----------------------------------------------------------------------------
-- 3. Storage Object Purpose Expansion & Diaper Photos (M2 / V1.1 / M3)
-- -----------------------------------------------------------------------------
ALTER TABLE storage_objects
    DROP CONSTRAINT IF EXISTS storage_objects_purpose_check;
ALTER TABLE storage_objects
    ADD CONSTRAINT storage_objects_purpose_check
    CHECK (purpose IN (
        'baby_avatar', 'medical_export', 'feedback_screenshot', 'db_backup',
        'diaper_photo', 'diary_photo', 'baby_album'
    ));

ALTER TABLE care_records
    ADD CONSTRAINT uq_care_records_family_id UNIQUE (family_id, id);

CREATE TABLE care_record_photos (
    record_id           UUID     NOT NULL,
    storage_object_id   UUID     NOT NULL,
    family_id           UUID     NOT NULL,
    sort_order          SMALLINT NOT NULL DEFAULT 0 CHECK (sort_order BETWEEN 0 AND 2),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (record_id, storage_object_id),
    CONSTRAINT fk_care_record_photos_record_family
        FOREIGN KEY (family_id, record_id) REFERENCES care_records(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_care_record_photos_object_family
        FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX uq_care_record_photos_sort
    ON care_record_photos(record_id, sort_order);

CREATE OR REPLACE FUNCTION enforce_care_record_photo_limit()
RETURNS TRIGGER AS $$
DECLARE
    cnt INT;
BEGIN
    SELECT count(*) INTO cnt
    FROM care_record_photos
    WHERE record_id = NEW.record_id;
    IF cnt >= 3 THEN
        RAISE EXCEPTION 'care record photos max 3 per record'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_care_record_photos_limit
    BEFORE INSERT ON care_record_photos
    FOR EACH ROW EXECUTE FUNCTION enforce_care_record_photo_limit();

CREATE OR REPLACE FUNCTION validate_care_record_photo()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose  VARCHAR(32);
    v_family   UUID;
    v_status   VARCHAR(20);
    v_cat      VARCHAR(20);
    v_deleted  BOOLEAN;
BEGIN
    SELECT purpose, family_id, status
    INTO v_purpose, v_family, v_status
    FROM storage_objects
    WHERE id = NEW.storage_object_id;

    IF v_purpose IS DISTINCT FROM 'diaper_photo'
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'care record photo must reference an active diaper_photo object in the same family'
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    SELECT category, is_deleted
    INTO v_cat, v_deleted
    FROM care_records
    WHERE id = NEW.record_id AND family_id = NEW.family_id;

    IF v_cat IS DISTINCT FROM 'diaper' OR v_deleted IS DISTINCT FROM FALSE THEN
        RAISE EXCEPTION 'care record photos are only allowed on active diaper records'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_care_record_photos_validate
    BEFORE INSERT OR UPDATE OF storage_object_id, record_id ON care_record_photos
    FOR EACH ROW EXECUTE FUNCTION validate_care_record_photo();

-- -----------------------------------------------------------------------------
-- 4. Growth Measurements & WHO Diary Domain (V1.1)
-- -----------------------------------------------------------------------------
CREATE TABLE growth_measurements (
    id              UUID PRIMARY KEY,
    family_id       UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id         UUID         NOT NULL,
    creator_id      UUID         NOT NULL,
    updated_by_id   UUID,
    measured_at     TIMESTAMPTZ  NOT NULL,
    weight_kg       NUMERIC(5,3) CHECK (weight_kg IS NULL OR (weight_kg >= 0.300 AND weight_kg <= 50.000)),
    height_cm       NUMERIC(5,1) CHECK (height_cm IS NULL OR (height_cm >= 25.0 AND height_cm <= 150.0)),
    head_cm         NUMERIC(4,1) CHECK (head_cm IS NULL OR (head_cm >= 20.0 AND head_cm <= 65.0)),
    note            VARCHAR(300),
    version         BIGINT       NOT NULL DEFAULT 1,
    is_deleted      BOOLEAN      NOT NULL DEFAULT FALSE,
    deleted_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT fk_growth_measurements_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_growth_measurements_creator_family
        FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_growth_measurements_updated_by_family
        FOREIGN KEY (family_id, updated_by_id) REFERENCES members(family_id, id) ON DELETE SET NULL (updated_by_id),
    CONSTRAINT chk_growth_measurements_non_empty
        CHECK (weight_kg IS NOT NULL OR height_cm IS NOT NULL OR head_cm IS NOT NULL),
    CONSTRAINT chk_growth_measurements_not_future
        CHECK (measured_at <= clock_timestamp() + INTERVAL '5 minutes'),
    CONSTRAINT chk_growth_measurements_deleted_at
        CHECK (is_deleted = (deleted_at IS NOT NULL))
);

CREATE INDEX idx_growth_measurements_sync
    ON growth_measurements(family_id, baby_id, updated_at ASC, id ASC);

CREATE INDEX idx_growth_measurements_baby_time
    ON growth_measurements(baby_id, measured_at DESC)
    WHERE is_deleted = FALSE;

CREATE TRIGGER trg_growth_measurements_updated_at
    BEFORE UPDATE ON growth_measurements
    FOR EACH ROW EXECUTE FUNCTION bump_version_updated_at();

CREATE TABLE milestone_catalog (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code        VARCHAR(40)  NOT NULL UNIQUE CHECK (code ~ '^[a-z0-9_]{2,40}$'),
    title       VARCHAR(40)  NOT NULL,
    stage_label VARCHAR(32)  NOT NULL,
    min_month   SMALLINT     NOT NULL CHECK (min_month >= 0 AND min_month <= 72),
    max_month   SMALLINT     NOT NULL CHECK (max_month >= min_month AND max_month <= 72),
    description VARCHAR(200),
    sort_order  INT          NOT NULL DEFAULT 100,
    is_enabled  BOOLEAN      NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp()
);

CREATE TRIGGER trg_milestone_catalog_updated_at
    BEFORE UPDATE ON milestone_catalog
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO milestone_catalog (code, title, stage_label, min_month, max_month, description, sort_order) VALUES
    ('first_smile',      '第一次社交性微笑', '0-2月',   0,  2,  '看着家人的脸露出开心微笑', 10),
    ('head_lift_45',     '俯卧抬头 45 度',   '1-3月',   1,  3,  '趴卧时可以抬起小脑袋并左右转头', 20),
    ('eye_tracking',     '追视移动物体',     '1-3月',   1,  3,  '眼睛能追随红色球或人脸移动 180 度', 30),
    ('roll_over',        '独立翻身',         '3-6月',   3,  6,  '从仰卧翻成俯卧或俯卧翻回仰卧', 40),
    ('laugh_aloud',      '咯咯大笑',         '3-5月',   3,  5,  '被逗乐时发出清脆的大笑声', 50),
    ('sit_without_help', '独立稳坐',         '6-8月',   6,  8,  '不需要双手支撑也能稳定坐着玩玩具', 60),
    ('first_solid',      '第一口辅食',       '6月',     5,  7,  '开启人生第一顿强化铁米粉/泥糊辅食', 70),
    ('first_tooth',      '萌出第一颗乳牙',   '4-10月',  4, 10,  '下牙床冒出白白的小乳牙尖', 80),
    ('crawl_forward',    '手膝爬行',         '7-10月',  7, 10,  '可以用手掌和膝盖协调向前爬行', 90),
    ('pincer_grasp',     '拇食指捏取',       '8-11月',  8, 11,  '用拇指和食指精准捏起小溶豆等小颗粒', 100),
    ('stand_with_help',  '扶物站立',         '8-11月',  8, 11,  '扶着沙发或床栏稳稳站起来', 110),
    ('wave_bye',         '挥手再见',         '9-12月',  9, 12,  '听懂“拜拜”并主动挥动小手', 120),
    ('first_words',      '有意识叫爸爸妈妈', '10-14月', 10, 14,  '看着对应家人清晰叫出爸爸或妈妈', 130),
    ('first_steps',      '独立迈出第一步',   '11-15月', 11, 15,  '不扶任何支撑物自己向前迈步', 140),
    ('drink_from_cup',   '学会用杯子喝水',   '12-18月', 12, 18,  '用吸管杯或敞口杯自主喝水', 150),
    ('two_word_phrase',  '说出双词短语',     '18-24月', 18, 24,  '能组合两个词表达需求，如“妈妈抱”', 160)
ON CONFLICT (code) DO NOTHING;

CREATE TABLE growth_diary_entries (
    id              UUID PRIMARY KEY,
    family_id       UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id         UUID         NOT NULL,
    creator_id      UUID         NOT NULL,
    updated_by_id   UUID,
    entry_type      VARCHAR(20)  NOT NULL CHECK (entry_type IN ('milestone', 'wish')),
    catalog_code    VARCHAR(40)  REFERENCES milestone_catalog(code) ON DELETE SET NULL,
    entry_date      DATE         NOT NULL,
    title           VARCHAR(40)  NOT NULL,
    content         VARCHAR(500),
    version         BIGINT       NOT NULL DEFAULT 1,
    is_deleted      BOOLEAN      NOT NULL DEFAULT FALSE,
    deleted_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (family_id, id),
    CONSTRAINT fk_growth_diary_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_growth_diary_creator_family
        FOREIGN KEY (family_id, creator_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_growth_diary_updated_by_family
        FOREIGN KEY (family_id, updated_by_id) REFERENCES members(family_id, id) ON DELETE SET NULL (updated_by_id),
    CONSTRAINT chk_growth_diary_wish_no_catalog
        CHECK (entry_type <> 'wish' OR catalog_code IS NULL),
    CONSTRAINT chk_growth_diary_deleted_at
        CHECK (is_deleted = (deleted_at IS NOT NULL))
);

CREATE UNIQUE INDEX uq_growth_diary_milestone_catalog
    ON growth_diary_entries(baby_id, catalog_code)
    WHERE catalog_code IS NOT NULL AND is_deleted = FALSE;

CREATE INDEX idx_growth_diary_sync
    ON growth_diary_entries(family_id, baby_id, updated_at ASC, id ASC);

CREATE INDEX idx_growth_diary_timeline
    ON growth_diary_entries(baby_id, entry_date DESC, created_at DESC)
    WHERE is_deleted = FALSE;

CREATE TRIGGER trg_growth_diary_entries_updated_at
    BEFORE UPDATE ON growth_diary_entries
    FOR EACH ROW EXECUTE FUNCTION bump_version_updated_at();

CREATE TABLE diary_entry_photos (
    entry_id            UUID     NOT NULL,
    storage_object_id   UUID     NOT NULL,
    family_id           UUID     NOT NULL,
    sort_order          SMALLINT NOT NULL DEFAULT 0 CHECK (sort_order BETWEEN 0 AND 2),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (entry_id, storage_object_id),
    CONSTRAINT fk_diary_entry_photos_entry_family
        FOREIGN KEY (family_id, entry_id) REFERENCES growth_diary_entries(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_diary_entry_photos_object_family
        FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX uq_diary_entry_photos_sort
    ON diary_entry_photos(entry_id, sort_order);

CREATE OR REPLACE FUNCTION enforce_diary_entry_photo_limit()
RETURNS TRIGGER AS $$
DECLARE
    cnt INT;
BEGIN
    SELECT count(*) INTO cnt
    FROM diary_entry_photos
    WHERE entry_id = NEW.entry_id;
    IF cnt >= 3 THEN
        RAISE EXCEPTION 'diary entry photos max 3 per entry'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_diary_entry_photos_limit
    BEFORE INSERT ON diary_entry_photos
    FOR EACH ROW EXECUTE FUNCTION enforce_diary_entry_photo_limit();

CREATE OR REPLACE FUNCTION validate_diary_entry_photo()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose VARCHAR(32);
    v_family  UUID;
    v_status  VARCHAR(20);
BEGIN
    SELECT purpose, family_id, status
    INTO v_purpose, v_family, v_status
    FROM storage_objects
    WHERE id = NEW.storage_object_id;

    IF v_purpose IS DISTINCT FROM 'diary_photo'
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'diary entry photo must reference an active diary_photo object in the same family'
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_diary_entry_photos_validate
    BEFORE INSERT OR UPDATE OF storage_object_id ON diary_entry_photos
    FOR EACH ROW EXECUTE FUNCTION validate_diary_entry_photo();

-- -----------------------------------------------------------------------------
-- 5. Voice Quick-Record Logs & Settings (V1.1)
-- -----------------------------------------------------------------------------
CREATE TABLE voice_parse_logs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    family_id       UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id         UUID         NOT NULL,
    member_id       UUID,
    input_type      VARCHAR(16)  NOT NULL CHECK (input_type IN ('audio', 'text')),
    provider        VARCHAR(40)  NOT NULL,
    status          VARCHAR(24)  NOT NULL CHECK (status IN ('saved', 'needs_confirmation', 'failed')),
    parsed_count    SMALLINT     NOT NULL DEFAULT 0,
    latency_ms      INT          NOT NULL DEFAULT 0,
    error_summary   VARCHAR(200),
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT fk_voice_parse_logs_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_voice_parse_logs_member_family
        FOREIGN KEY (family_id, member_id) REFERENCES members(family_id, id) ON DELETE SET NULL (member_id)
);

CREATE INDEX idx_voice_parse_logs_family_day
    ON voice_parse_logs(family_id, created_at DESC);

INSERT INTO platform_settings (key, value, description) VALUES
    ('voice.enabled', 'true'::jsonb, '是否开启 V1.1 AI 语音快记解析能力'),
    ('voice.daily_quota_per_family', '100'::jsonb, '单家庭每日语音/智能文本解析最大调用次数')
ON CONFLICT (key) DO NOTHING;

-- -----------------------------------------------------------------------------
-- 6. Baby Album (M3)
-- -----------------------------------------------------------------------------
CREATE TABLE baby_album_items (
    id                  UUID PRIMARY KEY,
    family_id           UUID         NOT NULL REFERENCES families(id) ON DELETE CASCADE,
    baby_id             UUID         NOT NULL,
    uploader_id         UUID         NOT NULL,
    updated_by_id       UUID,
    storage_object_id   UUID         NOT NULL,
    media_type          VARCHAR(16)  NOT NULL CHECK (media_type IN ('image', 'video')),
    taken_at            TIMESTAMPTZ  NOT NULL,
    caption             VARCHAR(200),
    tags                TEXT[]       NOT NULL DEFAULT '{}' CHECK (cardinality(tags) <= 5),
    width               INT          CHECK (width IS NULL OR width > 0),
    height              INT          CHECK (height IS NULL OR height > 0),
    duration_sec        INT          CHECK (duration_sec IS NULL OR duration_sec >= 0),
    is_favorite         BOOLEAN      NOT NULL DEFAULT FALSE,
    version             BIGINT       NOT NULL DEFAULT 1,
    is_deleted          BOOLEAN      NOT NULL DEFAULT FALSE,
    deleted_at          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at          TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    CONSTRAINT fk_baby_album_baby_family
        FOREIGN KEY (family_id, baby_id) REFERENCES babies(family_id, id) ON DELETE CASCADE,
    CONSTRAINT fk_baby_album_uploader_family
        FOREIGN KEY (family_id, uploader_id) REFERENCES members(family_id, id) ON DELETE RESTRICT,
    CONSTRAINT fk_baby_album_updated_by_family
        FOREIGN KEY (family_id, updated_by_id) REFERENCES members(family_id, id) ON DELETE SET NULL (updated_by_id),
    CONSTRAINT fk_baby_album_object_family
        FOREIGN KEY (family_id, storage_object_id) REFERENCES storage_objects(family_id, id) ON DELETE CASCADE,
    CONSTRAINT chk_baby_album_deleted_at
        CHECK (is_deleted = (deleted_at IS NOT NULL))
);

CREATE INDEX idx_baby_album_sync
    ON baby_album_items(family_id, baby_id, updated_at ASC, id ASC);

CREATE INDEX idx_baby_album_timeline
    ON baby_album_items(baby_id, taken_at DESC, created_at DESC)
    WHERE is_deleted = FALSE;

CREATE TRIGGER trg_baby_album_items_updated_at
    BEFORE UPDATE ON baby_album_items
    FOR EACH ROW EXECUTE FUNCTION bump_version_updated_at();

CREATE OR REPLACE FUNCTION validate_baby_album_object()
RETURNS TRIGGER AS $$
DECLARE
    v_purpose VARCHAR(32);
    v_family  UUID;
    v_status  VARCHAR(20);
BEGIN
    SELECT purpose, family_id, status
    INTO v_purpose, v_family, v_status
    FROM storage_objects
    WHERE id = NEW.storage_object_id;

    IF v_purpose IS DISTINCT FROM 'baby_album'
       OR v_family IS DISTINCT FROM NEW.family_id
       OR v_status IS DISTINCT FROM 'active' THEN
        RAISE EXCEPTION 'baby album item must reference an active baby_album object in the same family'
            USING ERRCODE = 'foreign_key_violation';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_baby_album_validate_object
    BEFORE INSERT OR UPDATE OF storage_object_id ON baby_album_items
    FOR EACH ROW EXECUTE FUNCTION validate_baby_album_object();

COMMIT;
