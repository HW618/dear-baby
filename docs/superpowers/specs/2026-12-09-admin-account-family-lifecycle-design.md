# 管理后台账号生命周期、家庭删除与初始超管设计

- 状态：已批准（实施中）
- 日期：2026-12-09
- 范围：`server/` 管理后台（Go SSR + `/api/v1/admin/*`）、`api/openapi.yaml`、`docs/API-SPEC.md`、`docs/PRD.md`
- 非范围：App 家庭端、付费套餐、在线切换数据库类型、对象存储历史迁移

---

## 1. 背景与问题校正

当前管理后台的账号能力只覆盖“登录、2FA、改角色、强踢、停用”，缺少完整的生命周期；家庭管理只能停用，不能硬删；初始超管虽然有环境变量，但默认值硬编码且不强制改密。

设计前先校正两条事实，避免在错误前提上做方案：

1. **服务端目前允许创建多个 `platform_super`**。创建弹窗包含该选项（`server/internal/web/static/admin.js`），`CreateAdmin` 也接受（`server/internal/service/admin_auth_service.go`）。真正缺失的是“唯一 active 超管”的数据库约束与并发保护，而不是一个前端限制。
2. **家庭硬删除已经存在**，入口在家庭超管侧：`FamilyRepo.PurgeFamily` 会级联删除家庭业务数据、吊销成员 token、异步清理 S3、写入审计（`server/internal/repo/family_repo.go`）。后台缺的是复用入口、权限与审计口径，不是从零实现。

同时，`BOOTSTRAP_ADMIN_EMAIL`、`BOOTSTRAP_ADMIN_PASSWORD`、`BOOTSTRAP_ADMIN_NAME` 已存在（`server/internal/config/config.go`），但：

- 默认密码 `dearbaby2026` 硬编码在源码；
- bootstrap 创建时 `force_twofa_setup = FALSE`；
- `admin_users` 没有 `must_change_password`，登录后无法强制改密；
- 没有自助改密、重发初始化链接、删除管理员、转让超管等接口。

---

## 2. 已确认的产品决策

| 编号 | 决策 | 说明 |
| :--- | :--- | :--- |
| D1 | **唯一超级管理员 + 应急恢复** | 同一时间最多一个 active `platform_super`；通过“转让超管”轮换；丢失凭据时使用服务器 shell 的 break-glass 命令恢复。 |
| D2 | **仅无业务历史的账号可硬删** | 产生过邀请、家庭密码重置、审批请求的管理员只能停用，不能物理删除；从未产生业务痕迹的账号可以删除。 |
| D3 | **家庭两阶段删除 + 紧急硬删** | 默认“停用 → 保留期 → 自动硬删”；后台提供仅超管可用的紧急硬删，要求家庭 ID、管理员密码、原因与二次确认。 |
| D4 | **保留默认初始口令 + 强制改密** | 环境变量未设置时使用默认口令，首次登录强制改密并强制 2FA；不做登录来源 IP 限制。 |
| D5 | **研发阶段直接重构，不做兼容迁移** | 不设计存量数据回填；开发库重建。结构变更仍通过新增迁移落地，便于迁移测试从零重放。 |
| D6 | **固定角色 + 权限码，不做自定义角色** | 保留 `platform_super` / `ops` / `support` 三角色；把散落的角色判断收敛为权限码与路由守卫。 |
| D7 | **高风险审批改为权限审批** | 服务重启、手动备份、备份下载等申请不再要求第二名 `platform_super`，改为要求 `ops.approve` 权限且审批人 ≠ 申请人；`platform_super` 与 `ops` 都持有该权限。 |

D4 的残留风险已明确接受：默认口令公开，存在“先到先得”抢占风险。缓解手段是强制改密、强制 2FA、启动高危告警与后台持续安全提示，不增加 IP 限制。

---

## 3. 目标与非目标

### 3.1 目标

- 管理员可以自助修改姓名、密码；在重认证后修改登录邮箱。
- 超管可以重发初始化链接、重置管理员密码、删除无业务历史的账号、转让超管。
- 唯一 active 超管的约束在数据库与事务层同时成立，并能通过 break-glass 恢复。
- 后台可以按保留期自动硬删家庭，也可以由超管紧急硬删；删除范围、审计与备份边界明确。
- 初始超管支持环境变量配置；未配置时首次登录必须改密并完成 2FA。
- 权限判断有单一入口，新增权限或角色不需要在几十处 `if` 中修改。

### 3.2 非目标

