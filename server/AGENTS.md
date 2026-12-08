# server/AGENTS.md — Go 服务端开发与数据库规范

> 本文件是对根目录 [AGENTS.md](../AGENTS.md) 的服务端专项补充，在本 Linux 服务器开发 `server/` 时必须遵守。

---

## 1. 目录与分层职责

遵循 [docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md) 锁定分层，**禁止跨层越权调用**：

```text
server/
├── cmd/server/        # 启动入口：读取 config、装配依赖、注册路由与优雅停机
├── internal/
│   ├── config/        # 环境变量解析（零业务逻辑）
│   ├── domain/        # 领域实体、枚举常量、错误码、单位/跨夜纯函数（零 DB/HTTP 依赖）
│   ├── api/           # HTTP Handlers、请求参数绑定/校验、JWT/RBAC/限流中间件
│   ├── web/           # Go SSR 渲染（/invite/*, /join/*, /reset/*, /admin/*）与 embed.FS
│   ├── service/       # 核心业务事务编排、Feistel 6位ID、防重、增量同步、睡眠状态机
│   └── repo/          # PostgreSQL 16.2（pgx/sqlc）与 Redis 7.2 访问层
├── migrations/        # PostgreSQL DDL 迁移（只增不改已提交版本）
└── tests/             # 数据库约束探针（run_migration_tests.sh）与集成测试
```

**依赖方向**：`cmd -> api/web -> service -> repo -> domain`（`domain` 不依赖任何外层；`api` 不直接执行 SQL）。

---

## 2. 数据库与迁移铁律

1. **禁止修改已定稿迁移**：`000001`–`000004` 已通过探针验证并记录基线；任何新表、字段、索引改动必须新建 `000005_<name>.up.sql` 与对称的 `.down.sql`，并在 [tests/migrations/constraints_test.sql](tests/migrations/constraints_test.sql) 补充验证探针。
2. **租户组合外键与查询过滤**：所有家庭作用域表均以 `(family_id, ...)` 隔离。所有 `SELECT / UPDATE / DELETE` 必须显式带 `WHERE family_id = $jwt_family_id`（即使用主键 UUID 查询也不例外，防 IDOR）。
3. **JSONB 字段契约校验**：写入 `care_records.detail_payload` 前，必须在 Go 服务端按 `sub_type` 校验必填字段、范围与枚举（对照 [docs/API-SPEC.md](../docs/API-SPEC.md) §3），同时写入 `detail_schema_version = 1`。
4. **同步时间戳与墓碑**：
   - `care_records.updated_at` 必须使用 PostgreSQL `clock_timestamp()`（禁止使用 `NOW()`），以配合 `(family_id, updated_at, id)` 游标同步。
   - 删除护理记录统一置 `is_deleted = TRUE` 墓碑，不物理删除；唯独**家庭注销**（`POST /api/v1/family/purge`）执行 `DELETE FROM families` 级联硬删除 + 事务提交后异步清理 S3 对象。
5. **审计日志防篡改**：`audit_logs` 为 append-only（触发器拦截 `UPDATE/DELETE`）。审计导出 CSV 时，对以 `= + - @` 开头的单元格必须加单引号前缀防公式注入。

---

## 3. 安全、鉴权与 Redis 规范

1. **密码与 Token 哈希**：
   - 成员/管理员密码及临时密码使用 **Argon2id**；
   - `invite_tokens`、`password_reset_links`、`member_sessions` / `admin_sessions` Refresh Token 仅存 **SHA-256** 哈希；
   - 数据库密码与 S3/SMTP/SMS 密钥仅存 `secret_ref`（如 `env:SMTP_PASSWORD`），API 响应永不回显明文。
2. **原子单次消费**：
   - 成员邀请消费：`UPDATE invite_tokens SET used_at = NOW() WHERE token_hash = $1 AND used_at IS NULL AND is_revoked = FALSE AND expires_at > NOW() RETURNING family_id, member_id`。
   - 平台注册邀请兑换：`UPDATE registration_invites SET used_count = used_count + 1 WHERE code = $1 AND state = 'active' AND expires_at > NOW() AND used_count < max_uses RETURNING id`。
3. **Redis Key 与缓存清理禁忌**：
   - Key 命名严格遵循 `API-SPEC.md` §4.4（`rl:*`、`otp:*`、`auth:member_ver:*`、`auth:admin_ver:*`、`admin:setup:*`、`captcha:*`）。
   - `POST /api/v1/admin/services/cache-clear` **严禁删除 `auth:member_ver:*` 与 `auth:admin_ver:*`**，避免已停用成员/被踢管理员的吊销态丢失。
4. **只读预览零副作用**：`GET /api/v1/public/password-reset/{token}` 与 `GET /reset/{token}` 必须设置 `Cache-Control: no-store` 且不得消耗查看次数（防止邮件扫描器误触发）。
5. **RBAC 守卫**：严格对照 `API-SPEC.md` §5 区分家庭角色（`super_admin` / `admin` / `editor` / `viewer`）与平台角色（`platform_super` / `ops` / `support`）；`ops_requests` 审批人严禁等于申请人；普通 `admin` 不可停用/修改 `super_admin`。

---

## 4. Go SSR 与 JSON API 边界

- `/invite/{token}`、`/join/{code}`、`/reset/{token}`、`/admin/*` 由 Go `internal/web` 通过 `embed.FS` 输出轻量 HTML 与静态资源，支持微信内防拦截口令复制及 Universal Links / App Links 唤醒。
- `/admin/*` 页面所有写操作、审批、2FA、管理员创建必须通过 `/api/v1/admin/*` JSON 接口完成，不得在 SSR POST 表单中绕过 JSON API 隐式执行。

---

## 5. 服务端自检清单

每次服务端变更完成后，按需执行并确认全绿：
- `make validate-openapi`（若修改了契约或对照验证路由/Schema）
- `make test-migrations`（若修改了 `migrations/` 或数据库查询依赖的约束）
- `make server-fmt && make server-vet && make server-test && make server-build`
