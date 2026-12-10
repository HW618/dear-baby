-- =============================================================================
-- 亲亲宝贝 (Qinqin Baby / dear-baby) Default Seed Data
-- 0~6岁标准疫苗目录 & 平台默认配置（PRD v3.0）
-- =============================================================================

BEGIN;

-- 1. 0~6岁标准疫苗目录（11 种国家一类免费 + 5 种常见二类自费）
INSERT INTO vaccine_catalog (
    code, name, is_free, total_doses, recommended_age_desc,
    dose_schedule_months, applicable_population, is_enabled, note, special_reminder, sort_order
) VALUES
    ('hepb', '乙肝疫苗', TRUE, 3, '出生时 / 1 / 6 月龄', '[0, 1, 6]'::jsonb, '全部儿童', TRUE,
     '出生后 24 小时内完成第 1 针',
     '出生后 24 小时内完成第 1 针；如宝宝有发热或严重黄疸，先咨询接种门诊。接种后局部轻微红肿通常可自行缓解，持续加重请就医。', 10),
    ('bcg', '卡介苗', TRUE, 1, '出生时', '[0]'::jsonb, '全部儿童', TRUE,
     '接种后注意局部反应',
     '接种后 2–3 周局部可能出现红肿、小脓疱，不要热敷或挤压，保持清洁干燥；出现明显肿大淋巴结请就医。', 20),
    ('ipv', '脊灰灭活疫苗', TRUE, 4, '2 / 3 / 4 / 18 月龄', '[2, 3, 4, 18]'::jsonb, '全部儿童', TRUE,
     '第 1、2 剂优先使用灭活疫苗',
     '口服减毒脊灰疫苗前后 30 分钟避免热食、热饮和母乳；如宝宝有呕吐、腹泻，先咨询接种门诊。', 30),
    ('opv', '脊灰减毒活疫苗', TRUE, 1, '4 岁', '[48]'::jsonb, '全部儿童', TRUE,
     '与灭活疫苗序贯接种',
     '口服减毒脊灰疫苗前后 30 分钟避免热食、热饮和母乳；如宝宝有呕吐、腹泻，先咨询接种门诊。', 40),
    ('dtap', '百白破疫苗', TRUE, 4, '3 / 4 / 5 / 18 月龄', '[3, 4, 5, 18]'::jsonb, '全部儿童', TRUE,
     '基础免疫 3 剂，加强 1 剂',
     '接种后可能出现低热或局部红肿，多喝水、注意休息；高热不退、哭闹不止或精神差请就医。', 50),
    ('dt', '白破疫苗', TRUE, 1, '6 岁', '[72]'::jsonb, '全部儿童', TRUE,
     '入学前加强针',
     '接种后可能出现低热或局部红肿，保持局部清洁干燥，如有持续高热或明显不适请及时就医。', 60),
    ('mmr', '麻腮风疫苗', TRUE, 2, '8 / 18 月龄', '[8, 18]'::jsonb, '全部儿童', TRUE,
     '两剂次均需完成',
     '接种后 1–2 周可能出现低热或轻微皮疹，通常可自行缓解；持续高热或精神差请就医。', 70),
    ('je_l', '乙脑减毒活疫苗', TRUE, 2, '8 月龄 / 2 岁', '[8, 24]'::jsonb, '全部儿童', TRUE,
     '蚊媒传播季节前完成',
     '接种后留观 30 分钟，注意休息与补水；出现持续高热或精神异常请及时就医。', 80),
    ('mena', 'A 群流脑多糖疫苗', TRUE, 2, '6 / 9 月龄', '[6, 9]'::jsonb, '全部儿童', TRUE,
     '基础免疫两剂',
     '接种前如实告知宝宝健康状况与过敏史；接种后 24 小时内避免洗澡，注意体温变化。', 90),
    ('menac', 'A+C 群流脑多糖疫苗', TRUE, 2, '3 岁 / 6 岁', '[36, 72]'::jsonb, '全部儿童', TRUE,
     '加强免疫',
     '接种后留观 30 分钟，局部轻微红肿通常 1–2 天内消退。', 100),
    ('hepa_l', '甲肝减毒活疫苗', TRUE, 1, '18 月龄', '[18]'::jsonb, '全部儿童', TRUE,
     '可与麻腮风同时接种',
     '接种后饮食清淡、多喝水，留意体温和注射部位情况。', 110),
    ('varicella', '水痘疫苗', FALSE, 2, '12 月龄 / 4 岁', '[12, 48]'::jsonb, '建议接种', TRUE,
     '部分地区纳入免费程序',
     '接种后局部可能轻微红肿，避免抓挠；如出现较多水疱、持续高热或精神差请就医。', 120),
    ('pcv13', '13价肺炎球菌疫苗', FALSE, 4, '2 / 4 / 6 / 12 月龄', '[2, 4, 6, 12]'::jsonb, '建议接种', TRUE,
     '按厂家说明书程序接种',
     '接种后可能出现发热或局部红肿，注意休息和补水；高热不退、呼吸困难或精神差请就医。', 130),
    ('rotavirus', '轮状病毒疫苗', FALSE, 3, '2 / 4 / 6 月龄', '[2, 4, 6]'::jsonb, '建议接种', TRUE,
     '口服疫苗，注意与喂奶间隔',
     '口服疫苗前后 30 分钟避免热食、热饮和母乳；接种后留观 30 分钟，持续呕吐或腹泻请就医。', 140),
    ('ev71', '手足口 EV71 疫苗', FALSE, 2, '6 月龄起', '[6, 7]'::jsonb, '建议接种', FALSE,
     '两剂间隔 1 个月',
     '建议在 12 月龄前完成两剂次接种，两剂至少间隔 1 个月。', 150),
    ('flu', '流感疫苗', FALSE, 1, '6 月龄起，每年', '[6]'::jsonb, '建议接种', TRUE,
     '每年流行季前接种',
     '首次接种流感疫苗的 6 月龄–8 岁儿童，如接种门诊要求间隔 4 周接种第 2 剂，请遵医嘱。', 160)