- 不做后台自定义角色/权限编辑器。
- 不做管理员邮箱验证邮件（SMTP 可能未配置）。
- 不删除审计日志、不追溯清理备份。
- 不做管理员登录来源 IP 白名单。
- 不做家庭数据恢复/回收站（保留期内仍可恢复家庭状态，但不提供自助恢复入口）。

---

## 4. 数据模型

### 4.1 `admin_users` 变更

新增迁移 `000009_admin_account_lifecycle`（仅结构变更，不做存量回填）：

```sql
ALTER TABLE admin_users
    ADD COLUMN must_change_password BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN password_updated_at  TIMESTAMPTZ,
    ADD COLUMN disabled_reason      VARCHAR(200);

CREATE UNIQUE INDEX uq_admin_users_single_active_super
    ON admin_users (role)
    WHERE role = 'platform_super' AND status = 'active';
```

约束语义：

- `uq_admin_users_single_active_super` 保证最多一个 active 超管；停用超管后索引不覆盖该行，因此可以重新启用或转让。
- 转让超管必须在同一事务中先降当前超管、再升目标管理员，避免唯一索引冲突。
- `must_change_password` 由 bootstrap、后台重置、break-glass 设置；管理员自助改密后清除。
- `password_updated_at` 用于审计与“密码年龄”展示，不参与登录判断。
- `disabled_reason` 记录停用原因，便于运营复盘；硬删除时随行删除。

`admin_users.status` 仍只有 `active` / `disabled`，不新增 `retired` 状态。有业务历史的账号通过停用表达“不可登录”，通过审计与匿名化需求后续单独评估。

### 4.2 Redis Key

| Key | TTL | 用途 |
| :--- | :--- | :--- |
| `admin:setup:{token_hash}` | 24h | 一次性设置密码的 token，消费即删除（沿用现有实现）。 |
| `admin:setup:current:{admin_id}` | 24h | 指向该管理员当前有效的 setup token hash；重发时先删除旧 token，保证旧链接立即失效。 |
| `auth:admin_ver:{admin_id}` | 与 Access Token 同长 | 踢下线/改角色/改密时递增（沿用现有实现）。 |

### 4.3 研发阶段重构策略

不编写“多超管自动降权”“默认密码识别回填”等兼容逻辑。开发库通过 `make migrate-down && make migrate-up` 或重建数据库卷获得干净结构；迁移从零重放必须通过 `make test-migrations`。上线前再冻结迁移基线。

---

## 5. 权限模型

### 5.1 权限码与角色矩阵

权限码定义在 Go 常量中，角色到权限的映射只写一处。路由使用 `requirePermission(code)` 守卫；service 保留关键不变量做纵深防御。

| 权限码 | platform_super | ops | support |
| :--- | :---: | :---: | :---: |
| `dashboard.read` | ✅ | ✅ | ✅ |
| `family.read` | ✅ | ✅ | ✅ |
| `family.status.write` | ✅ | ✅ | ✅ |
| `family.export` | ✅ | ✅ | ✅ |
| `family.reset_super_password` | ✅ | ❌ | ✅ |
| `family.purge` | ✅ | ❌ | ❌ |
| `feedback.read` | ✅ | ✅ | ✅ |
| `feedback.write` | ✅ | ❌ | ✅ |
| `registration.read` | ✅ | ✅ | ✅ |
| `registration.write` | ✅ | ✅ | ❌ |
| `vaccine.read` | ✅ | ✅ | ✅ |
| `vaccine.write` | ✅ | ✅ | ❌ |
| `infra.read` | ✅ | ✅ | ✅ |
| `infra.write` | ✅ | ✅ | ❌ |
| `settings.read` | ✅ | ✅ | ✅ |
| `settings.write` | ✅ | ✅ | ❌ |
| `admin.read` | ✅ | ✅ | ❌ |
| `admin.write` | ✅ | ❌ | ❌ |
| `admin.reset_password` | ✅ | ❌ | ❌ |
| `admin.transfer_super` | ✅ | ❌ | ❌ |
| `ops.approve` | ✅ | ✅ | ❌ |
| `audit.read` | ✅ | ✅ | ✅ |
| `audit.export` | ✅ | ✅ | ❌ |

说明：

- `family.purge` 是本次新增的最高风险权限，仅超管。
- `admin.read` 允许 ops 只读管理员列表，与现状一致。
- 不新增“只读审计员”等角色；未来有真实诉求再加角色并补矩阵。

