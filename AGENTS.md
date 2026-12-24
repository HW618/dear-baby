# AGENTS.md — 亲亲宝贝（Qinqin Baby / `dear-baby`）工程协作总则

> 本文件面向所有参与 `dear-baby` 开发的 AI Coding Agents 与人类开发者。
> 作用域覆盖 `server/`（Go 服务端）与 `app/`（Flutter 客户端）的全栈研发：不限定开发机器，任意一台机器都可以同时开发服务端与客户端。
> 子目录存在更细粒度的规范：[server/AGENTS.md](server/AGENTS.md) 与 [app/AGENTS.md](app/AGENTS.md)，进入对应目录工作时一并生效。

---

## 1. 锁定技术栈（严禁私自更换）

| 层级 | 选型 | 说明 |
| :--- | :--- | :--- |
| 移动端 App（V1.0） | **Flutter (Dart)** — `app/` | iOS + Android 原生体验；微信小程序延后至后期复用同一 Go API |
| 后端服务 & SSR Web | **Go** — `server/` | 单体二进制，提供 `/api/v1/*` JSON API、Go SSR（`/invite/*` `/join/*` `/reset/*` `/admin/*`）与 `.well-known` |
| 主数据库 | **PostgreSQL 16.2** | `JSONB`、`TEXT[]`、部分唯一索引、组合外键、append-only 审计（**不支持在线切换 DB 类型**） |
| 缓存与即时态 | **Redis 7.2** | 滑动窗口限流、验证码 TTL、Session 版本号即时踢下线、图形验证码 |
| 对象存储 | **S3 兼容 / MinIO** | 宝宝头像（512×512）、反馈截图（≤4 张）、备份元数据（不提供内容预览） |

**架构禁令**：禁止引入 Node.js / Vite / Webpack 前端构建链；管理后台由 Go SSR + HTMX + `embed.FS` 提供页面骨架，所有数据变更走 `/api/v1/admin/*` JSON 接口。

---

## 2. 单一事实来源（SSOT）与权威优先级

当代码、注释、个人记忆与设计文档冲突时，严格按以下优先级裁决，**绝不静默偏离**：

1. **[api/openapi.yaml](api/openapi.yaml)** — HTTP 接口、字段名、类型、枚举、错误码、`operationId` 的唯一契约（当前基线：157 paths / 195 operations / 162 schemas，以 `make validate-openapi` 输出为准）。
2. **[server/migrations/](server/migrations/)** — 数据库表、约束、索引、触发器与种子数据的唯一结构基准（PostgreSQL `000001`–`000019`，SQLite 增量另见 `migrations/sqlite/`）。
3. **[docs/API-SPEC.md](docs/API-SPEC.md)** — `detail_payload` JSONB 契约、原子 SQL 语义、Redis Key 规范、RBAC 权限矩阵与安全边界。
4. **[docs/PRD.md](docs/PRD.md)** — V1.0 移动端 + v3.0 管理后台产品逻辑与交互细节。
5. **[docs/design/README.md](docs/design/README.md)** — 当前版本界面与交互设计的唯一入口；版本设计契约见 [docs/superpowers/specs/](docs/superpowers/specs/)，原型事实源与同步规则见该文件。
6. **[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)** & **[design/prototypes/](design/prototypes/)** — 系统拓扑、目录分层与视觉/交互高保真参考。

---

## 3. 目录所有权与变更边界

仓库按目录划分职责，任意开发机均可同时承担服务端与客户端开发：

| 工作区 | 允许修改范围 | 约束 |
| :--- | :--- | :--- |
| 服务端 | `server/`、`docker-compose.yml`、`Makefile`、`.env.example` | 接口行为变更必须同步契约，见第 4 节 |
| 客户端 | `app/` | 不得单方面变更接口字段定义，契约变更见第 4 节 |
| 共享契约区 | `api/openapi.yaml`、`docs/API-SPEC.md`、`docs/PRD.md`、`scripts/` | 禁止只改实现或只改一端而不更新 `openapi.yaml` |

---

## 4. 契约优先（Contract-First）变更协议

联调质量取决于契约零漂移。任何新增、修改、删除接口或字段，**必须按以下顺序执行**：

