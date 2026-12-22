# 「亲亲宝贝（Qinqin Baby / dear-baby）」数据库 DDL 与 OpenAPI 契约设计说明

> **关联文档**：
> - 产品需求：[PRD.md](file:///Users/user/dear-baby/docs/PRD.md)（v3.1 + V1.2 + V1.3）
> - 技术架构：[ARCHITECTURE.md](file:///Users/user/dear-baby/docs/ARCHITECTURE.md)
> - 设计契约入口：[design/README.md](file:///Users/user/dear-baby/docs/design/README.md)（[V1.2 设计文档](file:///Users/user/dear-baby/docs/superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md)、[V1.3 设计文档](file:///Users/user/dear-baby/docs/superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md)）
> - 移动端原型：[mobile-v13/index.html](file:///Users/user/dear-baby/design/prototypes/mobile-v13/index.html)（V1.3 主原型） / [mobile-v12/index.html](file:///Users/user/dear-baby/design/prototypes/mobile-v12/index.html)（V1.2.1）
> - 管理后台原型：[admin-v13/index.html](file:///Users/user/dear-baby/design/prototypes/admin-v13/index.html)（V1.3 主原型） / [admin/index.html](file:///Users/user/dear-baby/design/prototypes/admin/index.html)（V3.0）
> - DDL 迁移脚本：PostgreSQL [000001](file:///Users/user/dear-baby/server/migrations/000001_init_schema.up.sql)–`000015_v13_private_deployment.up.sql`（实现期整理至 `server/migrations/postgres/`）；SQLite `server/migrations/sqlite/0001_init.sql`（详见 §10）
> - OpenAPI 契约：[openapi.yaml](file:///Users/user/dear-baby/api/openapi.yaml)（136 paths / 169 operations / 139 schemas）

---

## 1. 核心工程约定

| 维度 | 约定规范 |
| :--- | :--- |
| **数据库引擎（V1.3 起）** | 支持可插拔 **SQLite 3**（默认单机 WAL 模式，纯 Go 无 CGO 驱动）与 **PostgreSQL 16.2**（集群/已有容器模式）；V1.3 引入 `ephemeral_kv`、`upload_sessions`、`backup_jobs`、`app_meta` 与 `app_flags` 以保证双引擎功能等价（不支持运行期热切换，须离线迁移 + 重启生效） |
| **缓存与对象存储（V1.3 起）** | 缓存支持 **`none`（默认，进程内滑动限流 + DB `ephemeral_kv`）** 与 **`redis`（Redis 7.2）**；对象存储支持 **`local`（默认本地目录）** 与 **`s3`（S3/MinIO，全部经服务端代理流式读写）** |
| **主键与幂等** | 全部业务表主键为 `UUID`；`care_records.id` 由客户端生成 UUID v4/v7，弱网离线队列重传时按主键幂等落库；`vaccine_records.client_ref` 为自定义疫苗的客户端幂等键 |
| **租户隔离** | `family_id` 永远从 JWT 派生，不接受客户端传入；`care_records`、`vaccine_records`、`invite_tokens`、`member_sessions`、`password_reset_links`、`family_custom_tags`、`feedback_tickets`、`storage_objects` 等均使用 `(family_id, 引用列)` 组合外键，数据库层阻断跨家庭引用 |
| **并发编辑** | `members` / `babies` / `care_records` 带 `version` 乐观锁列；PATCH 支持 `If-Match`，版本不一致返回 `412 Precondition Failed`，避免协同互改时静默覆盖 |
| **家庭注销** | 注销为**立即硬删除**：`DELETE FROM families` 依赖 `ON DELETE CASCADE` 同步清空成员、宝宝、护理记录、疫苗、标签、会话、反馈等业务数据；对象存储文件由异步任务清理；`status='disabled'` 仅表示后台停用（可恢复），两者语义不同 |
| **密码重置边界** | 普通成员**不支持自助重置**，须联系家庭管理员通过 `/family/members/{memberId}/reset-password` 重置；家庭超级管理员由平台后台生成 24h 一次性重置链接（`/public/password-reset/*`）。因此验证码用途只保留 `register_family` |
| **增量同步游标** | `updated_at` 由 `clock_timestamp()` 生成（非事务开始时间），同步索引为 `(family_id, updated_at, id)`；客户端以 `(since, since_id)` 元组游标分页拉取，保留重叠窗口并对记录 upsert |
| **审计日志** | `audit_logs` 为 append-only：数据库触发器拒绝 `UPDATE/DELETE`；180 天保留通过受控 `purge_audit_logs_before()` 执行，避免业务代码误删 |
| **自定义家庭 ID** | `families.family_code` 为 `VARCHAR(20)`，由建家用户自定义 6–20 位字母、数字、下划线（至少含 1 个字母或数字），统一小写存储、大小写不敏感判重，兼容存量 6 位数字；格式、保留词与唯一性校验详见 §4.8 |
| **时间与跨夜口径** | 服务端全部存储 UTC `TIMESTAMPTZ`；按日查询需带 `tz`（默认 `Asia/Shanghai`，非法 IANA 时区返回 `422`）。护理记录 `start_time`/`end_time` 不得早于宝宝出生日期，并允许最多 **5 分钟客户端时钟偏差容差**。**跨夜睡眠整段归属到醒来时间（`end_time`）所在的日历日**；进行中睡眠（`status='in_progress'`）不计入已完成汇总 |
| **单位归一化** | 奶量/液量统一以整数或数值 **毫升（`ml`）** 存储；体温统一以 **摄氏度（`℃`）** 存储；前端按本机设置（`ml`/`oz`、`℃`/`℉`）实时换算展示 |
| **敏感情报边界** | 密码使用 Argon2id 哈希；一次性邀请 Token、重置链接 Token、Refresh Token、Setup Token、Upload Token、备份一次性下载票据均只存 SHA-256 哈希；数据库密码、Redis 密码、S3 Secret 与 JWT/媒体签名密钥存放在 `config.json`（`0600`）或环境变量中，客户端与管理端响应永不回显明文与 `bucket`/`object_key` |
| **套餐字段说明** | 依 PRD v3.0 §12.2 约定，V1.0 所有家庭按免费用户处理，**`families` 主表暂不添加套餐字段**，待后续订阅计费上线时独立建表关联 |

---

## 2. 数据库实体关系（ER）与分域表清单

### 2.1 33 张核心数据表分域总览（含 V1.1 / M2 / M3 预留扩展表）

| 业务域 | 表名 | 核心职责 |
| :--- | :--- | :--- |
| **家庭与成员** | `families` | 家庭主表（6–20 位自定义 `family_code`、超管邮箱、`allow_mutual_edit`、`status`） |
| | `members` | 成员账号（预设/自定义称呼 2–12 字家庭唯一、角色、停用状态、`token_version`） |
| | `member_sessions` | 多端并发 Refresh 会话（允许同成员多设备同时在线，停用/改密全量吊销） |
| | `invite_tokens` | 家庭内成员一次性登录链接/口令（72h 有效、原子单次消费） |
| | `family_custom_tags` | 全家共用自定义标签池（最长 8 字、每家庭上限 20 个、不与预设标签重名；V1.2 活跃 6 项，含已下线「吐奶」保留字） |
| **宝宝与护理** | `babies` | 宝宝档案（V1.0 单宝宝、预留 `baby_id` 多宝宝、头像对象 Key、过敏原、隐私同意时间） |
| | `care_records` | 喂养 / 尿布 / 睡眠 / 日常状况核心表（`JSONB detail_payload`、`TEXT[] tags`、`is_backfill`、墓碑 `is_deleted`） |
| **疫苗计划** | `vaccine_catalog` | 0~6 岁标准疫苗目录（11 种一类免费 + 5 种常见二类自费，支持后台启停与导入） |
| | `vaccine_records` | 宝宝个人疫苗接种计划与登记记录（免费/自费、第 X 针/共 Y 针、自定义疫苗） |
| **管理后台 (v3.0)** | `admin_users` | 平台员工账号（`platform_super` / `ops` / `support`、2FA 状态） |
| | `admin_sessions` | 管理后台员工会话（支持强踢下线） |
| | `platform_settings` | 平台开关与策略（开放注册、邮箱/短信验证开关、关闭文案、保留天数、通知偏好） |
| | `registration_invites` | 平台级注册邀请（链接+口令、有效期 24h/72h/7d/1–30 天、生效次数 1–20 次） |
| | `registration_invite_redemptions` | 注册邀请兑换明细（关联已创建的家庭） |
| | `password_reset_links` | 家庭超管密码重置（16 位随机临时密码哈希 + 24h 一次性链接、最多查看 3 次） |
| | `storage_configs` | 对象存储受控配置元数据（Bucket/Endpoint/CDN/单文件上限、`secret_ref`） |
| | `db_connection_configs` | 数据库受控连接配置元数据（固定 PostgreSQL 16.2、`pending_restart` 标记） |
| | `storage_objects` | 对象存储文件元数据（`(bucket, object_key)` 唯一、按用途/家庭归属校验，用于聚合统计与孤儿扫描，不预览内容） |
| | `db_backups` | 数据库全量/手动备份记录 |
| | `ops_requests` | 敏感运维申请单（服务重启、备份下载、家庭导出、手动备份；禁止自批，记录审批/完成时间） |
| | `messaging_logs` | 邮件/短信脱敏发送日志（不存正文、验证码和链接） |
| | `audit_logs` | 全量操作审计日志（append-only、模块、风险等级、原因、IP，保留 180 天） |
| **用户反馈** | `feedback_tickets` & `feedback_replies` | 家庭反馈工单与客服回复流水 |
| | `feedback_screenshots` | 反馈截图与 `storage_objects` 的关联表（最多 4 张，校验同家庭） |
| **V1.1 成长与扩展** | `growth_measurements` | 身高/体重/头围测量（`version` 乐观锁 + 家庭/宝宝维度同步索引 + 生理上下界校验） |
| | `milestone_catalog` & `growth_diary_entries` | 0~6 岁参考里程碑目录与成长日记（里程碑/家人寄语） |
| | `diary_entry_photos` | 成长日记媒体关联表（最多 3 张图片 + 1 段视频，合计 ≤4；组合外键校验同家庭） |
| | `diary_entry_album_refs`（V1.2.1 规划） | 成长日记关联相册条目表（最多 3 条，同宝宝同家庭且活跃） |
| | `voice_parse_logs` | V1.1 语音快记解析日志（不保存音频正文） |
| **M2 / M3 / V1.2** | `member_oauth_bindings` | 微信等第三方账号绑定关系（预留） |
| | `care_record_photos` | 护理记录图片关联表（`diaper` / `status_note` 最多 3 张，按用途与家庭校验） |
| | `baby_album_items` | 宝贝相册条目（V1.2 扩充 `title` / `description` / `message` 与派生 `milestone_linked`） |
| **V1.2 记录与档案** | `health_documents` & `health_document_files` | 健康档案条目与附件（每文档 12 张图片或 1 个 PDF，墓碑删除与 `version` 乐观锁） |

### 2.2 关键索引与约束设计说明

1. **全家庭并发单睡眠互斥**：
   ```sql
   CREATE UNIQUE INDEX uq_care_records_one_active_sleep
       ON care_records(baby_id)
       WHERE category = 'sleep' AND status = 'in_progress' AND is_deleted = FALSE;
   ```
   确保多人同时点击「开始睡觉」时，数据库层强制最多只生成一条 `in_progress` 睡眠记录。
2. **多端增量同步索引**：`idx_care_records_sync ON care_records(family_id, updated_at, id)`，配合 `is_deleted` 墓碑字段，客户端携带 `(since, since_id)` 拉取增量。`updated_at` 由 `clock_timestamp()` 生成，避免长事务下时间倒退导致漏行；同一时间戳用 `id` 作为并列排序键。
3. **跨夜睡眠归属索引**：`idx_care_records_sleep_end ON care_records(baby_id, end_time DESC) WHERE category = 'sleep' AND is_deleted = FALSE`，保证日历统计与睡眠专项页按 `end_time` 高效聚合。
4. **业务组合约束**：
   - `chk_care_records_category_subtype`：`category` 与 `sub_type` 必须匹配（如 `feeding` 不能是 `poop`；V1.2.1 在 `status_note` 下新增 `illness`，并保留 `spit_up` 兼容历史记录）；
   - `chk_care_records_sleep_state`：非睡眠记录 `status='completed' AND end_time IS NULL`；睡眠记录 `in_progress` 必须无 `end_time`、`completed` 必须有 `end_time`；
   - `chk_care_records_start_not_future`：`start_time` 不得晚于当前时间 5 分钟（容忍客户端时钟漂移）；
   - `chk_babies_birthday_not_future`：生日不得晚于 `Asia/Shanghai` 的今天；
   - `uq_vaccine_records_catalog_dose`：同一宝宝同一目录同一剂次最多一条未删除记录；
   - `uq_vaccine_records_client_ref`：自定义疫苗按 `(baby_id, client_ref)` 幂等；
   - `family_custom_tags` 插入触发器锁定家庭行，保证每家庭最多 20 个且不得与 7 个预设标签重名；
   - `chk_db_connection_pool`：`1 <= pool_min <= pool_max <= 1000`；
   - `chk_ops_requests_no_self_approval`：审批人不得等于申请人。

---

## 3. `care_records.detail_payload` JSONB 字段契约

每条记录带 `detail_schema_version`（V1 固定为 `1`）。OpenAPI 的 `CareDetailPayload` 定义了全部字段的类型/枚举超集，并通过 `x-subtype-required` 声明每个 `sub_type` 的条件必填字段；服务端必须按 `sub_type` 做字段级校验，不能只依赖 JSONB 接受任意结构。统计关键值（奶量、睡眠时长、体温、便便色）在写入时保持单位归一化。

| `category` | `sub_type` | `detail_payload` 结构与字段说明 | 业务校验规则 |
| :--- | :--- | :--- | :--- |
| `feeding` | `formula` | `{"amount_ml": 120, "brand": "爱他美", "stage": "1段"}` | `amount_ml` 整数 `0..500`；`brand`/`stage` 选填，前端自动沿用上次配方奶品牌 |
| `feeding` | `bottle` | `{"amount_ml": 90}` | 母乳瓶喂，`amount_ml` 整数 `0..500`（奶瓶滑块主范围 `0..240ml`） |
| `feeding` | `breast_direct` | `{"left_sec": 600, "right_sec": 480, "duration_min": 18, "last_side": "right"}` | `left_sec + right_sec >= 1`；`last_side` 用于下次推荐另一侧先喂 |
| `feeding` | `food` | `{"food_type": "solid", "food_name": "米糊", "amount": 30, "unit": "ml", "is_first_try": true, "allergy_watch_until": "2026-12-11T21:58:18Z", "acceptance": "like"}` | `food_name` 必填；`food_type`: `solid` \| `water`；`unit`: `ml` \| `g` \| `spoon`；`acceptance`: `like` \| `neutral` \| `reject`；开启 `is_first_try` 自动生成 72h 过敏观察横幅 |
| `diaper` | `dry` | `{"red_butt": false, "diaper_cream": false}` | 仅出现在时间轴，不计入嘘嘘/便便专项页 |
| `diaper` | `pee` | `{"pee_amount": "medium", "pee_color": "light_yellow", "red_butt": false, "diaper_cream": false}` | `pee_amount`: `small` \| `medium` \| `large`；`pee_color`: `clear` \| `light_yellow` \| `dark_yellow` |
| `diaper` | `poop` | `{"poop_amount": "medium", "stool_color": "golden_yellow", "is_abnormal_color": false, "consistency": ["soft"], "red_butt": false, "diaper_cream": false}` | `stool_color`: `golden_yellow` \| `yellow_green` \| `dark_green` \| `gray_white` \| `red_blood` \| `black`；后三者 `is_abnormal_color=true` 触发就医提示；`consistency` 多选：`watery`, `mushy`, `soft`, `formed`, `hard`, `mucus`, `curds`, `foamy` |
| `diaper` | `both` | 合并包含上述 `pee_*` 与 `poop_*` 字段 + `red_butt` / `diaper_cream` | 在「今日嘘嘘」与「今日便便」两个专项页同时出现并各计 1 次 |
| `sleep` | `nap` / `night_sleep` | `{"duration_min": 95}` | 进行中时 `status='in_progress'`, `end_time=NULL`；结束后计算 `duration_min`；单段不超过 24 小时；`<5 分钟` 由前端弹窗确认是否丢弃 |
| `status_note` | `temp` | `{"temp_c": 37.3, "site": "axillary"}` | `temp_c` 范围 `34.0..43.0`；`site` 默认 `axillary`（腋温） |
| `status_note` | `med` | `{"medicine_name": "维生素 D3", "dose": "1 滴"}` | `medicine_name` 必填（最长 30 字），`dose` 选填（最长 30 字） |
| `status_note` | `spit_up`（**deprecated**） | `{"severity": "small"}` | 已下线，仅保留历史记录展示与编辑；`severity`: `small`（少量）\| `large`（较多）\| `projectile`（喷射性） |
| `status_note` | `mood` | `{"mood": "happy"}` | `mood`: `happy`（开心）\| `fussy`（烦躁）\| `crying`（哭闹）\| `sleepy`（困倦） |
| `status_note` | `skin` | `{"skin_status": "脸颊轻微起皮", "is_custom": true}` | 固定四项（`正常`/`红疹`/`干燥`/`红屁屁`）时 `is_custom=false`；自定义最多 20 字，仅属于当前记录，**不写入 `family_custom_tags`** |
| `status_note` | `illness` | `{"symptoms": ["发热", "咳嗽"], "temperature_c": 38.2, "visited": true, "note": "精神一般，医生建议观察"}` | V1.2.1 新增：`symptoms`（字符串数组 ≤10 项，每项 ≤20 字）与 `temperature_c`（`34.0..43.0`）至少填一项；`visited` 布尔值（是否就医）；`note`（≤500 字）可与顶层 `CareRecord.note` 同步 |
| `status_note` | `other` | `{"text": "下午精神很好"}` | 随手记/其他日常文本记录 |

---

## 4. 关键原子操作与安全设计

### 4.1 一次性成员邀请链接原子消费

```sql
UPDATE invite_tokens
SET used_at = NOW()
WHERE token_hash = $1
  AND used_at IS NULL
  AND is_revoked = FALSE
  AND expires_at > NOW()
RETURNING family_id, member_id;
```
- 仅当返回 1 行且对应 `members.is_active = TRUE`、`families.status <> 'disabled'` 时签发会话，否则返回 `410 Gone` 或 `403 Forbidden`。

### 4.2 平台注册邀请原子兑换扣次

```sql
UPDATE registration_invites
SET used_count = used_count + 1
WHERE code = $1
  AND state = 'active'
  AND expires_at > NOW()
  AND used_count < max_uses
RETURNING id;
```
- 与创建 `families`、`members`、`babies`、`registration_invite_redemptions` 在同一数据库事务中执行；并发抢占归零时自动返回 `410 Gone`。

### 4.3 5 分钟全家庭同大类防重检测

- 语义为**全家庭同大类**：同一 `family_id` 下，任意成员/任意宝宝在 5 分钟内已有 `feeding` 或 `diaper` 记录即触发提示；V1 仅单宝宝，多宝宝时仍按全家庭口径。
- 仅当 `category IN ('feeding', 'diaper')` 且 `is_backfill = FALSE` 且 `force = FALSE` 时执行：
```sql
SELECT id, creator_id, sub_type, start_time
FROM care_records
WHERE family_id = $1
  AND category = $2
  AND is_deleted = FALSE
  AND start_time >= ($3::timestamptz - INTERVAL '5 minutes')
ORDER BY start_time DESC
LIMIT 1;
```
- 若命中则返回 `409 Conflict`（`code: DUPLICATE_WITHIN_5_MINUTES`），携带 `details.previous_record` 与 `details.minutes_ago`；前端弹出确认弹窗，用户选择「仍要保存」后携带 `force: true` 重新请求。
- 同 `id` 重试与防重是两种不同冲突：同家庭同 `id` 走幂等重放 `200`；`id` 被其他家庭占用返回 `409`（`code: RECORD_ID_CONFLICT`），不得回显其他家庭数据。

### 4.4 Redis Key 规范

| 用途 | Key 格式 | TTL | 说明 |
| :--- | :--- | :--- | :--- |
| 成员登录限流 | `rl:login:member:{ip}` / `rl:login:family:{family_code}` | 15 分钟 | 连续失败 5 次要求图形验证码或临时锁定 |
| 注册 IP / 邮箱限流 | `rl:reg:ip:{ip}` / `rl:reg:email:{email_hash}` | 24 小时 | 同 IP 24 小时最多 3 次注册 |
| 邮箱/短信验证码 | `otp:{purpose}:{channel}:{target_hash}` | 10 分钟 | 发送冷却 60 秒 |
| 成员即时踢下线 | `auth:member_ver:{member_id}` | 与 Access JWT 同长（e.g. 2h） | 停用/移除/改密/超管重置时写入最新 `token_version`，中间件比对 JWT 内版本号 |
| 管理员即时踢下线 | `auth:admin_ver:{admin_id}` | 与 Admin JWT 同长 | 强踢下线/停用/改角色时刷新 |
| 管理员一次性设置密码 | `admin:setup:{token_hash}` | 24 小时 | 创建管理员后发送一次性 `setup_url`，`/admin/auth/setup` 消费即删除 |
| 管理员当前初始化链接索引 | `admin:setup:current:{admin_id}` | 24 小时 | 重发链接时删除旧 `admin:setup:{token_hash}`，保证旧链接立即失效 |
| 图形验证码 | `captcha:{captcha_id}` | 5 分钟 | 管理后台登录与防爆破兜底 |
| App 版本清单限流 | `rl:apprel:ip:{ip}` | 1 分钟 | 同一 IP 每分钟最多 60 次 `GET /api/v1/public/app-releases/latest` |
| App 安装包下载限流 | `rl:apprel:dl:{ip}` | 1 小时 | 同一 IP 每小时最多 20 次下载启动，并发 2 连接 |

> 注意：后台「清理 Redis 缓存」接口（`POST /api/v1/admin/services/cache-clear`）**严禁删除 `auth:member_ver:*` 与 `auth:admin_ver:*`**，仅清理限流与查询缓存键。

### 4.5 对象存储归属与绑定

- `storage_objects` 唯一键为 `(bucket, object_key)`，不再全局唯一；`family_id` 为空的系统对象仅允许 `purpose='db_backup'`。
- 宝宝头像不再直接存 `object_key`，而是 `babies.avatar_object_id` 引用 `storage_objects(id)`，并由组合外键 + 触发器校验：
  - 对象必须属于同一 `family_id`；
  - `purpose='baby_avatar'`；
  - `status='active'`。
- 反馈截图改为 `feedback_screenshots(ticket_id, storage_object_id, family_id, sort_order)` 关联表，最多 4 张；截图走成员级 TUS `POST /api/v1/uploads`（`purpose='feedback_screenshot'`，无 `baby_id`），提交反馈时在 `screenshot_object_ids` 中只传 `storage_object_id`。
- 护理记录照片用途与记录类别严格匹配：`category='diaper'` 只能绑定 `purpose='diaper_photo'` 的对象；`category='status_note'` 只能绑定 `purpose='health_photo'` 的对象。上传接口的 `category` 缺省为 `diaper`，用于兼容旧客户端。护理照片由客户端静默压缩至 ≤1MB（服务端按用途校验 ≤1MB，超限返回 `413 FILE_TOO_LARGE`）。
- 相册照片/视频（`purpose='baby_album'`）与成长日记图片/视频（`purpose='diary_photo'`）保留原画质、不转码、不设产品级大小上限，服务端仅保留 **50MB** 技术保护阈值，超限返回 `413 FILE_TOO_LARGE`。日记媒体通过 `MediaAttachment.media_type`（`image` / `video`）区分类型。
- 健康档案文件使用 `purpose='health_document'`，一份文档最多 12 张图片（JPG/PNG/WebP，单张默认 ≤5MB，受后台 `max_file_size_mb` 约束）或 1 个 PDF（固定 ≤20MB），两者不可混用（混用返回 `422`），超限返回 `413 FILE_TOO_LARGE`。
- 这样即使客户端伪造 `object_key`/`object_id`，也无法把其他家庭的对象绑定到当前家庭（阻断 IDOR）。

### 4.6 审计日志 append-only

- `audit_logs` 上的触发器拒绝 `UPDATE` 与 `DELETE`；业务代码无法篡改历史。
- 180 天保留由 `purge_audit_logs_before(cutoff)` 执行：函数内部临时设置 `app.audit_retention_purge='on'` 才允许删除，并要求 `cutoff` 至少早于当前时间 30 天，避免误清近期日志。
- 审计导出 CSV 时，所有以 `= + - @` 开头的单元格必须加单引号前缀，防止公式注入。

### 4.7 家庭注销与数据清理

- 注销接口为 `POST /api/v1/family/purge`（不再使用带请求体的 `DELETE`），需密码 + 家庭 ID + `ack=true`。
- 数据库同步硬删除，事务提交后由异步任务删除对象存储中的头像、反馈截图与导出文件。
- 审计日志保留注销动作本身（`target_id` 为家庭 ID 字符串，不依赖外键），但不保留家庭业务数据。

### 4.8 自定义家庭 ID 规范（`000008`）

- `families.family_code` 升级为 `VARCHAR(20)`，数据库校验 `family_code ~ '^[a-z0-9_]{6,20}$' AND family_code ~ '[a-z0-9]'`（统一小写存储，唯一约束覆盖大小写不敏感判重，兼容存量 6 位纯数字）。
- 注册接口 `POST /api/v1/auth/register-family` 必填 `family_code`；预检接口 `GET /api/v1/public/auth/family-code-check`（IP 限流）与提交冲突均校验格式、保留词黑名单与唯一性，冲突时在 `suggestions` / `details.suggestions` 中返回最多 3 个可用替换 ID。

---

## 5. RBAC 权限矩阵（接口守卫规则）

### 5.1 移动端家庭角色（`members.role`）

| 权限项 | `super_admin` | `admin` | `editor` | `viewer` |
| :--- | :---: | :---: | :---: | :---: |
| 读取首页汇总 / 记录 / 疫苗 / 标签 | ✅ | ✅ | ✅ | ✅ |
| 新增记录 / 结束睡眠计时 / 新增标签 | ✅ | ✅ | ✅ | ❌ |
| 编辑 / 删除本人记录 | ✅ | ✅ | ✅ | ❌ |
| 编辑 / 删除他人记录 | ✅ | ✅ | 取决于 `families.allow_mutual_edit` | ❌ |
| 编辑 / 删除他人记录、日记、相册与健康档案 | ✅ | ✅ | 取决于 `families.allow_mutual_edit` | ❌ |
| 新增语音快记 / 护理拍照 / 成长日记 / 相册 / 健康档案 | ✅ | ✅ | ✅ | ❌ |
| 修改宝宝档案 / 上传头像 / 管理自定义疫苗 | ✅ | ✅ | ❌ | ❌ |
| 新增成员 / 签发邀请 / 重置普通成员密码 | ✅ | ✅ | ❌ | ❌ |
| 停用/移除/修改其他成员（含普通管理员） | ✅ | 仅非超管 | ❌ | ❌ |
| 导出健康报告数据 | ✅ | ✅ | ✅ | ❌ |
| 查看健康档案文件 | ✅ | ✅ | ✅ | ✅ |
| 解散注销家庭 | ✅ | ❌ | ❌ | ❌ |

### 5.2 管理后台角色（`admin_users.role`）

| 权限项 | `platform_super` | `ops` | `support` |
| :--- | :---: | :---: | :---: |
| 查看概览 / 家庭 / 成员邀请 / 反馈 / 日志 | ✅ | ✅ | ✅ |
| 重置家庭超管密码 / 停用恢复家庭 / 导出家庭数据 | ✅ | ❌ | ✅ |
| 处理反馈（改状态、备注、回复） | ✅ | ❌ | ✅ |
| 注册开关 / 验证开关 / 生成延期撤销注册邀请 | ✅ | ✅ | 只读 |
| 数据库 & 对象存储配置修改 / 孤儿清理 / 服务重启 / 清缓存 | ✅ | ✅ | ❌ |
| 备份目的地配置查看/保存、创建备份、媒体同步、完整导出创建/取消 | ✅ | ✅ | ❌ |
| 备份归档与完整导出列表查看 | ✅ | ✅ | ❌ |
| 备份密钥设置 / 更换 / 随机生成（`backup.key.manage`） | ✅ | ❌ | ❌ |
| 归档下载票据 / 删除归档、完整导出下载票据 / 删除导出（`backup.archive.download`） | ✅ | ❌ | ❌ |
| 疫苗目录维护与批量导入 | ✅ | ✅ | ❌ |
| 管理员账号创建 / 改角色 / 强踢 / 停用 | ✅ | 只读 | ❌ |
| 重置管理员密码 / 重发初始化链接 | ✅ | ❌ | ❌ |
| 转让平台超级管理员 | ✅ | ❌ | ❌ |
| 紧急硬删除家庭 | ✅ | ❌ | ❌ |
| 高风险运维申请审批（`ops.approve`） | ✅ | ✅ | ❌ |
| 导出操作日志 | ✅ | ✅ | 只读 |

> 平台超级管理员唯一：数据库部分唯一索引 `uq_admin_users_single_active_super` 保证最多一个 `active` 的 `platform_super`。超管变更只能通过“转让超管”或宿主机 break-glass CLI；审批人必须 ≠ 申请人。

### 5.3 管理员账号生命周期与受限 Token

| 场景 | 契约 | 关键约束 |
| :--- | :--- | :--- |
| 首次登录 | `POST /api/v1/admin/auth/login` | 若 `must_change_password = TRUE`，只签发 `scope=password_change` 的 Access Token；除 `GET/PATCH /admin/me`、`POST /admin/auth/change-password`、`POST /admin/auth/logout` 外一律 `403 MUST_CHANGE_PASSWORD` |
| 修改密码 | `POST /api/v1/admin/auth/change-password` | 校验当前密码；新密码 12–64 位、非常见口令、不含邮箱账号名；成功后 `token_version + 1` 并吊销全部 Session，必须重新登录 |
| 修改资料 | `PATCH /api/v1/admin/me` | 姓名 1–20 字；修改邮箱必须重验当前密码；改邮箱后 `token_version + 1` 并强制重登 |
| 重发初始化链接 | `POST /api/v1/admin/admins/{id}/password-reset-link` | 仅超管；需当前密码 + 原因 + `ack`；旧 `admin:setup:*` 立即删除；目标全部会话失效并置 `must_change_password=TRUE` |
| 硬删除管理员 | `DELETE /api/v1/admin/admins/{id}` | 仅超管；不能删除自己或唯一超管；仅当 `registration_invites.created_by`、`password_reset_links.created_by`、`ops_requests.requested_by` 均无记录时允许，否则 `409 ADMIN_HAS_BUSINESS_HISTORY`，只能停用 |
| 转让超管 | `POST /api/v1/admin/admins/{id}/transfer-super` | 仅当前超管；需当前密码 + 原因 + `ack`；事务内旧超管降为 `ops`、目标升为 `platform_super`；双方 Session 全部失效 |
| 停用超管 | `POST /api/v1/admin/admins/{id}/status` | 禁止停用唯一 `platform_super`，返回 `403 LAST_SUPER_ADMIN_PROTECTED` |
| 2FA 强制 | 登录响应与中间件 | `force_twofa_setup=TRUE && twofa_enabled=FALSE` 时只签发 `scope=twofa_setup`，仅允许 2FA 绑定与登出 |
| 初始超管 | 启动 `Bootstrap` | 未设置 `BOOTSTRAP_ADMIN_PASSWORD` 时使用默认口令并置 `must_change_password=TRUE`、`force_twofa_setup=TRUE`；设置后不强制改密但强制 2FA |
| Break-glass | `make admin-reset-super EMAIL=...` | 仅宿主机可执行；必要时降级现有超管并提升目标，生成 24h 一次性 setup URL，写管理员审计 |

---

## 6. Go SSR 网页路由与 App Links 约定

除 [openapi.yaml](file:///Users/user/dear-baby/api/openapi.yaml) 定义的 `/api/v1/*` JSON 接口外，Go 服务内置 SSR 渲染以下轻量页面：

| 路由 | 职责 |
| :--- | :--- |
| `GET /{$}` | 公网产品推广官网首页（功能特性、App 下载地址、使用步骤、隐私承诺与开放注册状态/邀请码直达；**不含管理端入口**） |
| `GET /invite/{token}` | 家庭成员一次性邀请 H5 落地页（微信内防拦截口令复制 + 唤起 App） |
| `GET /join/{code}` | 新家庭注册邀请 H5 落地页（展示 8 位口令与引导下载/唤醒 App） |
| `GET /reset/{token}` | 家庭超管 24 小时一次性密码重置 H5 页（只读预览不扣次数，用户点击继续后调用 `POST /api/v1/public/password-reset/{token}/views`） |
| `GET {admin_path}/*` | 管理后台服务端渲染（默认 `/admin/*`，支持 `ADMIN_PATH` 环境变量与后台 `site.admin_path` 动态热切换；静态资源 `embed.FS`） |
| `GET /.well-known/apple-app-site-association` | iOS Universal Links 配置 |
| `GET /.well-known/assetlinks.json` | Android App Links 配置 |

**管理后台前后端边界**：`{admin_path}/*`（默认 `/admin/*`）只负责页面骨架与静态资源；所有数据读写、审批、2FA、管理员邀请登录都通过 `/api/v1/admin/*` JSON 接口完成，不在 SSR 表单中隐式执行。若 `site.admin_path` 修改为自定义路径，旧路径立即返回 `404` 不作跳转。这样审批流（`ops_requests`）、2FA（`/admin/auth/2fa/*`）与管理员邀请设置密码（`/admin/auth/setup`）都有明确的契约、审计与测试入口。

---

## 7. 审查修复记录（2026-12-08）

本次针对 DDL 与 OpenAPI 的审查结论已落地为 `000003`、`000004` 两个迁移与契约修订，关键决策如下：

| 议题 | 决策 | 落地位置 |
| :--- | :--- | :--- |
| 家庭注销 | **立即硬删除**，`ON DELETE CASCADE` 清空业务数据，移除 `deleted_at/archived_at` 歧义 | `families`、`POST /api/v1/family/purge` |
| 5 分钟防重 | **全家庭同大类**，查询条件由 `baby_id` 改为 `family_id` | API-SPEC §4.3、`POST /care-records` |
| 普通成员忘记密码 | **不支持自助重置**，联系家庭管理员；验证码用途删除 `reset_password` | `/auth/verification-codes` |
| 管理后台 | 页面 SSR + **全部变更走 JSON API**；补审批、2FA、管理员邀请登录、refresh | `/api/v1/admin/*` |
| 租户隔离 | 组合外键 `(family_id, ...)`，阻断跨家庭引用 | `000003` |
| 同步游标 | `clock_timestamp()` + `(updated_at, id)` 元组 | `000003`、`GET /sync` |
| 并发编辑 | `version` 列 + `If-Match` + `412` | `000003`、PATCH 接口 |
| 对象归属 | `(bucket, object_key)` 唯一；头像/截图改对象 ID 关联 | `000004` |
| 审计日志 | append-only + 受控 180 天 purge | `000004` |
| 契约完整性 | 102 个 operation 全部补 `operationId`、`401/403/404/429`；`409` 统一 `ErrorResponse` | `openapi.yaml` |

**验证方式**：`000001`–`000004` 已在 PostgreSQL 16 容器中执行通过；28 组约束/行为探针全部通过（跨租户引用、状态组合、邮箱大小写、疫苗剂次、标签上限、连接池、自批、审计防篡改、硬删除级联等）；`000004`/`000003` 回滚脚本在干净库验证可逆；OpenAPI 通过 YAML 解析、`$ref` 解析、路径参数、operationId 唯一性与错误响应覆盖检查。

---

## 8. V1.1 / M2 / M3 阶段扩展设计（`000006_v11_growth_voice_m2_m3`）

### 8.1 新增数据表与扩展约定

| 阶段 | 表名 / 变更 | 核心职责与约束 |
| :--- | :--- | :--- |
| **V1.1 成长日记** | `growth_measurements` | 身高/体重/头围测量（`version` 乐观锁 + `(family_id, baby_id, updated_at, id)` 同步索引 + 生理上下界校验） |
| **V1.1 成长日记** | `milestone_catalog` & `growth_diary_entries` | 0~6 岁参考里程碑目录（16 项内置种子）+ 里程碑/家人寄语日记（`(baby_id, catalog_code)` 活跃唯一） |
| **V1.1 成长日记** | `diary_entry_photos` | 日记媒体关联表（最多 3 张图片 + 1 段视频，合计 ≤4；组合外键 + 触发器校验 `purpose='diary_photo'` 与图片/视频配额） |
| **V1.1 语音快记** | `voice_parse_logs` | 脱敏语音/智能文本解析调用日志，配合 `platform_settings`（`voice.enabled`、`voice.daily_quota_per_family`） |
| **M2 尿布拍照 / V1.2 日常状况拍照** | `care_record_photos` | 仅允许绑定 `category IN ('diaper', 'status_note')` 的活跃护理记录（最多 3 张）；`diaper` 记录必须使用 `purpose='diaper_photo'`，`status_note` 记录必须使用 `purpose='health_photo'`，由触发器校验 |
| **M3 多宝宝** | `babies` 扩展字段 | 新增 `is_default`（部分唯一索引保证每家庭至多一个活跃默认宝宝）、`is_archived`、`display_order` |
| **M3 微信生态** | `member_oauth_bindings` & `member_sessions` | 扩展 `platform` 支持 `wechat_miniapp`；绑定 `(provider, open_id)` 唯一且通过 `(family_id, member_id)` 隔离 |
| **M3 宝贝相册** | `baby_album_items` | 照片/视频元数据、标签（≤5）、收藏与 `(updated_at, id)` 增量同步（校验 `purpose='baby_album'`） |

### 8.2 新增 Redis Key 规范

| 用途 | Key 格式 | TTL | 说明 |
| :--- | :--- | :--- | :--- |
| 扫码登录会话 | `qr:sess:{qr_session_id}` | 3 分钟 | 存储扫码状态（`pending` / `scanned` / `confirmed` / `rejected`）、`qr_token` SHA-256 与授权目标成员；确认后仅允许一次原子消费 |
| 微信绑定票据 | `wechat:bind:{ticket}` | 10 分钟 | 未绑定微信扫码登录时签发短效票据，供成员登录后一键完成绑定 |
| 语音日配额计数 | `rl:voice:fam:{family_id}:{YYYYMMDD}` | 26 小时 | 按家庭控制每日 AI 语音/文本解析最大调用次数 |

> 清理规则保持不变：`POST /api/v1/admin/services/cache-clear` 仍仅清理 `rl:*`、`captcha:*`、`cache:*`，严禁删除 `auth:*` 与 `admin:setup:*`。

---

## 9. V1.2.1 / V1.2.2 契约对齐说明（成长中心、语音模型、健康报告与健康档案）

### 9.1 成长中心与相册 / 日记联动

| 模块 | 契约约定 | 服务端与同步语义 |
| :--- | :--- | :--- |
| **里程碑目录完成态** | `MilestoneCatalogItem` 新增只读派生字段 `achieved`（`boolean`）与 `achieved_entry_id`（`uuid \| null`） | 按同家庭、同宝宝、`entry_type='milestone'`、`catalog_code` 匹配且 `is_deleted=FALSE` 计算；软删除日记后自动恢复 `achieved=false` |
| **相册三层信息** | `BabyAlbumItem` / `CreateAlbumItemRequest` / `UpdateAlbumItemRequest` 新增 `title`（≤40）、`description`（≤500）、`message`（≤200）；`BabyAlbumItem` 新增只读 `milestone_linked`（`boolean`） | 保留 `caption`（`deprecated`）兼容老客户端；`milestone_linked` 由活跃日记 `album_refs` 派生 |
| **日记关联相册** | `GrowthDiaryEntry` / `CreateDiaryEntryRequest` / `UpdateDiaryEntryRequest` 新增 `album_refs[]`（最多 3 个 UUID）；`photo_object_ids[]` 最多 4 项，即最多 3 张图片 + 1 段视频（图片 JPG/PNG/WebP，视频 MP4/MOV）；`MediaAttachment` 新增可选 `media_type`（`image` / `video`） | 服务端校验所引相册同宝宝、同家庭、未删除；相册保存本体，日记通过 `album_refs` 引用；日记媒体按 content type 统计图片 ≤3、视频 ≤1、合计 ≤4，均使用 `purpose='diary_photo'` |
| **删除与关联保留** | 1. 删除相册（单删或 `POST /api/v1/babies/{babyId}/album/batch-delete`，1–50 个 ID 幂等）<br>2. 删除日记（`DELETE /api/v1/babies/{babyId}/diary/{entryId}?delete_linked_photos=false\|true`） | 1. 删除相册时保留 `growth_diary_entries` 文字，自动移除 `album_refs` 对被删条目的引用并刷新日记 `updated_at` 供同步<br>2. 删除日记默认保留相册照片本体并清除关联；仅当用户二次确认传 `delete_linked_photos=true` 时连带软删除关联相册条目 |

### 9.2 首页跨天统计与健康入口子类型

- **跨天统计**：`GET /api/v1/babies/{babyId}/home-summary` 当 `is_today=true` 时，`last_feed` 与 `last_completed_sleep` 跨天取当前时间之前最近一条有效记录，不受所选日期限制；历史日期则仅统计该日历日。客户端实时双卡不得仅过滤当天记录。
- **吐奶下线与生病新增**：`CareSubType.spit_up` 标记 `deprecated`（仅历史展示与编辑）；`status_note` 新增 `CareSubType.illness`（字段契约见 §3）。

### 9.3 成长中心与相册本地缓存 / 增量同步（Increment D）

- **同步来源**：成长日记以 `GET /api/v1/babies/{babyId}/growth/sync?include_diary=true` 为唯一增量来源；相册以 `GET /api/v1/babies/{babyId}/album/sync` 为增量来源。两者均按 `(updated_at, id)` 元组游标分页（`since` / `since_id`），游标持久化在客户端本地。
- **缓存优先渲染**：App 在本地存储缓存日记条目与相册条目的元数据（不含二进制），冷启动先渲染缓存，再发起增量同步刷新；服务端返回 `is_deleted=true` 的墓碑用于本地删除。
- **预签名 URL 刷新**：预签名 GET URL 短时有效，同步完成后 App 收集缓存中的 `storage_object_id`，以 ≤100 个为一批调用 `POST /api/v1/babies/{babyId}/media-urls`，按 `storage_object_id` 回填缓存中的 `url`，不重新拉取列表。
- **视频按需缓存**：视频二进制仅在用户显式选择“缓存到本机”时下载；缓存文件在本地建立索引，可单独移除或整体清理。列表与相册网格默认只下服务端缩略图（见 §10.5.1）；相册网格与大图经受管磁盘缓存（缩略图/原图分区、LRU 上限）命中复用，其余界面图片使用网络加载与 Flutter 内存缓存。
- **家庭隔离清理**：登出与切换家庭时清除本地媒体文件、家庭范围内的元数据与同步游标；设置页提供“清理缓存”入口。
- **批量刷新安全边界**：`/media-urls` 只返回调用者同家庭、purpose 为 `diary_photo` 或 `baby_album`、status 为 `active` 的对象；非法、已删除、他家的 ID 一律省略，绝不泄露对象是否存在。

### 9.4 语音识别双模式（`asr_provider`）

- 请求参数新增 `asr_provider: system | server`（默认 `system`）：
  - `system` 模式：客户端完成本地/系统转写，通过 `application/json` 上传 `transcript`（≤500 字），不上传音频；
  - `server` 模式：客户端通过 `multipart/form-data` 上传 `audio`（≤10MB）；若管理员未开启语音功能（`403`），客户端提示已关闭并引导改用文字记录，不绕过开关；ASR 不可用或超时（`503`），客户端自动回退 `system` 模式。
- 响应 `VoiceQuickRecordResponse.provider` 明确返回 `system_asr` 或 `server_asr` 供客户端标注来源。

### 9.5 健康报告接口直接重命名

- 原 `GET /api/v1/babies/{babyId}/medical-report`（`getBabiesBabyIdMedicalReport`）直接更名为 `GET /api/v1/babies/{babyId}/health-report`（`getBabiesBabyIdHealthReport`），**不保留旧路径别名**。
- 响应 `HealthReportResponse` 保留全部统计结构，并在 V1.2.2 末尾新增可选 `health_documents` 索引数组（仅返回 `id`、`doc_type`、`title`、`organization`、`document_date`、`file_count`，不嵌文件内容）。

### 9.6 健康档案（V1.2.2：`health_documents` & `health_document_files`）

- **接口集合（6 个操作）**：
  - `POST /api/v1/babies/{babyId}/health-documents/upload-url`（用途 `health_document`，图片 JPG/PNG/WebP 默认 ≤5MB、PDF 固定 ≤20MB，超限 `413 FILE_TOO_LARGE`）
  - `GET /api/v1/babies/{babyId}/health-documents`（按 `document_date DESC, id DESC` 游标分页，支持 `doc_type` 筛选与 `q` 标题/医院搜索）
  - `POST /api/v1/babies/{babyId}/health-documents`（客户端 UUID 幂等；单家庭上限 1000 份活跃文档，超限 `409 HEALTH_ARCHIVE_LIMIT_REACHED`）
  - `PATCH /api/v1/babies/{babyId}/health-documents/{documentId}`（支持 `If-Match` 乐观锁，冲突 `412`；替换附件时旧无引用对象转 `orphan`）
  - `DELETE /api/v1/babies/{babyId}/health-documents/{documentId}`（墓碑软删除，附件对象交由孤儿清理任务回收）
  - `GET /api/v1/babies/{babyId}/health-documents/sync`（`(updated_at, id)` 元组增量游标 + 墓碑 `deleted_document_ids`）
- **附件硬约束**：每份文档绑定 `1–12` 张图片或 `1` 个 PDF，图片与 PDF 不可混用（混用返回 `422`）；数据库组合外键与触发器阻断跨家庭或非 `health_document` 对象引用。
- **隐私边界**：文件仅通过短时预签名 URL 访问，不生成公开外链；管理后台对象存储仅展示 `health_document` 聚合文件数与容量统计，**严禁提供内容预览或后台下载**。

---

## 10. V1.3 可插拔私有化部署、TUS 上传与相册稳定性契约

本章节为 V1.3 增量与替换契约的唯一规格说明，与 [`api/openapi.yaml`](file:///Users/user/dear-baby/api/openapi.yaml)（136 paths / 169 operations / 139 schemas）完全对齐。

### 10.1 配置文件（`config.json`）与环境变量优先级

#### 10.1.1 `config.json` v1 正式结构

默认路径 `<data_dir>/config.json`（可通过 `--config` 或 `CONFIG_FILE` 指定，权限强制 `0600`；原子写入采用同目录 `.tmp` + `fsync` + `os.Rename`）：

```json
{
  "schema_version": 1,
  "server_id": "srv_01jfk7a8b9c0d1e2f3g4h5j6k7",
  "display_name": "亲亲宝贝家庭服务器",
  "setup": {
    "completed": false,
    "completed_at": null
  },
  "network": {
    "lan_base_url": "http://192.168.1.50:8080",
    "wan_base_url": "https://baby.example.com"
  },
  "database": {
    "backend": "sqlite",
    "sqlite": { "path": "/data/dearbaby.db", "busy_timeout_ms": 5000, "synchronous": "FULL" },
    "postgres": { "dsn": "", "host": "", "port": 5432, "db_name": "", "db_user": "", "password": "", "ssl_mode": "disable", "pool_min": 4, "pool_max": 30 }
  },
  "cache": {
    "backend": "none",
    "redis": { "addr": "", "password": "", "db": 0 }
  },
  "storage": {
    "backend": "local",
    "local": { "root_dir": "/data/media" },
    "s3": { "endpoint": "", "bucket": "", "region": "us-east-1", "access_key": "", "secret_key": "", "use_path_style": true }
  },
  "secrets": {
    "jwt_member_secret": "<首次启动自动生成 32B hex>",
    "jwt_admin_secret": "<首次启动自动生成 32B hex>",
    "totp_enc_key": "<首次启动自动生成 32B hex>",
    "media_signing_secret": "<首次启动自动生成 32B hex>",
    "family_code_feistel_key": "<首次启动自动生成 32B hex>"
  }
}
```

#### 10.1.2 优先级与 `SETUP_ENV_OVERRIDE`

- **读取优先级**：**环境变量 > `--config` / `config.json` > 默认值**（例外：若通过 CLI `--config` 明确指定路径，则定位文件本身优先使用 CLI 参数）。
- **`config_source` 口径**：仅统计三项后端与网络地址来源：`defaults`（全默认）| `file`（全由 `config.json` 显式配置且无 env 覆盖）| `mixed`（默认与 `config.json` 混合且无 env 覆盖）| `env`（至少一项被环境变量覆盖）；`env_overrides[]` 返回被覆盖的规范键路径（如 `database.backend`、`database.postgres.dsn`、`cache.redis.addr`、`storage.s3.bucket`、`network.lan_base_url`、`network.wan_base_url`）。
- **冲突检测**：当 `PUT /api/v1/admin/system/backends`、`POST /api/v1/setup/apply` 或 `PATCH /api/v1/admin/settings` 提交的字段已被环境变量锁定且传入值与有效 env 值不一致时，拒绝写入并返回 **`409 SETUP_ENV_OVERRIDE`**（`details.conflicts` 列出 `{ field, env_key, requested, effective }`）。`GET /api/v1/setup/options` 与 `GET /api/v1/admin/system/backends` 必须完整回传 `env_overrides` 数组，前端据其置灰对应表单项。
- **`server_id` 稳定不变量**：
  1. 首次启动在 setup 前生成稳定 `server_id`（建议带 `srv_` 前缀的时间有序标识，length 8–64）并同时写入配置/内存，保证 `/api/v1/public/server-info` 与 `/api/v1/setup/status` 在配置落盘前已具稳定标识。
  2. `setup/apply` 完成后同步写入 `config.json` 及业务库 `app_meta(key='server_id')`。
  3. 存量 V1.2 PostgreSQL 升级时若已有 `app_meta.server_id` 则沿用；无则回填并与 `config.json` 保持一致。
  4. 切换数据库时迁移工具保留原 `server_id`；`dear-baby restore` 恢复时严格比对备份 `manifest.json.server_id` 与目标 `app_meta.server_id` 并按确认更新。

### 10.2 Setup 模式状态机与鉴权边界

- **触发条件**：同时不存在有效 `config.json` 与足以直接启动的环境变量后端配置时，进入 `setup` 模式；若检测到完整 env 配置（如已有 `docker-compose` / V1.2 部署），直接进入正常模式并在升级迁移中回填 `server_id`。
- **端口监听与开放面**：
  - `GET /setup`（Go SSR 安装向导，`/admin` 设置页保留 `/setup` 禁止自定义占用）、`GET /healthz`、`GET /readyz`、`/.well-known/*`、`GET /api/v1/public/server-info`、`GET /api/v1/public/registration-policy`、`GET /api/v1/setup/status`、`POST /api/v1/setup/verify` 免鉴权开放。
  - `GET /api/v1/setup/options`、`POST /api/v1/setup/test`、`POST /api/v1/setup/apply` 必须校验 `SetupTokenAuth`（请求头 `X-Setup-Token`，`<data_dir>/setup.hash` SHA-256 校验，24 小时过期）。
  - 除上述路由外，setup 模式下所有业务接口与管理接口（含 `/api/v1/auth/*` 与 `Bootstrap` 默认管理员生成）全部关闭，统一返回 `503 SETUP_REQUIRED`（含 `details.setup_url: "/setup"`）；禁绝创建固定密码 `admin123` 等默认管理员。
- **完成后封闭**：`POST /api/v1/setup/apply`（新建超管密码要求 `12..64` 位）原子写完 `config.json` 并删除 `setup.hash` 后，服务端在进程内标记 `completed` 并提示**宿主机重启生效**；任何后续对 `/api/v1/setup/{verify,options,test,apply}` 的请求固定返回 **`410 SETUP_ALREADY_COMPLETED`**；`GET /api/v1/setup/status` 仍返回 `200`（`setup_required=false, setup_completed=true`）以便跳转登录页。
- **重入与 V1.2 升级**：迁移或探活失败允许使用同一未过期 Setup Token 重复调用 `/setup/test` 与 `/setup/apply`；若目标库已存在 `admin_users` 记录，`options` 返回 `admin_exists=true`，`apply` 自动跳过创建管理员（`admin_skipped_existing=true`）并沿用原管理员数据；新建 `platform_super` 默认 `must_change_password=false` 且 `force_twofa_setup=false`（除非设置 `FORCE_ADMIN_2FA=true`）。

### 10.3 服务器发现、客户端档案与 LAN/WAN 切换

- **发现端点**：`GET /api/v1/public/server-info` 返回 `ServerInfoResponse`：
  - 必填 `server_id`、`display_name`、`server_version`、`api_version`、**`min_app_version: "1.3.0"`**、`setup_required`、`setup_url: "/setup"`（仅 setup 模式非空）、`backends`（`database: sqlite|postgres`, `cache: none|redis`, `storage: local|s3`）、`capabilities`（`tus_upload`, `video_album`, `offline_geo`, **`lan_discovery: false`**）。
  - `endpoints[]` 包含按 `priority` 排序的候选 `{ type: lan|wan, url, priority }`。
- **二维码连接 payload**：固定使用自定义 Scheme URI：
  `dearbaby://server?v=1&id=<server_id>&name=<url_encoded_display_name>&lan=<url_encoded_lan_url>&wan=<url_encoded_wan_url>`
  `lan` 与 `wan` 为空时省略对应参数；客户端扫码或手动输入后先调用 `GET /api/v1/public/server-info`，以响应返回的 `server_id` 为唯一主机指纹键建立本机档案。
- **客户端多服务器隔离**：
  - `flutter_secure_storage` 按 `server_id` 隔离存储 `access_token`、`refresh_token`、`upload_token`；
  - 本机 SQLite 缓存、增量同步游标 `(since, since_id)` 与离线队列按 `server_id` 分库/分前缀隔离；
  - 切换或重新探测 LAN/WAN 时，若响应 `server_id` 与档案记录不一致，**立即阻断并拒绝携带旧 Token 请求**，弹窗提示用户重新核对服务器。
- **HTTPS 与内网 HTTP 安全边界**：对公网非私有 IP / 非 `.local` 域名强制验证系统 CA 证书；仅内网 RFC1918 IP（`10/8`、`172.16/12`、`192.168/16`）或 `.local` 允许显式弹窗确认后使用明文 `http://`（状态栏标记「内网直连 · 非加密」）。

### 10.4 TUS 1.0 可恢复上传子集契约

V1.3 废除所有 V1.0–V1.2 直传签名接口（`*/upload-url`、`*/photo-upload-url`，统一返回 `404`），全部媒体经 TUS 子集上传并由 Go 服务端落盘到当前 `storage`（`local` / `s3`）。

#### 10.4.1 `UploadPurpose` 7 项精确枚举与校验矩阵

数据库表 `storage_objects.purpose` 与 `upload_sessions.purpose` 使用同一枚举集合，**不存在 `care_photo`**：

| `purpose` | 创建入口 | `baby_id` 归属 | 角色限制 | 允许 MIME | 单文件大小上限 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `baby_avatar` | `POST /api/v1/babies/{babyId}/uploads` | 必填（校验同家庭未归档宝宝） | 仅 `admin` | `image/jpeg`, `image/png`, `image/webp` | ≤ **5 MB** (`5242880`) |
| `diaper_photo` | `POST /api/v1/babies/{babyId}/uploads` | 必填（校验同家庭） | 任意家庭成员 | `image/jpeg`, `image/png`, `image/webp` | ≤ **1 MB** (`1048576`) |
| `health_photo` | `POST /api/v1/babies/{babyId}/uploads` | 必填（校验同家庭） | 任意家庭成员 | `image/jpeg`, `image/png`, `image/webp` | ≤ **1 MB** (`1048576`) |
| `diary_photo` | `POST /api/v1/babies/{babyId}/uploads` | 必填（校验同家庭） | 任意家庭成员 | `image/jpeg|png|webp`, `video/mp4|quicktime` | ≤ **50 MB** (`52428800`) |
| `baby_album` | `POST /api/v1/babies/{babyId}/uploads` | 必填（校验同家庭） | 任意家庭成员 | `image/jpeg|png|webp`, `video/mp4|quicktime` | ≤ **50 MB** (`52428800`) |
| `health_document` | `POST /api/v1/babies/{babyId}/uploads` | 必填（校验同家庭） | 任意家庭成员 | `image/jpeg|png|webp`, `application/pdf` | 图 ≤ **5 MB**；PDF ≤ **20 MB** |
| `feedback_screenshot` | `POST /api/v1/uploads` | **必为 `NULL`**（成员级） | 任意家庭成员 | `image/jpeg`, `image/png`, `image/webp` | ≤ **5 MB** (`5242880`) |

#### 10.4.2 会话状态机、续传与幂等 `complete`

1. **会话令牌隔离**：`POST /babies/{babyId}/uploads` 或 `POST /uploads`（请求字段 `filename`, `content_type`, `size_bytes`, `sha256?`）返回相对路径 `upload_url: "/api/v1/uploads/{uploadId}"`、一次性明文 `upload_token` 与 `size_bytes`（服务端仅存 `upload_token_hash = SHA-256(token)`）；`Upload-Token` 仅允许用于 `/api/v1/uploads/{uploadId}` 与 `/complete`，**调用任意其他业务接口一律返回 `401`/`403`**；若所属成员/家庭被停用或注销，所有续传即时拒绝（`403`）。
2. **协议头与状态转移**：
   - `HEAD` / `PATCH` / `DELETE /api/v1/uploads/{uploadId}` 均必带 `Tus-Resumable: 1.0.0`（缺失或不等于 `"1.0.0"` 返回 `412 PRECONDITION_FAILED`）。
   - `PATCH` 必带 `Content-Type: application/offset+octet-stream`（否则 `415`）、`Upload-Offset`（≠ 当前 `offset_bytes` 返回 `409 UPLOAD_OFFSET_MISMATCH`，响应头带 `Upload-Offset` 与 JSON `details: { expected_offset, received_offset }`）、`Content-Length`；追加后若超过 `size_bytes` 返回 `413 FILE_TOO_LARGE`。客户端切网重试前先发 `HEAD /api/v1/uploads/{uploadId}`，从 `Upload-Offset` 续传。
   - **状态机**：`created` → `uploading` → `completed` | `cancelled` | `expired`；超时（默认 24 小时未活动，每次 `PATCH` 续期 24 小时）返回 `410 UPLOAD_SESSION_EXPIRED`；`DELETE` 幂等返回 `204` 并清理本地临时分片目录 `staging_path`（已 `completed` 则返回 `409`）。
3. **完成与头像绑定**：
   - `POST /api/v1/uploads/{uploadId}/complete` 校验 `offset_bytes == size_bytes`（否则 `409 UPLOAD_OFFSET_MISMATCH`）与 `sha256`（不匹配 `422 UPLOAD_HASH_MISMATCH`，`details: { expected_sha256, actual_sha256 }`），将流写入当前 `storage` 并创建 `storage_objects(status='active', storage_backend=..., content_hash=...)`，原子更新会话 `status='completed', storage_object_id=...`。
   - 重复调用已 `completed` 会话按 `storage_object_id` **幂等返回 `200 UploadCompleteResponse`**（`storage_object_id`, `content_type`, `size_bytes`, `sha256`, 可选相对代理 `url`），绝不重复创建对象或删流报错；响应严格禁止包含 `bucket`、`object_key` 或 S3 凭据。
   - **`PUT /api/v1/babies/{babyId}/avatar`** 改为接收 `{ "storage_object_id": "<uuid>|null" }`：校验对象必须属于当前家庭（否则 `403`）且 `purpose='baby_avatar' AND status='active'`（否则 `422`）。

### 10.5 统一短时签名媒体代理（`/api/v1/media/{mediaId}`）

- **统一短时签名媒体代理**：所有响应中的 `url`（`BabyProfile.avatar_url`、`BabyAlbumItem.url`、`MediaAttachment.url`、`HealthDocumentFile.url`、`BatchMediaURLItem.url` 等）固定返回相对路径 `/api/v1/media/{mediaId}?exp=<unix>&sig=<base64url>`，由 Flutter 按当前 `activeBaseUrl` 拼接加载。
- **校验与流式代理**：服务端校验 `sig = Base64URL(HMAC-SHA256(media_signing_secret, mediaId + ":" + exp))`、当前时间 `<= exp`（默认 TTL 受系统设置控制）、`storage_objects.status = 'active'` 且对应家庭非 `disabled`，随后由后端从 `local` 文件或 `s3` 代理读取并输出 `Accept-Ranges: bytes`、`ETag`、`Cache-Control` 与 `200`/`206`（`Range` 越界返回 `416`）。

#### 10.5.1 服务端缩略图 variant 与派生数据口径（V1.4）

- **variant 签名**：`GET /api/v1/media/{mediaId}?variant=thumb&exp=<unix>&sig=<base64url>`；签名兼容规则——无 `variant` 时载荷为 `mediaId:exp`（旧客户端不变），`variant=thumb` 时载荷为 `mediaId:exp:thumb`，显式 `variant=original` 时新旧两种载荷（`mediaId:exp` 与 `mediaId:exp:original`）均可通过；未知 `variant` 值返回 `422 INVALID_ARGUMENT`，签名被篡改返回 `401`。`variant=thumb` 且缩略图未就绪（`none/pending/failed/unavailable`）返回 `404 MEDIA_THUMBNAIL_NOT_READY`，同时对 `none|failed` 懒入队生成；就绪后忽略 `Range` 固定返回 `200` 全量派生图，`ETag` 为不透明字符串 `"{mediaId}-thumb-{thumb_size_bytes}-{thumb_updated_at_unix}"`（缩略图重新生成后必然变化，客户端仅将其用于 `If-None-Match` → `304`）、`Cache-Control: private, max-age=300`、`Content-Type` 以派生对象为准（原图路径的 Range/ETag/304 语义不变）。派生图调试响应头可带 `X-Thumbnail: ready|unavailable`（非契约字段）。
- **响应字段**：`MediaAttachment`、`BabyAlbumItem`、`HealthDocumentFile`、`BatchMediaURLItem`、`UploadCompleteResponse` 新增只读 `thumb_url`（仅 `thumb_status='ready'` 时签发短时相对签名 URL，否则 `null`）与 `thumb_status` 枚举 `none|pending|ready|failed|unavailable`（契约 schema `ThumbStatus`）；`GET /api/v1/public/server-info` 新增能力位 `media_thumbnails`、`video_poster`。
- **storage_objects 派生列**（PG `000018` / SQLite `0005` 双引擎等价）：`thumb_status VARCHAR(12) NOT NULL DEFAULT 'none' CHECK(none|pending|ready|failed|unavailable)`、`thumb_object_key TEXT`、`thumb_content_type VARCHAR(64)`、`thumb_size_bytes BIGINT CHECK(>=0)`、`thumb_width/thumb_height INT CHECK(>0)`、`thumb_updated_at TIMESTAMPTZ`；部分索引 `idx_storage_objects_thumb_pending(status, thumb_status) WHERE status='active'`。
- **生成管线**：上传完成入队；进程启动补齐扫描（`thumb_status='none'` 的适用对象，每次启动另重试一轮 `failed`）；读取侧对 `none|failed` 懒入队（`failed` 受单项冷却约束）。全程有界工作池 + per-media 单飞去重，派生键固定 `{原 object_key}.thumb.jpg`。图片纯 Go 解码缩放（长边 ≤960px、JPEG Q80，解码失败置 `failed`）；视频靠可选系统 `ffmpeg`（`FFMPEG_PATH` 或 `PATH`，超时 30s）抽首帧（0s 优先、失败回退 0.5s），无 `ffmpeg` 置 `unavailable` 且不影响原媒体链路。适用用途：`baby_album`、`diary_photo`、`diaper_photo`、`health_photo`、`health_document` 且内容为 `image/*`|`video/*`（PDF 与 `baby_avatar`、`feedback_screenshot` 不生成）。
- **备份/归档口径**：派生文件与原文件同存储同目的地（`{key}.thumb.jpg`），本地全量备份按目录打包天然包含；S3 后端仅导清单（数据库导出含 `thumb_*` 六列元数据），完整恢复依赖外部对象备份。派生对象可由原文件确定性重建：离线迁移默认不搬媒体字节，迁后 `ready` 行可能无对应派生文件，由下述请求时自愈重建。
- **就绪自愈与孤儿清理**：`thumb_status='ready'` 但派生文件缺失时，`variant=thumb` 请求把状态重置 `none` 并入队重建、返回 `404 MEDIA_THUMBNAIL_NOT_READY`。启动期补齐只扫 `thumb_status='none'`（不对存量 `ready` 逐个 HEAD 校验，成本不可控），一致性由请求时自愈兜底。删除口径：原对象软删仅置 `orphan`（行还在、派生键可查），管理员孤儿清理删除原文件时同步删除其派生文件；家庭注销硬删（含管理员按码注销、停用保留期自动清理）同删派生文件。孤儿清单以 `storage_objects` 行状态为准，派生文件无独立行、不会被当孤儿单独列出，清理前二次核对原行状态。

### 10.6 相册双媒体、去重、月分组与离线地理编码

- **扩展字段（`baby_album_items`）**：`taken_offset_minutes`（`SMALLINT NULL`, `-720..840`）、`taken_month`（`CHAR(7) NOT NULL`, `YYYY-MM`）、`taken_latitude`/`taken_longitude`（必须成对写入或成对置空）、`location_city`/`location_district`（≤40 字）、`location_source`（`exif_gps|offline_geo|manual|none`）、`metadata_source`（`exif|file|manual|none`）、`content_hash`（`CHAR(64) NULL`, lowercase hex sha256，响应只读）。
- **月分组与时区口径**：入库由服务端按 `taken_at + taken_offset_minutes` 计算 `taken_month`（偏移缺失时按 UTC 兜底）；`GET /api/v1/babies/{babyId}/album?month=YYYY-MM&tz=...` 对有偏移条目直接匹配 `taken_month`，对无偏移条目按传入 IANA `tz`（缺省 `Asia/Shanghai`）换算的 UTC 区间兜底。
- **两层 SHA-256 去重与部分唯一索引**：
  1. **上传前预检**：`POST /api/v1/babies/{babyId}/uploads`（`purpose=baby_album` + `sha256`）命中 `(family_id, baby_id, content_hash) WHERE is_deleted = FALSE` 时返回 `200` 与 `already_exists=true`、`existing_album_item`，客户端跳过上传。
  2. **并发兜底**：部分唯一索引 `uq_baby_album_dedup`（`(family_id, baby_id, content_hash) WHERE content_hash IS NOT NULL AND is_deleted = FALSE`）保证跨家庭/跨宝宝彼此独立、软删除后自动释放允许重新导入；若两台设备并发上传同图，先入库者胜出，后调用 `POST /album` 捕获唯一冲突后将本次多余 `storage_object_id` 转标 `orphan` 并幂等返回 `200`（带响应头 `X-Deduplicated: true`）。
- **人工优先级与隔离不变量**：当用户设置 `metadata_source='manual'` 或 `location_source='manual'` 后，后续同步/自动重扫不得覆盖用户手动修改；相册批量导入只写入 `baby_album_items`，**严禁隐式创建 `care_records`**。
- **离线地理反查（`POST /api/v1/geo/reverse`）**：单次 `points` 限 `1..50` 组坐标 `{ id?, lat, lng }`；底层内置源自 GeoNames 的只读 SQLite R*Tree 库（≤10MB，CC BY 4.0，随镜像/发布包附带 `NOTICE`/许可归属，不访问外网）。响应按入参顺序返回 `{ id?, matched, country?, admin1?, city?, district? }`；未命中返回 `matched: false`；离线地名库缺失或损坏时返回 **`503 GEO_NOT_AVAILABLE`**，客户端静默降级留空城市文本，不影响导入与浏览。

### 10.7 PostgreSQL `000015` 与 SQLite `0001_init` 双引擎等价规范

#### 10.7.1 新增与扩展表结构对照

| 表 / 变更 | PostgreSQL（`migrations/postgres/000015_v13_private_deployment.up.sql`） | SQLite（`migrations/sqlite/0001_init.sql`） |
| :--- | :--- | :--- |
| `schema_migrations`（新增） | `version INT PK, name VARCHAR(120) NOT NULL, checksum CHAR(64) NOT NULL, applied_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()` | `version INTEGER PRIMARY KEY, name TEXT NOT NULL, checksum TEXT NOT NULL, applied_at TEXT NOT NULL` |
| `app_meta`（新增） | `key VARCHAR(64) PK, value TEXT NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()` | `key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL` |
| `sequences`（SQLite 专用） | *（PG 沿用 `000005` 原生 `SEQUENCE`）* | `name TEXT PRIMARY KEY, current_value INTEGER NOT NULL DEFAULT 0`（种子 4 条运行序列） |
| `app_flags`（新增） | `key VARCHAR(64) PK, value TEXT NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()`（种子 `audit_retention_purge='off'`） | `key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL` |
| `ephemeral_kv`（新增，支持 `cache=none`） | `key VARCHAR(200) PK, value TEXT NOT NULL, expires_at TIMESTAMPTZ NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()` + `idx_ephemeral_kv_expires` | `key TEXT PRIMARY KEY, value TEXT NOT NULL, expires_at TEXT NOT NULL, updated_at TEXT NOT NULL` + `idx_ephemeral_kv_expires` |
| `upload_sessions`（新增） | `id UUID PK, family_id UUID FK, baby_id UUID NULL, member_id UUID NOT NULL, purpose VARCHAR(32) CHECK(7 enums), filename VARCHAR(255) NOT NULL, content_type VARCHAR(64) NOT NULL, size_bytes BIGINT NOT NULL, sha256 CHAR(64) NULL, upload_token_hash CHAR(64) NOT NULL UNIQUE, offset_bytes BIGINT NOT NULL DEFAULT 0, status VARCHAR(16) CHECK(created/uploading/completed/expired/cancelled), staging_path TEXT NOT NULL, storage_backend VARCHAR(16) NULL CHECK(local/s3), storage_key TEXT NULL, storage_object_id UUID NULL, expires_at TIMESTAMPTZ NOT NULL, created_at/updated_at TIMESTAMPTZ` + `CHK(purpose/baby_id)` + `CHK(completed => storage_object_id IS NOT NULL)` | 同名列与 CHECK/UNIQUE 约束；外键跨家庭一致性通过单列 `REFERENCES` + 触发器校验 |
| `backup_jobs`（新增） | `id UUID PK, backup_type VARCHAR(20) CHECK(full/manual), database_backend VARCHAR(16) CHECK(sqlite/postgres), storage_backend VARCHAR(16) CHECK(local/s3), include_media BOOLEAN DEFAULT TRUE, archive_path TEXT NOT NULL, manifest_sha256 CHAR(64) NULL, size_bytes BIGINT DEFAULT 0, duration_ms INT DEFAULT 0, status VARCHAR(20) CHECK(running/success/failed), error_message TEXT NULL, created_by UUID NULL REFERENCES admin_users(id) ON DELETE SET NULL, started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ NULL` + `uq_backup_jobs_one_running` | 同名列（`BOOLEAN` 映射 `INTEGER CHECK(IN (0,1))`）+ 同部分唯一索引 |
| `storage_objects`（扩展） | 新增 `storage_backend VARCHAR(16) NOT NULL DEFAULT 's3'`, `content_hash CHAR(64) NULL`；唯一键改为 `uq_storage_objects_backend_bucket_key(storage_backend, bucket, object_key)` | 初始表即含 `storage_backend`（默认 `'local'`）与 `content_hash` + 同唯一键 |
| `baby_album_items`（扩展） | 新增 `taken_offset_minutes SMALLINT NULL`, `taken_month CHAR(7) NOT NULL`, `taken_latitude DOUBLE PRECISION NULL`, `taken_longitude DOUBLE PRECISION NULL`, `location_city VARCHAR(40) NULL`, `location_district VARCHAR(40) NULL`, `location_source VARCHAR(16) DEFAULT 'none'`, `metadata_source VARCHAR(16) DEFAULT 'none'`, `content_hash CHAR(64) NULL`；按 `Asia/Shanghai` 回填存量 `taken_month`；建 `uq_baby_album_dedup` 与 `idx_baby_album_month` | 初始表全量对齐并建相同索引与触发器 |

#### 10.7.2 类型、时间游标与触发器等价约束

1. **类型映射**：`UUID` → `TEXT`（36 字符小写 UUID）；`TIMESTAMPTZ` → **固定 24 字符 UTC 毫秒格式 `2006-01-02T15:04:05.000Z`**（与 `server/internal/repo/sqlite.go` 的 `sqliteTimeLayout` 一致；严禁使用 `RFC3339Nano` 可变小数位，保证 `(updated_at, id)` 游标严格全序）；`DATE` → `YYYY-MM-DD`；`JSONB` / `TEXT[]` → JSON 文本 + `json_valid()` CHECK；`BOOLEAN` → `INTEGER CHECK IN (0,1)`；`NUMERIC` → `REAL`（Go 侧按业务精度舍入）；`INET` → `TEXT`；`SEQUENCE` → SQLite `sequences` + `BEGIN IMMEDIATE ... RETURNING`。
2. **SQLite 列级 `ON DELETE SET NULL (col)` 等价实现**：`000011` 中 PostgreSQL 15 语法 `FOREIGN KEY (family_id, avatar_object_id) REFERENCES storage_objects(family_id, id) ON DELETE SET NULL (avatar_object_id)` 在 SQLite 不合法；SQLite Schema **改为单列 `REFERENCES parent(id) ON DELETE SET NULL`**，并辅以 **`BEFORE INSERT` / `BEFORE UPDATE` 触发器校验 `NEW.col` 所属 `family_id = NEW.family_id`**（适用于 `babies.avatar_object_id`、`growth_diaries.cover_object_id`、`growth_milestone_records.cover_object_id`、`upload_sessions.baby_id` 等）。
3. **存量 PG 升级 baseline 规则**：由于不同环境历史 PG 迁移停留在 `000010`–`000014` 不等且无 `schema_migrations` 表，自动升级引擎按**逐版本结构指纹探针**（`000001`–`000014` 依次检查对应表/列/约束指纹）登记已存在版本后再执行后续迁移至 `000015`，禁止盲目假设全量为 `000014`。
4. **事务与并发**：SQLite 写连接池推荐 `MaxOpenConns(1)`（或读写分离）+ WAL + `busy_timeout=5000`，写事务显式使用 **`BEGIN IMMEDIATE`** + `version` OCC 校验替代 PG `FOR UPDATE`。

### 10.8 备份、恢复与管理端敏感操作边界

- **敏感操作审计**：`PUT /api/v1/admin/system/backends`、`POST /api/v1/admin/system/backups`、`POST .../download-ticket`、`POST .../delete` 全部强制携带 `SensitiveActionGuard`（`reason` 最短长度统一为 **`4`** 字符）并写入只追加审计日志；`ops_requests` 保留 `service_restart` 与 `family_export`（历史 `manual_backup`/`backup_download` 行保留只读）。
- **备份包规范（V1.5 加密归档，取代 V1.3 明文禁令）**：
  - 数据库与配置全量归档：内层 tar.gz（数据库转储 + 完整 `config.json` + `manifest.json`（scheme 2、`includes_secrets=true`、`key_id`、`server_id`、后端类型、对象清单）），外层 `DEARB0001` 加密容器（AES-256-GCM 1MiB 分块；HKDF-SHA256 以 `server_id` 为盐、固定 info 派生加密密钥与 KeyID（`KID-XXXX-...`））。`AdminBackupJob.key_id` / `archive_filename` / `destination_type` 记录归属。备份密钥明文仅在设置/随机生成响应中出现一次，落库仅存 KEK 包裹值，永不回显、不写日志；生成接口的明文必须由管理员当场保存，丢失后只能轮换新密钥且旧归档不可恢复。
  - `storage=s3` 时仅备份数据库、配置与对象元数据清单，**不经应用服务器中转 S3 对象字节**、不承诺代下载第三方桶内媒体。
  - 旧 V1.3 明文归档（`includes_secrets=false`、不含密钥）仍可下载；恢复含密钥归档必须走解密路径，KeyID / `server_id` 不匹配或解密失败在写盘前拒绝（`BACKUP_KEY_MISMATCH` / `BACKUP_DECRYPTION_FAILED`，均为 401）。
- **备份目的地与路径**：`local_mount` / `webdav` 二选一，`db_config_path`（数据库与配置保存路径）与 `media_path`（媒体保存路径）独立且必填；规范化去尾斜杠，拒绝 `..`、根目录、两路径相同或互相包含；本地路径禁止与 `DATA_DIR` / `DATA_DIR/media` / `DATA_DIR/incoming` 重叠。错误码：`BACKUP_PATH_INVALID`（格式类）/ `BACKUP_PATH_OVERLAP`（重叠类），均 400。WebDAV 未填密码拒绝保存（`400 WEBDAV_PASSWORD_REQUIRED`）；`webdav_skip_tls=true` 必须携带守卫 `ack=true` 并二次验密、审计；WebDAV 密码落库包裹、不回显，`GET backup-config` 仅返回 `webdav_password_configured`。
- **权限与二次验密**：`backup.config.read/write`、`backup.run`、媒体同步与完整导出创建（`platform_super`/`ops`）；`backup.key.manage`（仅 `platform_super`）；`backup.archive.read`（列表）；`backup.archive.download`（下载票据、删除归档、导出下载/删除，仅 `platform_super`）。设置/更换密钥、生成密钥、下载、删除类敏感操作必须 `SensitiveActionGuard`（`ack=true` + `reason` 4–300 字 + 管理员密码二次校验）并写审计。
- **媒体增量同步**（仅 `storage=local`；S3 返回 `409 MEDIA_SYNC_UNAVAILABLE_S3`）：按相对路径组织，大小+mtime 快速跳过、内容 SHA-256 比对判定新增/变更；默认仅同步 `originals/`（含 legacy `families/**`），配置 `sync_thumbnails=true` 后才同步 `thumbnails/`；单文件失败落 `backup_media_failures`（相对路径+状态码/原因），可 `retry-failed` 仅重试失败项；源文件删除不删除备份目的地历史文件。运行中重复触发 `409 MEDIA_SYNC_IN_PROGRESS`。
- **完整归档导出**：异步作业，创建先预检输出磁盘余量（`409 EXPORT_DISK_INSUFFICIENT`），状态含进度字节数、可取消（重复创建 `409 EXPORT_IN_PROGRESS`）、72h 到期自动清理、下载票据 60s 单次、完成时落 SHA-256；媒体按拍摄/记录年月（入档盖章 `storage_objects.archive_month`，Asia/Shanghai）组织且不加密、不含缩略图；database/config/catalog 部分强制加密。
- **保留策略**：每目的地保留最新 `retention_keep` 份 + 每月首份（V1.5 设计 §4.4），超限归档在备份成功后清理并审计。
- **通知**：`admin_notifications`（`dedup_key` 唯一去重）供后台铃铛读取，受系统设置 `notify_backup_failure` / `notify_cert_expiring` 开关门控；HTTPS 证书临期（≤30 天）/过期通知联动服务健康 API 节点状态（warning/down）。`GET /api/v1/admin/system/tls-certificate` 返回模式（`builtin_self_signed`/`custom`/`reverse_proxy`/`disabled`）、主题/SAN/签发者/有效期/剩余天数/SHA-256 指纹，永不返回私钥。
- **下载两步票据**：先 `POST /download-ticket`（`AdminBearerAuth` + `SensitiveActionGuard`）签发 60 秒单次有效相对 `download_url`，再 `GET /download?ticket=...`（`security: []`、原子消费 `ticket`，不允许直传 Bearer 绕过下载流）。
- **离线 CLI**：
  - `dearbaby-server archive export --from sqlite|postgres --dsn <dsn> --out <archive.tar.gz> [--drop-media]`
  - `dearbaby-server archive import --to sqlite|postgres --dsn <dsn> --in <archive.tar.gz> [--identity keep|adopt] [--secrets keep|strip] [--reset-admin-2fa] [--report <json>]`
  - `dearbaby-server migrate --from <backend> --from-dsn <dsn> --to <backend> --to-dsn <dsn> [--drop-media] [--identity keep|adopt] [--secrets keep|strip] [--reset-admin-2fa] [--report <json>] [--keep-archive <path>]`
  - `dearbaby-server restore --backup <tar.gz.enc> --config <config.json> --backup-key <密钥>（或 --backup-key-file <path>）[--media <备份媒体目录>]`（V1.5 加密归档先解密到临时文件、校验 KeyID 与 `server_id` 后再解包恢复；恢复后重置全库 `token_version` 强制全端重登；`--media` 按相对路径拷回备份媒体树）。不提供在线一键覆盖恢复接口。
  - 归档格式 `dear-baby-archive` v1：`manifest.json`、`schema.json`、`sequences.json`、`data/<table>.jsonl`、`checksums.sha256`；时间统一 UTC 毫秒；不含任何密钥。`archive export|import` 与 `migrate` 均为离线、双向、引擎中立；`migrate` 是两者组合，中间归档默认写临时文件。
  - v1 只导入空目标（`families=0` 且 `admin_users=0`），不支持合并、热迁移或双写；媒体字节不在范围内，`--drop-media` 用于「只迁记录」，`migrate-media` 不提供。
  - `migrate-media`（`local` ↔ `s3` 对象搬迁并更新 `storage_backend`）尚未实现，不在本迁移命令范围内。

### 10.9 V1.3 新增与收口错误码矩阵

| HTTP 状态 | `ErrorResponse.code` | 触发条件 | `details` 结构 | 客户端处理与重试策略 |
| :--- | :--- | :--- | :--- | :--- |
| `401` | `SETUP_TOKEN_INVALID` / `SETUP_TOKEN_EXPIRED` | Setup Token 错误、缺失或超过 24h | `{}` / `{ "expired_at": "RFC3339" }` | 提示检查宿主机日志或重新生成令牌；不自动重试 |
| `401` | `MEDIA_SIGNATURE_INVALID` | 媒体代理 `sig` 非法或已过期 `exp` | `{ "expired": bool }` | 自动调用 `/media-urls` 批量刷新相对路径后重试一次 |
| `403` | `FORBIDDEN` | 跨家庭 `storage_object_id` 绑定（IDOR）、非 `admin` 传 `baby_avatar`、`Upload-Token` 越权访问其他接口 | `{}` | 阻断并提示无权操作；不自动重试 |
| `404` | `UPLOAD_SESSION_NOT_FOUND` | `uploadId` 不存在或不属于当前令牌 | `{}` | 停止续传；允许点击重新上传创建新会话 |
| `409` | `SETUP_ENV_OVERRIDE` | 提交值与环境变量强制覆盖值不一致 | `{ "conflicts": [{ "field": string, "env_key": string, "requested": string, "effective": string }] }` | 高亮并锁定只读表单项；不自动重试 |
| `409` | `BACKEND_SWITCH_REQUIRES_MIGRATION` | 目标库/存储非空且未传 `acknowledge_no_migration: true` | `{ "target": string, "backend": string, "existing_count": int }` | 提示运行 CLI 迁移工具或显式二次确认覆盖关联 |
| `409` | `RESTART_REQUIRED` | 已有待重启变更时执行冲突运维操作 | `{ "changed_at": "RFC3339" }` | 提示宿主机重启服务生效 |
| `409` | `BACKUP_IN_PROGRESS` | 已有备份任务处于 `running` 状态时重复触发 | `{ "running_backup_id": uuid }` | 提示等待当前备份完成 |
| `400` | `BACKUP_PATH_INVALID` | 备份路径为空 / 相对路径 / 根目录 / 含 `..` 段 | `{}` | 按提示修正路径（须为独立子目录） |
| `400` | `BACKUP_PATH_OVERLAP` | 两条保存路径相同或互相包含，或本地路径与 `DATA_DIR` 及其 `media`/`incoming` 子目录重叠 | `{}` | 改用与运行目录不重叠的独立路径 |
| `400` | `WEBDAV_PASSWORD_REQUIRED` | WebDAV 目的地未设置密码 | `{}` | 填写 WebDAV 密码后重试 |
| `401` | `BACKUP_KEY_MISMATCH` | 恢复（CLI）时密钥 KeyID 与归档头不一致 | `{}` | 使用归档 `key_id` 对应的密钥；不自动重试 |
| `401` | `BACKUP_DECRYPTION_FAILED` | 恢复（CLI）时解密或完整性校验失败 | `{}` | 核对密钥与归档完整性，不写盘 |
| `409` | `BACKUP_KEY_NOT_CONFIGURED` | 未设置备份密钥时创建备份或完整导出 | `{}` | 先由平台超管设置备份密钥 |
| `409` | `BACKUP_DESTINATION_NOT_READY` | 备份目的地未配置完成（含 cron 表达式非法） | `{}` | 完成目的地配置并通过连通测试 |
| `409` | `MEDIA_SYNC_UNAVAILABLE_S3` | `storage=s3` 时触发媒体增量同步 | `{}` | 依赖 S3 版本/生命周期或外部备份 |
| `409` | `MEDIA_SYNC_IN_PROGRESS` | 已有媒体同步 `running` 时重复触发 | `{}` | 等待当前同步完成 |
| `409` | `EXPORT_IN_PROGRESS` | 已有完整导出运行中重复创建 | `{}` | 等待完成或先取消 |
| `409` | `EXPORT_DISK_INSUFFICIENT` | 输出位置磁盘余量不足以预估导出体积 | `{}` | 释放空间或更换输出位置 |
| `409` | `UPLOAD_OFFSET_MISMATCH` | `PATCH` `Upload-Offset` 或 `/complete` 总字节与服务端不一致 | `{ "expected_offset": int64, "received_offset": int64 }` | 先发 `HEAD /api/v1/uploads/{id}` 对齐后重传（最多纠偏 3 次） |
| `410` | `SETUP_ALREADY_COMPLETED` | 设置完成后访问 `/setup/{verify,options,test,apply}` | `{ "completed_at": "RFC3339" }` | 引导跳转登录页，停止调用向导接口 |
| `410` | `UPLOAD_SESSION_EXPIRED` | 上传会话超过 24h 过期或已取消 | `{ "expired_at": "RFC3339" }` | 重建上传会话并从第 0 片重新上传 |
| `412` | `PRECONDITION_FAILED` | `If-Match` 版本冲突，或 TUS `Tus-Resumable` 缺失/非 `"1.0.0"` | `{}` | 刷新实体版本或补正 `Tus-Resumable: 1.0.0` 请求头 |
| `413` | `FILE_TOO_LARGE` | 字节数超过该 `purpose` 限额（1/5/20/50MB） | `{ "max_bytes": int64, "purpose": string }` | 停止重试，提示压缩或更换较小文件 |
| `415` | `UNSUPPORTED_MEDIA_TYPE` | 分片非 `application/offset+octet-stream` 或不支持的 MIME | `{}` | 修正请求头或跳过不支持格式 |
| `422` | `BACKEND_TEST_FAILED` | 候选/当前后端连通性或读写测试失败 | `{ "backend": string, "reason": string }` | 阻断保存/应用，展示排查原因 |
| `422` | `UPLOAD_HASH_MISMATCH` | `/complete` 计算的 SHA-256 与声明不符 | `{ "expected_sha256": string, "actual_sha256": string }` | 标记校验失败，需新建会话重传 |
| `503` | `SETUP_REQUIRED` | setup 模式下访问业务或管理端点 | `{ "setup_url": "/setup" }` | 引导管理员前往相对 `/setup` 完成配置 |
| `503` | `BACKEND_UNAVAILABLE` | 依赖后端异常（如缺少 `pg_dump`、S3 临时不可达） | `{ "backend": string, "missing_tool"?: string }` | 读/TUS complete 允许退避重试；缺工具不自动重试 |
| `503` | `GEO_NOT_AVAILABLE` | 离线 GeoNames 库缺失或损坏 | `{}` | 静默降级留空城市/区县，允许相册正常导入 |
| `0` *(本地)* | `NETWORK_ERROR` / `SERVER_ID_MISMATCH` | 网络超时/TLS 失败（500 不切换）或探测返回错误 `server_id` | `{ "expected_server_id"?: string, "actual_server_id"?: string }` | `NETWORK_ERROR` 退避并重探 LAN/WAN；`SERVER_ID_MISMATCH` 立即全屏阻断 |

## 11. V1.3.1 App OTA 升级契约

### 11.1 发布模型

- `app_releases` 每个 `(platform, channel)` 至多一条 `is_current = true`；发布历史包即回滚。
- Android 记录必须包含 `file_name`、`size_bytes`、`sha256` 与 `storage_object_id`；iOS 记录必须包含 `external_url`。
- 软删除只允许非当前版本；删除时同步清理存储对象，保留最近 `retention` 个版本。存储对象清理为 best-effort：清理失败不阻塞软删除，也不返回 `503`。

### 11.2 升级策略

接口清单：

- 公开：`GET /api/v1/public/app-releases/latest`（版本检查）、`GET /api/v1/public/app-releases/{releaseId}/download`（Android 安装包下载）。
- 管理：`GET|POST /api/v1/admin/system/app-releases`（列表/上传）、`PUT /api/v1/admin/system/app-releases/policy`（策略）、`POST /api/v1/admin/system/app-releases/{releaseId}/publish`（发布/回滚）、`POST /api/v1/admin/system/app-releases/{releaseId}/delete`（软删除）。

`platform_settings['app_update.policy']`：

```json
{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}
```

`GET /api/v1/public/server-info` 的 `min_app_version` 读取该策略；缺失时回退 `1.3.0`。`ios_store_url` 为 `null` 或空字符串均表示未配置，服务端读取时统一归一化为空字符串。

### 11.3 下载语义

- 公开下载不要求认证，只允许未删除的发布记录；服务端从 local/S3 流式代理，不返回对象 key 或签名 URL。
- 支持单区间 `Range` 与 `If-Range`；`ETag` 固定为 `"sha256:<hash>"`；非法区间返回 `416`。
- 清单按 IP 限流 60 次/分钟（`rl:apprel:ip:{ip}`）；下载启动按 IP 限流 20 次/小时（`rl:apprel:dl:{ip}`），并发 2 连接。

### 11.4 审计

发布、回滚、策略更新、删除写入 `audit_logs`（`module=config`），记录发布 ID、版本、build、SHA-256 与操作原因。

### 11.5 错误码

| HTTP 状态 | `ErrorResponse.code` | 触发条件 | 客户端处理 |
| :--- | :--- | :--- | :--- |
| `400` | `INVALID_PLATFORM` | `platform` 缺失或非 `android`/`ios` | 修正请求参数后重试 |
| `400` | `INVALID_APK` | 上传文件不是合法 ZIP 或缺少 `AndroidManifest.xml` | 提示重新选择正确 APK，不自动重试 |
| `400` | `INVALID_RELEASE_METADATA` | 版本、build、链接等元数据非法或缺失 | 高亮错误字段，修正后重试 |
| `404` | `RELEASE_NOT_FOUND` | `releaseId` 不存在或已删除 | 停止操作并刷新列表 |
| `404` | `RELEASE_FILE_NOT_FOUND` | 发布记录存在但无可下载安装包文件 | 提示该版本不可下载，刷新版本信息 |
| `409` | `RELEASE_VERSION_EXISTS` | 同平台同版本号已存在 | 提示更换版本号，不自动重试 |
| `409` | `RELEASE_IS_CURRENT` | 尝试删除当前发布版本 | 提示先发布其他版本再删除 |
| `413` | `RELEASE_UPLOAD_TOO_LARGE` | 安装包超过 300MB | 提示压缩或改用外部分发，不重试 |
| `503` | `RELEASE_STORAGE_UNAVAILABLE` | 存储后端不可用导致上传/读取失败 | 允许退避重试；持续失败提示检查存储后端 |
| `416` | `RANGE_NOT_SATISFIABLE` | `Range` 头非法或越界 | 回退为完整下载或修正区间后重试 |