### 5.2 权限守卫落地

- 新增 `server/internal/domain/permissions.go`：权限常量与 `RolePermissions` 映射。
- 新增 HTTP 中间件/辅助函数：从 `AdminPrincipal` 取角色，校验权限；失败返回 `403 FORBIDDEN`。
- 逐步替换 `admin_service.go` 与 `admin_auth_service.go` 中的角色判断；首轮只覆盖本次新增/修改的接口，避免无关重构。
- 为矩阵增加表驱动测试：每个角色 × 每个权限码断言允许/拒绝。

### 5.3 双人审批与唯一超管的兼容

唯一超管与“第二名超管审批”天然冲突。本期把高风险申请的审批规则改为：

- 审批人必须持有 `ops.approve` 权限（`platform_super` 与 `ops` 均有）；
- 审批人不能是申请人；
- `support` 不能审批；
- 申请创建权限保持现状（服务重启/备份下载由 `platform_super`/`ops` 发起）；
- 审批仍要求敏感操作守卫（当前密码 + 原因 + `ack`）。

这样单超管 + 一名运维即可完成双人复核。若部署中只有超管一人，超管提交的高风险申请仍然无法自批，这是有意的安全边界；部署文档要求至少配置一名 `ops`。

---

## 6. 账号管理 API

### 6.1 自助接口

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| GET | `/api/v1/admin/me` | 当前管理员资料：姓名、邮箱、角色、状态、`must_change_password`、`password_updated_at`、最近登录。 |
| PATCH | `/api/v1/admin/me` | 修改姓名（1–20 字）；可选修改邮箱。改邮箱要求 `current_password`，已启用 2FA 时再要求 `totp_code`；成功后 `token_version++`，要求重新登录。 |
| POST | `/api/v1/admin/auth/change-password` | `current_password` + `new_password`；校验策略；成功后清 `must_change_password`、写 `password_updated_at`、`token_version++`、吊销全部会话，返回“请重新登录”。 |

密码策略：

- 长度 12–64；
- 不得与邮箱相同或包含邮箱本地部分；
- 拒绝常见弱口令清单（内置 Top 10k，离线校验）；
- 不强制大小写/符号组合（遵循长度优先的现代建议）。

邮箱变更：

- 唯一性校验（大小写不敏感，沿用 `uq_admin_users_email_lower`）；
- 不做邮件验证；
- 写高风险审计；
- 改完强制重新登录。

### 6.2 超管接口

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| POST | `/api/v1/admin/admins` | 创建管理员；`role` 枚举移除 `platform_super`，任何创建超管的请求返回 `409 SUPER_ADMIN_EXISTS`；超管只能通过转让或 break-glass 产生。 |
| POST | `/api/v1/admin/admins/{adminId}/password-reset-link` | 重发初始化链接/重置密码；要求当前超管密码 + `reason`；生成新 token，旧 token 立即失效；踢目标会话；返回 `setup_url`、`expires_at`，仅本次显示。 |
| DELETE | `/api/v1/admin/admins/{adminId}` | 仅无业务历史可删；不能删自己；不能删唯一超管；成功返回 `204`，失败返回 `409 ADMIN_HAS_BUSINESS_HISTORY`。 |
| POST | `/api/v1/admin/admins/{adminId}/transfer-super` | 原子转让：当前超管降为 `ops`，目标 active 管理员升为 `platform_super`；双方 `token_version++`；写两条高风险审计。 |

已有接口保留：`PATCH /admins/{id}/role`（不再允许把任何人改为 `platform_super`）、`POST /admins/{id}/kick`、`POST /admins/{id}/status`。

### 6.3 “业务历史”判定

硬删除前检查以下 `ON DELETE RESTRICT` 引用：

- `registration_invites.created_by`
- `password_reset_links.created_by`
- `ops_requests.requested_by`

存在任一记录即视为有业务历史。实现上同时做两件事：

1. 列表与详情返回 `has_business_history` / `can_delete`，UI 提前置灰；
2. 删除事务内捕获外键冲突，映射为 `409 ADMIN_HAS_BUSINESS_HISTORY`，防止检查与删除之间的竞态。

以下引用不阻塞删除：

- `admin_sessions`：`ON DELETE CASCADE`；
- `feedback_replies.admin_user_id`、`db_connection_configs.updated_by`、`storage_configs.updated_by`、`platform_settings.updated_by` 等：`SET NULL`；
- `audit_logs`：无外键，审计保留。