1. **先改契约**：修改 `api/openapi.yaml`，确保满足：
   - 唯一且规范的 `operationId`（PascalCase/camelCase 字母数字）；
   - 完整的 `tags`、`summary`、`responses`；
   - 非公开接口必须声明 `401`、`403`；含路径参数必须声明 `404`；写操作（`POST/PUT/PATCH/DELETE`）必须声明 `429`；
   - 冲突/错误响应统一使用 `#/components/schemas/ErrorResponse`（`code` + `message` + 可选 `details`）。
2. **同步规格文档**：若涉及 `care_records.detail_payload`、Redis Key、权限矩阵或并发状态机，同步更新 `docs/API-SPEC.md`。
3. **运行契约校验**：必须执行 `make validate-openapi`（即 `python3 scripts/validate_openapi.py api/openapi.yaml`）并确认退出码为 `0`。
4. **独立提交或明确标注**：契约变更使用 `feat(contract): ...` 或 `fix(api): ...` 提交并推送到远端分支，通知协作者拉取后再实现或重新生成 `app/lib/generated/`。

### 4.5 设计契约与原型同步

界面与交互变更必须遵循「设计契约 → 原型 → App」的顺序，禁止先改原型或 App 再补文档。

1. **唯一入口**：`docs/design/README.md` 定义当前版本的权威链、原型事实源与同步命令。
2. **事实源**：当前 V1.4 原型以外部 OpenDesign 工程 `dear-baby-prototypes/mobile-v14` 为唯一编辑源；仓库 `design/prototypes/mobile-v14/` 是覆盖式交付副本，禁止在副本上直接迭代（详见 [docs/design/README.md](docs/design/README.md)）。
3. **同步**：修改设计文件或原型后，运行 `make design-sync` 覆盖仓库副本，再运行 `make design-check`；两项都必须通过。
4. **契约先行**：Tab 顺序、默认落地页、分段顺序、首页拍照入口等交互约定，先写入 `docs/superpowers/specs/2026-12-10-v1.2-growth-health-archive-design.md` 与 `DESIGN.md`，再实现。
5. **一致性**：设计契约、原型副本、截图与 App 实现应在同一变更单元内保持一致；仅改一端视为未完成。

---

## 5. 不可妥协的跨端业务与工程不变量

以下规则是本系统多端协同、弱网幂等与隐私合规的底线，服务端必须强校验，客户端必须正确消费：

1. **租户隔离绝对化**：`family_id` 永远由服务端从已校验的 JWT 中派生，**绝不信任请求体或 Query 传入的 `family_id`**。
2. **客户端 UUID 幂等**：
   - `care_records.id` 由客户端生成 UUID v4/v7；自定义疫苗使用 `vaccine_records.client_ref`。
   - 同家庭相同 `id` 重传走幂等重放（返回 `200`）；若 `id` 已被其他家庭占用，返回 `409 RECORD_ID_CONFLICT`，且严禁泄露他家任何信息。
3. **5 分钟全家庭防重**：
   - `category IN ('feeding', 'diaper')` 且 `is_backfill = false` 且 `force = false` 时，检测**全家庭**最近 5 分钟内是否存在同大类未删除记录。
   - 命中返回 `409 DUPLICATE_WITHIN_5_MINUTES`（含 `details.previous_record` 与 `details.minutes_ago`）；客户端弹窗确认后携带 `force: true` 重试。
4. **计量单位与时间口径归一化**：
   - **数据库与 API 传输层永远归一化**：液量用整数/数值 **`ml`**，体温用 **`℃`**，时间用 **UTC `TIMESTAMPTZ`**。
   - `oz` 与 `℉` 仅由客户端按本机偏好实时换算展示与回传转换。
   - 按日查询必须传 `tz`（默认 `Asia/Shanghai`）。
   - **跨夜睡眠**：整段睡眠时长 **100% 归属醒来时间（`end_time`）所在的家庭日历日**；`status='in_progress'` 不计入已完成时长。
5. **乐观并发控制（OCC）**：`members`、`babies`、`care_records` 带 `version` 字段；PATCH 请求支持 `If-Match`，版本不一致返回 `412 Precondition Failed`。
6. **增量同步游标**：服务端 `updated_at` 使用 `clock_timestamp()`，同步接口按 `(updated_at, id)` 元组游标分页返回（含 `is_deleted = true` 墓碑记录）。
7. **功能边界隔离（V1.0）**：
   - 皮肤自定义状态（最多 20 字）仅存该条记录 `detail_payload`，**不进入 `family_custom_tags`**；
   - `family_custom_tags` 全家共用、最长 8 字、每家庭最多 20 个、不与预设标签重名（V1.2 活跃 6 个，含已下线「吐奶」保留字）、每条记录最多 3 个标签；
   - `families` 主表不加付费套餐字段；
   - 本地偏好（长辈大字模式、夜间模式、`ml/oz`、`℃/℉`、快捷区排列、点击喂养偏好、横幅 7 天静默）**仅存客户端本机，不同步他人**。

