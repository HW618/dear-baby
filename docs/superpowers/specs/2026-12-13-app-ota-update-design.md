# V1.3.1 设计：App 客户端 OTA 升级

> **文档状态**：设计定稿 v1（待实现）
> **日期**：2026-12-13
> **分支**：`feat/v1.3-private-deployment`
> **关联基线**：[PRD](../../PRD.md)、[API-SPEC](../../API-SPEC.md)、[ARCHITECTURE](../../ARCHITECTURE.md)、[openapi.yaml](../../../api/openapi.yaml)、[V1.3 私有化部署设计](2026-12-12-v1.3-private-deployment-album-stability-design.md)

---

## 1. 背景与目标

当前私有用部署已经具备运行时服务器地址、LAN/WAN 探测与 `GET /api/v1/public/server-info`，但 App 升级仍是纯人工流程：

- App 通过网盘或手动传递 APK 安装，家庭用户不知道有新版本；
- `server-info.min_app_version` 在 [setup_handlers.go](../../../server/internal/api/setup_handlers.go) 中**硬编码为 `1.3.0`**，只能阻断连接，没有升级出口；
- 服务端没有任何发布记录、安装包托管、回滚或审计能力；
- App 版本号在 `AppConfig` 中硬编码，与 `pubspec.yaml` 的 `1.3.0+3` 存在漂移风险。

**目标**：由私有化服务端托管安装包与版本清单，App 在应用内完成检查、断点下载、哈希校验与系统安装；低于最低兼容版本时强制升级；管理后台可上传、发布、回滚并审计。整个链路不依赖外网应用商店。

### 1.1 明确不做（本次）

- 增量/差分更新、多渠道灰度、定时发布；
- iOS 自托管 IPA（仅跳转 TestFlight / App Store）；
- Android 静默安装（必须经系统安装器确认）；
- 服务端 Go 二进制自升级（另立设计）；
- 跨服务器同步发布包、中央 CDN 发布服务。

---

## 2. 已锁定决策

| 决策 | 结论 |
| :--- | :--- |
| 升级对象 | App 客户端 |
| 分发通道 | 当前连接的私有化服务端托管 APK 与版本清单 |
| 更新策略 | 普通版本提示更新；低于 `min_supported_version` 强制升级 |
| 平台范围 | Android 完整链路；iOS 展示更新说明并跳转商店链接 |
| 信任模型 | SHA-256 校验 + Android 系统签名校验 + HTTPS（LAN HTTP 需用户已确认） |
| 发布管理 | 单 `stable` 渠道，保留历史包，可切换 current 回滚 |
| 契约优先级 | 先改 `api/openapi.yaml` 与 `docs/API-SPEC.md`，再实现服务端，最后接客户端 |

---

## 3. 总体架构

```text
Flutter App                              Go 单体服务端
┌────────────────────┐    manifest     ┌──────────────────────────────┐
│ UpdateService      │────────────────▶│ GET /api/v1/public/          │
│ · 版本比较          │                 │     app-releases/latest      │
│ · 断点下载          │◀── 206 Range ───│ GET .../{id}/download        │
│ · SHA-256 校验      │                 │                              │
│ · 系统安装器        │                 │ ReleaseService ── ObjectStore│
└────────────────────┘                 │   (local / S3 代理)           │
                                       │                              │
管理后台（Go SSR + HTMX）                │ PostgreSQL / SQLite           │
┌────────────────────┐                 │ · app_releases               │
│ 应用升级页          │────────────────▶│ · platform_settings          │
│ 上传 / 发布 / 回滚  │                 │   (app_update.policy)        │
└────────────────────┘                 └──────────────────────────────┘
```

职责边界：

- `ReleaseService` 只负责发布记录、current 指针、策略与安装包读写，不参与家庭业务；
- APK 使用现有 `repo.ObjectStore` 抽象（本地目录或 S3），下载由服务端代理，存储 key 与凭据不下发；
- 管理后台沿用现有 RBAC 与 `SensitiveActionGuard`；所有发布态变更写 `audit_logs`；
- `server-info.min_app_version` 改为读取升级策略，成为强制升级的唯一口径。

---

## 4. 数据模型

