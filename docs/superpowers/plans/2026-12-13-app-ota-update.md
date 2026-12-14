# App OTA 升级实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让私有化服务端托管 Android 安装包与版本清单，App 完成检查、断点下载、SHA-256 校验与系统安装，并支持强制升级与后台发布回滚。

**Architecture:** 服务端新增独立发布域（`app_releases` 表 + `ReleaseService` + 公开/管理接口 + 管理后台页面）；APK 走现有 `ObjectStore`，下载由服务端代理并支持 Range。App 新增 `core/update/` 模块，通过运行时版本号比对、断点下载和 Android 系统安装器完成升级；`server-info.min_app_version` 改为读取升级策略。

**Tech Stack:** Go 1.27 / PostgreSQL 16 / SQLite（modernc）/ `embed.FS` + HTMX；Flutter 3.5+ / Dio / `package_info_plus` / `open_filex` / `crypto`；OpenAPI 3.0.3 契约校验。

**设计文档：** [2026-12-13-app-ota-update-design.md](../specs/2026-12-13-app-ota-update-design.md)

---

## 文件结构

### 服务端（增量 1）

| 文件 | 责任 |
| :--- | :--- |
| `api/openapi.yaml` | 2 个公开 + 5 个管理接口，及 6 个 Schema |
| `docs/API-SPEC.md` | 升级策略、发布状态机、下载与限流语义 |
| `server/migrations/000017_app_releases.up.sql` / `.down.sql` | PostgreSQL 表与约束 |
| `server/migrations/sqlite/0004_app_releases.sql` | SQLite 等价表与种子策略 |
| `server/internal/repo/sqlite.go` | SQLite 迁移清单追加 0004 |
| `server/internal/domain/app_release.go` | 模型、错误码、版本比较 |
| `server/internal/repo/app_release_repo.go` | 发布记录与策略访问 |
| `server/internal/service/release_service.go` | 上传、发布、回滚、策略、保留清理 |
| `server/internal/api/app_release_handlers.go` | 公开清单/下载与管理接口 |
| `server/internal/api/router.go` | 路由注册与公开接口装配 |
| `server/internal/api/setup_handlers.go` | `min_app_version` 改为策略来源 |
| `server/internal/service/cron.go` | 每日保留清理 |
| `server/cmd/server/main.go` | 依赖装配 |
| `server/internal/web/templates/admin.html` | 应用升级页面与导航 |
| `server/internal/web/static/admin.js` | 上传、发布、回滚、策略交互 |
| `server/tests/migrations/constraints_test.sql` | 约束探针 |

### 客户端（增量 2）

| 文件 | 责任 |
| :--- | :--- |
| `app/lib/core/update/app_release.dart` | 清单模型、`AppVersion`、版本比较 |
| `app/lib/core/update/update_preferences.dart` | 本机偏好 |
| `app/lib/core/update/apk_downloader.dart` | 断点下载与哈希校验 |
| `app/lib/core/update/apk_installer.dart` | Android 安装 Intent / iOS 商店链接 |
| `app/lib/core/update/update_service.dart` | 检查、下载、安装编排 |
| `app/lib/features/update/update_dialog.dart` | 普通/强制更新弹窗 |
| `app/lib/core/data/app_store.dart` | 运行时版本、更新服务、自动检查入口 |
| `app/lib/features/family/settings_page.dart` | “关于与更新”区块 |
| `app/lib/features/server/server_connect_page.dart` | 强制升级入口 |
| `app/lib/core/network/server_endpoint_resolver.dart` | 异常携带 `baseUrl` |
| `app/android/app/src/main/AndroidManifest.xml` | `REQUEST_INSTALL_PACKAGES` |

---

# 增量 1：服务端发布域

## Task 1：OpenAPI 契约与 API-SPEC

**Files:**
- Modify: `api/openapi.yaml`（tags、paths、components.schemas）
- Modify: `docs/API-SPEC.md`（新增 `## 11`）
- Test: `make validate-openapi`

- [ ] **Step 1：在 `tags` 中补充 AdminInfra 描述（不改名）**

将 `AdminInfra` 的 description 追加一句：

```yaml
  - name: AdminInfra
    description: V1.3 服务健康（6 节点含 backend）、后端插件切换、数据库/缓存/对象存储监控、备份、消息通道与 App 发布维护
```

- [ ] **Step 2：在 `/api/v1/public/server-info` 之后插入公开接口**

```yaml
  /api/v1/public/app-releases/latest:
    get:
      operationId: getPublicAppReleaseLatest
      tags: [Public]
      summary: 检查客户端新版本与最低兼容版本（V1.3.1 OTA）
      description: |
        - 无已发布版本时返回 `200`，`latest=null`、`update_available=false`。
        - `mandatory` 仅由 `current_version` 与 `min_supported_version` 比较决定。
        - 客户端与服务端都必须拒绝低于本机版本的结果。
      security: []
      parameters:
        - name: platform
          in: query
          required: true
          schema: { type: string, enum: [android, ios] }
        - name: current_version
          in: query
          required: true
          schema: { type: string, example: "1.3.0" }
        - name: current_build
          in: query
          required: false
          description: Android 客户端应传运行时 versionCode
          schema: { type: integer, format: int64, minimum: 0 }
      responses:
        "200":
          description: 当前版本状态
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AppReleaseStatus"
        "400":
          $ref: "#/components/responses/BadRequest"
        "429":
          $ref: "#/components/responses/TooManyRequests"

  /api/v1/public/app-releases/{releaseId}/download:
    get:
      operationId: downloadPublicAppRelease
      tags: [Public]
      summary: 下载 Android 安装包（支持单区间 Range 断点续传）（V1.3.1）
      security: []
      parameters:
        - name: releaseId
          in: path
          required: true
          schema: { type: string, format: uuid }
      responses:
        "200":
          description: 完整安装包
          headers:
            ETag:
              schema: { type: string }
            Accept-Ranges:
              schema: { type: string, enum: [bytes] }
          content:
            application/vnd.android.package-archive:
              schema: { type: string, format: binary }
        "206":
          description: 区间内容
          content:
            application/vnd.android.package-archive:
              schema: { type: string, format: binary }
        "404":
          description: 发布记录不存在或无可下载文件（`RELEASE_NOT_FOUND` / `RELEASE_FILE_NOT_FOUND`）
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
        "416":
          description: Range 非法（标准 416，无 JSON 体）
        "429":
          $ref: "#/components/responses/TooManyRequests"
        "503":
          $ref: "#/components/responses/ServiceUnavailable"
```

- [ ] **Step 3：在 `/api/v1/admin/system/backups/{backupId}/delete` 之后插入管理接口**

```yaml
  /api/v1/admin/system/app-releases:
    get:
      operationId: listAdminAppReleases
      tags: [AdminInfra]
      summary: 查看 App 发布记录与升级策略（V1.3.1）
      security:
        - AdminBearerAuth: []
      responses:
        "200":
          description: 发布记录与策略
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AppReleaseListResponse"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
    post:
      operationId: createAdminAppRelease
      tags: [AdminInfra]
      summary: 上传 Android APK 或登记 iOS 商店链接（V1.3.1）
      security:
        - AdminBearerAuth: []
      requestBody:
        required: true
        content:
          multipart/form-data:
            schema:
              type: object
              required: [platform, version, build_number]
              properties:
                platform: { type: string, enum: [android, ios] }
                version: { type: string, pattern: '^[0-9]+\.[0-9]+\.[0-9]+$' }
                build_number: { type: integer, format: int64, minimum: 1 }
                release_notes: { type: string, maxLength: 2000 }
                file:
                  type: string
                  format: binary
                  description: Android 必填，≤300MB，ZIP 且含 AndroidManifest.xml
                external_url:
                  type: string
                  format: uri
                  maxLength: 500
                  description: iOS 必填，仅 https
      responses:
        "201":
          description: 发布记录已创建
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AppReleaseItem"
        "400":
          $ref: "#/components/responses/BadRequest"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
        "409":
          description: 同平台版本重复（`RELEASE_VERSION_EXISTS`）
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
        "413":
          description: 安装包超过 300MB（`RELEASE_UPLOAD_TOO_LARGE`）
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
        "429":
          $ref: "#/components/responses/TooManyRequests"
        "503":
          $ref: "#/components/responses/ServiceUnavailable"

  /api/v1/admin/system/app-releases/policy:
    put:
      operationId: updateAdminAppReleasePolicy
      tags: [AdminInfra]
      summary: 更新最低兼容版本、下载开关、iOS 链接与保留数量（需 SensitiveActionGuard）（V1.3.1）
      security:
        - AdminBearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UpdateAppReleasePolicyRequest"
      responses:
        "200":
          description: 更新后的策略
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AppUpdatePolicy"
        "400":
          $ref: "#/components/responses/BadRequest"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
        "429":
          $ref: "#/components/responses/TooManyRequests"

  /api/v1/admin/system/app-releases/{releaseId}/publish:
    post:
      operationId: publishAdminAppRelease
      tags: [AdminInfra]
      summary: 发布或将历史版本切回当前（回滚），需 SensitiveActionGuard（V1.3.1）
      security:
        - AdminBearerAuth: []
      parameters:
        - name: releaseId
          in: path
          required: true
          schema: { type: string, format: uuid }
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/SensitiveActionGuard"
      responses:
        "200":
          description: 已切换当前版本
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AppReleaseItem"
        "400":
          $ref: "#/components/responses/BadRequest"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
        "404":
          description: 发布记录不存在（`RELEASE_NOT_FOUND`）
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
        "429":
          $ref: "#/components/responses/TooManyRequests"

  /api/v1/admin/system/app-releases/{releaseId}/delete:
    post:
      operationId: deleteAdminAppRelease
      tags: [AdminInfra]
      summary: 软删除历史安装包并清理存储对象（当前版本拒绝），需 SensitiveActionGuard（V1.3.1）
      security:
        - AdminBearerAuth: []
      parameters:
        - name: releaseId
          in: path
          required: true
          schema: { type: string, format: uuid }
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/SensitiveActionGuard"
      responses:
        "200":
          description: 已删除
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/MessageResponse"
        "400":
          $ref: "#/components/responses/BadRequest"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
        "404":
          description: 发布记录不存在（`RELEASE_NOT_FOUND`）
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
        "409":
          description: 当前版本不可删除（`RELEASE_IS_CURRENT`）
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
        "429":
          $ref: "#/components/responses/TooManyRequests"
```

- [ ] **Step 4：在 `components.schemas` 末尾追加 Schema**

```yaml
    AppUpdatePolicy:
      type: object
      required: [min_supported_version, download_enabled, ios_store_url, retention]
      properties:
        min_supported_version: { type: string, example: "1.3.0" }
        download_enabled: { type: boolean }
        ios_store_url:
          type: string
          nullable: true
        retention: { type: integer, minimum: 1, maximum: 20 }

    AppReleaseInfo:
      type: object
      required: [id, version, build_number, release_notes, published_at]
      properties:
        id: { type: string, format: uuid }
        version: { type: string }
        build_number: { type: integer, format: int64 }
        size_bytes: { type: integer, format: int64 }
        sha256: { type: string }
        release_notes: { type: string }
        published_at: { type: string, format: date-time }
        download_url:
          type: string
          nullable: true
        external_url:
          type: string
          nullable: true

    AppReleaseStatus:
      type: object
      required: [platform, channel, min_supported_version, mandatory, update_available, latest]
      properties:
        platform: { type: string, enum: [android, ios] }
        channel: { type: string, enum: [stable] }
        min_supported_version: { type: string }
        mandatory: { type: boolean }
        update_available: { type: boolean }
        latest:
          allOf:
            - $ref: "#/components/schemas/AppReleaseInfo"
          nullable: true

    AppReleaseItem:
      type: object
      required: [id, platform, channel, version, build_number, release_notes, is_current, created_at]
      properties:
        id: { type: string, format: uuid }
        platform: { type: string, enum: [android, ios] }
        channel: { type: string, enum: [stable] }
        version: { type: string }
        build_number: { type: integer, format: int64 }
        release_notes: { type: string }
        file_name: { type: string, nullable: true }
        size_bytes: { type: integer, format: int64 }
        sha256: { type: string, nullable: true }
        external_url: { type: string, nullable: true }
        is_current: { type: boolean }
        published_at: { type: string, format: date-time, nullable: true }
        created_at: { type: string, format: date-time }
        created_by: { type: string, format: uuid, nullable: true }

    AppReleaseListResponse:
      type: object
      required: [items, policy]
      properties:
        items:
          type: array
          items:
            $ref: "#/components/schemas/AppReleaseItem"
        policy:
          $ref: "#/components/schemas/AppUpdatePolicy"

    UpdateAppReleasePolicyRequest:
      allOf:
        - $ref: "#/components/schemas/SensitiveActionGuard"
        - type: object
          required: [min_supported_version, download_enabled, retention]
          properties:
            min_supported_version: { type: string }
            download_enabled: { type: boolean }
            ios_store_url: { type: string, nullable: true, maxLength: 500 }
            retention: { type: integer, minimum: 1, maximum: 20 }
```

- [ ] **Step 5：在 `docs/API-SPEC.md` 末尾追加章节**

```markdown
## 11. V1.3.1 App OTA 升级契约

### 11.1 发布模型

- `app_releases` 每个 `(platform, channel)` 至多一条 `is_current = true`；发布历史包即回滚。
- Android 记录必须包含 `file_name`、`size_bytes`、`sha256` 与 `storage_object_id`；iOS 记录必须包含 `external_url`。
- 软删除只允许非当前版本；删除时同步清理存储对象，保留最近 `retention` 个版本。

### 11.2 升级策略

`platform_settings['app_update.policy']`：

```json
{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}
```

`GET /api/v1/public/server-info` 的 `min_app_version` 读取该策略；缺失时回退 `1.3.0`。

### 11.3 下载语义

- 公开下载不要求认证，只允许未删除的发布记录；服务端从 local/S3 流式代理，不返回对象 key 或签名 URL。
- 支持单区间 `Range` 与 `If-Range`；`ETag` 固定为 `"sha256:<hash>"`；非法区间返回 `416`。
- 清单按 IP 限流 60 次/分钟（`rl:apprel:ip:<ip>`）；下载启动按 IP 限流 20 次/小时（`rl:apprel:dl:<ip>`），并发 2 连接。

### 11.4 审计

发布、回滚、策略更新、删除写入 `audit_logs`（`module=config`），记录发布 ID、版本、build、SHA-256 与操作原因。
```

- [ ] **Step 6：校验契约**

Run: `make validate-openapi`
Expected: `OpenAPI OK: ...` 且退出码 `0`（路径数 +7、operationId 全部唯一）。

- [ ] **Step 7：提交**

```bash
git add api/openapi.yaml docs/API-SPEC.md
git commit -m "feat(contract): add app OTA release and download endpoints"
```

---

## Task 2：数据库迁移

**Files:**
- Create: `server/migrations/000017_app_releases.up.sql`
- Create: `server/migrations/000017_app_releases.down.sql`
- Create: `server/migrations/sqlite/0004_app_releases.sql`
- Modify: `server/internal/repo/sqlite.go:165-168`
- Modify: `server/internal/repo/sqlite_test.go:37`
- Modify: `server/tests/migrations/constraints_test.sql`

- [ ] **Step 1：写 PostgreSQL 迁移**

`server/migrations/000017_app_releases.up.sql`：

```sql
-- 000017: V1.3.1 App OTA release management
BEGIN;

CREATE TABLE IF NOT EXISTS app_releases (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    platform          VARCHAR(16)  NOT NULL CHECK (platform IN ('android', 'ios')),
    channel           VARCHAR(16)  NOT NULL DEFAULT 'stable' CHECK (channel IN ('stable')),
    version           VARCHAR(32)  NOT NULL,
    build_number      BIGINT       NOT NULL CHECK (build_number > 0),
    release_notes     TEXT         NOT NULL DEFAULT '',
    file_name         VARCHAR(255),
    size_bytes        BIGINT,
    sha256            CHAR(64),
    storage_object_id TEXT,
    external_url      TEXT,
    is_current        BOOLEAN      NOT NULL DEFAULT FALSE,
    published_at      TIMESTAMPTZ,
    created_by        UUID         REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    updated_at        TIMESTAMPTZ  NOT NULL DEFAULT clock_timestamp(),
    deleted_at        TIMESTAMPTZ,
    CONSTRAINT chk_app_releases_payload CHECK (
        (platform = 'android'
            AND storage_object_id IS NOT NULL
            AND file_name IS NOT NULL
            AND size_bytes IS NOT NULL
            AND size_bytes > 0
            AND sha256 IS NOT NULL
            AND sha256 ~ '^[0-9a-f]{64}$'
            AND external_url IS NULL)
        OR
        (platform = 'ios'
            AND external_url IS NOT NULL
            AND storage_object_id IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_app_releases_version
    ON app_releases (platform, channel, version, build_number)
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_app_releases_current
    ON app_releases (platform, channel)
    WHERE is_current AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_app_releases_list
    ON app_releases (platform, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_app_releases_updated_at
    BEFORE UPDATE ON app_releases
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO platform_settings (key, value, description)
VALUES (
    'app_update.policy',
    '{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}'::jsonb,
    'V1.3.1 App OTA 升级策略'
)
ON CONFLICT (key) DO NOTHING;

COMMIT;
```

