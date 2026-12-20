<img src="assets/icon.svg" width="64" height="64" alt="">

# 亲亲宝贝（Qinqin Baby / `dear-baby`）

> 极简快记 · 家庭协同 · 适老友好的跨平台宝宝成长记录应用（V1.0：Flutter iOS/Android + Go RESTful API & SSR + PostgreSQL 16.2 + Redis 7.2 + S3/MinIO）。

---

## 1. 核心文档与设计契约（SSOT）

| 文档 / 资产 | 路径 | 说明 |
| :--- | :--- | :--- |
| Agent 协作总则 | [AGENTS.md](AGENTS.md) | 跨机研发（服务端 / 客户端）、契约优先、质量门禁与联调规范 |
| OpenAPI 契约（唯一接口基准） | [api/openapi.yaml](api/openapi.yaml) | 128 paths / 159 operations / 159 unique operationIds / 105 schemas |
| 数据库 DDL 与后端设计 | [docs/API-SPEC.md](docs/API-SPEC.md) | 33 张表、JSONB 契约、原子操作、Redis Key、RBAC 矩阵 |
| 数据库迁移脚本 | [server/migrations/](server/migrations/) | PostgreSQL 16.2 迁移与约束探针（`000001`–`000011`） |
| 产品需求文档 | [docs/PRD.md](docs/PRD.md) | V1.0 移动端 + v3.1 管理后台与协同变更基线 |
| 设计契约与原型同步 | [docs/design/README.md](docs/design/README.md) | 当前版本设计权威链、OpenDesign 事实源与 `make design-sync` / `make design-check` |
| 技术架构定稿 | [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Go 单体服务（REST API + SSR）+ Flutter 架构图 |
| 高保真交互原型 | [design/prototypes/index.html](design/prototypes/index.html) | 移动端 V1.0 / V1.2、管理后台与官网可点击原型与截图 |

---

## 2. 工程目录结构

```text
dear-baby/
├── AGENTS.md                 # 全局 Agent 协作规范与工程边界
├── Makefile                  # 统一构建、迁移、校验与测试入口
├── docker-compose.yml        # 本地 PostgreSQL 16.2 + Redis 7.2 + MinIO
├── docker-compose.nas.yml    # NAS/单机零依赖：SQLite + 本地目录
├── .env.example              # 服务端环境变量模板
├── .env.nas.example          # NAS 可选进阶覆盖（默认免配置无需此文件）
├── api/openapi.yaml          # 前后端唯一 API 契约
├── docs/                     # PRD / ARCHITECTURE / API-SPEC / 可行性评估
├── design/prototypes/        # HTML 高保真原型与截图
├── scripts/                  # OpenAPI 契约校验等工具脚本
├── server/                   # Go 服务端 (本机 Linux 服务器开发)
│   ├── AGENTS.md             # 服务端开发规范
│   ├── cmd/server/           # 主程序入口 (API + SSR + .well-known)
│   ├── internal/             # config / domain / api / web / service / repo
│   ├── migrations/           # PostgreSQL DDL 迁移
│   └── tests/                # 迁移约束探针与集成测试
└── app/                      # Flutter 客户端 (另一台 PC 开发)
    ├── AGENTS.md             # 客户端开发规范
    ├── README.md             # 客户端初始化与联调指南
    ├── pubspec.yaml          # Dart / Flutter 依赖清单
    └── lib/                  # core / features / generated
```

---

## 3. 服务端快速启动与日常命令

### 3.1 本地开发启动

```bash
cp .env.example .env   # 如仅在本地配合 docker-compose 测试，默认配置即可直接运行
make infra-up          # 启动 PostgreSQL(5433) + Redis(6379) + MinIO(9000/9001)
make migrate-up        # 初始化 33 张业务表（含 V1.1 预留扩展表）、序列与标准疫苗/默认配置种子数据
make server-run        # 加载 .env 并启动 Go 服务，默认监听 0.0.0.0:8080
```

如需使用 `docker-compose` 一键部署服务端容器（含自动建库迁移）：

```bash
cp .env.example .env
make docker-up         # 或 docker compose up -d --build
```

**NAS / 单机零依赖**（免配置，仅 1 个容器；无 PostgreSQL/Redis/MinIO）：

```bash
make docker-nas-up     # 或 docker compose -f docker-compose.nas.yml up -d --build
docker compose -f docker-compose.nas.yml logs -f server   # 复制日志里的 setup_token
# 浏览器打开 http://<NAS-IP>:8080/setup ，向导内确认 SQLite/本地存储并创建超管
```

数据在 `./nas-data`（备份该目录即可）。局域网地址、密钥与后端切换均在 `/setup` 与管理后台完成；一般无需环境变量（可选模板见 `.env.nas.example`）。

从云上 PostgreSQL 迁移到 NAS SQLite（或反向迁移）使用离线归档命令，支持 `--drop-media` 只迁记录；完整步骤、校验与回滚见 [私有化部署：数据库迁移运维](docs/operations/private-deployment.md)。

> **提示**：
> - 宿主机 `127.0.0.1:5432` 在部分环境下已被占用，因此 [docker-compose.yml](docker-compose.yml) 默认将 PostgreSQL 映射至 **`5433`**；
> - 若宿主机 `6379` 已被其他 Redis 实例占用（导致 `NOAUTH` 等异常），请在 `.env` 中设置 `REDIS_PORT=6380` 与 `REDIS_ADDR=127.0.0.1:6380`；
> - Android 模拟器联调上传头像/截图或打开邀请页时，需将 `.env` 中 `S3_PUBLIC_ENDPOINT` 设为 `http://10.0.2.2:9000`、`PUBLIC_BASE_URL` 设为 `http://10.0.2.2:8080`（真机则使用宿主机局域网 IP）；
> - 如需运行编译后的二进制文件（`make server-build` 输出至 `bin/dearbaby-server`），注意 Go 二进制**不会自动读取 `.env`**，需先加载环境变量：
>   ```bash
>   set -a && source .env && set +a
>   ./bin/dearbaby-server
>   ```

### 3.2 健康检查与质量门禁

```bash
curl -sf http://127.0.0.1:8080/healthz   # 进程存活探针
curl -sf http://127.0.0.1:8080/readyz    # PostgreSQL + Redis 就绪探针

make check-all         # OpenAPI 校验 + Go vet + Go 单元测试与端到端集成测试
make test-migrations   # 在隔离 Docker PG16 容器中跑完整迁移、28 组约束探针与回滚重放
make server-build      # 编译 Go 单体二进制到 bin/dearbaby-server
```

---

## 4. 服务端配置与环境变量说明

### 4.1 配置机制与持久化说明

- **进程配置以环境变量为主**（见 [server/internal/config/config.go](server/internal/config/config.go) 与 [.env.example](.env.example)）；V1.3 私有化部署在 `DATA_DIR` 下保存一个 `config.json`，记录首次启动生成的 `server_id`、媒体签名密钥、后台选择的数据库/缓存/存储后端等运行时配置，环境变量中的显式值始终优先。
- **后台动态参数存放在 PostgreSQL**：注册准入策略、SMTP/SMS 非密钥配置、后台通知偏好存于 `platform_settings` 表；对象存储（`max_file_mb`、`signed_url_ttl_minutes`、`bucket` 等）与数据库展示配置分别存于 `storage_configs` 和 `db_connection_configs` 表。
- **服务端进程的本地数据集中在 `DATA_DIR`**（容器内固定 `/data`，由 [docker-compose.yml](docker-compose.yml) 的命名卷 `dearbaby_data` 持久化）：`config.json`、零依赖模式下的 SQLite 兜底库、本地媒体目录以及 TUS 上传暂存分片。模板和静态资源通过 `embed.FS` 编译进二进制，日志输出到标准输出 `stdout`。业务数据仍主要保存在三个依赖服务中：
  - **PostgreSQL 16.2**（卷 `dearbaby_pgdata`）：家庭、成员、宝宝、护理记录、疫苗、反馈、审计日志与系统配置；
  - **Redis 7.2**（卷 `dearbaby_redisdata`，开启 AOF）：限流计数器、图形验证码、OTP、管理员初始化 Token 与 JWT 吊销版本号；
  - **MinIO / S3 兼容存储**（卷 `dearbaby_miniodata`，桶默认 `dear-baby-dev`）：宝宝头像、反馈截图、成长相册媒体与数据库手动备份包。

### 4.2 必须配置的变量（按部署场景区分）

| 变量名 | 默认值 | 本地测试 | 生产 / 外部联调要求 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `DATABASE_URL` | `postgres://dearbaby:dearbaby_dev_change_me@127.0.0.1:5433/dear_baby?sslmode=disable` | 可用默认 | **必改** | PostgreSQL 16 连接串；连外部托管库（如 Supabase）需改为对应连接串并加 `sslmode=require` |
| `REDIS_ADDR` | `127.0.0.1:6379` | 可用默认 | **必改** | Redis 7 地址（`host:port`），服务端启动强依赖 |
| `S3_ENDPOINT` | `http://127.0.0.1:9000` | 可用默认 | **必改** | 服务端访问 S3/MinIO 的内部端点 |
| `S3_PUBLIC_ENDPOINT` | `http://127.0.0.1:9000` | 真机联调需改 | **必改** | 生成预签名上传/下载 URL 使用的客户端可达端点（真机联调不能填 `127.0.0.1`，应填局域网 IP 或公网域名） |
| `S3_BUCKET` | `dear-baby-dev` | 可用默认 | **必改** | 对象存储 Bucket 名称 |
| `S3_ACCESS_KEY` / `S3_SECRET_KEY` | `dearbaby_minio` / `dearbaby_minio_dev_change_me` | 可用默认 | **必改** | S3/MinIO 访问凭证 |
| `PUBLIC_BASE_URL` | `http://localhost:8080` | 测 H5 落地页需改 | **必改** | 生成 `/invite/*`、`/join/*`、`/reset/*`、`/admin/setup` 链接的外部基础 URL |
| `JWT_MEMBER_SECRET` | `dev-member-jwt-secret-...` | 可用默认 | **必改（≥32 字节强随机）** | 家庭成员 Access Token HS256 签名密钥 |
| `JWT_ADMIN_SECRET` | `dev-admin-jwt-secret-...` | 可用默认 | **必改（≥32 字节强随机）** | 管理后台 Access Token HS256 签名密钥 |
| `FAMILY_CODE_FEISTEL_KEY` | `dev-feistel-secret-change-in-prod` | 可用默认 | **必改（强随机）** | 生成 6 位非顺序家庭 ID 的 Feistel 置换密钥 |
| `TOTP_ENC_KEY` | `dev-32byte-aes-gcm-key-change-me` | 可用默认 | **必改（恰好 32 字节）** | 管理员 2FA TOTP 密钥落库 AES-GCM 加密密钥 |
| `BOOTSTRAP_ADMIN_EMAIL` / `BOOTSTRAP_ADMIN_PASSWORD` | `ops@dearbaby.cn` / `dearbaby2026` | 可用默认 | **建议首启即改** | 当 `admin_users` 表为空时自动创建的初始平台超管账号密码（之后可在后台改密或新建账号） |
| `POSTGRES_PASSWORD` / `MINIO_ROOT_PASSWORD` | `*_dev_change_me` | 可用默认 | **生产必改** | 供 `docker-compose.yml` 与连接校验状态展示使用；使用外部数据库时 `POSTGRES_HOST/PORT/DB/USER/PASSWORD` 若不填会自动从 `DATABASE_URL` 解析 |

### 4.3 可以忽略 / 按需配置的可选变量

| 变量名 | 默认值 | 何时需要配置 | 说明 |
| :--- | :--- | :--- | :--- |
| `SERVER_ADDR` | `0.0.0.0:8080` | 需要换端口或仅绑定内网网卡时 | HTTP 监听地址 |
| `APP_ENV` / `LOG_LEVEL` | `development` / `debug` | 上线建议改为 `production` / `info` | 运行环境标识与 `slog` 日志级别 |
| `TZ` | `Asia/Shanghai` | 一般无需修改 | 默认按日统计与年龄计算时区 |
| `CORS_ALLOWED_ORIGINS` | `*` | 生产收紧后台/H5 跨域来源时 | 逗号分隔的允许 Origin 列表 |
| `TRUSTED_PROXY_CIDRS` | 空（不信任代理头） | 部署在 Nginx / Caddy / ALB 等反向代理后时 | 逗号分隔的受信代理 IP/CIDR（如 `127.0.0.1/32,10.0.0.0/8`）。未命中时服务端会忽略 `X-Forwarded-For` 与 `X-Real-IP`，防止伪造 IP 绕过限流 |
| `REDIS_PASSWORD` / `REDIS_DB` | 空 / `0` | Redis 开启密码或使用非 0 DB 时 | Redis 认证密码与库索引 |
| `S3_REGION` / `S3_USE_PATH_STYLE` | `us-east-1` / `true` | 对接阿里云 OSS / AWS S3 / 虚拟主机风格时 | 区域与是否使用 Path-Style 寻址 |
| `JWT_ACCESS_TTL` / `JWT_REFRESH_TTL` / `ADMIN_REFRESH_TTL` | `2h` / `720h` / `168h` | 需要调整令牌有效期时 | Go `duration` 格式（如 `30m`、`24h`） |
| `SMTP_PASSWORD` | 空 | **开启邮箱验证码或后台发测试邮件/重置通知时必填** | SMTP 密码。未配置时：发信接口与测试发送会失败并记 `failed` 日志，且后台不允许开启「邮箱验证」开关；默认关闭验证时可忽略 |
| `DATA_DIR` | 容器内 `/data`；本地 `.env.example` 为 `./.data` | 自定义运行时数据位置时必须可写 | `config.json`、SQLite 兜底库、本地媒体与 TUS 暂存目录。本地 `make server-run` 从 `server/` 启动，相对路径即 `server/.data`；Docker 部署请挂载卷到 `/data` |
| `SMS_ACCESS_KEY` | 空 | 预留变量，当前可忽略 | 当前未接入真实短信网关，短信发送会返回不可用且禁止开启「短信验证」开关 |
| `BOOTSTRAP_ADMIN_NAME` | `周敏` | 仅首次初始化库前需要自定义超管姓名时 | 引导超管显示名称 |
| `SERVER_VERSION` / `BUILD_TIME` / `LAST_DEPLOYER` | `v1.2.1` / `2026-12-08T20:00:00+08:00` / `dear-baby-ci` | CI/CD 构建注入版本卡信息时 | 仅用于后台「服务状态」页面展示 |
| `IOS_APP_ID` / `ANDROID_PACKAGE_NAME` / `ANDROID_SHA256_CERT_FINGERPRINTS` | `TEAMID.com.dearbaby.app` / `com.dearbaby.app` / 空 | 联调 iOS Universal Links / Android App Links 时 | 用于 `GET /.well-known/apple-app-site-association` 与 `GET /.well-known/assetlinks.json` |

---

## 5. 管理后台（Web Console）使用说明

管理后台随 Go 服务端一体提供（Go SSR + 原生 JS/CSS，无 Node 构建链），无需额外启动前端服务。

### 5.1 访问入口与初始化账号

- **管理后台登录页**：`http://<服务端地址>:8080/admin/`（访问 `/` 或 `/admin` 会自动重定向到 `/admin/`）
- **新管理员设置密码页**：`http://<服务端地址>:8080/admin/setup?token=...`（由超管创建管理员后生成 24 小时一次性链接）
- **默认引导超管凭证**（`admin_users` 为空时首次启动自动创建，可通过环境变量覆盖）：
  - 邮箱：`ops@dearbaby.cn`
  - 密码：`dearbaby2026`
  - 角色：`platform_super`（平台超级管理员）
- **H5 落地页路由**（由同一 Go 服务挂载，供 App 分享与客服发送）：
  - 家庭成员邀请：`/invite/{token}`
  - 平台注册邀请：`/join/{code}`
  - 家庭超管重置密码：`/reset/{token}`

### 5.2 登录流程与强制两步验证（2FA / TOTP）

1. 在 `/admin/` 输入管理员邮箱、密码与页面右侧显示的 4 位图形验证码。
2. 如该账号已启用 2FA，界面会自动展开 6 位 TOTP 验证码输入框。
3. **强制 2FA 策略**：创建管理员时默认勾选「强制首次登录后开启 2FA」（`force_twofa_setup=true`）。
   - 该类管理员完成 `/admin/setup` 设置密码或首次登录后，后端会签发受限令牌（仅允许调用 2FA 绑定与登出接口，其余接口返回 `403 TWOFA_REQUIRED`）；
   - 前端会弹出不可跳过的 **2FA 绑定弹窗**，使用 Google Authenticator / 1Password 等验证器扫描/输入密钥并校验 6 位验证码后，才解锁完整后台功能，且之后无法自行关闭 2FA。

### 5.3 平台角色与权限分工

| 角色 | 枚举值 | 核心权限范围 |
| :--- | :--- | :--- |
| **平台超级管理员** | `platform_super` | 全部后台能力：创建/停用/修改/踢下线平台管理员、审批或驳回敏感运维申请单（不可自批）、停用/恢复家庭、重置家庭超管密码，以及运维/客服全部操作 |
| **平台运维** | `ops` | 服务监控、提交重启/手动备份/备份下载申请、清理 Redis 安全缓存、修改数据库与对象存储配置、测试连通性与清理孤儿文件、管理注册策略与注册邀请、维护标准疫苗目录、导出操作日志 CSV |
| **平台客服** | `support` | 查看平台概览、家庭管理详情、生成家庭超管密码重置链接并发送重置邮件、申请导出家庭数据、处理与回复用户反馈工单、查看成员邀请与操作日志 |

### 5.4 主要功能模块速览

- **平台（监控与基础设施）**
  - **平台概览**：展示家庭数、7 日活跃家庭、今日护理记录数、待处理反馈数、7/14/30 天趋势图、记录分类占比及核心依赖健康条。
  - **服务状态**：查看 Go API、PostgreSQL、Redis、MinIO、发信通道与定时任务运行态；提交「服务重启」双人审批单；执行「清理 Redis 安全缓存」（自动保留 `auth:member_ver:*` 与 `auth:admin_ver:*`，不使在线用户/管理员掉线）。
  - **数据库**：查看连接参数与运行指标、测试连通性、受控修改连接配置（标记待重启生效）、申请手动全量备份（需双人审批后执行 `pg_dump` 并上传至 S3）与申请备份下载。
  - **对象存储**：配置 Bucket / Endpoint / `max_file_mb`（动态限制头像与截图上传大小）/ 签名 TTL、测试读写、查看与清理孤儿对象（`orphan`）。
  - **邮件与短信**：查看脱敏配置、24h 发送统计与日志，触发测试发送（未配置 `SMTP_PASSWORD` 时将真实报错并记录 `failed`）。
- **用户与家庭**
  - **家庭管理**：按自定义家庭 ID / 家庭名 / 邮箱 / 宝宝小名搜索家庭，查看详情抽屉（宝宝档案、成员列表、近 7 天统计）、停用/恢复家庭、为忘记密码的家庭超管生成临时密码与 24h 一次性重置链接。
  - **注册与准入 / 注册邀请**：控制是否开放自助注册、自定义关闭注册提示文案、管理邮箱/短信验证开关（需已配置真实发信通道才允许开启），以及生成/延期/撤销 8 位注册邀请口令（最多 20 次）。
  - **管理员账号**（仅 `platform_super` 可写）：新增管理员并复制一次性 `/admin/setup` 链接、调整角色、强制下线或停用。
- **内容与运营 & 系统**
  - **疫苗库**：维护 0–6 岁标准疫苗目录，支持单条新增/编辑及 CSV 批量导入（模板可在导入弹窗下载）。
  - **反馈处理**：查看家长提交的反馈工单，更新状态（待处理/处理中/已解决）、记录内部备注并发送官方回复。
  - **成员邀请 / 操作日志 / 系统设置**：审计家庭成员邀请状态、检索并导出操作日志 CSV（内置 `= + - @` 公式注入防护）、管理当前账号 2FA 及后台通知偏好与停用家庭保留天数。

> **敏感操作复验（`SensitiveActionGuard`）**：停用家庭、重置家庭超管密码、修改数据库/存储配置、清理缓存/孤儿文件、发起和审批运维申请等高风险操作，均需重新输入管理员密码、填写 4–300 字原因并勾选二次确认，所有操作不可篡改地写入 `audit_logs`。

---

## 6. 客户端联调（另一台 PC）

详见 [app/README.md](app/README.md) 与 [AGENTS.md](AGENTS.md)：

```bash
cd app
flutter pub get
flutter run --dart-define=API_BASE_URL=http://<服务端IP或SSH隧道地址>:8080
```

## 7. CI/CD：Release 构建（GitHub Actions + instabox）

[.github/workflows/release-build.yml](.github/workflows/release-build.yml) 在**发布 GitHub Release**（`release: published`）或**手动触发**（`workflow_dispatch`）时执行，任务运行在 instabox 的 GitHub App Runner（`runs-on: instabox-medium`）上：

| 任务 | 产物 | 说明 |
| :--- | :--- | :--- |
| `server-image` | `ghcr.io/hw618/dear-baby-server` | `linux/amd64` + `linux/arm64` 多架构镜像；Release 事件打 `<tag>` 与非预发布 `latest`，手动触发打 `sha-<短哈希>` |
| `android` | `dear-baby-<ref>-android.apk` | Flutter 3.50.1 Release APK；Release 事件自动附加到该 Release，手动触发上传为 workflow artifact |

前置条件：

1. 在 instabox 控制台 **CI → Connect GitHub** 安装 instabox GitHub App 并授权本仓库；否则任务会一直排队。
2. 工作流文件必须位于默认分支 `main`：`workflow_dispatch` 按钮要求文件存在于默认分支；`release` 事件读取被打标签提交中的工作流。
3. GHCR 首次推送后，在包的设置中把 `dear-baby-server` 可见性改为 public（如需匿名拉取）。

可选配置（Settings → Secrets and variables → Actions）：

| 名称 | 类型 | 用途 |
| :--- | :--- | :--- |
| `ANDROID_KEYSTORE_BASE64` | Secret | 正式签名 keystore 的 base64；未设置时回退 debug 签名 |
| `ANDROID_KEYSTORE_PASSWORD` | Secret | keystore 密码 |
| `ANDROID_KEY_ALIAS` | Secret | 密钥别名 |
| `ANDROID_KEY_PASSWORD` | Secret | 密钥密码 |
| `APP_API_BASE_URL` | Variable | 可选，作为 `--dart-define=API_BASE_URL=...` 注入；V1.3 首次启动已有服务器配置向导，通常无需设置 |

生成正式签名 keystore 并写入 Secret（keystore 与 `key.properties` 均已被 `.gitignore` 忽略）：

```bash
keytool -genkeypair -v -keystore release.jks -alias dearbaby \
  -keyalg RSA -keysize 2048 -validity 10000
# macOS: base64 -i release.jks；Linux: base64 -w0 release.jks
base64 -i release.jks | gh secret set ANDROID_KEYSTORE_BASE64
```