### 4.1 `app_releases` 表

新增 PostgreSQL `server/migrations/000017_app_releases.up.sql` / `.down.sql`，以及 SQLite `server/migrations/sqlite/0004_app_releases.sql`。

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `id` | UUID PK | 发布记录 ID |
| `platform` | VARCHAR(16) | `android` / `ios` |
| `channel` | VARCHAR(16) | 固定 `stable` |
| `version` | VARCHAR(32) | 语义化版本，如 `1.3.1` |
| `build_number` | BIGINT | Android versionCode / iOS build |
| `release_notes` | TEXT | 纯文本更新说明，≤2000 字 |
| `file_name` | VARCHAR(255) | Android 安装包文件名 |
| `size_bytes` | BIGINT | 安装包字节数 |
| `sha256` | CHAR(64) | 安装包 SHA-256（小写十六进制） |
| `storage_object_id` | TEXT | `ObjectStore` key，禁止对外返回 |
| `external_url` | TEXT | iOS 商店/TestFlight 链接 |
| `is_current` | BOOLEAN | 默认 `false` |
| `published_at` | TIMESTAMPTZ | 首次发布为当前版本的时间 |
| `created_by` | UUID | 管理员 ID，`ON DELETE SET NULL` |
| `created_at` / `updated_at` | TIMESTAMPTZ | `clock_timestamp()` |
| `deleted_at` | TIMESTAMPTZ | 软删除；文件随后清理 |

约束：

```sql
-- PostgreSQL
CREATE UNIQUE INDEX uq_app_releases_version
    ON app_releases (platform, channel, version, build_number)
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX uq_app_releases_current
    ON app_releases (platform, channel)
    WHERE is_current AND deleted_at IS NULL;

ALTER TABLE app_releases ADD CONSTRAINT chk_app_release_payload CHECK (
    (platform = 'android' AND storage_object_id IS NOT NULL AND file_name IS NOT NULL
        AND size_bytes > 0 AND sha256 ~ '^[0-9a-f]{64}$' AND external_url IS NULL)
    OR
    (platform = 'ios' AND external_url IS NOT NULL AND storage_object_id IS NULL)
);
```

SQLite 使用 `TEXT` 主键与 `INTEGER` 布尔、`length(sha256) = 64` + `GLOB '[0-9a-f]*'` 等价校验；部分唯一索引语法双方一致。

保留策略：每个平台保留最近 `retention`（默认 5）个已发布版本。发布新版本或定时任务触发时，超出数量且非 current 的旧记录软删除并清理存储对象。

### 4.2 升级策略

存 `platform_settings` 的键 `app_update.policy`（JSONB）：

```json
{
  "min_supported_version": "1.3.0",
  "download_enabled": true,
  "ios_store_url": null,
  "retention": 5
}
```

- 未配置时使用上述默认值；`min_supported_version` 默认 `"1.3.0"`，与当前硬编码行为一致。
- `download_enabled=false` 时公开清单仍返回策略，但 `latest=null` 且 `update_available=false`，用于停用自托管分发。
- `GET /api/v1/public/server-info` 的 `min_app_version` 改为读取该值。

### 4.3 迁移配套

- PostgreSQL 迁移由 `server/internal/setup/migrate.go` 通过 `embed.FS` 自动发现，无需登记；`server/migrations/embed.go` 使用 glob，保持不变；
- 在 `server/tests/migrations/constraints_test.sql` 增加：重复版本冲突、双 current 冲突、android/ios 载荷 CHECK、软删除后唯一性释放；
- 在 `server/internal/repo/sqlite.go` 的 SQLite 迁移执行清单中追加 `{4, "0004_app_releases", "sqlite/0004_app_releases.sql"}`。

---

## 5. 接口契约

契约先改 `api/openapi.yaml`，再更新 `docs/API-SPEC.md`（新章节：升级策略、发布状态机、下载语义、Redis 限流 key）。所有写接口声明 `401/403/429`，含路径参数声明 `404`。

### 5.1 公开接口（`security: []`）

#### `GET /api/v1/public/app-releases/latest`