`server/migrations/000017_app_releases.down.sql`：

```sql
BEGIN;
DROP TABLE IF EXISTS app_releases;
DELETE FROM platform_settings
WHERE key = 'app_update.policy'
  AND value = '{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}'::jsonb;
COMMIT;
```

- [ ] **Step 2：写 SQLite 迁移**

`server/migrations/sqlite/0004_app_releases.sql`：

```sql
-- 0004: V1.3.1 App OTA release management (SQLite)
CREATE TABLE IF NOT EXISTS app_releases (
    id                TEXT PRIMARY KEY DEFAULT (gen_random_uuid()),
    platform          TEXT NOT NULL CHECK (platform IN ('android', 'ios')),
    channel           TEXT NOT NULL DEFAULT 'stable' CHECK (channel IN ('stable')),
    version           TEXT NOT NULL,
    build_number      INTEGER NOT NULL CHECK (build_number > 0),
    release_notes     TEXT NOT NULL DEFAULT '',
    file_name         TEXT,
    size_bytes        INTEGER,
    sha256            TEXT,
    storage_object_id TEXT,
    external_url      TEXT,
    is_current        INTEGER NOT NULL DEFAULT 0 CHECK (is_current IN (0, 1)),
    published_at      TIMESTAMP,
    created_by        TEXT REFERENCES admin_users(id) ON DELETE SET NULL,
    created_at        TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at        TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    deleted_at        TIMESTAMP,
    CONSTRAINT chk_app_releases_payload CHECK (
        (platform = 'android'
            AND storage_object_id IS NOT NULL
            AND file_name IS NOT NULL
            AND size_bytes IS NOT NULL
            AND size_bytes > 0
            AND sha256 IS NOT NULL
            AND length(sha256) = 64
            AND sha256 NOT GLOB '*[^0-9a-f]*'
            AND external_url IS NULL)
        OR
        (platform = 'ios'
            AND external_url IS NOT NULL
            AND storage_object_id IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_app_releases_version
    ON app_releases (platform, channel, version, build_number)
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_app_releases_current
    ON app_releases (platform, channel)
    WHERE is_current AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_app_releases_list
    ON app_releases (platform, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TRIGGER trg_app_releases_updated_at
    BEFORE UPDATE ON app_releases
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO platform_settings (key, value, description)
VALUES (
    'app_update.policy',
    '{"min_supported_version":"1.3.0","download_enabled":true,"ios_store_url":null,"retention":5}',
    'V1.3.1 App OTA 升级策略'
)
ON CONFLICT (key) DO NOTHING;
```

- [ ] **Step 3：登记 SQLite 迁移**

`server/internal/repo/sqlite.go` 中迁移列表改为：

```go
		{1, "0001_init", "sqlite/0001_init.sql"},
		{2, "0002_seed", "sqlite/0002_seed.sql"},
		{3, "0003_album_taken_month_update", "sqlite/0003_album_taken_month_update.sql"},
		{4, "0004_app_releases", "sqlite/0004_app_releases.sql"},
```

- [ ] **Step 4：更新 SQLite 测试期望**

`server/internal/repo/sqlite_test.go`：

```go
	if got := db.CurrentMigrationVersion(ctx); got != "0004_app_releases" {
		t.Fatalf("migration version = %q", got)
	}
```

并在 `tables IN (...)` 列表中加入 `'app_releases'`，期望值从 `7` 改为 `8`。追加索引/触发器存在性断言：

```go
	for _, name := range []string{
		"uq_app_releases_version",
		"uq_app_releases_current",
		"idx_app_releases_list",
		"trg_app_releases_updated_at",
	} {
		var found int
		if err := db.Pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE name = ?`, name).Scan(&found); err != nil {
			t.Fatal(err)
		}
		if found != 1 {
			t.Fatalf("missing schema object %s", name)
		}
	}
```

再加一个行为断言：插入合法 Android 行后，插入第二条 `is_current = TRUE` 的同平台记录必须报错。

- [ ] **Step 5：追加约束探针**

在 `server/tests/migrations/constraints_test.sql` 末尾按现有 `\echo` + `RAISE NOTICE 'PASS ...'` 风格追加：

```sql
\echo 'T57 app_releases payload/version/current constraints (000017)'
DO $$
DECLARE v_android UUID;
BEGIN
  INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
  VALUES (gen_random_uuid(), 'android', '1.3.1', 4, 'a.apk', 10, repeat('a', 64), 'k1')
  RETURNING id INTO v_android;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
    VALUES (gen_random_uuid(), 'android', '1.3.1', 4, 'b.apk', 10, repeat('b', 64), 'k2');
    RAISE EXCEPTION 'FAILED: duplicate version accepted';
  EXCEPTION WHEN unique_violation THEN
    NULL;
  END;

  INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, is_current)
  VALUES (gen_random_uuid(), 'android', '1.3.2', 5, 'c.apk', 10, repeat('c', 64), 'k3', TRUE);

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id, is_current)
    VALUES (gen_random_uuid(), 'android', '1.3.3', 6, 'd.apk', 10, repeat('d', 64), 'k4', TRUE);
    RAISE EXCEPTION 'FAILED: second current release accepted';
  EXCEPTION WHEN unique_violation THEN
    NULL;
  END;

  BEGIN
    INSERT INTO app_releases (id, platform, version, build_number, sha256)
    VALUES (gen_random_uuid(), 'android', '1.3.4', 7, repeat('e', 64));
    RAISE EXCEPTION 'FAILED: android release without payload accepted';
  EXCEPTION WHEN check_violation THEN
    NULL;
  END;

  UPDATE app_releases SET deleted_at = clock_timestamp() WHERE id = v_android;
  INSERT INTO app_releases (id, platform, version, build_number, file_name, size_bytes, sha256, storage_object_id)
  VALUES (gen_random_uuid(), 'android', '1.3.1', 4, 'a2.apk', 10, repeat('a', 64), 'k5');
  RAISE NOTICE 'PASS app_releases constraints and soft-delete uniqueness';
END $$;
```

同时把文件头注释的 `000001~000015` 更新为 `000001~000017`。

T57 还需覆盖以下反例（同样 `RAISE EXCEPTION 'FAILED: ...'` + `WHEN check_violation`，并用 `RAISE NOTICE 'PASS ...'` 让每个用例可见）：sha256 非小写十六进制、`size_bytes = 0`、Android 带 `external_url`、Android 缺 `file_name`、iOS 同时带 `external_url` 与 `storage_object_id`；以及软删除一条 current 记录后，同平台可再插入 current（验证 current 索引的 `deleted_at IS NULL` 谓词）。

最后在 `server/tests/run_migration_tests.sh` 的 000017 回滚校验之后重放 `000017`，断言表与策略种子重新存在（同时证明受保护的 down 删除在干净库上仍然生效）。探针计数由脚本自动累计，无需修改脚本。

- [ ] **Step 6：运行迁移测试**

Run: `make test-migrations`
Expected: 迁移与全部约束探针通过，退出码 `0`。

- [ ] **Step 7：提交**

```bash
git add server/migrations server/internal/repo/sqlite.go server/internal/repo/sqlite_test.go server/tests/migrations/constraints_test.sql
git commit -m "feat(server): add app_releases migration for OTA releases"
```

---

## Task 3：领域模型与版本比较

**Files:**
- Create: `server/internal/domain/app_release.go`
- Test: `server/internal/domain/app_release_test.go`

- [ ] **Step 1：写失败测试**

`server/internal/domain/app_release_test.go`：

```go
package domain

import "testing"

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.3.0", "1.3.0", 0},
		{"1.3.1", "1.3.0", 1},
		{"1.9.0", "1.10.0", -1},
		{"v1.10.0", "1.9.9", 1},
		{"1.3.0+4", "1.3.0", 0},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); (got > 0) != (tc.want > 0) || (got < 0) != (tc.want < 0) {
			t.Fatalf("CompareSemver(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCompareReleaseUpdate(t *testing.T) {
	if CompareReleaseUpdate("1.3.0", 4, "1.3.0", 3) <= 0 {
		t.Fatal("higher build number must win")
	}
	if CompareReleaseUpdate("1.4.0", 3, "1.3.9", 3) <= 0 {
		t.Fatal("higher semver must win when builds match")
	}
	if CompareReleaseUpdate("1.3.0", 3, "1.3.0", 3) != 0 {
		t.Fatal("same release must compare equal")
	}
}
```

- [ ] **Step 2：运行测试确认失败**

Run: `cd server && go test ./internal/domain -run 'TestCompareSemver|TestCompareReleaseUpdate' -v`
Expected: FAIL（`undefined: CompareSemver`）。

- [ ] **Step 3：实现模型**

`server/internal/domain/app_release.go`：

```go
package domain

import (
	"strconv"
	"strings"
	"time"
)

const (
	AppReleasePlatformAndroid = "android"
	AppReleasePlatformIOS     = "ios"
	AppReleaseChannelStable   = "stable"

	SettingAppUpdatePolicy = "app_update.policy"

	ErrCodeAppReleaseInvalidPlatform = "INVALID_PLATFORM"
	ErrCodeAppReleaseInvalidAPK      = "INVALID_APK"
	ErrCodeAppReleaseInvalidMeta     = "INVALID_RELEASE_METADATA"
	ErrCodeAppReleaseNotFound        = "RELEASE_NOT_FOUND"
	ErrCodeAppReleaseFileNotFound    = "RELEASE_FILE_NOT_FOUND"
	ErrCodeAppReleaseVersionExists   = "RELEASE_VERSION_EXISTS"
	ErrCodeAppReleaseIsCurrent       = "RELEASE_IS_CURRENT"
	ErrCodeAppReleaseStorage         = "RELEASE_STORAGE_UNAVAILABLE"
	ErrCodeAppReleaseRange           = "RANGE_NOT_SATISFIABLE"
)

// AppUpdatePolicy is the persisted platform_settings['app_update.policy'] document.
type AppUpdatePolicy struct {
	MinSupportedVersion string `json:"min_supported_version"`
	DownloadEnabled     bool   `json:"download_enabled"`
	IOSStoreURL         string `json:"ios_store_url"`
	Retention           int    `json:"retention"`
}

func DefaultAppUpdatePolicy() AppUpdatePolicy {
	return AppUpdatePolicy{
		MinSupportedVersion: "1.3.0",
		DownloadEnabled:     true,
		Retention:           5,
	}
}

type AppRelease struct {
	ID              string     `json:"id"`
	Platform        string     `json:"platform"`
	Channel         string     `json:"channel"`
	Version         string     `json:"version"`
	BuildNumber     int64      `json:"build_number"`
	ReleaseNotes    string     `json:"release_notes"`
	FileName        string     `json:"file_name,omitempty"`
	SizeBytes       int64      `json:"size_bytes,omitempty"`
	SHA256          string     `json:"sha256,omitempty"`
	StorageObjectID string     `json:"-"`
	ExternalURL     string     `json:"external_url,omitempty"`
	IsCurrent       bool       `json:"is_current"`
	PublishedAt     *time.Time `json:"published_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	CreatedBy       *string    `json:"created_by,omitempty"`
}

type AppReleaseInfo struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	BuildNumber  int64  `json:"build_number"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	ReleaseNotes string `json:"release_notes"`
	PublishedAt  string `json:"published_at"`
	DownloadURL  string `json:"download_url,omitempty"`
	ExternalURL  string `json:"external_url,omitempty"`
}

type AppReleaseStatus struct {
	Platform            string          `json:"platform"`
	Channel             string          `json:"channel"`
	MinSupportedVersion string          `json:"min_supported_version"`
	Mandatory           bool            `json:"mandatory"`
	UpdateAvailable     bool            `json:"update_available"`
	Latest              *AppReleaseInfo `json:"latest"`
}

type AppReleaseListResponse struct {
	Items  []AppRelease    `json:"items"`
	Policy AppUpdatePolicy `json:"policy"`
}

// CompareSemver compares leading dotted numeric versions. Build metadata and
// pre-release suffixes are ignored; missing segments count as zero.
func CompareSemver(a, b string) int {
	parse := func(raw string) []int {
		core := strings.TrimSpace(raw)
		core = strings.TrimPrefix(core, "v")
		core = strings.TrimPrefix(core, "V")
		core = strings.SplitN(core, "-", 2)[0]
		core = strings.SplitN(core, "+", 2)[0]
		parts := strings.Split(core, ".")
		out := make([]int, 0, len(parts))
		for _, p := range parts {
			n, _ := strconv.Atoi(strings.TrimSpace(p))
			out = append(out, n)
		}
		return out
	}
	left, right := parse(a), parse(b)
	n := len(left)
	if len(right) > n {
		n = len(right)
	}
	for i := 0; i < n; i++ {
		var l, r int
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		if l != r {
			if l > r {
				return 1
			}
			return -1
		}
	}
	return 0
}

// CompareReleaseUpdate returns >0 when the candidate release is newer than the
// client. The Android versionCode (build number) is authoritative.
func CompareReleaseUpdate(candidateVersion string, candidateBuild int64, currentVersion string, currentBuild int64) int {
	if candidateBuild != currentBuild {
		if candidateBuild > currentBuild {
			return 1
		}
		return -1
	}
	return CompareSemver(candidateVersion, currentVersion)
}
```

- [ ] **Step 4：运行测试确认通过**

Run: `cd server && go test ./internal/domain -run 'TestCompareSemver|TestCompareReleaseUpdate' -v`
Expected: PASS。

- [ ] **Step 5：提交**

```bash
git add server/internal/domain/app_release.go server/internal/domain/app_release_test.go
git commit -m "feat(server): add app release domain models"
```

---

## Task 4：发布仓储

**Files:**
- Create: `server/internal/repo/app_release_repo.go`
- Test: `server/internal/repo/app_release_repo_test.go`

- [ ] **Step 1：写失败测试**

`server/internal/repo/app_release_repo_test.go`：

```go
package repo

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
)