删除成功后写审计，`target_label` 保存“姓名（邮箱）”快照，`target_id` 保留已删除 UUID。

### 6.4 登录响应与受限 Token

`AdminAuthResponse` 与管理员的 `AdminUserItem` 增加：

- `must_change_password: boolean`
- `password_updated_at: string|null`
- `has_business_history: boolean`（列表/详情）
- `can_delete: boolean`（列表/详情）

登录成功后，Access Token 增加 `scope`：

- `full`：正常后台访问；
- `password_change`：仅允许 `POST /admin/auth/change-password`、`POST /admin/auth/logout`、`GET /admin/me`；
- `twofa_setup`：仅允许 2FA 初始化/启用、`POST /admin/auth/logout`、`GET /admin/me`。

中间件在 `scope != full` 时拒绝其他接口，返回 `403 MUST_CHANGE_PASSWORD` 或 `403 TWO_FA_SETUP_REQUIRED`。不能只靠前端跳转。

### 6.5 错误码

| 错误码 | HTTP | 场景 |
| :--- | :--- | :--- |
| `MUST_CHANGE_PASSWORD` | 403 | 未完成首次改密，访问受限接口。 |
| `TWO_FA_SETUP_REQUIRED` | 403 | 策略要求 2FA，尚未完成绑定。 |
| `SUPER_ADMIN_EXISTS` | 409 | 尝试创建或提升超管；超管只能通过转让或 break-glass 产生。 |
| `LAST_SUPER_ADMIN_PROTECTED` | 403 | 尝试停用/降级/删除唯一超管。 |
| `ADMIN_HAS_BUSINESS_HISTORY` | 409 | 目标管理员存在邀请、重置或审批记录，不能硬删。 |
| `FAMILY_PURGE_CONFIRMATION_REQUIRED` | 400 | 家庭 ID、密码、原因或确认项不完整。 |

---

## 7. 家庭删除

### 7.1 默认路径：停用 → 保留期 → 自动硬删

1. 运营通过现有 `POST /api/v1/admin/families/{familyCode}/status` 停用家庭，写入 `disabled_at`。
2. 后台任务按 `disabled_at + disabled_family_retention_days < now()` 扫描到期家庭。
3. 任务复用家庭硬删服务，`actor_type=system`，写审计。
4. 多实例部署使用 PostgreSQL advisory lock，保证同一轮只有一个实例执行。

保留期沿用 `platform_settings` 中的 `disabled_family_retention_days`，默认 180 天；本期不新增独立配置项。

### 7.2 紧急硬删

新增 `POST /api/v1/admin/families/{familyCode}/purge`：

- 权限：仅 `family.purge`（即 `platform_super`）。
- 请求体：

```json
{
  "confirm_family_code": "abc123",
  "admin_password": "当前管理员密码",
  "reason": "user_request | test_data | spam | security | other",
  "reason_detail": "可选，最多 200 字",
  "ack": true,
  "export_first": false
}
```

- 校验：家庭 ID 大小写不敏感匹配、管理员密码正确、`ack=true`、原因合法。
- 执行：
  - 事务内锁定家庭行，收集成员 ID 与 `storage_objects`；
  - 删除 `families` 行，依赖 `ON DELETE CASCADE` 清理业务数据与成员；
  - 事务提交后同步把成员 token version 推到失效值；
  - 异步删除 S3 对象；
  - 写高风险审计（`actor_type=admin`，目标保存家庭名称 + `family_code` 快照，附原因）。
- 返回 `200`（立即完成）或 `202`（未来异步化时）。

### 7.3 删除边界

确认弹窗必须展示：

- 家庭资料、成员账号、宝宝档案、照护记录、成长记录、邀请、标签等业务数据：删除；
- S3 对象：删除；
- 审计日志：保留 180 天，仅含家庭名称/ID 快照；
- 备份：不追溯删除，按 14 天保留策略自然过期。

“所有数据全删”在合规语境下不包含审计与备份；这是有意设计，避免删除动作本身失去留痕。

---

## 8. 初始超管与首次登录

### 8.1 环境变量行为

| 场景 | 密码来源 | `must_change_password` | `force_twofa_setup` |
| :--- | :--- | :--- | :--- |
| `BOOTSTRAP_ADMIN_PASSWORD` 已设置 | 环境变量 | false | true |
| 未设置（开发/生产） | 默认 `dearbaby2026` | **true** | true |
| `admin_users` 非空 | 不执行 bootstrap | 保持原值 | 保持原值 |

实现要点：