| 参数 | 位置 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `platform` | query | 是 | `android` / `ios`，非法值 `400 INVALID_PLATFORM` |
| `current_version` | query | 是 | 客户端运行时版本 |
| `current_build` | query | Android 必填 | 客户端 build number |

响应 `200 AppReleaseStatus`：

```json
{
  "platform": "android",
  "channel": "stable",
  "min_supported_version": "1.3.0",
  "mandatory": false,
  "update_available": true,
  "latest": {
    "id": "0190b7c4-7b6a-7c3e-9a1f-2c3d4e5f6a7b",
    "version": "1.3.1",
    "build_number": 4,
    "size_bytes": 78234567,
    "sha256": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
    "release_notes": "修复相册上传中断后的续传问题。",
    "published_at": "2026-12-13T02:00:00Z",
    "download_url": "/api/v1/public/app-releases/0190b7c4-7b6a-7c3e-9a1f-2c3d4e5f6a7b/download",
    "external_url": null
  }
}
```

语义：

- 无已发布版本 → `200`，`latest=null`、`update_available=false`；
- `mandatory = compare(current_version, min_supported_version) < 0`，与 build 号无关；
- `update_available` 仅在 `latest` 非空且 `(build_number, version)` 高于客户端时 `true`；服务端与客户端都拒绝降级；
- 响应 `Cache-Control: no-store`，按 IP 限流 60 次/分钟（复用 `IncrWithTTL`，key `rl:apprel:ip:<ip>`）。

#### `GET /api/v1/public/app-releases/{releaseId}/download`

- 校验 `releaseId` 为 UUID 且记录存在、未删除；否则 `404 RELEASE_NOT_FOUND`。不要求仍为 current，避免发布或回滚时打断正在进行的下载；
- iOS 记录或文件缺失 → `404 RELEASE_FILE_NOT_FOUND`；
- 响应头：`Content-Type: application/vnd.android.package-archive`、`Content-Disposition: attachment; filename="<file_name>"`、`ETag: "sha256:<hash>"`、`Accept-Ranges: bytes`、`X-Content-Type-Options: nosniff`；
- 支持单区间 `Range`：命中返回 `206` + `Content-Range`；非法区间 `416`；不支持多区间，返回 `416`；
- 本地存储用 `http.ServeContent` 语义；S3 用 `GetObject(Range)` 流式转发，绝不返回签名 URL；
- 按 IP 限流：启动下载 20 次/小时，并发 2 连接（key `rl:apprel:dl:<ip>`）。

### 5.2 管理接口（管理员 JWT + RBAC）

| 方法 / 路径 | 用途 | 权限与保护 |
| :--- | :--- | :--- |
| `GET /api/v1/admin/system/app-releases` | 发布列表 + 当前策略 | `platform_super` / `ops` / `support` 只读 |
| `POST /api/v1/admin/system/app-releases` | multipart 上传 APK 或登记 iOS 链接 | 超管/运维；≤300MB；流式写临时文件并计算 SHA-256；不触发 guard |
| `POST /api/v1/admin/system/app-releases/{releaseId}/publish` | 发布或回滚（切换 current） | 超管/运维；`SensitiveActionGuard`；审计 `app_release.publish` / `app_release.rollback` |
| `PUT /api/v1/admin/system/app-releases/policy` | 更新最低兼容版本、下载开关、iOS 链接、保留数量 | 超管/运维；`SensitiveActionGuard`；审计 `app_release.policy_update` |
| `POST /api/v1/admin/system/app-releases/{releaseId}/delete` | 软删除历史包 | 超管/运维；`SensitiveActionGuard`；当前版本拒绝；审计 `app_release.delete` |

上传请求字段：

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `platform` | text | `android` / `ios` |
| `version` | text | `^\d+\.\d+\.\d+$` |
| `build_number` | integer | ≥1 |
| `release_notes` | text | ≤2000 字 |
| `file` | file | Android 必填；ZIP 且含 `AndroidManifest.xml` |
| `external_url` | text | iOS 必填；仅 `https://` |

### 5.3 `server-info` 变更

`min_app_version` 改为读取 `app_update.policy.min_supported_version`；其余字段不变。该变更为数据来源修正，不改变旧客户端语义。

---

## 6. 客户端设计