func newTestAppReleaseRepo(t *testing.T) (*AppReleaseRepo, *Postgres) {
	t.Helper()
	db, err := OpenSQLite(context.Background(), SQLiteConfig{Path: filepath.Join(t.TempDir(), "t.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewAppReleaseRepo(db), db
}

func TestAppReleasePolicyDefaultsAndSave(t *testing.T) {
	repo, _ := newTestAppReleaseRepo(t)
	ctx := context.Background()
	pol, err := repo.GetPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pol.MinSupportedVersion != "1.3.0" || !pol.DownloadEnabled || pol.Retention != 5 {
		t.Fatalf("unexpected defaults: %+v", pol)
	}
	pol.MinSupportedVersion = "1.3.1"
	pol.DownloadEnabled = false
	if err := repo.SavePolicy(ctx, pol, "admin-1"); err != nil {
		t.Fatal(err)
	}
	got, _ := repo.GetPolicy(ctx)
	if got.MinSupportedVersion != "1.3.1" || got.DownloadEnabled {
		t.Fatalf("policy not persisted: %+v", got)
	}
}

func TestAppReleaseCreatePublishRollback(t *testing.T) {
	repo, _ := newTestAppReleaseRepo(t)
	ctx := context.Background()
	mk := func(version string, build int64) *domain.AppRelease {
		return &domain.AppRelease{
			ID: version + "-id", Platform: domain.AppReleasePlatformAndroid,
			Channel: domain.AppReleaseChannelStable, Version: version, BuildNumber: build,
			ReleaseNotes: "notes", FileName: "a.apk", SizeBytes: 10,
			SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			StorageObjectID: "obj-" + version,
		}
	}
	first, second := mk("1.3.1", 4), mk("1.3.2", 5)
	if err := repo.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := repo.Publish(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	cur, ok, err := repo.Current(ctx, domain.AppReleasePlatformAndroid, domain.AppReleaseChannelStable)
	if err != nil || !ok || cur.ID != first.ID {
		t.Fatalf("current = %+v ok=%v err=%v", cur, ok, err)
	}
	if err := repo.Publish(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Publish(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	cur, ok, _ = repo.Current(ctx, domain.AppReleasePlatformAndroid, domain.AppReleaseChannelStable)
	if !ok || cur.ID != first.ID {
		t.Fatalf("rollback failed: %+v", cur)
	}
}

func TestAppReleaseSoftDeleteReleasesUniqueVersion(t *testing.T) {
	repo, _ := newTestAppReleaseRepo(t)
	ctx := context.Background()
	rel := &domain.AppRelease{
		ID: "rel-1", Platform: domain.AppReleasePlatformAndroid, Channel: domain.AppReleaseChannelStable,
		Version: "1.3.1", BuildNumber: 4, FileName: "a.apk", SizeBytes: 1,
		SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		StorageObjectID: "obj",
	}
	if err := repo.Create(ctx, rel); err != nil {
		t.Fatal(err)
	}
	if err := repo.SoftDelete(ctx, rel.ID); err != nil {
		t.Fatal(err)
	}
	again := *rel
	again.ID = "rel-2"
	if err := repo.Create(ctx, &again); err != nil {
		t.Fatalf("soft delete must free the unique version: %v", err)
	}
}
```

- [ ] **Step 2：运行测试确认失败**

Run: `cd server && go test ./internal/repo -run TestAppRelease -v`
Expected: FAIL（`undefined: NewAppReleaseRepo`）。

- [ ] **Step 3：实现仓储**

`server/internal/repo/app_release_repo.go`：

```go
package repo

import (
	"context"
	"encoding/json"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type AppReleaseRepo struct {
	pg *Postgres
}

func NewAppReleaseRepo(pg *Postgres) *AppReleaseRepo { return &AppReleaseRepo{pg: pg} }

// PG exposes the connection so the service layer can write audit logs.
func (r *AppReleaseRepo) PG() *Postgres { return r.pg }

const appReleaseColumns = `id, platform, channel, version, build_number, release_notes,
	COALESCE(file_name, ''), COALESCE(size_bytes, 0), COALESCE(sha256, ''),
	COALESCE(storage_object_id, ''), COALESCE(external_url, ''), is_current,
	published_at, created_at, created_by`

func scanAppRelease(row interface{ Scan(dest ...any) error }) (domain.AppRelease, error) {
	var r domain.AppRelease
	err := row.Scan(
		&r.ID, &r.Platform, &r.Channel, &r.Version, &r.BuildNumber, &r.ReleaseNotes,
		&r.FileName, &r.SizeBytes, &r.SHA256, &r.StorageObjectID, &r.ExternalURL,
		&r.IsCurrent, &r.PublishedAt, &r.CreatedAt, &r.CreatedBy,
	)
	return r, err
}

func (r *AppReleaseRepo) GetPolicy(ctx context.Context) (domain.AppUpdatePolicy, error) {
	pol := domain.DefaultAppUpdatePolicy()
	var raw []byte
	err := r.pg.Pool.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1`, domain.SettingAppUpdatePolicy).Scan(&raw)
	if IsNoRows(err) {
		return pol, nil
	}
	if err != nil {
		return pol, err
	}
	if err := json.Unmarshal(raw, &pol); err != nil {
		return domain.DefaultAppUpdatePolicy(), nil
	}
	if pol.MinSupportedVersion == "" {
		pol.MinSupportedVersion = "1.3.0"
	}
	if pol.Retention < 1 || pol.Retention > 20 {
		pol.Retention = 5
	}
	return pol, nil
}

func (r *AppReleaseRepo) SavePolicy(ctx context.Context, pol domain.AppUpdatePolicy, adminID string) error {
	id := adminID
	return upsertPlatformSetting(ctx, r.pg.Pool, domain.SettingAppUpdatePolicy, pol, &id)
}

func (r *AppReleaseRepo) Create(ctx context.Context, rel *domain.AppRelease) error {
	if rel.Channel == "" {
		rel.Channel = domain.AppReleaseChannelStable
	}
	var createdBy any
	if rel.CreatedBy != nil && *rel.CreatedBy != "" {
		createdBy = *rel.CreatedBy
	}
	return r.pg.Pool.QueryRow(ctx, `
		INSERT INTO app_releases (
			id, platform, channel, version, build_number, release_notes,
			file_name, size_bytes, sha256, storage_object_id, external_url, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING created_at
	`, rel.ID, rel.Platform, rel.Channel, rel.Version, rel.BuildNumber, rel.ReleaseNotes,
		nullableString(rel.FileName), nullableInt64(rel.SizeBytes), nullableString(rel.SHA256),
		nullableString(rel.StorageObjectID), nullableString(rel.ExternalURL), createdBy,
	).Scan(&rel.CreatedAt)
}

func (r *AppReleaseRepo) List(ctx context.Context, platform string) ([]domain.AppRelease, error) {
	q := `SELECT ` + appReleaseColumns + ` FROM app_releases WHERE deleted_at IS NULL`
	args := []any{}
	if platform != "" {
		q += ` AND platform = $1`
		args = append(args, platform)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := r.pg.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AppRelease, 0)
	for rows.Next() {
		rel, err := scanAppRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

func (r *AppReleaseRepo) ByID(ctx context.Context, id string) (domain.AppRelease, error) {
	rel, err := scanAppRelease(r.pg.Pool.QueryRow(ctx,
		`SELECT `+appReleaseColumns+` FROM app_releases WHERE id = $1 AND deleted_at IS NULL`, id))
	if IsNoRows(err) {
		return domain.AppRelease{}, domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
	}
	return rel, err
}

func (r *AppReleaseRepo) Current(ctx context.Context, platform, channel string) (domain.AppRelease, bool, error) {
	rel, err := scanAppRelease(r.pg.Pool.QueryRow(ctx,
		`SELECT `+appReleaseColumns+` FROM app_releases
		 WHERE platform = $1 AND channel = $2 AND is_current AND deleted_at IS NULL LIMIT 1`, platform, channel))
	if IsNoRows(err) {
		return domain.AppRelease{}, false, nil
	}
	if err != nil {
		return domain.AppRelease{}, false, err
	}
	return rel, true, nil
}

func (r *AppReleaseRepo) VersionExists(ctx context.Context, platform, channel, version string, build int64) (bool, error) {
	var exists bool
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM app_releases
			WHERE platform = $1 AND channel = $2 AND version = $3 AND build_number = $4
			  AND deleted_at IS NULL
		)`, platform, channel, version, build).Scan(&exists)
	return exists, err
}

func (r *AppReleaseRepo) Publish(ctx context.Context, id string) error {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var platform, channel string
	if err := tx.QueryRow(ctx,
		`SELECT platform, channel FROM app_releases WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id,
	).Scan(&platform, &channel); err != nil {
		if IsNoRows(err) {
			return domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
		}
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE app_releases
		SET is_current = FALSE, updated_at = clock_timestamp()
		WHERE platform = $1 AND channel = $2 AND is_current AND deleted_at IS NULL
	`, platform, channel); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE app_releases
		SET is_current = TRUE,
		    published_at = COALESCE(published_at, clock_timestamp()),
		    updated_at = clock_timestamp()
		WHERE id = $1
	`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *AppReleaseRepo) SoftDelete(ctx context.Context, id string) error {
	tag, err := r.pg.Pool.Exec(ctx, `
		UPDATE app_releases
		SET deleted_at = clock_timestamp(), is_current = FALSE, updated_at = clock_timestamp()
		WHERE id = $1 AND deleted_at IS NULL
	`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
	}
	return nil
}

func (r *AppReleaseRepo) ListPrunable(ctx context.Context, platform string, keep int) ([]domain.AppRelease, error) {
	if keep < 0 {
		keep = 0
	}
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT `+appReleaseColumns+` FROM app_releases
		WHERE platform = $1 AND deleted_at IS NULL AND NOT is_current
		ORDER BY COALESCE(published_at, created_at) DESC, created_at DESC, id DESC
		LIMIT 9223372036854775807 OFFSET $2
	`, platform, keep)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.AppRelease, 0)
	for rows.Next() {
		rel, err := scanAppRelease(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, rows.Err()
}

func nullableInt64(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}
```

`nullableString` already exists in `server/internal/repo/upload_repo.go:185` — reuse it, do not redeclare. Drop the `fmt` import (it is unused in this file).

- [ ] **Step 4：运行测试确认通过**

Run: `cd server && go test ./internal/repo -run TestAppRelease -v`
Expected: PASS（3 个测试）。

- [ ] **Step 5：提交**

```bash
git add server/internal/repo/app_release_repo.go server/internal/repo/app_release_repo_test.go
git commit -m "feat(server): add app release repository"
```

---

## Task 5：发布服务（上传、发布、回滚、策略）

**Files:**
- Create: `server/internal/service/release_service.go`
- Test: `server/internal/service/release_service_test.go`

- [ ] **Step 1：写失败测试**

`server/internal/service/release_service_test.go`：

```go
package service

import (
	"archive/zip"
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

type fakeGuard struct{ err error }

func (f fakeGuard) VerifySensitiveAction(context.Context, domain.AdminPrincipal, domain.SensitiveActionGuard) error {
	return f.err
}

func newReleaseServiceForTest(t *testing.T) (*ReleaseService, *repo.Postgres, repo.ObjectStore) {
	t.Helper()
	dir := t.TempDir()
	db, err := repo.OpenSQLite(context.Background(), repo.SQLiteConfig{Path: filepath.Join(dir, "t.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	storage, err := repo.NewLocalStorage(context.Background(), filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewReleaseService(repo.NewAppReleaseRepo(db), storage, dir)
	svc.SetSensitiveGuard(fakeGuard{})
	return svc, db, storage
}

func apkBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("<manifest/>"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func adminPrincipal(role string) domain.AdminPrincipal {
	return domain.AdminPrincipal{AdminID: "admin-1", Name: "测试管理员", Role: role}
}

func TestReleaseServiceCreatePublishAndStatus(t *testing.T) {
	svc, _, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	apk := apkBytes(t)
	rel, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, ReleaseNotes: "修复上传",
		FileName: "dear-baby.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if rel.SHA256 == "" || rel.StorageObjectID == "" {
		t.Fatalf("missing integrity fields: %+v", rel)
	}
	if _, err := svc.Publish(ctx, p, rel.ID, domain.SensitiveActionGuard{Reason: "首次发布", AdminPassword: "x", Ack: true}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status(ctx, domain.AppReleasePlatformAndroid, "1.3.0", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !status.UpdateAvailable || status.Latest == nil || status.Latest.BuildNumber != 4 {
		t.Fatalf("unexpected status: %+v", status)
	}
}

func TestReleaseServiceRejectsNonAPKAndDuplicate(t *testing.T) {
	svc, _, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	bad := []byte("not a zip")
	_, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, FileName: "x.apk", SizeBytes: int64(len(bad)),
	}, bytes.NewReader(bad), "127.0.0.1")
	if err == nil || !strings.Contains(err.Error(), domain.ErrCodeAppReleaseInvalidAPK) {
		t.Fatalf("expected INVALID_APK, got %v", err)
	}
	apk := apkBytes(t)
	in := AndroidReleaseInput{Version: "1.3.1", BuildNumber: 4, FileName: "x.apk", SizeBytes: int64(len(apk))}
	if _, err := svc.CreateAndroid(ctx, p, in, bytes.NewReader(apk), "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateAndroid(ctx, p, in, bytes.NewReader(apk), "127.0.0.1")
	if err == nil || !strings.Contains(err.Error(), domain.ErrCodeAppReleaseVersionExists) {
		t.Fatalf("expected RELEASE_VERSION_EXISTS, got %v", err)
	}
}

func TestReleaseServicePolicyAndForceFlag(t *testing.T) {
	svc, _, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRoleOps)
	if err := svc.SavePolicy(ctx, p, domain.SensitiveActionGuard{Reason: "提高最低版本", AdminPassword: "x", Ack: true},
		domain.AppUpdatePolicy{MinSupportedVersion: "1.4.0", DownloadEnabled: true, Retention: 3}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	status, err := svc.Status(ctx, domain.AppReleasePlatformAndroid, "1.3.0", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Mandatory || status.MinSupportedVersion != "1.4.0" {
		t.Fatalf("expected mandatory status, got %+v", status)
	}
}
```

- [ ] **Step 2：运行测试确认失败**

Run: `cd server && go test ./internal/service -run TestReleaseService -v`
Expected: FAIL（`undefined: NewReleaseService`）。

- [ ] **Step 3：实现服务**

`server/internal/service/release_service.go`：

```go
package service

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

const MaxAppReleaseBytes int64 = 300 << 20

var appVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

type SensitiveVerifier interface {
	VerifySensitiveAction(context.Context, domain.AdminPrincipal, domain.SensitiveActionGuard) error
}

type ReleaseService struct {
	repo    *repo.AppReleaseRepo
	storage repo.ObjectStore
	guard   SensitiveVerifier
	dataDir string
}

func NewReleaseService(r *repo.AppReleaseRepo, storage repo.ObjectStore, dataDir string) *ReleaseService {
	return &ReleaseService{repo: r, storage: storage, dataDir: dataDir}
}

// SetSensitiveGuard wires the admin service after construction so the cron
// scheduler can start before the admin service exists.
func (s *ReleaseService) SetSensitiveGuard(g SensitiveVerifier) { s.guard = g }

func (s *ReleaseService) verifyGuard(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard) error {
	if s.guard == nil {
		return domain.ErrInternal("敏感操作校验未初始化")
	}
	return s.guard.VerifySensitiveAction(ctx, p, guard)
}

type AndroidReleaseInput struct {
	Version      string
	BuildNumber  int64
	ReleaseNotes string
	FileName     string
	SizeBytes    int64
}

type IOSReleaseInput struct {
	Version      string
	BuildNumber  int64
	ReleaseNotes string
	ExternalURL  string
}

func (s *ReleaseService) Policy(ctx context.Context) (domain.AppUpdatePolicy, error) {
	return s.repo.GetPolicy(ctx)
}

func (s *ReleaseService) List(ctx context.Context, platform string) (domain.AppReleaseListResponse, error) {
	items, err := s.repo.List(ctx, platform)
	if err != nil {
		return domain.AppReleaseListResponse{}, err
	}
	pol, err := s.repo.GetPolicy(ctx)
	if err != nil {
		return domain.AppReleaseListResponse{}, err
	}
	return domain.AppReleaseListResponse{Items: items, Policy: pol}, nil
}

func (s *ReleaseService) Status(ctx context.Context, platform, currentVersion string, currentBuild int64) (domain.AppReleaseStatus, error) {
	if !isValidPlatform(platform) {
		return domain.AppReleaseStatus{}, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidPlatform, "platform 必须是 android 或 ios")
	}
	pol, err := s.repo.GetPolicy(ctx)
	if err != nil {
		return domain.AppReleaseStatus{}, err
	}
	status := domain.AppReleaseStatus{
		Platform:            platform,
		Channel:             domain.AppReleaseChannelStable,
		MinSupportedVersion: pol.MinSupportedVersion,
	}
	if currentVersion != "" && domain.CompareSemver(currentVersion, pol.MinSupportedVersion) < 0 {
		status.Mandatory = true
	}
	if !pol.DownloadEnabled && platform == domain.AppReleasePlatformAndroid {
		return status, nil
	}
	rel, ok, err := s.repo.Current(ctx, platform, domain.AppReleaseChannelStable)
	if err != nil {
		return domain.AppReleaseStatus{}, err
	}
	if !ok {
		return status, nil
	}
	info := &domain.AppReleaseInfo{
		ID:          rel.ID,
		Version:     rel.Version,
		BuildNumber: rel.BuildNumber,
		SizeBytes:   rel.SizeBytes,
		SHA256:      rel.SHA256,
		ReleaseNotes: rel.ReleaseNotes,
	}
	if rel.PublishedAt != nil {
		info.PublishedAt = rel.PublishedAt.UTC().Format(time.RFC3339)
	}
	if rel.Platform == domain.AppReleasePlatformAndroid {
		info.DownloadURL = "/api/v1/public/app-releases/" + rel.ID + "/download"
	} else {
		info.ExternalURL = rel.ExternalURL
	}
	status.Latest = info
	status.UpdateAvailable = domain.CompareReleaseUpdate(rel.Version, rel.BuildNumber, currentVersion, currentBuild) > 0
	return status, nil
}

func (s *ReleaseService) CreateAndroid(ctx context.Context, p domain.AdminPrincipal, in AndroidReleaseInput, src io.Reader, clientIP string) (domain.AppRelease, error) {
	if err := requireWriteRole(p); err != nil {
		return domain.AppRelease{}, err
	}
	if err := s.ensureStorage(); err != nil {
		return domain.AppRelease{}, err
	}
	if err := validateReleaseMeta(in.Version, in.BuildNumber, in.ReleaseNotes); err != nil {
		return domain.AppRelease{}, err
	}
	if in.SizeBytes <= 0 || in.SizeBytes > MaxAppReleaseBytes {
		return domain.AppRelease{}, domain.ErrPayloadTooLarge("安装包大小需在 1 字节到 300MB 之间")
	}
	exists, err := s.repo.VersionExists(ctx, domain.AppReleasePlatformAndroid, domain.AppReleaseChannelStable, in.Version, in.BuildNumber)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if exists {
		return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
	}

	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "无法创建临时目录")
	}
	tmp, err := os.CreateTemp(tmpDir, "app-release-*.apk")
	if err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "无法创建临时文件")
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(src, MaxAppReleaseBytes+1))
	closeErr := tmp.Close()
	if err != nil || closeErr != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "保存安装包失败")
	}
	if written > MaxAppReleaseBytes {
		return domain.AppRelease{}, domain.ErrPayloadTooLarge("安装包超过 300MB")
	}
	if written != in.SizeBytes {
		return domain.AppRelease{}, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "安装包大小与声明不一致")
	}
	if err := validateAPK(tmpPath); err != nil {
		return domain.AppRelease{}, err
	}

	id := uuid.NewString()
	objectKey := fmt.Sprintf("app-releases/android/%s+%d/%s.apk", in.Version, in.BuildNumber, id)
	fh, err := os.Open(tmpPath)
	if err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "无法读取安装包")
	}
	defer fh.Close()
	if err := s.storage.PutObjectStream(ctx, objectKey, "application/vnd.android.package-archive", fh, written); err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "安装包写入存储失败")
	}

	adminID := p.AdminID
	rel := domain.AppRelease{
		ID: id, Platform: domain.AppReleasePlatformAndroid, Channel: domain.AppReleaseChannelStable,
		Version: in.Version, BuildNumber: in.BuildNumber, ReleaseNotes: strings.TrimSpace(in.ReleaseNotes),
		FileName: sanitizeFileName(in.FileName), SizeBytes: written,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), StorageObjectID: objectKey, CreatedBy: &adminID,
	}
	if err := s.repo.Create(ctx, &rel); err != nil {
		_ = s.storage.RemoveObject(ctx, s.storage.Bucket(), objectKey)
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
		}
		return domain.AppRelease{}, err
	}
	s.audit(ctx, p, "upload", rel.ID, nil, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber, "sha256": rel.SHA256,
	})
	return rel, nil
}

