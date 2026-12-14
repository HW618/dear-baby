# 「亲亲宝贝（Qinqin Baby）」系统技术架构定稿

> **文档状态**：V1.3 架构定稿（指导可插拔私有化部署、TUS 上传与相册稳定性全端实现）
> **关联文档**：[PRD.md](file:///Users/user/dear-baby/docs/PRD.md)（v3.1 + V1.2 + V1.3）、[API-SPEC.md](file:///Users/user/dear-baby/docs/API-SPEC.md)、[2026-12-12-v1.3 设计规格](file:///Users/user/dear-baby/docs/superpowers/specs/2026-12-12-v1.3-private-deployment-album-stability-design.md)

---

## 1. 最终技术栈锁定（V1.3 可插拔单二进制架构）

| 层级 | 选型方案 | 职责范围 |
| :--- | :--- | :--- |
| **移动端 App（V1.0–V1.3）** | **Flutter（Dart）** | 覆盖 iOS 与 Android；提供多服务器档案管理（扫码/手动接入、`server_id` 隔离）、LAN/WAN 自动探测切换、TUS 断点续传、EXIF/SHA-256 客户端预检去重、奶瓶滑动控件、健康档案、成长中心与长辈大字/夜间模式 |
| **后端 API 服务** | **Go 单体二进制（OpenAPI 3.0）** | 提供首次设置 `/api/v1/setup/*`、服务器发现 `server-info`、全业务 `/api/v1/*` JSON API、TUS 上传子集、统一媒体流式代理 `/api/v1/media/{mediaId}`、离线反向地理编码 `/api/v1/geo/reverse` 与 CLI 运维工具（`archive export/import`、`migrate`、`restore`） |
| **网页端（Setup + H5 + 后台）** | **Go 原生服务端渲染（`html/template` + HTMX + `embed.FS`）** | 1. **首次设置向导（`/setup`）**：一次性 Setup Token 引导选型与测试<br>2. **邀请/重置落地页（`/invite/*` `/join/*` `/reset/*`）**<br>3. **运营管理后台（`/admin/*`）**：含后端插件配置、数据库完整性检查与两步备份导出 |
| **数据库引擎（可插拔）** | **SQLite 3 WAL（默认）** / **PostgreSQL 16+** | 零外部依赖默认走纯 Go SQLite 3 WAL（`BEGIN IMMEDIATE` + 毫秒定长 UTC 字符串游标）；中大型或存量部署可选 PostgreSQL 16.2（`pgx`），双引擎均通过等价迁移与 `ephemeral_kv` 对齐语义 |
| **缓存与限流（可插拔）** | **`none`（默认）** / **Redis 7.2** | `none` 模式采用进程内滑动窗口 + 数据库 `ephemeral_kv`（Session 黑名单/验证码/一次性票据）；分布式需求可切至 Redis 7.2 |
| **对象存储（可插拔）** | **`local`（默认）** / **S3 兼容（MinIO/OSS/COS）** | 媒体全部经 `/api/v1/media/{mediaId}` HMAC 签名代理流式输出（支持 `Range` 206），客户端不直连 S3 或接触桶密钥 |
| **离线地理数据（V1.3）** | **只读 SQLite R\*Tree（`geo/places.db`）** | 基于 GeoNames 数据构建（≤10MB，CC BY 4.0 许可），完全本机解析城市/区县，断网可用，缺失时优雅降级 `GEO_NOT_AVAILABLE` |

---

## 2. 系统总体部署与通信拓扑

```mermaid
flowchart TB
    Mobile["Flutter App (多服务器档案 + LAN/WAN 探测 + TUS 客户端)"]
    Browser["手机浏览器 / 微信内置浏览器 (邀请 H5)"]
    AdminWeb["PC 浏览器 (Setup 向导 & 运营管理后台)"]

    subgraph GoServer["Go 单体二进制服务 (dear-baby)"]
        API["RESTful API & TUS 上传 (/api/v1/setup/*, /uploads/*, /media/*, /geo/*)"]
        SSR["Go SSR 模块 (/setup, /invite/*, /admin/*, embed.FS)"]
        Plugins["可插拔存储与数据适配层 (Repo / Cache / Storage / Geo)"]
    end

    SQLite[("默认: SQLite 3 WAL + ephemeral_kv")]
    LocalFS[("默认: 本地文件系统 data/media")]
    GeoDB[("只读: geo/places.db (GeoNames R-Tree)")]
    PG[("可选: PostgreSQL 16.2")]
    RD[("可选: Redis 7.2")]
    S3[("可选: S3 / MinIO")]

    Mobile -- "HTTPS 或内网确认 HTTP (相对 media 与 upload_url)" --> API
    Browser -- "GET /invite/:token" --> SSR
    AdminWeb -- "SSR HTML + HTMX + SensitiveActionGuard" --> SSR
    API --> Plugins
    SSR --> Plugins
    Plugins --> SQLite
    Plugins --> LocalFS
    Plugins --> GeoDB
    Plugins -. "可选升级" .-> PG
    Plugins -. "可选升级" .-> RD
    Plugins -. "可选升级" .-> S3
```

### 架构核心优势
1. **真正单二进制开箱即用**：默认 SQLite + `cache=none` + `storage=local` + `embed.FS` + 内置离线 `places.db`，无 Node.js / Vite 构建链，零外部中间件即可在 NAS、树莓派或轻量云主机单命令运行。
2. **契约驱动 + 双后端等价**：[api/openapi.yaml](file:///Users/user/dear-baby/api/openapi.yaml)（136 paths / 169 operations / 139 schemas）唯一锁定接口；`repo.Store`、`cache.Store`、`storage.Store` 接口屏蔽 SQLite/PG、进程/Redis、local/S3 差异，禁止热切换以防跨库漂移。
3. **媒体与网络全闭环防护**：TUS 相对路径 `upload_url` 与相对代理 `media/{mediaId}` 解耦内网/公网切换；S3 密钥、`bucket`、`object_key` 与 `config.json` 永不出后端进程或进入备份归档。

---

## 3. 工程目录结构

```text
dear-baby/
├── docs/
│   ├── PRD.md                     # 产品需求文档 (v3.1 + V1.2 + V1.3)
│   ├── ARCHITECTURE.md            # 本技术架构定稿文档
│   ├── API-SPEC.md                # 双引擎 DDL 与 OpenAPI 契约（含第 10 章 V1.3 契约）
│   ├── operations/
│   │   └── private-deployment.md  # 私有化部署与离线数据库迁移运维
│   └── superpowers/               # V1.2 / V1.3 设计规格与实施计划
├── api/
│   └── openapi.yaml               # 前后端唯一 API 契约 (136 paths / 169 ops / 139 schemas)
├── design/prototypes/             # mobile-v12 / mobile-v13 / admin / admin-v13 高保真交付副本
├── scripts/                       # OpenAPI 与设计同步校验脚本 (validate_openapi.py 等)
├── geo/                           # GeoNames CC BY 4.0 离线 SQLite R*Tree 数据包与构建说明
├── server/                        # Go 后端 + Go SSR + 离线运维 CLI
│   ├── cmd/
│   │   ├── server/                # 主程序入口（含 setup 模式、API、Web SSR 与 restore/archive/migrate CLI）
│   │   └── adminctl/              # 管理员维护 CLI
│   ├── internal/
│   │   ├── config/                # config.json + ENV > file > default + ENV 覆盖校验
│   │   ├── domain/                # 领域模型、7 项 UploadPurpose、错误码与常量
│   │   ├── api/                   # RESTful / TUS / Media Proxy / Geo / Setup / Admin Handlers
│   │   ├── web/                   # Go SSR 模板 (/setup /invite /reset /admin)
│   │   ├── service/               # 业务逻辑（Setup/备份恢复/TUS/相册去重/同步）
│   │   ├── migrate/               # 引擎中立归档：archive export/import 与 migrate
│   │   └── repo/                  # 双引擎 Repository（PostgreSQL pgx + SQLite）与 Cache/Storage 适配
│   └── migrations/
│       ├── postgres/              # PostgreSQL DDL 迁移脚本 (000001–000015)
│       └── sqlite/                # SQLite DDL 初始化、种子与触发器 (0001_init.sql, 0002_seed.sql)
├── app/                           # Flutter 客户端 (iOS + Android)
│   └── lib/
│       ├── core/                  # 多服务器 ServerProfile、BaseUrlProvider、TUS 客户端、安全存储
│       ├── features/              # server_connect / care / growth(album) / vaccine / family
│       └── generated/             # OpenAPI 契约衍生模型
├── docker-compose.yml             # 可选完整 PG + Redis + MinIO 编排环境
└── docker-compose.nas.yml         # NAS/单机零依赖：SQLite + 本地目录
```