### 6.1 模块划分

| 文件 | 职责 |
| :--- | :--- |
| `app/lib/core/update/app_release.dart` | `AppReleaseStatus` / `AppReleaseInfo` 模型与 JSON 解析 |
| `app/lib/core/update/update_service.dart` | 单例状态机：检查、比较、强制判定、下载/安装编排、并发去重 |
| `app/lib/core/update/apk_downloader.dart` | `dio` 断点续传、进度通知、SHA-256 流式校验、取消 |
| `app/lib/core/update/apk_installer.dart` | Android `ACTION_VIEW` 安装 Intent；iOS 商店链接 |
| `app/lib/core/update/update_preferences.dart` | `SharedPreferences`：自动检查、仅 Wi-Fi 下载 |
| `app/lib/features/update/update_dialog.dart` | 普通/强制更新弹窗、下载进度、安装引导 |

状态机：`idle → checking → upToDate | available → downloading → verifying → readyToInstall → installing → done | failed`。同一时刻只允许一个检查/下载任务；页面销毁不取消下载，`UpdateService` 持有进度。

### 6.2 版本来源

- 新增 `package_info_plus`，启动时读取运行时 `version + buildNumber`；
- `ServerEndpointResolver` 的版本门禁、清单请求、设置页展示统一使用运行时值；
- `AppConfig.appVersion` 仅作编译期兜底与未初始化时的展示值；
- 比较规则：先比 `build_number`，再比语义化版本；低于本机版本一律视为无更新。

### 6.3 触发时机

| 场景 | 行为 |
| :--- | :--- |
| 连接/登录成功后 | 自动检查一次（5 秒超时，失败静默） |
| 设置页「检查更新」 | 手动检查，明确反馈结果 |
| 低于 `min_app_version` | 连接页版本错误卡片升级为强制升级页，提供「立即升级」 |
| 回到前台且距上次检查 >24h | 静默复查（失败不打扰） |

`ServerAppVersionException` 增加 `baseUrl` 字段，携带报出版本要求的候选服务器地址，使未连接状态下也能拉取清单与下载。

### 6.4 下载与校验

1. 拉取清单并确认 `update_available`；
2. 校验剩余空间 ≥ `size_bytes × 1.5`；
3. 开启“仅 Wi-Fi”且当前在移动网络时，弹窗确认；
4. 下载到 `应用支持目录/updates/dear-baby-<version>+<build>.apk.part`：
   - 存在分片时发送 `Range: bytes=<n>-` 与 `If-Range: <ETag>`；
   - 服务端返回 `200` 表示 ETag 变化，丢弃分片重下；
   - 展示进度、速度与取消；取消保留分片；
5. 完成后流式计算 SHA-256 与大小，不一致则删除分片并提示可重试；
6. 校验通过后改名为 `.apk` 并进入安装。

### 6.5 安装

- **Android**：`open_filex` 触发 `ACTION_VIEW` + `application/vnd.android.package-archive`；
  - `AndroidManifest.xml` 增加 `android.permission.REQUEST_INSTALL_PACKAGES`；
  - 配置 `FileProvider`（authority `com.dearbaby.dearbaby.fileprovider`，`res/xml/file_paths.xml` 覆盖 updates 目录）；
  - 系统安装器再次校验 APK 签名，签名不一致的包无法覆盖安装；
  - “未知来源”被拒绝或用户取消时保留 APK，提示并提供跳转系统设置入口。
- **iOS**：不下载 IPA；弹窗展示版本与说明，`url_launcher` 打开 `external_url`；未配置时提示前往 App Store。
- 安装返回后重新读取运行时版本；仍低于最低版本则强制页保持。

### 6.6 交互与本地偏好

设置页新增「关于与更新」：

```text
当前版本 1.3.0 (3)
服务器版本 v1.3.0
[检查更新]
自动检查更新   [默认开]
仅 Wi-Fi 下载  [默认开]
```

- **普通更新**：标题「发现新版本 1.3.1」，更新说明可滚动，展示包大小；按钮「稍后」「立即更新」；下载中显示进度与「取消」。
- **强制更新**：无「稍后」，说明“当前版本已不受支持，更新后才能继续使用”；提供「立即更新」与「退出 App」。
- 关闭弹窗不丢进度；设置页可重新打开下载进度。
- 偏好仅存本机，符合现有“本地偏好不同步他人”的约束。

