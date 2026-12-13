-- Default vaccine catalog, milestone catalog and platform settings.

INSERT INTO vaccine_catalog (
    code, name, is_free, total_doses, recommended_age_desc,
    dose_schedule_months, applicable_population, is_enabled, note, special_reminder, sort_order
) VALUES
    ('hepb', '乙肝疫苗', TRUE, 3, '出生时 / 1 / 6 月龄', '[0, 1, 6]', '全部儿童', TRUE,
     '出生后 24 小时内完成第 1 针',
     '出生后 24 小时内完成第 1 针；如宝宝有发热或严重黄疸，先咨询接种门诊。接种后局部轻微红肿通常可自行缓解，持续加重请就医。', 10),
    ('bcg', '卡介苗', TRUE, 1, '出生时', '[0]', '全部儿童', TRUE,
     '接种后注意局部反应',
     '接种后 2–3 周局部可能出现红肿、小脓疱，不要热敷或挤压，保持清洁干燥；出现明显肿大淋巴结请就医。', 20),
    ('ipv', '脊灰灭活疫苗', TRUE, 4, '2 / 3 / 4 / 18 月龄', '[2, 3, 4, 18]', '全部儿童', TRUE,
     '第 1、2 剂优先使用灭活疫苗',
     '口服减毒脊灰疫苗前后 30 分钟避免热食、热饮和母乳；如宝宝有呕吐、腹泻，先咨询接种门诊。', 30),
    ('opv', '脊灰减毒活疫苗', TRUE, 1, '4 岁', '[48]', '全部儿童', TRUE,
     '与灭活疫苗序贯接种',
     '口服减毒脊灰疫苗前后 30 分钟避免热食、热饮和母乳；如宝宝有呕吐、腹泻，先咨询接种门诊。', 40),
    ('dtap', '百白破疫苗', TRUE, 4, '3 / 4 / 5 / 18 月龄', '[3, 4, 5, 18]', '全部儿童', TRUE,
     '基础免疫 3 剂，加强 1 剂',
     '接种后可能出现低热或局部红肿，多喝水、注意休息；高热不退、哭闹不止或精神差请就医。', 50),
    ('dt', '白破疫苗', TRUE, 1, '6 岁', '[72]', '全部儿童', TRUE,
     '入学前加强针',
     '接种后可能出现低热或局部红肿，保持局部清洁干燥，如有持续高热或明显不适请及时就医。', 60),
    ('mmr', '麻腮风疫苗', TRUE, 2, '8 / 18 月龄', '[8, 18]', '全部儿童', TRUE,
     '两剂次均需完成',
     '接种后 1–2 周可能出现低热或轻微皮疹，通常可自行缓解；持续高热或精神差请就医。', 70),
    ('je_l', '乙脑减毒活疫苗', TRUE, 2, '8 月龄 / 2 岁', '[8, 24]', '全部儿童', TRUE,
     '蚊媒传播季节前完成',
     '接种后留观 30 分钟，注意休息与补水；出现持续高热或精神异常请及时就医。', 80),
    ('mena', 'A 群流脑多糖疫苗', TRUE, 2, '6 / 9 月龄', '[6, 9]', '全部儿童', TRUE,
     '基础免疫两剂',
     '接种前如实告知宝宝健康状况与过敏史；接种后 24 小时内避免洗澡，注意体温变化。', 90),
    ('menac', 'A+C 群流脑多糖疫苗', TRUE, 2, '3 岁 / 6 岁', '[36, 72]', '全部儿童', TRUE,
     '加强免疫',
     '接种后留观 30 分钟，局部轻微红肿通常 1–2 天内消退。', 100),
    ('hepa_l', '甲肝减毒活疫苗', TRUE, 1, '18 月龄', '[18]', '全部儿童', TRUE,
     '可与麻腮风同时接种',
     '接种后饮食清淡、多喝水，留意体温和注射部位情况。', 110),
    ('varicella', '水痘疫苗', FALSE, 2, '12 月龄 / 4 岁', '[12, 48]', '建议接种', TRUE,
     '部分地区纳入免费程序',
     '接种后局部可能轻微红肿，避免抓挠；如出现较多水疱、持续高热或精神差请就医。', 120),
    ('pcv13', '13价肺炎球菌疫苗', FALSE, 4, '2 / 4 / 6 / 12 月龄', '[2, 4, 6, 12]', '建议接种', TRUE,
     '按厂家说明书程序接种',
     '接种后可能出现发热或局部红肿，注意休息和补水；高热不退、呼吸困难或精神差请就医。', 130),
    ('rotavirus', '轮状病毒疫苗', FALSE, 3, '2 / 4 / 6 月龄', '[2, 4, 6]', '建议接种', TRUE,
     '口服疫苗，注意与喂奶间隔',
     '口服疫苗前后 30 分钟避免热食、热饮和母乳；接种后留观 30 分钟，持续呕吐或腹泻请就医。', 140),
    ('ev71', '手足口 EV71 疫苗', FALSE, 2, '6 月龄起', '[6, 7]', '建议接种', FALSE,
     '两剂间隔 1 个月',
     '建议在 12 月龄前完成两剂次接种，两剂至少间隔 1 个月。', 150),
    ('flu', '流感疫苗', FALSE, 1, '6 月龄起，每年', '[6]', '建议接种', TRUE,
     '每年流行季前接种',
     '首次接种流感疫苗的 6 月龄–8 岁儿童，如接种门诊要求间隔 4 周接种第 2 剂，请遵医嘱。', 160)