- `config.Config` 增加 `BootstrapAdminPasswordProvided bool`，用 `os.LookupEnv` 判断，不能只比较字符串。
- `CreateBootstrapAdmin` 签名增加 `mustChangePassword`、`forceTwoFA`；bootstrap 调用时按上表传值。
- 未设置环境变量时，启动日志输出高危告警；后台首页展示持续安全提示，直到改密完成。
- 修改环境变量不会影响已存在的管理员账号；部署文档必须写明。

### 8.2 首次登录状态机

1. `POST /api/v1/admin/auth/login` 成功，返回 `must_change_password=true`，签发 `scope=password_change` 的受限 token。
2. 前端忽略原目标页，强制进入改密页；其他接口返回 `403 MUST_CHANGE_PASSWORD`。
3. 改密成功：清 `must_change_password`、写 `password_updated_at`、`token_version++`、吊销全部会话，要求重新登录。
4. 重新登录后，若 `force_twofa_setup && !twofa_enabled`，签发 `scope=twofa_setup`，只允许 2FA 初始化/启用；完成后进入后台。
5. 全部完成后签发 `scope=full`。

### 8.3 Break-glass 恢复

新增服务器 shell 命令：

```bash
make admin-reset-super EMAIL=ops@example.com
```

行为：

- 连接 PostgreSQL 与 Redis；
- 查找目标邮箱；不存在时创建为 `ops`；
- 在事务内确保目标成为唯一 active 超管：若目标是普通管理员，先把现有 active 超管降为 `ops`，再提升目标；若目标已是超管，只执行重置；
- 生成 24h 一次性 setup URL，终端仅打印一次；
- 置 `must_change_password=true`、`force_twofa_setup=true`；
- 吊销目标全部会话；
- 写 `actor_type=system` 的高风险审计。

不提供 HTTP 版本，避免把恢复能力暴露到公网。

### 8.4 密码策略

与 6.1 相同：12–64 位、非邮箱派生、拒绝常见弱口令。bootstrap 默认口令只用于首次登录，改密后立即失效。

---

## 9. 契约与文档变更

按契约优先顺序执行：

1. `api/openapi.yaml`
   - 新增路径：`/api/v1/admin/me`（GET/PATCH）、`/api/v1/admin/auth/change-password`、`/api/v1/admin/admins/{adminId}/password-reset-link`、`/api/v1/admin/admins/{adminId}/transfer-super`、`/api/v1/admin/families/{familyCode}/purge`、`DELETE /api/v1/admin/admins/{adminId}`。
   - 修改 `POST /api/v1/admin/admins`：移除 `platform_super` 枚举，增加 `409 SUPER_ADMIN_EXISTS`。
   - 修改 `AdminUserItem`、`AdminAuthResponse`、`AdminCreateResult`。
   - 所有新写接口补齐 `401`、`403`、`404`（有路径参数时）、`429`。
   - 错误响应统一使用 `#/components/schemas/ErrorResponse`。
2. `docs/API-SPEC.md`
   - 5.2 管理后台角色矩阵：增加 `family.purge`、`admin.reset_password`、`admin.transfer_super`、`ops.approve`。
   - 新增“管理员生命周期”章节：自助改密、重发链接、硬删条件、唯一超管、受限 token。
   - 新增“家庭硬删”章节：保留期、紧急硬删、审计/备份边界。
   - Redis Key 表增加 `admin:setup:current:{admin_id}`。
3. `docs/PRD.md`
   - 管理后台账号页：重置密码、重发链接、删除、转让超管、首次登录改密。
   - 家庭管理：紧急删除入口与确认文案。
   - 初始超管：环境变量、默认口令、强制改密与 2FA。
4. 运行 `make validate-openapi`，退出码必须为 0。

---

## 10. 测试与验收

### 10.1 必跑命令

- `make validate-openapi`
- `make test-migrations`
- `make server-vet && make server-test && make server-build`
- 收尾：`make check-all`

### 10.2 关键测试用例

**唯一超管**

- 创建或提升超管的请求一律返回 `409 SUPER_ADMIN_EXISTS`；超管只能通过转让或 break-glass 产生。
- 两个并发转让请求只有一个成功，最终始终有且仅有一个 active 超管（DB 索引 + 事务）。
- 停用/降级/删除唯一超管返回 `LAST_SUPER_ADMIN_PROTECTED`。
- 转让超管原子完成：当前降 `ops`、目标升 `platform_super`，双方旧 token 失效。
- 超管提交高风险申请后，由持有 `ops.approve` 的 `ops` 审批通过；超管自批返回 `403`。
- `ops` 提交的高风险申请可由超管或另一名 `ops` 审批；`support` 审批返回 `403`。