func (s *ReleaseService) CreateIOS(ctx context.Context, p domain.AdminPrincipal, in IOSReleaseInput, clientIP string) (domain.AppRelease, error) {
	if err := requireWriteRole(p); err != nil {
		return domain.AppRelease{}, err
	}
	if err := validateReleaseMeta(in.Version, in.BuildNumber, in.ReleaseNotes); err != nil {
		return domain.AppRelease{}, err
	}
	storeURL := strings.TrimSpace(in.ExternalURL)
	parsed, urlErr := url.Parse(storeURL)
	if urlErr != nil || parsed.Scheme != "https" || parsed.Host == "" || len(storeURL) > 500 {
		return domain.AppRelease{}, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "iOS 商店链接必须是 https 且不超过 500 字符")
	}
	exists, err := s.repo.VersionExists(ctx, domain.AppReleasePlatformIOS, domain.AppReleaseChannelStable, in.Version, in.BuildNumber)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if exists {
		return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
	}
	adminID := p.AdminID
	rel := domain.AppRelease{
		ID: uuid.NewString(), Platform: domain.AppReleasePlatformIOS, Channel: domain.AppReleaseChannelStable,
		Version: in.Version, BuildNumber: in.BuildNumber, ReleaseNotes: strings.TrimSpace(in.ReleaseNotes),
		ExternalURL: storeURL, CreatedBy: &adminID,
	}
	if err := s.repo.Create(ctx, &rel); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
		}
		return domain.AppRelease{}, err
	}
	s.audit(ctx, p, "upload", rel.ID, nil, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber,
	})
	return rel, nil
}

func (s *ReleaseService) Publish(ctx context.Context, p domain.AdminPrincipal, id string, guard domain.SensitiveActionGuard, clientIP string) (domain.AppRelease, error) {
	if err := requireWriteRole(p); err != nil {
		return domain.AppRelease{}, err
	}
	if err := s.verifyGuard(ctx, p, guard); err != nil {
		return domain.AppRelease{}, err
	}
	normalized, err := parseReleaseID(id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	id = normalized
	rel, err := s.repo.ByID(ctx, id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	action := "publish"
	if cur, ok, curErr := s.repo.Current(ctx, rel.Platform, rel.Channel); curErr == nil && ok && cur.ID != rel.ID &&
		domain.CompareReleaseUpdate(rel.Version, rel.BuildNumber, cur.Version, cur.BuildNumber) < 0 {
		action = "rollback"
	}
	if err := s.repo.Publish(ctx, id); err != nil {
		return domain.AppRelease{}, err
	}
	reason := guard.Reason
	s.audit(ctx, p, action, id, &reason, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber, "sha256": rel.SHA256,
	})
	updated, err := s.repo.ByID(ctx, id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	_ = s.prune(ctx, rel.Platform)
	return updated, nil
}

func (s *ReleaseService) SavePolicy(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, pol domain.AppUpdatePolicy, clientIP string) error {
	if err := requireWriteRole(p); err != nil {
		return err
	}
	if err := s.verifyGuard(ctx, p, guard); err != nil {
		return err
	}
	pol.MinSupportedVersion = strings.TrimSpace(pol.MinSupportedVersion)
	if !appVersionPattern.MatchString(pol.MinSupportedVersion) {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "最低兼容版本必须是 x.y.z")
	}
	pol.IOSStoreURL = strings.TrimSpace(pol.IOSStoreURL)
	if pol.IOSStoreURL != "" {
		u, err := url.Parse(pol.IOSStoreURL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "iOS 商店链接必须是 https 且包含主机名")
		}
		if len(pol.IOSStoreURL) > 500 {
			return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "iOS 商店链接不能超过 500 字符")
		}
	}
	if pol.Retention < 1 || pol.Retention > 20 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "保留数量需在 1–20 之间")
	}
	if err := s.repo.SavePolicy(ctx, pol, p.AdminID); err != nil {
		return err
	}
	reason := guard.Reason
	s.audit(ctx, p, "policy_update", domain.SettingAppUpdatePolicy, &reason, clientIP, map[string]any{
		"min_supported_version": pol.MinSupportedVersion,
		"download_enabled":     pol.DownloadEnabled,
		"retention":            pol.Retention,
	})
	return nil
}

func (s *ReleaseService) Delete(ctx context.Context, p domain.AdminPrincipal, id string, guard domain.SensitiveActionGuard, clientIP string) error {
	if err := requireWriteRole(p); err != nil {
		return err
	}
	if err := s.verifyGuard(ctx, p, guard); err != nil {
		return err
	}
	normalized, err := parseReleaseID(id)
	if err != nil {
		return err
	}
	id = normalized
	rel, err := s.repo.ByID(ctx, id)
	if err != nil {
		return err
	}
	if rel.IsCurrent {
		return domain.ErrConflict(domain.ErrCodeAppReleaseIsCurrent, "当前版本不可删除，请先发布其他版本")
	}
	if err := s.repo.SoftDelete(ctx, id); err != nil {
		return err
	}
	if rel.StorageObjectID != "" {
		_ = s.storage.RemoveObject(ctx, s.storage.Bucket(), rel.StorageObjectID)
	}
	reason := guard.Reason
	s.audit(ctx, p, "delete", id, &reason, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber, "sha256": rel.SHA256,
	})
	return nil
}

// parseReleaseID keeps malformed ids on the documented 404 path instead of
// letting Postgres raise an invalid-UUID error.
func parseReleaseID(id string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return "", domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
	}
	return parsed.String(), nil
}

func (s *ReleaseService) Content(ctx context.Context, id string) (domain.AppRelease, error) {
	normalized, err := parseReleaseID(id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	rel, err := s.repo.ByID(ctx, normalized)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if s.storage == nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "对象存储不可用")
	}
	if rel.Platform != domain.AppReleasePlatformAndroid || rel.StorageObjectID == "" {
		return domain.AppRelease{}, domain.NewAppError(404, domain.ErrCodeAppReleaseFileNotFound, "该发布没有可下载的安装包")
	}
	return rel, nil
}

func (s *ReleaseService) PruneAll(ctx context.Context) {
	for _, platform := range []string{domain.AppReleasePlatformAndroid, domain.AppReleasePlatformIOS} {
		_ = s.prune(ctx, platform)
	}
}

func (s *ReleaseService) prune(ctx context.Context, platform string) error {
	pol, err := s.repo.GetPolicy(ctx)
	if err != nil {
		return err
	}
	items, err := s.repo.ListPrunable(ctx, platform, pol.Retention-1)
	if err != nil {
		return err
	}
	for _, rel := range items {
		if err := s.repo.SoftDelete(ctx, rel.ID); err != nil {
			continue
		}
		if rel.StorageObjectID != "" {
			_ = s.storage.RemoveObject(ctx, s.storage.Bucket(), rel.StorageObjectID)
		}
	}
	return nil
}

func (s *ReleaseService) ensureStorage() error {
	if s.storage == nil {
		return domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "对象存储不可用")
	}
	return nil
}

func (s *ReleaseService) audit(ctx context.Context, p domain.AdminPrincipal, action, targetID string, reason *string, clientIP string, meta map[string]any) {
	_ = repo.InsertAuditLog(ctx, s.repo.PG().Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleConfig, TargetType: "app_release", TargetID: targetID,
		TargetLabel: targetID, Action: "app_release." + action, RiskLevel: domain.RiskHigh,
		Reason: reason, Metadata: meta, IPAddress: clientIP,
	})
}

func validateReleaseMeta(version string, build int64, notes string) error {
	if !appVersionPattern.MatchString(strings.TrimSpace(version)) {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "版本号必须是 x.y.z")
	}
	if len(strings.TrimSpace(version)) > 32 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "版本号不能超过 32 字符")
	}
	if build < 1 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "build_number 必须大于 0")
	}
	if len([]rune(notes)) > 2000 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "更新说明不能超过 2000 字")
	}
	return nil
}

func validateAPK(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidAPK, "安装包不是有效的 APK")
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "AndroidManifest.xml") {
			return nil
		}
	}
	return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidAPK, "APK 缺少 AndroidManifest.xml")
}

func sanitizeFileName(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "dear-baby.apk"
	}
	return base
}

func isValidPlatform(platform string) bool {
	return platform == domain.AppReleasePlatformAndroid || platform == domain.AppReleasePlatformIOS
}

func requireWriteRole(p domain.AdminPrincipal) error {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.ErrForbidden("仅平台超管或运维可维护 App 发布")
	}
	return nil
}
```

- [ ] **Step 4：运行测试确认通过**

Run: `cd server && go test ./internal/service -run TestReleaseService -v`
Expected: PASS（3 个测试）。

- [ ] **Step 5：提交**

```bash
git add server/internal/service/release_service.go server/internal/service/release_service_test.go server/internal/repo/app_release_repo.go
git commit -m "feat(server): implement app release service"
```

---

## Task 6：公开清单与下载接口

**Files:**
- Create: `server/internal/api/app_release_handlers.go`
- Modify: `server/internal/api/router.go`
- Test: `server/internal/api/app_release_handlers_test.go`

- [ ] **Step 1：写失败测试**

`server/internal/api/app_release_handlers_test.go`：

```go
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
)

type passGuard struct{}

func (passGuard) VerifySensitiveAction(context.Context, domain.AdminPrincipal, domain.SensitiveActionGuard) error {
	return nil
}