ON CONFLICT (code) DO NOTHING;

INSERT INTO platform_settings (key, value, description) VALUES
    ('registration.open', 'true', '是否开放自助创建家庭（关闭后仅限注册邀请创建）'),
    ('registration.closed_tip', '"当前仅限邀请注册，请联系客服获取邀请链接"', '关闭注册时 App 登录页提示文案（最多40字）'),
    ('registration.keep_issued_invites', 'true', '关闭注册后已发出的未过期/未用尽注册邀请是否继续有效'),
    ('registration.keep_join_entry', 'true', '关闭注册后是否保留「链接/口令加入现有家庭」入口'),
    ('registration.email_verify_enabled', 'false', '注册时是否强制校验邮箱验证码（默认关闭）'),
    ('registration.sms_verify_enabled', 'false', '注册时是否强制校验短信验证码（默认关闭）'),
    ('messaging.smtp_config', '{"host":"smtp.dearbaby.app","port":465,"encryption":"ssl_tls","sender_email":"no-reply@dearbaby.app","sender_name":"亲亲宝贝","bounce_email":"bounce@dearbaby.app","username":"smtp-prod","secret_ref":"env:SMTP_PASSWORD","configured":false}', 'SMTP 邮件通道非密钥配置'),
    ('messaging.sms_config', '{"provider":"aliyun_sms","sign_name":"亲亲宝贝","template_code":"SMS_2048","secret_ref":"env:SMS_ACCESS_KEY","configured":false}', '短信通道非密钥配置（仅作为验证码兜底）'),
    ('audit.disabled_family_retention_days', '180', '停用家庭数据保留天数（90/180/365）'),
    ('admin.notification_prefs', '{"notify_feedback":true,"notify_invite":true,"notify_family":false}', '管理后台默认通知偏好')
ON CONFLICT (key) DO NOTHING;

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

INSERT INTO platform_settings (key, value, description) VALUES
    ('voice.enabled', 'true', '是否开启 V1.1 AI 语音快记解析能力'),
    ('voice.daily_quota_per_family', '100', '单家庭每日语音/智能文本解析最大调用次数')
ON CONFLICT (key) DO NOTHING;

INSERT INTO platform_settings (key, value, description) VALUES
    ('registration.rate_limit', '{"enabled":true,"window_hours":24,"max_per_ip":3,"max_per_email":3}', '注册频率限制策略（可配置开关、时间窗与 IP/邮箱次数上限）')
ON CONFLICT (key) DO NOTHING;

INSERT INTO platform_settings (key, value, description) VALUES
    ('site.admin_path', '"/admin"', '自定义管理后台入口路径（默认 /admin）'),
    ('site.brand_title', '"亲亲宝贝"', '官网首页品牌标题'),
    ('site.hero_subtitle', '"为家人设计的极简私密育儿记录：喂奶、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。"', '官网首页主视觉副标题'),
    ('site.ios_download_url', '""', 'iOS App Store 或 TestFlight 下载链接'),
    ('site.android_download_url', '""', 'Android APK 或应用商店下载链接'),
    ('site.app_version', '"v1.0.0"', '官网展示的客户端当前版本号'),
    ('site.release_notes', '"支持单手速记、跨夜睡眠计时、身高体重趋势与一键生成就医报告。"', '官网展示的客户端更新摘要'),
    ('site.wechat_miniapp_tip', '"微信小程序端同步开发中，现可直接使用 iOS / Android 客户端。"', '官网小程序入口提示文案'),
    ('site.icp_record', '""', '网站 ICP 备案号（留空则首页不展示）'),
    ('site.police_record', '""', '公安网备号（留空则首页不展示）'),
    ('site.contact_email', '""', '官网底部联系邮箱（留空则不展示）')
ON CONFLICT (key) DO NOTHING;

UPDATE platform_settings SET value = '"为家人设计的极简私密育儿记录：喂养、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。"' WHERE key = 'site.hero_subtitle' AND value = '"为家人设计的极简私密育儿记录：喂奶、尿布、睡眠、生长曲线与就医一页纸，全家实时同步。"';

UPDATE vaccine_catalog SET note = '口服疫苗，注意与喂养间隔' WHERE code = 'rotavirus' AND note = '口服疫苗，注意与喂奶间隔';

INSERT INTO app_flags (key, value)
VALUES ('audit_retention_purge', 'off')
ON CONFLICT (key) DO NOTHING;