**账号生命周期**

- 重发链接后旧 token 返回 `410`，新 token 可用且仅一次。
- 改密后 `must_change_password=false`、`password_updated_at` 更新、旧 token 返回 `401`。
- 受限 token 访问家庭/配置/审计接口返回 `403 MUST_CHANGE_PASSWORD`。
- 有业务历史的管理员硬删返回 `409`；无历史删除成功，`admin_sessions` 清空，审计保留。
- 删除自己、删除唯一超管返回 `403`。
- 邮箱修改后旧 token 失效，新邮箱可登录。
- 创建超管返回 `409`；转让超管后双方旧 token 失效。

**家庭删除**

- 停用家庭到期后任务硬删；未到期不删。
- 紧急硬删：错误家庭 ID/密码/原因为拒绝；成功后业务表计数为 0、成员 token 失效、S3 删除被调用、审计可查。
- 审计日志在删除后仍存在；备份不做删除。
- 两个实例同时跑保留期任务，只有一个执行（advisory lock）。

**bootstrap**

- 未设置密码：创建超管、`must_change_password=true`、`force_twofa_setup=true`；首次登录只能改密。
- 设置密码：创建超管、`must_change_password=false`、`force_twofa_setup=true`。
- `admin_users` 非空时不重复创建、不覆盖现有账号。

### 10.3 手工冒烟

- 全新数据库启动 → 默认超管登录 → 强制改密 → 重新登录 → 强制 2FA → 进入后台。
- 创建 ops 管理员 → 复制链接 → 完成设置 → 超管重发链接 → 旧链接失效。
- 创建测试家庭 → 停用 → 紧急硬删 → 家庭列表与详情 404，审计可见。
- 非超管角色访问 `family.purge`、`admin.write` 返回 403。

---

## 11. 实施阶段

1. **契约与迁移**：修改 `api/openapi.yaml`、新增 `000009_admin_account_lifecycle`、同步 API-SPEC/PRD，跑 `make validate-openapi`。
2. **权限与认证**：权限码与守卫、`must_change_password`、受限 token、改密接口、登录响应。
3. **账号管理**：`/admin/me`、重发链接、删除、转让超管；后台账号页与设置页 UI。
4. **家庭删除**：硬删服务参数化 `actor_type`、紧急硬删接口、保留期任务与 advisory lock。
5. **初始超管**：bootstrap 环境变量判断、强制改密/2FA、break-glass CLI 与 Makefile 目标。
6. **测试与收尾**：补齐 10.2 用例，跑 `make check-all`，更新联调冒烟清单。

---

## 12. 风险与遗留

| 风险 | 影响 | 处理 |
| :--- | :--- | :--- |
| 默认口令先到先得 | 攻击者可抢先登录并改密 | 已接受不做 IP 限制；通过强制改密、强制 2FA、启动告警、后台持续提示降低风险；生产部署必须设置 `BOOTSTRAP_ADMIN_PASSWORD`。 |
| 停用账号占用邮箱 | 同邮箱无法重建账号 | 本期接受；后续可评估“释放邮箱/改绑”动作。 |
| 唯一超管轮换依赖转让/恢复 | 超管失联时无法自助恢复 | 转让接口 + break-glass CLI 双通道；break-glass 需要服务器 shell。 |
| 审计/备份不随家庭删除 | 与“全删”字面预期不一致 | 确认弹窗与文档明确边界；审计保留 180 天，备份 14 天过期。 |
| 权限码改造范围扩散 | 可能牵动大量既有接口 | 首轮只覆盖本次新增/修改接口；存量接口按模块逐步替换，禁止顺手重构。 |

---

## 13. 参考文件

- `api/openapi.yaml`
- `server/migrations/000001_init_schema.up.sql`
- `server/migrations/000003_tenant_integrity_and_sync.up.sql`
- `server/internal/config/config.go`
- `server/internal/service/bootstrap.go`
- `server/internal/service/admin_auth_service.go`
- `server/internal/service/admin_service.go`
- `server/internal/repo/admin_auth_repo.go`
- `server/internal/repo/family_repo.go`
- `server/internal/web/static/admin.js`
- `server/internal/web/templates/admin_setup.html`
- `docs/API-SPEC.md`
- `docs/PRD.md`