func newReleaseTestHandler(t *testing.T) (*appReleaseHandler, *service.ReleaseService) {
	t.Helper()
	dir := t.TempDir()
	db, err := repo.OpenSQLite(context.Background(), repo.SQLiteConfig{Path: filepath.Join(dir, "t.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	storage, err := repo.NewLocalStorage(context.Background(), filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.NewReleaseService(repo.NewAppReleaseRepo(db), storage, dir)
	svc.SetSensitiveGuard(passGuard{})
	return &appReleaseHandler{svc: svc, downloads: map[string]int{}}, svc
}

func TestPublicAppReleaseStatusEmpty(t *testing.T) {
	h, _ := newReleaseTestHandler(t)
	req := httptest.NewRequest("GET", "/api/v1/public/app-releases/latest?platform=android&current_version=1.3.0&current_build=3", nil)
	rec := httptest.NewRecorder()
	h.getLatest(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var status domain.AppReleaseStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Latest != nil || status.UpdateAvailable {
		t.Fatalf("expected no release: %+v", status)
	}
}

func TestPublicAppReleaseStatusAndRangeDownload(t *testing.T) {
	h, svc := newReleaseTestHandler(t)
	apk := testAPK(t)
	p := domain.AdminPrincipal{AdminID: "a1", Name: "管理员", Role: domain.AdminRolePlatformSuper}
	rel, err := svc.CreateAndroid(context.Background(), p, service.AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, FileName: "app.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(context.Background(), p, rel.ID,
		domain.SensitiveActionGuard{Reason: "发布", AdminPassword: "x", Ack: true}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("GET", "/api/v1/public/app-releases/latest?platform=android&current_version=1.3.0&current_build=3", nil)
	rec := httptest.NewRecorder()
	h.getLatest(rec, req)
	var status domain.AppReleaseStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &status)
	if !status.UpdateAvailable || status.Latest == nil || status.Latest.SHA256 == "" {
		t.Fatalf("unexpected status: %s", rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/api/v1/public/app-releases/"+rel.ID+"/download", nil)
	req.Header.Set("Range", "bytes=0-3")
	rec = httptest.NewRecorder()
	h.download(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("range status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.Bytes(); !bytes.Equal(got, apk[:4]) {
		t.Fatalf("range body mismatch: %x", got)
	}
	if etag := rec.Header().Get("ETag"); etag != fmt.Sprintf("%q", "sha256:"+rel.SHA256) {
		t.Fatalf("etag = %q", etag)
	}
}
```

`testAPK` 与 Task 5 相同，放进测试文件：

```go
func testAPK(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("AndroidManifest.xml")
	_, _ = w.Write([]byte("<manifest/>"))
	_ = zw.Close()
	return buf.Bytes()
}
```

- [ ] **Step 2：运行测试确认失败**

Run: `cd server && go test ./internal/api -run TestPublicAppRelease -v`
Expected: FAIL（`undefined: appReleaseHandler`）。

- [ ] **Step 3：实现 Handler**

`server/internal/api/app_release_handlers.go`（完整实现）：

```go
package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
)

type appReleaseHandler struct {
	svc       *service.ReleaseService
	ephemeral repo.EphemeralStore
	mu        sync.Mutex
	downloads map[string]int
}

func newAppReleaseHandler(svc *service.ReleaseService, ephemeral repo.EphemeralStore) *appReleaseHandler {
	return &appReleaseHandler{svc: svc, ephemeral: ephemeral, downloads: map[string]int{}}
}

func registerPublicAppReleaseRoutes(mux *http.ServeMux, h *appReleaseHandler) {
	mux.HandleFunc("GET /api/v1/public/app-releases/latest", h.getLatest)
	mux.HandleFunc("GET /api/v1/public/app-releases/{releaseId}/download", h.download)
}

func registerAdminAppReleaseRoutes(mux *http.ServeMux, auth func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc, h *appReleaseHandler) {
	mux.HandleFunc("GET /api/v1/admin/system/app-releases", auth(h.adminList))
	mux.HandleFunc("POST /api/v1/admin/system/app-releases", auth(h.adminCreate))
	mux.HandleFunc("PUT /api/v1/admin/system/app-releases/policy", auth(h.adminPolicy))
	mux.HandleFunc("POST /api/v1/admin/system/app-releases/{releaseId}/publish", auth(h.adminPublish))
	mux.HandleFunc("POST /api/v1/admin/system/app-releases/{releaseId}/delete", auth(h.adminDelete))
}

func (h *appReleaseHandler) getLatest(w http.ResponseWriter, r *http.Request) {
	platform := strings.TrimSpace(r.URL.Query().Get("platform"))
	if platform != domain.AppReleasePlatformAndroid && platform != domain.AppReleasePlatformIOS {
		writeError(w, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidPlatform, "platform 必须是 android 或 ios"))
		return
	}
	if !h.allow(r.Context(), "rl:apprel:ip:"+extractClientIP(r), 60, time.Minute) {
		writeError(w, domain.ErrRateLimited("请求过于频繁，请稍后再试"))
		return
	}
	currentVersion := strings.TrimSpace(r.URL.Query().Get("current_version"))
	currentBuild, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("current_build")), 10, 64)
	if h.svc == nil {
		pol := domain.DefaultAppUpdatePolicy()
		writeJSON(w, http.StatusOK, domain.AppReleaseStatus{
			Platform: platform, Channel: domain.AppReleaseChannelStable,
			MinSupportedVersion: pol.MinSupportedVersion,
			Mandatory:           currentVersion != "" && domain.CompareSemver(currentVersion, pol.MinSupportedVersion) < 0,
		})
		return
	}
	status, err := h.svc.Status(r.Context(), platform, currentVersion, currentBuild)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, status)
}

func (h *appReleaseHandler) download(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.NewAppError(404, domain.ErrCodeAppReleaseFileNotFound, "当前没有可下载的安装包"))
		return
	}
	ip := extractClientIP(r)
	if !h.allow(r.Context(), "rl:apprel:dl:"+ip, 20, time.Hour) {
		writeError(w, domain.ErrRateLimited("下载请求过于频繁，请稍后再试"))
		return
	}
	if !h.acquire(ip) {
		writeError(w, domain.ErrRateLimited("同一网络下载连接过多，请稍后再试"))
		return
	}
	defer h.release(ip)

	rel, err := h.svc.Content(r.Context(), r.PathValue("releaseId"))
	if err != nil {
		writeError(w, err)
		return
	}
	info, err := h.svc.Storage().StatObject(r.Context(), h.svc.Storage().Bucket(), rel.StorageObjectID)
	if err != nil {
		writeError(w, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "安装包文件不可用"))
		return
	}
	etag := `"sha256:` + rel.SHA256 + `"`
	header := w.Header()
	header.Set("Accept-Ranges", "bytes")
	header.Set("ETag", etag)
	header.Set("X-Content-Type-Options", "nosniff")

	start, end := int64(0), info.Size-1
	status := http.StatusOK
	if raw := strings.TrimSpace(r.Header.Get("Range")); raw != "" && ifRangeMatches(r.Header.Get("If-Range"), etag) {
		s, e, ok := parseSingleRange(raw, info.Size)
		if !ok {
			header.Set("Content-Range", fmt.Sprintf("bytes */%d", info.Size))
			writeError(w, domain.NewAppError(http.StatusRequestedRangeNotSatisfiable, domain.ErrCodeAppReleaseRange, "请求的字节范围不可满足"))
			return
		}
		start, end, status = s, e, http.StatusPartialContent
		header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, info.Size))
	}
	rc, err := h.svc.Storage().OpenObjectRange(r.Context(), h.svc.Storage().Bucket(), rel.StorageObjectID, start, end)
	if err != nil {
		writeError(w, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "安装包读取失败"))
		return
	}
	defer rc.Close()
	header.Set("Content-Type", "application/vnd.android.package-archive")
	header.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", rel.FileName))
	header.Set("Cache-Control", "public, max-age=31536000, immutable")
	header.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, rc)
}

func (h *appReleaseHandler) adminList(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	resp, err := h.svc.List(r.Context(), strings.TrimSpace(r.URL.Query().Get("platform")))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *appReleaseHandler) adminCreate(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxAppReleaseBytes+(2<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, domain.ErrPayloadTooLarge("安装包超过 300MB"))
			return
		}
		writeError(w, domain.ErrBadRequest("multipart 表单解析失败"))
		return
	}
	defer r.MultipartForm.RemoveAll()

	platform := strings.TrimSpace(r.FormValue("platform"))
	version := strings.TrimSpace(r.FormValue("version"))
	build, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("build_number")), 10, 64)
	notes := r.FormValue("release_notes")
	p := adminFromCtx(r.Context())

	var (
		rel domain.AppRelease
		err error
	)
	switch platform {
	case domain.AppReleasePlatformAndroid:
		file, header, ferr := r.FormFile("file")
		if ferr != nil {
			if errors.Is(ferr, http.ErrMissingFile) {
				writeError(w, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "Android 发布必须上传 APK"))
				return
			}
			writeError(w, domain.ErrBadRequest("读取上传文件失败"))
			return
		}
		defer file.Close()
		rel, err = h.svc.CreateAndroid(r.Context(), p, service.AndroidReleaseInput{
			Version: version, BuildNumber: build, ReleaseNotes: notes,
			FileName: header.Filename, SizeBytes: header.Size,
		}, file, extractClientIP(r))
	case domain.AppReleasePlatformIOS:
		rel, err = h.svc.CreateIOS(r.Context(), p, service.IOSReleaseInput{
			Version: version, BuildNumber: build, ReleaseNotes: notes,
			ExternalURL: r.FormValue("external_url"),
		}, extractClientIP(r))
	default:
		writeError(w, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidPlatform, "platform 必须是 android 或 ios"))
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rel)
}