### 6.7 错误处理

| 情况 | 客户端表现 |
| :--- | :--- |
| 无发布包 | “当前已是最新版本” |
| 网络失败/超时 | 静默等待下次检查；手动检查提示稍后重试 |
| 磁盘不足 | 提示所需空间与清理入口 |
| SHA-256 不匹配 | 删除分片，提示校验失败并可重试 |
| 安装被系统拒绝 | 保留 APK，引导开启“未知来源” |
| 清单版本低于本机 | 忽略，不提示降级 |
| 强制版本但下载失败 | 保持阻断页，提供重试与检查网络提示 |

---

## 7. 服务端安全与错误处理

### 7.1 安全措施

| 面 | 措施 |
| :--- | :--- |
| 上传鉴权 | 仅超管/运维可写，客服只读；发布、改策略、删除强制 `SensitiveActionGuard`（`reason` ≥4 字 + 管理员密码 + `ack`） |
| 上传校验 | `http.MaxBytesReader` 300MB；ZIP 结构与 `AndroidManifest.xml` 校验；文件名清洗；先写 `DATA_DIR/tmp`（0600）再入存储；临时文件必删 |
| 对象 key | `app-releases/<platform>/<version>+<build>/<id>.apk`，任何 API 不返回 key |
| 公开下载 | 不认证但限流限并发；只允许下载未删除的已发布记录；UUID 校验；禁止目录遍历 |
| 响应头 | `nosniff`、固定 `Content-Disposition`、`ETag` 基于 SHA-256 |
| setup 模式 | 清单返回 `latest=null`，下载 `404`；不暴露存储与配置 |
| 审计 | `app_release.upload/publish/rollback/policy_update/delete`，记录管理员、版本、哈希、IP、时间 |

信任边界说明：SHA-256 与清单来自同一服务器，不能独立证明发布者身份；真正的替换防护是 Android 系统对 APK 签名的校验。生产环境应使用 HTTPS；LAN 明文 HTTP 仅在用户已确认的内网场景允许。

### 7.2 错误码

| 场景 | HTTP / code |
| :--- | :--- |
| platform 非法 | `400 INVALID_PLATFORM` |
| 非 APK / 缺 `AndroidManifest.xml` | `400 INVALID_APK` |
| 版本格式或 build 号非法 | `400 INVALID_RELEASE_METADATA` |
| 发布记录不存在 | `404 RELEASE_NOT_FOUND` |
| iOS 记录请求文件 | `404 RELEASE_FILE_NOT_FOUND` |
| 同平台版本重复 | `409 RELEASE_VERSION_EXISTS` |
| 删除当前版本 | `409 RELEASE_IS_CURRENT` |
| 上传超限 | `413 RELEASE_UPLOAD_TOO_LARGE` |
| 存储不可用或文件丢失 | `503 RELEASE_STORAGE_UNAVAILABLE` |
| Range 非法 | `416`（标准状态，无 JSON 体） |
| 敏感操作校验失败 | 沿用 `412` |
| 限流 | 沿用 `429` |

所有 JSON 错误统一 `ErrorResponse { code, message, details? }`。

---

## 8. 兼容与迁移

- 接口全部为增量新增；旧 App 不请求新接口，无感知。
- `server-info.min_app_version` 数据来源改变，但默认值保持 `1.3.0`，行为不变。
- 新表初始为空：清单返回 `latest=null`，App 显示“已是最新”，不产生错误。
- PostgreSQL 存量部署通过 `000017` 增量迁移；SQLite 零依赖部署通过 `sqlite/0004` 建表。
- 不修改任何已定稿迁移（`000001`–`000016`）。
- 文档同步：`docs/API-SPEC.md` 增加升级策略、发布状态机、下载与限流语义；`README.md` 管理后台章节补充上传/发布/回滚操作；`api/openapi.yaml` 为接口字段唯一契约。

---

## 9. 测试与验收

### 9.1 服务端