ON CONFLICT (code) DO NOTHING;

-- 2. 平台默认准入与系统配置（v3.0）
INSERT INTO platform_settings (key, value, description) VALUES
    ('registration.open', 'true'::jsonb, '是否开放自助创建家庭（关闭后仅限注册邀请创建）'),
    ('registration.closed_tip', '"当前仅限邀请注册，请联系客服获取邀请链接"'::jsonb, '关闭注册时 App 登录页提示文案（最多40字）'),
    ('registration.keep_issued_invites', 'true'::jsonb, '关闭注册后已发出的未过期/未用尽注册邀请是否继续有效'),
    ('registration.keep_join_entry', 'true'::jsonb, '关闭注册后是否保留「链接/口令加入现有家庭」入口'),
    ('registration.email_verify_enabled', 'false'::jsonb, '注册时是否强制校验邮箱验证码（默认关闭）'),
    ('registration.sms_verify_enabled', 'false'::jsonb, '注册时是否强制校验短信验证码（默认关闭）'),
    ('messaging.smtp_config', '{"host":"smtp.dearbaby.app","port":465,"encryption":"ssl_tls","sender_email":"no-reply@dearbaby.app","sender_name":"亲亲宝贝","bounce_email":"bounce@dearbaby.app","username":"smtp-prod","secret_ref":"env:SMTP_PASSWORD","configured":false}'::jsonb, 'SMTP 邮件通道非密钥配置'),
    ('messaging.sms_config', '{"provider":"aliyun_sms","sign_name":"亲亲宝贝","template_code":"SMS_2048","secret_ref":"env:SMS_ACCESS_KEY","configured":false}'::jsonb, '短信通道非密钥配置（仅作为验证码兜底）'),
    ('audit.disabled_family_retention_days', '180'::jsonb, '停用家庭数据保留天数（90/180/365）'),
    ('admin.notification_prefs', '{"notify_feedback":true,"notify_invite":true,"notify_family":false}'::jsonb, '管理后台默认通知偏好')
ON CONFLICT (key) DO NOTHING;

COMMIT;