---

## 6. Git 协作与联调规范

### 6.1 Git 分支与提交纪律
- `dev` 为日常集成分支；服务端特性建议使用 `feat/server-<topic>`，客户端特性使用 `feat/app-<topic>`，纯契约使用 `feat/contract-<topic>`，合并回 `dev`。
- **开工前必 `git pull --rebase`**（或同步 `origin/dev`），避免覆盖他人提交。
- 严禁向 `main` / `dev` 强制推送（`git push --force`）；严禁提交 `.env`、`*.pem`、`*.key`、`*.jks`、`*.keystore`、本地数据库数据目录。
- 提交信息遵循 Conventional Commits：`feat(server): ...` / `feat(app): ...` / `feat(contract): ...` / `fix(server): ...` / `docs: ...`。

### 6.2 开发环境事实与联调准备
- **端口冲突规避**：为避免与宿主机已有的 `127.0.0.1:5432` 冲突，`docker-compose.yml` 默认将开发库映射至 **`5433`**（测试迁移脚本使用临时端口 `55432`）。切勿改回 `5432`。
- **服务端监听地址**：`SERVER_ADDR` 默认 `0.0.0.0:8080`，便于局域网、Tailscale 或 SSH 隧道（`ssh -L 8080:127.0.0.1:8080 <host>`）联调。
- **客户端接入方式**：客户端通过 `--dart-define=API_BASE_URL=http://<服务端地址>:8080` 切换环境，禁止在 Dart 代码中硬编码服务器 IP。
- **注册验证开发开关**：依 `PRD.md` v3.0，`registration.email_verify_enabled` 与 `registration.sms_verify_enabled` 默认为 `false`，联调环境无需真实 SMTP/SMS 即可走通建家注册全流程。

### 6.3 联调前冒烟检查清单
服务端开启联调前，必须满足：
1. `make infra-up` 正常（PostgreSQL 16.2 / Redis 7.2 / MinIO 均为 healthy）；
2. `make migrate-up` 成功执行且包含 `000002_seed_defaults.up.sql` 种子数据；
3. `make check-all` 全部通过；
4. `curl -sf http://127.0.0.1:8080/healthz` 返回 `{"status":"ok",...}`；
5. `GET /api/v1/public/registration-policy` 返回合法 JSON（在实现后）。

---

## 7. 质量门禁（Evidence Before Completion）

Agent 在声明任何任务完成前，**必须实际运行对应命令并观察到真实通过输出**；未运行或失败的检查不得宣称通过：

| 变更范围 | 必跑验证命令 |
| :--- | :--- |
| 修改 `api/openapi.yaml` | `make validate-openapi` |
| 修改 `server/migrations/` 或数据库逻辑 | `make test-migrations`（需 Docker，完整跑通 28 组约束探针 + 回滚重放） |
| 修改 `server/` Go 代码 | `make server-vet && make server-test && make server-build` |
| 修改 `app/` Flutter 代码 | `cd app && flutter analyze && flutter test` |
| 修改 `design/prototypes/` 或设计契约 | `make design-sync && make design-check` |
| 涉及契约或跨模块收尾 | `make check-all` |

---

## 8. Agent 行为准则（反幻觉与最小变更）

1. **先读契约与迁移，再写代码**：实现任何接口前，先精读 `api/openapi.yaml` 对应路径与 `docs/API-SPEC.md` 对应章节，严禁凭猜测编造字段名或状态码。
2. **禁止隐式降级测试**：不得通过删除测试断言、跳过迁移探针或放宽 OpenAPI 校验规则来“让检查通过”。
3. **增量、可审查变更**：每次只解决当前明确的任务范围，不顺手重构无关模块；保持函数短小、错误显式处理、敏感凭据零日志输出。
4. **明确汇报事实**：最终回复中仅陈述已读取的文件路径、已验证的符号和**修改后实际运行通过**的命令输出；如某项检查因当前机器缺少工具（如本机无 Flutter SDK）未运行，必须如实说明。