- 仓储测试：发布创建/列表/软删除、current 切换与回滚、部分唯一索引、保留数量清理；
- Handler 测试：无发布包、有新版本、强制判定、`Range` `206/416`、非 ZIP 拒绝、重复版本、删除当前版本、策略读写、RBAC 越权、`SensitiveActionGuard` 失败；
- 迁移探针：`server/tests/migrations/constraints_test.sql` 覆盖 `app_releases` 约束；
- 门禁：`make validate-openapi`、`make test-migrations`、`make server-fmt && make server-vet && make server-test && make server-build`、`make check-all`。

### 9.2 客户端

- 单元：版本比较边界（`1.9` vs `1.10`、build 号优先）、清单解析、强制判定、断点续传（mock HTTP）、哈希失败、偏好读写；
- Widget：普通/强制弹窗、设置页“关于与更新”；
- 门禁：`cd app && flutter analyze && flutter test`；
- 手动冒烟（Android 模拟器/真机）：
  1. 管理后台上传并发布 APK；
  2. 旧版本启动收到提示 → 下载 → 校验 → 安装 → 重连成功；
  3. 调高最低兼容版本，验证强制页与“退出 App”；
  4. 断网/中断后恢复，验证续传；
  5. S3 后端部署至少验证一次下载。

### 9.3 验收标准

- [ ] 管理后台可上传 Android APK 与 iOS 链接，列表展示 current 与历史版本；
- [ ] 发布、回滚、改策略、删除均需敏感操作确认并产生审计日志；
- [ ] 公开清单正确返回 `update_available`、`mandatory`、`latest`；
- [ ] 下载支持断点续传与 `206/416`，SHA-256 与 `Content-Length` 正确；
- [ ] App 能在 Android 完成检查、下载、校验、安装全链路；
- [ ] 低于最低兼容版本时无法继续使用，升级后恢复；
- [ ] iOS 能展示更新并跳转商店链接；
- [ ] 所有质量门禁通过，文档与契约同步。

---

## 10. 交付切分

### 增量 1：契约与发布域（服务端）

- `api/openapi.yaml`：3 个公开 + 5 个管理接口；
- `docs/API-SPEC.md`：升级策略、发布状态机、下载语义、Redis key；
- `000017` + `sqlite/0004` 迁移与约束探针；
- `ReleaseService` / repo / handlers、管理后台“应用升级”页、`server-info` 策略化；
- 验收：curl 完成上传 → 发布 → 清单 → Range 下载 → 回滚；服务端门禁全绿。

### 增量 2：客户端升级链路

- `core/update/` 模块、`package_info_plus` / `open_filex`、FileProvider 与权限；
- 普通/强制弹窗、设置页、iOS 跳转、强制页入口；
- 验收：Android 模拟器/真机完成完整升级；`flutter analyze && flutter test` 通过。

### 增量 3：加固与文档

- 保留策略定时清理、下载限流参数、S3 后端冒烟、管理页细节；
- `README.md` 与 `docs/API-SPEC.md` 收尾；
- 验收：`make check-all`、真机升级复测。

---

## 11. 风险与应对

| 风险 | 应对 |
| :--- | :--- |
| Android “未知来源”限制导致安装失败 | 保留安装包，提示并提供系统设置入口，可重试 |
| APK 较大、管理后台上传慢或反代超时 | 流式处理、300MB 上限、文档说明反代 `client_max_body_size` 与超时 |
| 公开下载占用带宽 | 默认限流限并发；可关闭 `download_enabled` |
| 版本信息漂移 | 统一使用 `package_info_plus`；`pubspec.yaml` 为唯一版本源 |
| 服务器被控后下发恶意包 | Android 签名校验兜底；生产强制 HTTPS；发布操作审计 |
| 回滚误操作 | current 部分唯一索引 + 敏感操作确认 + 审计 |
| SQLite 与 PostgreSQL 行为差异 | 双方都写约束探针；仓储测试覆盖两套后端 |

---

## 12. 开放项

无阻塞性开放项。后续可选增强（不在本次范围）：

- 发布清单离线签名（Ed25519）；
- 多渠道（stable/beta）与按家庭灰度；
- 差分更新与服务端二进制自升级。