func (h *appReleaseHandler) adminPolicy(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	var body struct {
		domain.SensitiveActionGuard
		MinSupportedVersion string `json:"min_supported_version"`
		DownloadEnabled     bool   `json:"download_enabled"`
		IOSStoreURL         string `json:"ios_store_url"`
		Retention           int    `json:"retention"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := h.svc.SavePolicy(r.Context(), adminFromCtx(r.Context()), body.SensitiveActionGuard, domain.AppUpdatePolicy{
		MinSupportedVersion: body.MinSupportedVersion,
		DownloadEnabled:     body.DownloadEnabled,
		IOSStoreURL:         body.IOSStoreURL,
		Retention:           body.Retention,
	}, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	pol, err := h.svc.Policy(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (h *appReleaseHandler) adminPublish(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	rel, err := h.svc.Publish(r.Context(), adminFromCtx(r.Context()), r.PathValue("releaseId"), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}

func (h *appReleaseHandler) adminDelete(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	if err := h.svc.Delete(r.Context(), adminFromCtx(r.Context()), r.PathValue("releaseId"), guard, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "发布记录已删除"})
}

func (h *appReleaseHandler) allow(ctx context.Context, key string, limit int64, window time.Duration) bool {
	if h.ephemeral == nil {
		return true
	}
	n, err := h.ephemeral.IncrWithTTL(ctx, key, window)
	if err != nil {
		return true
	}
	return n <= limit
}

func (h *appReleaseHandler) acquire(ip string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.downloads[ip] >= 2 {
		return false
	}
	h.downloads[ip]++
	return true
}

func (h *appReleaseHandler) release(ip string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.downloads[ip] <= 1 {
		delete(h.downloads, ip)
		return
	}
	h.downloads[ip]--
}

func ifRangeMatches(value, etag string) bool {
	value = strings.TrimSpace(value)
	return value == "" || value == etag
}

func parseSingleRange(raw string, size int64) (int64, int64, bool) {
	if !strings.HasPrefix(raw, "bytes=") || strings.Contains(raw, ",") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(raw, "bytes=")
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	var start, end int64
	var err error
	if strings.TrimSpace(parts[0]) == "" {
		suffix, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		if suffix > size {
			suffix = size
		}
		return size - suffix, size - 1, true
	}
	start, err = strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end = size - 1
	if strings.TrimSpace(parts[1]) != "" {
		end, err = strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true
}
```

需要在 `ReleaseService` 暴露 Storage：

```go
func (s *ReleaseService) Storage() repo.ObjectStore { return s.storage }
```

- [ ] **Step 4：接入路由**

在 `server/internal/api/router.go` 的 `AppDeps` 增加（`Redis` 已经是 `repo.EphemeralStore`）：

```go
	ReleaseSvc   *service.ReleaseService
```

把现有第 150 行改为传入发布服务：

```go
	registerSetupRoutes(mux, cfg, deps.Runtime, deps.SetupSvc, deps.ReleaseSvc)
```

紧随其后加入公开发布路由（setup 模式下 `/api/v1/` 通配兜底不会遮蔽更具体的路径）：

```go
	releaseHandler := newAppReleaseHandler(deps.ReleaseSvc, deps.Redis)
	registerPublicAppReleaseRoutes(mux, releaseHandler)
```

在鉴权分支内、现有 `registerAdminOpsRoutes(...)` 之后加入：

```go
		if deps.ReleaseSvc != nil {
			adminAuth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
				return requireAdminAuth(deps.JWT, deps.AdminAuthSvc, fn)
			}
			registerAdminAppReleaseRoutes(mux, adminAuth, releaseHandler)
		}
```

`requireAdminAuth` 已存在于 `server/internal/api/middleware.go:313`，签名为 `(jwtSvc, adminAuthSvc, next)`。

- [ ] **Step 5：运行测试确认通过**

Run: `cd server && go test ./internal/api -run TestPublicAppRelease -v`
Expected: PASS（2 个测试）。

- [ ] **Step 6：提交**

```bash
git add server/internal/api/app_release_handlers.go server/internal/api/app_release_handlers_test.go server/internal/api/router.go server/internal/service/release_service.go server/internal/repo/app_release_repo.go
git commit -m "feat(server): add public app release and download endpoints"
```

---

## Task 7：管理接口装配与依赖注入

**Files:**
- Modify: `server/cmd/server/main.go`
- Modify: `server/internal/api/router.go`（若 Task 6 未完成装配）
- Test: `cd server && go test ./...`

- [ ] **Step 1：在 main.go 装配服务**

`cronSched.Start(bootCtx)` 之前（即 `cronSched.SetRetentionDeps(...)` 之后）插入，保证 cron 启动时依赖已就绪：

```go
	releaseSvc := service.NewReleaseService(repo.NewAppReleaseRepo(pg), storage, cfg.DataDir)
	cronSched.SetReleaseDeps(releaseSvc)
```

在 `adminSvc.SetRuntime(runtimeCfg)` 之后补上敏感操作校验依赖（AdminService 实现 `VerifySensitiveAction`）：

```go
	releaseSvc.SetSensitiveGuard(adminSvc)
```

在 `api.NewRouterWithDeps(api.AppDeps{...})` 的字段列表中加入：

```go
		ReleaseSvc:   releaseSvc,
```

- [ ] **Step 2：确认所有构造函数编译**

Run: `cd server && go build ./...`
Expected: 编译通过，无未定义符号。

- [ ] **Step 3：更新路由覆盖断言并运行服务端测试**

`server/tests/v11_m2_m3_test.go` 的 `TestOpenAPI_AllOperationsRouted` 硬编码了 operation 总数 `168`，新增 7 个 operation 后改为 `176`；该测试会真实请求每条路由，发布 handler 返回业务 404 不含 `API endpoint not found:`，因此仍应通过。

Run: `cd server && go test ./...`
Expected: 全部通过。

- [ ] **Step 4：提交**

```bash
git add server/cmd/server/main.go server/internal/api/router.go
git commit -m "feat(server): wire app release service"
```

---

## Task 8：`server-info.min_app_version` 改为策略来源

**Files:**
- Modify: `server/internal/api/setup_handlers.go`
- Test: `server/internal/api/setup_handlers_test.go`

- [ ] **Step 1：写失败测试**

在 `server/internal/api/setup_handlers_test.go` 追加（该文件已在 `package api`，只新增 `context` 导入）：

```go
func TestServerInfoMinAppVersionDefaultsWithoutReleaseService(t *testing.T) {
	h := &setupHandler{}
	if got := h.minAppVersion(context.Background()); got != "1.3.0" {
		t.Fatalf("default min_app_version = %q", got)
	}
}
```

- [ ] **Step 2：运行测试确认失败**

Run: `cd server && go test ./internal/api -run TestServerInfoMinAppVersion -v`
Expected: FAIL（`h.minAppVersion undefined`）。

- [ ] **Step 3：实现策略读取**

`setupHandler` 增加字段：

```go
	releaseSvc *service.ReleaseService
```

`registerSetupRoutes` 增加最后一个参数 `releaseSvc *service.ReleaseService`，并写入 handler：

```go
func registerSetupRoutes(mux *http.ServeMux, cfg config.Config, rt *config.Runtime, svc *setup.Service, releaseSvc *service.ReleaseService) {
	if svc == nil || rt == nil {
		return
	}
	h := &setupHandler{cfg: cfg, rt: rt, svc: svc, releaseSvc: releaseSvc}
```

（Task 6 Step 4 已把调用点改为 5 参数；`NewSetupRouter` 经 `NewRouterWithDeps` 传入 `ReleaseSvc = nil`，自然回退默认值，无需改动其签名。）

将 `getServerInfo` 第 71 行的字面量改为：

```go
		MinAppVersion: h.minAppVersion(r.Context()),
```

`setup_handlers.go` 需要新增 `"strings"` 与 `"github.com/HW618/dear-baby/server/internal/service"` 导入（`context` 若未导入也一并补上）。

新增：

```go
func (h *setupHandler) minAppVersion(ctx context.Context) string {
	if h.releaseSvc != nil {
		if pol, err := h.releaseSvc.Policy(ctx); err == nil && strings.TrimSpace(pol.MinSupportedVersion) != "" {
			return pol.MinSupportedVersion
		}
	}
	return "1.3.0"
}
```

`getServerInfo` 中 `MinAppVersion: h.minAppVersion(r.Context())`。

- [ ] **Step 4：运行测试确认通过**

Run: `cd server && go test ./internal/api -run 'TestServerInfo|TestSetup' -v`
Expected: 既有 setup 测试与新测试全部通过。

- [ ] **Step 5：提交**

```bash
git add server/internal/api/setup_handlers.go server/internal/api/setup_handlers_test.go server/internal/api/router.go
git commit -m "fix(server): source min_app_version from update policy"
```

---

## Task 9：管理后台“应用升级”页面

**Files:**
- Modify: `server/internal/web/templates/admin.html`
- Modify: `server/internal/web/static/admin.js`

- [ ] **Step 1：加入导航项**

在“系统”分组 `data-view="audit"` 之前插入：

```html
        <button class="nav-item" data-view="apprelease">
          <svg class="icon" aria-hidden="true"><use href="#i-upload"></use></svg><span>应用升级</span>
        </button>
```

- [ ] **Step 2：加入页面区块**

在 `data-view="backup"` 区块之后插入：

```html
    <!-- 应用升级 -->
    <section class="page-view" data-view="apprelease" hidden>
      <div class="page">
        <div class="page-head">
          <div class="page-title"><h1>应用升级</h1><p>上传 Android 安装包或登记 iOS 商店链接；发布历史版本即回滚。</p></div>
          <div class="page-actions">
            <button class="btn btn-primary" type="button" data-action="release-upload"><svg class="icon" aria-hidden="true"><use href="#i-upload"></use></svg>上传发布</button>
          </div>
        </div>
        <article class="card config-card" style="margin-bottom:16px">
          <div class="config-head"><div><h2>升级策略</h2><p>低于最低兼容版本的客户端将被阻断使用</p></div></div>
          <div class="form-grid" style="grid-template-columns:repeat(4,minmax(0,1fr));gap:10px">
            <div class="field"><label class="field-label" for="releaseMinVersion">最低兼容版本</label><input class="input mono" id="releaseMinVersion" placeholder="1.3.0" /></div>
            <div class="field"><label class="field-label" for="releaseRetention">保留版本数</label><input class="input mono" id="releaseRetention" type="number" min="1" max="20" /></div>
            <div class="field"><label class="field-label" for="releaseIosUrl">iOS 商店链接</label><input class="input" id="releaseIosUrl" placeholder="https://testflight.apple.com/..." /></div>
            <label class="check-line" style="align-self:end"><input type="checkbox" id="releaseDownloadEnabled" /><span>允许自托管下载</span></label>
          </div>
          <div class="config-actions" style="margin-top:12px">
            <button class="btn btn-primary btn-sm" type="button" data-action="release-policy-save">保存策略</button>
          </div>
        </article>
        <article class="card table-card">
          <div class="card-head"><div><h2>发布记录</h2><p>当前版本与历史包</p></div><span class="badge badge-muted" id="releaseCountBadge">0 个</span></div>
          <div class="table-wrap">
            <table class="table">
              <thead><tr><th>状态</th><th>平台</th><th>版本</th><th>Build</th><th>大小</th><th>SHA-256</th><th>时间</th><th></th></tr></thead>
              <tbody id="releaseTbody"></tbody>
            </table>
          </div>
        </article>
      </div>
    </section>
```

- [ ] **Step 3：加入 JS 数据加载与动作**

在 `VIEW_TITLES` 中加 `apprelease: '应用升级'`；在 `loadViewData` 的 `switch` 中加：

```js
      case 'apprelease':
        return loadReleases();
```

在 `handleDataAction` 的 `switch` 末尾加入：

```js
      case 'release-upload':
        return openReleaseUploadModal();
      case 'release-policy-save':
        return saveReleasePolicy();
      case 'release-publish':
        return publishRelease(el.dataset.id);
      case 'release-delete':
        return deleteRelease(el.dataset.id);
```

新增函数（放在 `loadBackups` 附近）：

```js
  async function loadReleases() {
    const d = await apiFetch('/api/v1/admin/system/app-releases');
    const pol = d.policy || {};
    $('#releaseMinVersion').value = pol.min_supported_version || '1.3.0';
    $('#releaseRetention').value = String(pol.retention || 5);
    $('#releaseIosUrl').value = pol.ios_store_url || '';
    $('#releaseDownloadEnabled').checked = pol.download_enabled !== false;
    const items = d.items || [];
    $('#releaseCountBadge').textContent = `${items.length} 个`;
    $('#releaseTbody').innerHTML = items.map((r) => {
      const badge = r.is_current
        ? '<span class="badge badge-sage">当前</span>'
        : '<span class="badge badge-muted">历史</span>';
      const actions = r.is_current
        ? ''
        : `<button class="text-btn" type="button" data-action="release-publish" data-id="${esc(r.id)}">设为当前</button>
           <button class="text-btn" type="button" data-action="release-delete" data-id="${esc(r.id)}">删除</button>`;
      const size = r.size_bytes ? `${(r.size_bytes / 1024 / 1024).toFixed(1)} MB` : '—';
      return `<tr>
        <td>${badge}</td>
        <td>${esc(r.platform)}</td>
        <td class="mono">${esc(r.version)}</td>
        <td class="mono">${esc(r.build_number)}</td>
        <td>${size}</td>
        <td class="mono truncate">${esc((r.sha256 || '').slice(0, 12))}</td>
        <td>${esc((r.created_at || '').slice(0, 19).replace('T', ' '))}</td>
        <td>${actions}</td>
      </tr>`;
    }).join('') || '<tr><td colspan="8" class="empty">暂无发布记录</td></tr>';
  }

  function openReleaseUploadModal() {
    openModal(
      '上传 App 发布',
      'Android 上传 APK；iOS 仅登记商店链接',
      `<form id="releaseUploadForm" class="form-grid" style="grid-template-columns:repeat(2,minmax(0,1fr));gap:10px">
        <div class="field"><label class="field-label">平台</label><select class="select" name="platform" id="releasePlatform"><option value="android">Android</option><option value="ios">iOS</option></select></div>
        <div class="field"><label class="field-label">版本 (x.y.z)</label><input class="input mono" name="version" required placeholder="1.3.1" /></div>
        <div class="field"><label class="field-label">Build number</label><input class="input mono" name="build_number" type="number" min="1" required /></div>
        <div class="field"><label class="field-label">更新说明</label><input class="input" name="release_notes" maxlength="2000" /></div>
        <div class="field" style="grid-column:1/-1"><label class="field-label">Android APK（≤300MB）</label><input class="input" type="file" name="file" id="releaseFile" accept=".apk,application/vnd.android.package-archive" /></div>
        <div class="field" style="grid-column:1/-1"><label class="field-label">iOS 商店链接</label><input class="input" name="external_url" id="releaseExternalUrl" placeholder="https://testflight.apple.com/..." /></div>
        <div class="inline-error" id="modalErr" hidden style="grid-column:1/-1"></div>
      </form>`,
      `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>
       <button class="btn btn-primary" type="submit" form="releaseUploadForm">上传</button>`,
    );
    const form = $('#releaseUploadForm');
    const sync = () => {
      const android = $('#releasePlatform').value === 'android';
      $('#releaseFile').disabled = !android;
      $('#releaseExternalUrl').disabled = android;
    };
    $('#releasePlatform').addEventListener('change', sync);
    sync();
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const errEl = $('#modalErr');
      errEl.hidden = true;
      try {
        await apiFetch('/api/v1/admin/system/app-releases', { method: 'POST', body: new FormData(form) });
        closeModal();
        showToast('发布记录已上传');
        loadReleases();
      } catch (err) {
        errEl.textContent = err.message || '上传失败';
        errEl.hidden = false;
      }
    });
  }

  function saveReleasePolicy() {
    openSensitiveModal({
      title: '保存升级策略',
      subtitle: '影响全部客户端连接与升级判断',
      warnText: '调高最低兼容版本会阻断旧客户端；变更将记入审计日志。',
      submitLabel: '保存策略',
      onSubmit: async ({ reason, admin_password, ack }) => {
        await apiFetch('/api/v1/admin/system/app-releases/policy', {
          method: 'PUT',
          body: {
            reason, admin_password, ack,
            min_supported_version: $('#releaseMinVersion').value.trim(),
            download_enabled: $('#releaseDownloadEnabled').checked,
            ios_store_url: $('#releaseIosUrl').value.trim(),
            retention: Number($('#releaseRetention').value || 5),
          },
        });
        showToast('升级策略已保存');
        loadReleases();
      },
    });
  }

  function publishRelease(id) {
    openSensitiveModal({
      title: '切换当前版本',
      subtitle: '发布或回滚到该安装包',
      warnText: '切换后新连接客户端将收到该版本；回滚不会删除较新版本。',
      submitLabel: '确认切换',
      onSubmit: async ({ reason, admin_password, ack }) => {
        await apiFetch(`/api/v1/admin/system/app-releases/${encodeURIComponent(id)}/publish`, {
          method: 'POST', body: { reason, admin_password, ack },
        });
        showToast('当前版本已切换');
        loadReleases();
      },
    });
  }

  function deleteRelease(id) {
    openSensitiveModal({
      title: '删除历史安装包',
      subtitle: '软删除并清理存储对象',
      warnText: '当前版本不可删除；删除后无法恢复该历史包。',
      submitLabel: '确认删除',
      onSubmit: async ({ reason, admin_password, ack }) => {
        await apiFetch(`/api/v1/admin/system/app-releases/${encodeURIComponent(id)}/delete`, {
          method: 'POST', body: { reason, admin_password, ack },
        });
        showToast('历史安装包已删除');
        loadReleases();
      },
    });
  }
```

- [ ] **Step 4：手动检查页面**

Run: `cd server && go build ./... && go test ./internal/web -v`
Expected: 编译与 web 测试通过；启动后导航出现“应用升级”，上传/发布/回滚路径可达。

- [ ] **Step 5：提交**

```bash
git add server/internal/web/templates/admin.html server/internal/web/static/admin.js
git commit -m "feat(admin): add app release management page"
```

---

## Task 10：保留清理定时任务

**Files:**
- Modify: `server/internal/service/cron.go`
- Test: `server/internal/service/release_service_test.go`（追加 prune 测试）

- [ ] **Step 1：追加失败测试**

```go
func TestReleaseServicePruneKeepsRetention(t *testing.T) {
	svc, _, _ := newReleaseServiceForTest(t)
	ctx := context.Background()
	p := adminPrincipal(domain.AdminRolePlatformSuper)
	apk := apkBytes(t)
	for i := int64(1); i <= 7; i++ {
		rel, err := svc.CreateAndroid(ctx, p, AndroidReleaseInput{
			Version: "1.3." + string(rune('0'+i)), BuildNumber: i + 10,
			FileName: "a.apk", SizeBytes: int64(len(apk)),
		}, bytes.NewReader(apk), "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Publish(ctx, p, rel.ID,
			domain.SensitiveActionGuard{Reason: "发布", AdminPassword: "x", Ack: true}, "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
	}
	svc.PruneAll(ctx)
	list, err := svc.List(ctx, domain.AppReleasePlatformAndroid)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) > 5 {
		t.Fatalf("retention kept %d items, want <= 5", len(list.Items))
	}
}
```

- [ ] **Step 2：运行确认失败**

Run: `cd server && go test ./internal/service -run TestReleaseServicePrune -v`
Expected: FAIL（`PruneAll` 或保留逻辑未生效）。

- [ ] **Step 3：接入 Cron**

`server/internal/service/cron.go`：

```go
type CronScheduler struct {
	// ...existing fields
	releaseSvc      *ReleaseService
	lastReleasePrune time.Time
}
```

```go
func (c *CronScheduler) SetReleaseDeps(svc *ReleaseService) {
	c.releaseSvc = svc
	c.lastReleasePrune = time.Now().UTC()
}

func (c *CronScheduler) runReleasePrunePass(ctx context.Context) {
	if c.releaseSvc == nil {
		return
	}
	if time.Since(c.lastReleasePrune) < 24*time.Hour {
		return
	}
	c.lastReleasePrune = time.Now().UTC()
	c.releaseSvc.PruneAll(ctx)
}
```

在 `Start` 的 ticker 分支中追加 `c.runReleasePrunePass(context.Background())`。

- [ ] **Step 4：运行测试确认通过**

Run: `cd server && go test ./internal/service -run TestReleaseService -v`
Expected: PASS（含 prune 测试）。

- [ ] **Step 5：提交**

```bash
git add server/internal/service/cron.go server/internal/service/release_service_test.go
git commit -m "feat(server): prune old app releases daily"
```

---

## Task 11：增量 1 门禁

- [ ] **Step 1：格式化与静态检查**

Run: `make server-fmt && make server-vet`
Expected: 无报错。

- [ ] **Step 2：运行全部服务端测试**

Run: `make server-test`
Expected: 全部 PASS。

- [ ] **Step 3：编译二进制**

Run: `make server-build`
Expected: 生成 `bin/dearbaby-server`。

- [ ] **Step 4：契约与迁移**

Run: `make validate-openapi && make test-migrations`
Expected: 均退出码 `0`。

- [ ] **Step 5：提交收尾**

```bash
git add -A
git commit -m "test(server): cover app OTA release domain"
```

---

# 增量 2：客户端升级链路

## Task 12：Flutter 依赖、清单模型与本地偏好

**Files:**
- Modify: `app/pubspec.yaml`
- Create: `app/lib/core/update/app_release.dart`
- Create: `app/lib/core/update/update_preferences.dart`
- Test: `app/test/v131_ota_update_test.dart`

- [ ] **Step 1：添加依赖**

Run: `cd app && flutter pub add package_info_plus open_filex`
Expected: `pubspec.yaml` 出现两个依赖，`flutter pub get` 成功。

- [ ] **Step 2：写失败测试**

`app/test/v131_ota_update_test.dart`：

```dart
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';

void main() {
  test('compareReleaseVersion prefers build number', () {
    expect(compareReleaseVersion('1.3.0', 4, '1.3.0', 3), greaterThan(0));
    expect(compareReleaseVersion('1.4.0', 3, '1.3.9', 3), greaterThan(0));
    expect(compareReleaseVersion('1.3.0', 3, '1.3.0', 3), 0);
  });

  test('AppReleaseStatus parses manifest', () {
    final status = AppReleaseStatus.fromJson({
      'platform': 'android',
      'channel': 'stable',
      'min_supported_version': '1.3.0',
      'mandatory': false,
      'update_available': true,
      'latest': {
        'id': 'r1',
        'version': '1.3.1',
        'build_number': 4,
        'size_bytes': 100,
        'sha256': List.filled(64, 'a').join(),
        'release_notes': 'notes',
        'published_at': '2026-12-13T00:00:00Z',
        'download_url': '/api/v1/public/app-releases/r1/download',
      },
    });
    expect(status.updateAvailable, isTrue);
    expect(status.latest!.version, '1.3.1');
    expect(status.latest!.sizeBytes, 100);
  });

  test('UpdatePreferences default to enabled', () async {
    SharedPreferences.setMockInitialValues({});
    final prefs = UpdatePreferences(await SharedPreferences.getInstance());
    expect(prefs.autoCheck, isTrue);
    expect(prefs.wifiOnly, isTrue);
    await prefs.setWifiOnly(false);
    expect(prefs.wifiOnly, isFalse);
  });
}
```

- [ ] **Step 3：运行确认失败**

Run: `cd app && flutter test test/v131_ota_update_test.dart`
Expected: FAIL（找不到 `app_release.dart`）。

- [ ] **Step 4：实现模型与偏好**

`app/lib/core/update/app_release.dart`：

```dart
import 'package:dear_baby/core/config/server_profile.dart' show compareAppVersions;

class AppVersion {
  const AppVersion(this.version, this.buildNumber);

  final String version;
  final int buildNumber;

  @override
  String toString() => '$version ($buildNumber)';
}

int compareReleaseVersion(
  String candidateVersion,
  int candidateBuild,
  String currentVersion,
  int currentBuild,
) {
  if (candidateBuild != currentBuild) {
    return candidateBuild.compareTo(currentBuild);
  }
  return compareAppVersions(candidateVersion, currentVersion);
}

class AppReleaseInfo {
  const AppReleaseInfo({
    required this.id,
    required this.version,
    required this.buildNumber,
    required this.sizeBytes,
    required this.sha256,
    required this.releaseNotes,
    required this.publishedAt,
    this.downloadUrl = '',
    this.externalUrl = '',
  });

  final String id;
  final String version;
  final int buildNumber;
  final int sizeBytes;
  final String sha256;
  final String releaseNotes;
  final String publishedAt;
  final String downloadUrl;
  final String externalUrl;

  factory AppReleaseInfo.fromJson(Map<String, dynamic> json) => AppReleaseInfo(
        id: (json['id'] as String? ?? '').trim(),
        version: (json['version'] as String? ?? '').trim(),
        buildNumber: (json['build_number'] as num?)?.toInt() ?? 0,
        sizeBytes: (json['size_bytes'] as num?)?.toInt() ?? 0,
        sha256: (json['sha256'] as String? ?? '').trim().toLowerCase(),
        releaseNotes: (json['release_notes'] as String? ?? '').trim(),
        publishedAt: (json['published_at'] as String? ?? '').trim(),
        downloadUrl: (json['download_url'] as String? ?? '').trim(),
        externalUrl: (json['external_url'] as String? ?? '').trim(),
      );
}

class AppReleaseStatus {
  const AppReleaseStatus({
    required this.platform,
    required this.channel,
    required this.minSupportedVersion,
    required this.mandatory,
    required this.updateAvailable,
    this.latest,
  });

  final String platform;
  final String channel;
  final String minSupportedVersion;
  final bool mandatory;
  final bool updateAvailable;
  final AppReleaseInfo? latest;

  factory AppReleaseStatus.fromJson(Map<String, dynamic> json) {
    final rawLatest = json['latest'];
    return AppReleaseStatus(
      platform: (json['platform'] as String? ?? '').trim(),
      channel: (json['channel'] as String? ?? 'stable').trim(),
      minSupportedVersion:
          (json['min_supported_version'] as String? ?? '1.3.0').trim(),
      mandatory: json['mandatory'] as bool? ?? false,
      updateAvailable: json['update_available'] as bool? ?? false,
      latest: rawLatest is Map
          ? AppReleaseInfo.fromJson(rawLatest.cast<String, dynamic>())
          : null,
    );
  }

  AppReleaseStatus copyWith({bool? updateAvailable}) => AppReleaseStatus(
        platform: platform,
        channel: channel,
        minSupportedVersion: minSupportedVersion,
        mandatory: mandatory,
        updateAvailable: updateAvailable ?? this.updateAvailable,
        latest: latest,
      );
}
```

`app/lib/core/update/update_preferences.dart`：

```dart
import 'package:shared_preferences/shared_preferences.dart';

class UpdatePreferences {
  UpdatePreferences(this._prefs);

  static const _autoCheckKey = 'update.auto_check';
  static const _wifiOnlyKey = 'update.wifi_only';

  final SharedPreferences _prefs;

  bool get autoCheck => _prefs.getBool(_autoCheckKey) ?? true;
  bool get wifiOnly => _prefs.getBool(_wifiOnlyKey) ?? true;

  Future<void> setAutoCheck(bool value) => _prefs.setBool(_autoCheckKey, value);
  Future<void> setWifiOnly(bool value) => _prefs.setBool(_wifiOnlyKey, value);
}
```

- [ ] **Step 5：运行测试确认通过**

Run: `cd app && flutter test test/v131_ota_update_test.dart`
Expected: PASS（3 个测试）。

- [ ] **Step 6：提交**

```bash
git add app/pubspec.yaml app/pubspec.lock app/lib/core/update/app_release.dart app/lib/core/update/update_preferences.dart app/test/v131_ota_update_test.dart
git commit -m "feat(app): add app release models and update preferences"
```

---

## Task 13：APK 断点下载与哈希校验

**Files:**
- Create: `app/lib/core/update/apk_downloader.dart`
- Test: `app/test/v131_ota_download_test.dart`

- [ ] **Step 1：写失败测试**

`app/test/v131_ota_download_test.dart`：

```dart
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/update/apk_downloader.dart';

void main() {
  late HttpServer server;
  late Uri uri;
  late List<int> payload;

  setUp(() async {
    payload = List<int>.generate(64, (i) => i);
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    uri = Uri.parse('http://127.0.0.1:${server.port}/app.apk');
    server.listen((request) async {
      final range = request.headers.value('range');
      var start = 0;
      if (range != null && range.startsWith('bytes=')) {
        final spec = range.substring(6);
        final dash = spec.indexOf('-');
        start = int.parse(spec.substring(0, dash));
        request.response.statusCode = HttpStatus.partialContent;
        request.response.headers.set(
          'Content-Range',
          'bytes $start-${payload.length - 1}/${payload.length}',
        );
      }
      request.response.headers.set('ETag', '"sha256:${sha256.convert(payload)}"');
      request.response.headers.contentType = ContentType.binary;
      request.response.add(payload.sublist(start));
      await request.response.close();
    });
  });

  tearDown(() async {
    await server.close(force: true);
  });

  test('resumes a partial download and verifies hash', () async {
    final dir = await Directory.systemTemp.createTemp('ota-test-');
    final hash = sha256.convert(payload).toString();
    final part = File('${dir.path}/app.apk.part');
    await part.writeAsBytes(payload.sublist(0, 16));

    final downloader = ApkDownloader(Dio());
    final file = await downloader.download(
      uri: uri,
      directory: dir,
      fileName: 'app.apk',
      sha256: hash,
      sizeBytes: payload.length,
    );
    expect(await file.readAsBytes(), payload);
    expect(await part.exists(), isFalse);
  });

  test('deletes a corrupt partial download', () async {
    final dir = await Directory.systemTemp.createTemp('ota-test-');
    final downloader = ApkDownloader(Dio());
    await expectLater(
      downloader.download(
        uri: uri,
        directory: dir,
        fileName: 'app.apk',
        sha256: List.filled(64, 'b').join(),
        sizeBytes: payload.length,
      ),
      throwsA(isA<ApkChecksumException>()),
    );
  });
}
```

- [ ] **Step 2：运行确认失败**

Run: `cd app && flutter test test/v131_ota_download_test.dart`
Expected: FAIL（找不到 `apk_downloader.dart`）。

- [ ] **Step 3：实现下载器**

`app/lib/core/update/apk_downloader.dart`：

```dart
import 'dart:async';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:dio/dio.dart';

class ApkChecksumException implements Exception {
  const ApkChecksumException(this.message);
  final String message;
  @override
  String toString() => message;
}

class ApkSizeException implements Exception {
  const ApkSizeException(this.message);
  final String message;
  @override
  String toString() => message;
}

class ApkDownloader {
  ApkDownloader(this._dio);

  final Dio _dio;

  Future<File> download({
    required Uri uri,
    required Directory directory,
    required String fileName,
    required String sha256,
    required int sizeBytes,
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    await directory.create(recursive: true);
    final target = File('${directory.path}/$fileName');
    final part = File('${target.path}.part');
    var start = 0;
    if (await part.exists()) {
      start = await part.length();
      if (start > sizeBytes) {
        await part.delete();
        start = 0;
      }
    }
    if (start == sizeBytes && sizeBytes > 0) {
      return _finalize(part, target, sha256, sizeBytes);
    }

    final response = await _dio.get<ResponseBody>(
      uri.toString(),
      options: Options(
        responseType: ResponseType.stream,
        receiveTimeout: const Duration(minutes: 30),
        headers: {
          if (start > 0) 'Range': 'bytes=$start-',
          if (start > 0) 'If-Range': '"sha256:$sha256"',
        },
        validateStatus: (code) => code == 200 || code == 206,
      ),
      cancelToken: cancelToken,
    );
    var status = response.statusCode ?? 0;
    if (status == 200) {
      start = 0;
    }
    final sink = await part.open(
      mode: start > 0 && status == 206 ? FileMode.append : FileMode.write,
    );
    var received = start;
    onProgress?.call(received, sizeBytes);
    try {
      await for (final chunk in response.data!.stream) {
        await sink.writeFrom(chunk);
        received += chunk.length;
        onProgress?.call(received, sizeBytes);
      }
    } finally {
      await sink.close();
    }
    if (received != sizeBytes) {
      throw ApkSizeException('安装包大小不完整：$received/$sizeBytes');
    }
    return _finalize(part, target, sha256, sizeBytes);
  }

  Future<File> _finalize(
    File part,
    File target,
    String expectedSha256,
    int sizeBytes,
  ) async {
    final digest = await sha256.bind(part.openRead()).first;
    if (digest.toString().toLowerCase() != expectedSha256.toLowerCase()) {
      if (await part.exists()) await part.delete();
      throw const ApkChecksumException('安装包校验失败，请重新下载');
    }
    if (await target.exists()) await target.delete();
    return part.rename(target.path);
  }
}
```

- [ ] **Step 4：运行测试确认通过**

Run: `cd app && flutter test test/v131_ota_download_test.dart`
Expected: PASS（2 个测试）。

- [ ] **Step 5：提交**

```bash
git add app/lib/core/update/apk_downloader.dart app/test/v131_ota_download_test.dart
git commit -m "feat(app): add resumable APK downloader with checksum"
```

---

## Task 14：更新服务

**Files:**
- Create: `app/lib/core/update/update_service.dart`
- Test: `app/test/v131_ota_service_test.dart`

- [ ] **Step 1：写失败测试**

`app/test/v131_ota_service_test.dart`：

```dart
import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';
import 'package:dear_baby/core/update/update_service.dart';

void main() {
  late HttpServer server;
  late String baseUrl;

  setUp(() async {
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    baseUrl = 'http://127.0.0.1:${server.port}';
    server.listen((request) async {
      request.response.headers.contentType = ContentType.json;
      request.response.write(jsonEncode({
        'platform': 'android',
        'channel': 'stable',
        'min_supported_version': '1.3.0',
        'mandatory': false,
        'update_available': true,
        'latest': {
          'id': 'r1',
          'version': '1.3.1',
          'build_number': 4,
          'size_bytes': 10,
          'sha256': List.filled(64, 'a').join(),
          'release_notes': 'notes',
          'published_at': '2026-12-13T00:00:00Z',
          'download_url': '/api/v1/public/app-releases/r1/download',
        },
      }));
      await request.response.close();
    });
  });

  tearDown(() async => server.close(force: true));

  test('check parses server manifest', () async {
    SharedPreferences.setMockInitialValues({});
    final svc = UpdateService(
      dio: Dio(),
      baseUrlProvider: () => baseUrl,
      preferences: UpdatePreferences(await SharedPreferences.getInstance()),
      currentVersion: () => const AppVersion('1.3.0', 3),
    );
    final status = await svc.check();
    expect(status, isNotNull);
    expect(status!.updateAvailable, isTrue);
    expect(status.latest!.buildNumber, 4);
  });
}
```

- [ ] **Step 2：运行确认失败**

Run: `cd app && flutter test test/v131_ota_service_test.dart`
Expected: FAIL（找不到 `update_service.dart`）。

- [ ] **Step 3：实现服务**

`app/lib/core/update/update_service.dart`：

```dart
import 'dart:async';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:path_provider/path_provider.dart';

import 'package:dear_baby/core/update/apk_downloader.dart';
import 'package:dear_baby/core/update/apk_installer.dart';
import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';

class UpdateService {
  UpdateService({
    required Dio dio,
    required String Function() baseUrlProvider,
    required UpdatePreferences preferences,
    required AppVersion Function() currentVersion,
    ApkDownloader? downloader,
    ApkInstaller? installer,
    Future<Directory> Function()? updateDirectory,
  })  : _dio = dio,
        _baseUrlProvider = baseUrlProvider,
        _prefs = preferences,
        _currentVersion = currentVersion,
        _downloader = downloader ?? ApkDownloader(dio),
        _installer = installer ?? ApkInstaller(),
        _updateDirectory = updateDirectory ??
            (() async {
              final root = await getApplicationSupportDirectory();
              return Directory('${root.path}/updates');
            });

  final Dio _dio;
  final String Function() _baseUrlProvider;
  final UpdatePreferences _prefs;
  final AppVersion Function() _currentVersion;
  final ApkDownloader _downloader;
  final ApkInstaller _installer;
  final Future<Directory> Function() _updateDirectory;

  UpdatePreferences get preferences => _prefs;

  String _base(String? override) {
    final raw = (override ?? _baseUrlProvider()).trim();
    return raw.replaceAll(RegExp(r'/+$'), '');
  }

  Future<AppReleaseStatus?> check({String? baseUrl, String platform = 'android'}) async {
    final base = _base(baseUrl);
    if (base.isEmpty) return null;
    final current = _currentVersion();
    try {
      final response = await _dio.get<Map<String, dynamic>>(
        '$base/api/v1/public/app-releases/latest',
        queryParameters: {
          'platform': platform,
          'current_version': current.version,
          'current_build': current.buildNumber,
        },
        options: Options(
          receiveTimeout: const Duration(seconds: 8),
          validateStatus: (code) => code == 200,
          headers: const {'Accept': 'application/json'},
        ),
      );
      final data = response.data;
      if (data == null) return null;
      var status = AppReleaseStatus.fromJson(data);
      final latest = status.latest;
      if (latest != null &&
          compareReleaseVersion(latest.version, latest.buildNumber,
                  current.version, current.buildNumber) <=
              0) {
        status = status.copyWith(updateAvailable: false);
      }
      return status;
    } on DioException {
      return null;
    }
  }

  Future<File> download(
    AppReleaseInfo release, {
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    final base = _base(null);
    final raw = release.downloadUrl;
    final uri = Uri.parse(raw.startsWith('http') ? raw : '$base$raw');
    final dir = await _updateDirectory();
    final fileName = 'dear-baby-${release.version}+${release.buildNumber}.apk';
    return _downloader.download(
      uri: uri,
      directory: dir,
      fileName: fileName,
      sha256: release.sha256,
      sizeBytes: release.sizeBytes,
      onProgress: onProgress,
      cancelToken: cancelToken,
    );
  }

  Future<void> install(File apk) => _installer.install(apk);

  Future<void> openStore(String url) => _installer.openStore(url);
}
```

`app/lib/core/update/apk_installer.dart`（Task 15 完整实现，此处先给出可编译版本）：

```dart
import 'dart:io';

import 'package:open_filex/open_filex.dart';
import 'package:url_launcher/url_launcher.dart';

class ApkInstallException implements Exception {
  const ApkInstallException(this.message);
  final String message;
  @override
  String toString() => message;
}

class ApkInstaller {
  Future<void> install(File apk) async {
    if (!Platform.isAndroid) {
      throw const ApkInstallException('当前平台不支持应用内安装');
    }
    final result = await OpenFilex.open(
      apk.path,
      type: 'application/vnd.android.package-archive',
    );
    if (result.type != ResultType.done) {
      throw ApkInstallException(result.message.isEmpty ? '无法启动系统安装器' : result.message);
    }
  }

  Future<void> openStore(String url) async {
    final uri = Uri.tryParse(url);
    if (uri == null || !await launchUrl(uri, mode: LaunchMode.externalApplication)) {
      throw const ApkInstallException('无法打开商店链接');
    }
  }
}
```

- [ ] **Step 4：运行测试确认通过**

Run: `cd app && flutter test test/v131_ota_service_test.dart`
Expected: PASS。

- [ ] **Step 5：提交**

```bash
git add app/lib/core/update/update_service.dart app/lib/core/update/apk_installer.dart app/test/v131_ota_service_test.dart
git commit -m "feat(app): add update service orchestration"
```

---

## Task 15：Android 安装权限与 FileProvider

**Files:**
- Modify: `app/android/app/src/main/AndroidManifest.xml`

- [ ] **Step 1：加入安装权限**

在 `INTERNET` 权限之后加入：

```xml
    <uses-permission android:name="android.permission.REQUEST_INSTALL_PACKAGES"/>
```

- [ ] **Step 2：确认 FileProvider 覆盖 updates 目录**

现有 `<provider>` 使用 `${applicationId}.fileprovider`，`res/xml/file_paths.xml` 已包含：

```xml
    <files-path name="files" path="." />
```

`getApplicationSupportDirectory()` 在 Android 映射到应用 files 目录，因此无需新增路径。

- [ ] **Step 3：编译检查**

Run: `cd app && flutter build apk --debug`
Expected: 构建成功（若本机未安装 Android SDK，则记录为未验证并继续）。

- [ ] **Step 4：提交**

```bash
git add app/android/app/src/main/AndroidManifest.xml
git commit -m "feat(android): allow APK install intents"
```

---

## Task 16：更新弹窗与设置页

**Files:**
- Create: `app/lib/features/update/update_dialog.dart`
- Modify: `app/lib/features/family/settings_page.dart`
- Modify: `app/lib/core/data/app_store.dart`
- Test: `app/test/v131_ota_dialog_test.dart`

- [ ] **Step 1：写失败测试**

`app/test/v131_ota_dialog_test.dart`：

```dart
import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_preferences.dart';
import 'package:dear_baby/core/update/update_service.dart';
import 'package:dear_baby/features/update/update_dialog.dart';

void main() {
  testWidgets('normal dialog shows version and notes', (tester) async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    final service = UpdateService(
      dio: Dio(),
      baseUrlProvider: () => 'http://127.0.0.1:1',
      preferences: UpdatePreferences(await SharedPreferences.getInstance()),
      currentVersion: () => const AppVersion('1.3.0', 3),
    );
    await tester.pumpWidget(MaterialApp(
      home: Builder(
        builder: (context) => Scaffold(
          body: ElevatedButton(
            onPressed: () => showUpdateDialog(
              context,
              service: service,
              status: const AppReleaseStatus(
                platform: 'android',
                channel: 'stable',
                minSupportedVersion: '1.3.0',
                mandatory: false,
                updateAvailable: true,
                latest: AppReleaseInfo(
                  id: 'r1',
                  version: '1.3.1',
                  buildNumber: 4,
                  sizeBytes: 10,
                  sha256: 'a',
                  releaseNotes: '修复上传',
                  publishedAt: '2026-12-13T00:00:00Z',
                  downloadUrl: '/x',
                ),
              ),
            ),
            child: const Text('open'),
          ),
        ),
      ),
    ));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    expect(find.textContaining('1.3.1'), findsOneWidget);
    expect(find.textContaining('修复上传'), findsOneWidget);
    expect(find.text('稍后'), findsOneWidget);
  });
}
```

- [ ] **Step 2：运行确认失败**

Run: `cd app && flutter test test/v131_ota_dialog_test.dart`
Expected: FAIL（找不到 `update_dialog.dart`）。

- [ ] **Step 3：实现弹窗**

`app/lib/features/update/update_dialog.dart`：

```dart
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';

import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_service.dart';

Future<void> showUpdateDialog(
  BuildContext context, {
  required AppReleaseStatus status,
  required UpdateService service,
}) {
  final mandatory = status.mandatory;
  return showDialog<void>(
    context: context,
    barrierDismissible: !mandatory,
    builder: (dialogContext) {
      return PopScope(
        canPop: !mandatory,
        child: AlertDialog(
          title: Text('发现新版本 ${status.latest?.version ?? ''}'),
          content: SingleChildScrollView(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                if (mandatory)
                  const Padding(
                    padding: EdgeInsets.only(bottom: 8),
                    child: Text('当前版本已不受支持，更新后才能继续使用。'),
                  ),
                Text(status.latest?.releaseNotes.isNotEmpty == true
                    ? status.latest!.releaseNotes
                    : '包含稳定性与体验改进。'),
                const SizedBox(height: 12),
                Text(
                  _sizeLabel(status.latest?.sizeBytes ?? 0),
                  style: Theme.of(dialogContext).textTheme.bodySmall,
                ),
              ],
            ),
          ),
          actions: [
            if (!mandatory)
              TextButton(
                onPressed: () => Navigator.of(dialogContext).pop(),
                child: const Text('稍后'),
              ),
            if (mandatory)
              TextButton(
                onPressed: () => exit(0),
                child: const Text('退出 App'),
              ),
            FilledButton(
              onPressed: () => _startUpdate(dialogContext, status, service),
              child: const Text('立即更新'),
            ),
          ],
        ),
      );
    },
  );
}

Future<void> _startUpdate(
  BuildContext context,
  AppReleaseStatus status,
  UpdateService service,
) async {
  final release = status.latest;
  if (release == null) return;
  if (status.platform == 'ios') {
    if (release.externalUrl.isEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('服务器尚未配置 iOS 商店链接')),
      );
      return;
    }
    try {
      await service.openStore(release.externalUrl);
    } catch (_) {
      if (context.mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('无法打开商店链接')),
        );
      }
    }
    return;
  }
  final progress = ValueNotifier<double?>(null);
  final cancel = CancelToken();
  showDialog<void>(
    context: context,
    barrierDismissible: false,
    builder: (progressContext) => PopScope(
      canPop: false,
      child: AlertDialog(
        title: const Text('正在下载安装包'),
        content: ValueListenableBuilder<double?>(
          valueListenable: progress,
          builder: (_, value, __) => Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              LinearProgressIndicator(value: value),
              const SizedBox(height: 8),
              Text(value == null
                  ? '准备中…'
                  : '${(value * 100).clamp(0, 100).toStringAsFixed(0)}%'),
            ],
          ),
        ),
        actions: [
          TextButton(
            onPressed: () {
              cancel.cancel('user_cancelled');
              Navigator.of(progressContext).pop();
            },
            child: const Text('取消'),
          ),
        ],
      ),
    ),
  );
  try {
    final file = await service.download(
      release,
      cancelToken: cancel,
      onProgress: (received, total) {
        if (total > 0) progress.value = received / total;
      },
    );
    if (context.mounted) Navigator.of(context).pop();
    await service.install(file);
  } catch (error) {
    if (context.mounted) {
      Navigator.of(context).pop();
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(_friendlyError(error))),
      );
    }
  }
}

String _friendlyError(Object error) {
  if (error is ApkInstallException) return error.message;
  if (error is CancelException || error is DioException) return '下载已取消或网络中断';
  return '安装包下载失败，请稍后重试';
}

String _sizeLabel(int bytes) {
  if (bytes <= 0) return '';
  return '安装包大小 ${(bytes / 1024 / 1024).toStringAsFixed(1)} MB';
}
```

需要在 import 中加入 `apk_installer.dart`。

- [ ] **Step 4：接入 AppStore 运行时版本与设置页**

`app/lib/core/data/app_store.dart` 增加：

```dart
  AppVersion? clientVersion;
  UpdateService? updateService;

  String get clientVersionLabel =>
      clientVersion == null ? AppConfig.appVersion : clientVersion.toString();
```

在 `load()` 中 `_prefs = await SharedPreferences.getInstance();` 之后：

```dart
    try {
      final info = await PackageInfo.fromPlatform();
      clientVersion = AppVersion(
        info.version.isEmpty ? AppConfig.appVersion : info.version,
        int.tryParse(info.buildNumber) ?? 0,
      );
    } catch (_) {
      clientVersion = const AppVersion(AppConfig.appVersion, 0);
    }
```

在 `_api = ...` 装配之后：

```dart
      updateService = UpdateService(
        dio: Dio(),
        baseUrlProvider: () =>
            _endpointResolver?.activeBaseUrl ?? AppConfig.apiBaseUrl,
        preferences: UpdatePreferences(_prefs!),
        currentVersion: () =>
            clientVersion ?? const AppVersion(AppConfig.appVersion, 0),
      );
```

顶部 import：

```dart
import 'package:package_info_plus/package_info_plus.dart';
import 'package:dio/dio.dart';
import 'package:dear_baby/core/update/app_release.dart';
import 'package:dear_baby/core/update/update_service.dart';
import 'package:dear_baby/core/update/update_preferences.dart';
```

增加：

```dart
  Future<AppReleaseStatus?> checkForUpdate() async {
    return updateService?.check();
  }
```

`settings_page.dart`：在“账号”区块之前加入：

```dart
                  _sectionTitle('关于与更新', palette),
                  _card(
                    palette,
                    Column(
                      children: [
                        _navRow(
                          palette,
                          title: '当前版本',
                          subtitle: store.clientVersionLabel,
                          icon: Icons.info_outline_rounded,
                          onTap: () {},
                        ),
                        _navRow(
                          palette,
                          title: '检查更新',
                          subtitle: '从当前服务器获取最新安装包',
                          icon: Icons.system_update_alt_rounded,
                          onTap: () async {
                            final service = store.updateService;
                            if (service == null) {
                              showToast(context, '更新服务尚未初始化');
                              return;
                            }
                            final status = await store.checkForUpdate();
                            if (!context.mounted) return;
                            if (status == null) {
                              showToast(context, '检查更新失败，请稍后重试');
                              return;
                            }
                            if (status.updateAvailable && status.latest != null) {
                              await showUpdateDialog(context, status: status, service: service);
                            } else {
                              showToast(context, '当前已是最新版本');
                            }
                          },
                        ),
                        SwitchListTile(
                          value: store.updateService?.preferences.autoCheck ?? true,
                          title: const Text('自动检查更新'),
                          subtitle: const Text('登录后静默检查一次'),
                          onChanged: (value) async {
                            await store.updateService?.preferences.setAutoCheck(value);
                            if (context.mounted) (context as Element).markNeedsBuild();
                          },
                        ),
                        SwitchListTile(
                          value: store.updateService?.preferences.wifiOnly ?? true,
                          title: const Text('仅 Wi-Fi 下载'),
                          subtitle: const Text('移动网络下会先询问'),
                          onChanged: (value) async {
                            await store.updateService?.preferences.setWifiOnly(value);
                            if (context.mounted) (context as Element).markNeedsBuild();
                          },
                        ),
                      ],
                    ),
                  ),
```

并 import `update_dialog.dart`。`_navRow` 的 `onTap` 与 `trailing` 参数需按现有定义调整；若签名不同，使用现有 `ListTile` 风格重写。

- [ ] **Step 5：运行测试与静态检查**

Run: `cd app && flutter test test/v131_ota_dialog_test.dart && flutter analyze`
Expected: 测试 PASS，analyze 无 error。

- [ ] **Step 6：提交**

```bash
git add app/lib/features/update/update_dialog.dart app/lib/features/family/settings_page.dart app/lib/core/data/app_store.dart app/test/v131_ota_dialog_test.dart
git commit -m "feat(app): add update dialog and settings entry"
```

---

## Task 17：强制升级入口与自动检查

**Files:**
- Modify: `app/lib/core/network/server_endpoint_resolver.dart`
- Modify: `app/lib/features/server/server_connect_page.dart`
- Modify: `app/lib/features/home/home_shell.dart`
- Test: `app/test/v131_ota_force_update_test.dart`

- [ ] **Step 1：异常携带 baseUrl**

`ServerAppVersionException` 增加字段：

```dart
  const ServerAppVersionException({
    required this.requiredVersion,
    required this.currentVersion,
    this.baseUrl = '',
  });

  final String baseUrl;
```

抛出处：

```dart
      throw ServerAppVersionException(
        requiredVersion: info.minAppVersion,
        currentVersion: AppConfig.appVersion,
        baseUrl: preferred.candidate.url,
      );
```

- [ ] **Step 2：强制升级页按钮**

`server_connect_page.dart` 的 `_versionCard` 末尾加入：

```dart
          const SizedBox(height: 12),
          FilledButton.icon(
            onPressed: () => _forcedUpdate(error),
            icon: const Icon(Icons.system_update_alt_rounded, size: 18),
            label: const Text('立即升级'),
          ),
```

新增方法：

```dart
  Future<void> _forcedUpdate(ServerAppVersionException error) async {
    final store = StoreProvider.read(context);
    final service = store.updateService;
    if (service == null) {
      showToast(context, '更新服务尚未初始化');
      return;
    }
    final status = await service.check(baseUrl: error.baseUrl);
    if (!mounted) return;
    if (status == null) {
      showToast(context, '无法获取更新清单，请检查网络');
      return;
    }
    if (status.latest == null) {
      showToast(context, '服务器尚未发布安装包，请联系管理员');
      return;
    }
    await showUpdateDialog(
      context,
      status: status,
      service: service,
    );
  }
```

并 import `update_dialog.dart`、`store_provider.dart`（若未导入）。

- [ ] **Step 3：登录后自动检查**

`home_shell.dart` 的 `initState`：

```dart
    WidgetsBinding.instance.addPostFrameCallback((_) => _maybePromptUpdate());
```

新增：

```dart
  Future<void> _maybePromptUpdate() async {
    if (!mounted) return;
    final store = StoreProvider.read(context);
    final service = store.updateService;
    if (service == null || !service.preferences.autoCheck) return;
    final status = await store.checkForUpdate();
    if (!mounted || status == null || !status.updateAvailable || status.latest == null) {
      return;
    }
    await showUpdateDialog(context, status: status, service: service);
  }
```

并 import `update_dialog.dart`。

- [ ] **Step 4：写测试**

`app/test/v131_ota_force_update_test.dart`：

```dart
import 'package:flutter_test/flutter_test.dart';

import 'package:dear_baby/core/network/server_endpoint_resolver.dart';

void main() {
  test('ServerAppVersionException carries baseUrl', () {
    const error = ServerAppVersionException(
      requiredVersion: '1.4.0',
      currentVersion: '1.3.0',
      baseUrl: 'http://192.168.1.10:8080',
    );
    expect(error.baseUrl, 'http://192.168.1.10:8080');
  });
}
```

- [ ] **Step 5：运行测试与分析**

Run: `cd app && flutter test test/v131_ota_force_update_test.dart && flutter analyze`
Expected: PASS 且 analyze 无 error。

- [ ] **Step 6：提交**

```bash
git add app/lib/core/network/server_endpoint_resolver.dart app/lib/features/server/server_connect_page.dart app/lib/features/home/home_shell.dart app/test/v131_ota_force_update_test.dart
git commit -m "feat(app): add forced update entry and launch check"
```

---

## Task 18：增量 2 门禁

- [ ] **Step 1：运行全部 Flutter 测试**

Run: `cd app && flutter test`
Expected: 全部 PASS（含既有 150+ 与新增测试）。

- [ ] **Step 2：静态分析**

Run: `cd app && flutter analyze`
Expected: `No issues found!`。

- [ ] **Step 3：构建调试 APK**

Run: `cd app && flutter build apk --debug`
Expected: 构建成功；若本机缺少 Android SDK，记录未验证，不宣称通过。

- [ ] **Step 4：提交收尾**

```bash
git add -A
git commit -m "test(app): cover OTA update flow"
```

---

# 增量 3：加固、文档与验收

## Task 19：文档同步与最终验收

**Files:**
- Modify: `README.md`（管理后台“应用升级”操作说明）
- Modify: `docs/API-SPEC.md`（限流 Key 与保留策略补充）
- Modify: `docs/PRD.md`（如已有版本变更记录，追加 V1.3.1 条目）

- [ ] **Step 1：README 追加操作说明**

在管理后台章节追加：

```markdown
### 应用升级（V1.3.1 OTA）

1. 打开管理后台「应用升级」；
2. 上传 Android APK（≤300MB）或登记 iOS TestFlight/App Store 链接；
3. 点击「设为当前」发布；回滚时把上一个版本重新设为当前；
4. 在「升级策略」设置最低兼容版本；低于该版本的客户端会被阻断并提示升级；
5. 历史包默认保留最近 5 个，删除历史包会同步清理存储对象。
```

- [ ] **Step 2：API-SPEC 补充限流 Key**

在 `## 11` 章节补充已实现语义（若 Task 1 已写入则只核对）：

```markdown
- `rl:apprel:ip:{ip}`：清单检查，60 次/分钟；
- `rl:apprel:dl:{ip}`：下载启动，20 次/小时；同 IP 并发 2 连接。
```

- [ ] **Step 2b：同步数据表清单**

`docs/API-SPEC.md` §2.1 的分域表增加 `app_releases`（归属“平台配置/发布”域），标题中的表数量由 33 改为 34；核对 `server/migrations` 实际表数一致。

- [ ] **Step 3：最终门禁**

Run: `make check-all`
Expected: `validate-openapi`、`design-check`、`server-vet`、`server-test` 全部通过。

Run: `make test-migrations`
Expected: 退出码 `0`。

Run: `cd app && flutter analyze && flutter test`
Expected: analyze 无问题，测试全部通过。

- [ ] **Step 4：手动冒烟（Android 模拟器/真机）**

1. 服务端启动，管理后台上传并发布 APK；
2. 安装旧版本 App，登录后收到更新提示；
3. 下载中断后重试，确认从断点续传；
4. 安装完成，重新登录，版本号更新；
5. 把最低兼容版本调高到高于当前 App 版本，确认连接页强制升级；
6. 上传第二个版本并回滚，确认清单版本随之变化。

- [ ] **Step 5：提交**

```bash
git add README.md docs/API-SPEC.md docs/PRD.md
git commit -m "docs: document app OTA release operations"
```

---

## 自检记录

已对照设计文档逐节核对，并对照仓库现有符号做了修正：

- **规格覆盖：** 设计第 4–9 节 → Task 2–8、12–17；交付切分第 10 节 → Task 1–18；风险第 11 节 → Task 18/19 的门禁与手动冒烟。
- **符号核对：** `NewAppError`/`ErrPayloadTooLarge`/`ErrConflict`（`internal/domain/errors.go`）、`AdminRolePlatformSuper`/`AdminRoleOps`/`RiskHigh`（`constants.go`）、`upsertPlatformSetting`（`common_repo.go:293`）、`InsertAuditLog(ctx, DBTX, ...)`、`requireAdminAuth`（`middleware.go:313`）、`adminFromCtx`、`EphemeralStore.IncrWithTTL`、`ObjectStore.StatObject/OpenObjectRange/PutObjectStream` 均与计划代码一致。
- **修正项：**
  - 删除与 `upload_repo.go:185` 重名的 `nullableString`，只新增 `nullableInt64`；
  - 下载 handler 中 `h := w.Header()` 遮蔽 receiver → 改为 `header`；
  - `AppReleaseRepo` 增加 `PG()` 供审计使用；
  - 回滚判定改为与当前版本 build 比较，而非 `is_current`；
  - `download_enabled` 只抑制 Android 自托管清单，iOS 商店链接照常下发；
  - 保留策略按“总数 ≤ retention”计算（`ListPrunable(retention-1)`）；
  - 服务构造改为 `NewReleaseService(repo, storage, dataDir)` + `SetSensitiveGuard`，解决 main.go 中 cron 先于 AdminService 启动的顺序问题；
  - Dart 测试去掉非法字符串乘法与未用导入，弹窗测试补齐 `service` 参数；
  - 设置页按现有 `_navRow(palette, title:, subtitle:, icon:, onTap:)` 签名改写；
  - 迁移探针改为现有 `\echo`/`PASS` 风格并覆盖软删除后版本唯一性。
- **类型一致性：** `AppReleaseStatus`/`AppReleaseInfo`/`AppUpdatePolicy` 的 JSON 字段在服务端与客户端两处一致；`Status`、`CreateAndroid`、`CreateIOS`、`Publish`、`SavePolicy`、`Delete`、`Content`、`PruneAll` 的签名在 handler 与测试中一致。
