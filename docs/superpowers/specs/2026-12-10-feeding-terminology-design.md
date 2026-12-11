# P0「喂奶 → 喂养」全端统一设计

- 状态：已批准（实施中）
- 日期：2026-12-10
- 分支：`feat/contract-feeding-terminology`
- 范围：`app/`、`server/`（含 SSR 与迁移测试脚本）、`api/openapi.yaml`、`docs/`、`design/prototypes/`、根目录与子目录 `AGENTS.md`
- 非范围：API 字段与枚举、数据库结构、内部标识符、图标与交互

---

## 1. 背景与目标

v1.0.0 收尾阶段要求全端术语统一：所有面向用户与文档的「喂奶」统一为「喂养」。
当前仓库共 84 处「喂奶」，分布于 App、Go SSR 默认文案、OpenAPI 描述、PRD/UX 文档、设计原型与数据库种子数据。

目标是消除同一动作在不同端出现两种叫法，同时保持契约、数据与代码标识符零漂移：

- 不改 `care_records.category = 'feeding'`；
- 不改 `feed`/`breast`/`bottle`/`formula` 等内部枚举与标识；
- 不改类名、函数名、测试名；
- 不改数据库表结构。

---

## 2. 改动设计

### 2.1 运行时 UI

| 区域 | 文件 | 说明 |
| :--- | :--- | :--- |
| 快捷区 | `app/lib/core/quick_actions.dart` | `喂奶` 动作标签改为 `喂养` |
| 首页 | `app/lib/features/home/home_page.dart` | 状态卡「距上次喂奶 / 该日最后一次喂奶」→「喂养」 |
| 上次记录抽屉 | `app/lib/features/care/record_utils.dart` | 标题、空态、按钮提示与注释统一 |
| 记录偏好 | `app/lib/features/family/settings_page.dart` | 「点击喂奶按钮后」→「点击喂养按钮后」 |
| 登录页 | `app/lib/features/auth/login_page.dart` | 品牌副文案统一 |
| 尿布提示 | `app/lib/features/care/diaper_sheet.dart` | 深黄尿色提示统一 |
| 就医导出 | `app/lib/features/family/export_page.dart`、`visit_report_builder.dart` | 「最近一次喂奶」→「最近一次喂养」 |
| 测试 | `app/test/fixes_test.dart` | 同步断言文案 |

服务端 SSR 与默认文案：

- `server/internal/web/templates/home.html`
- `server/internal/web/templates/invite.html`
- `server/internal/web/handlers.go`（`defaultSiteSettings`）
- `server/internal/repo/admin_ops_repo.go`（`GetSitePublicSettings` 回退值）

### 2.2 契约与文档

- `api/openapi.yaml`：`getBabiesBabyIdHomeSummary` 的 `description`。
- `docs/PRD.md`：全部产品文案与历史变更记录。
- `docs/MOBILE-UX-REFINEMENT-SUGGESTIONS.md`。
- `AGENTS.md`、`app/AGENTS.md`：本地偏好术语。
- `design/prototypes/README.md`、`design/prototypes/index.html`、`site/index.html`、`mobile/index.html`、`admin/index.html`。

### 2.3 数据库种子文案

已有迁移禁止直接修改，新增数据迁移：

- `server/migrations/000010_feeding_terminology.up.sql`
- `server/migrations/000010_feeding_terminology.down.sql`

更新对象与保护条件：

1. `platform_settings.site.hero_subtitle`：仅当当前 JSONB 值仍等于旧默认文案时更新，避免覆盖后台自定义。
2. `vaccine_catalog.code = 'rotavirus'` 的 `note`：仅当当前值仍等于旧默认文案时更新。

同步更新 `server/tests/run_migration_tests.sh` 的全新库应用、回滚与重放清单。

### 2.4 语音识别输入

`server/internal/service/voice_service.go` 的食物/奶量识别分支：

- 保留既有「喂奶」关键词，保证既有口述习惯不失效；
- 新增「喂养」关键词；
- 不改变识别结果、`detail_payload` 字段与展示摘要。

### 2.5 明确不改

- OpenAPI 字段名、枚举值与状态码；
- `QuickAction('feed', ...)` 等内部 id；
- 数据库 schema、索引、触发器与审计；
- 后端聚合、统计与同步逻辑；
- UI 布局、颜色、图标与交互。

---

## 3. 验收标准

1. 运行时 UI、SSR、OpenAPI 描述、PRD/原型与种子迁移中不再存在面向用户的「喂奶」。
2. `rg '喂奶'` 的剩余命中仅限：语音输入别名、迁移中的旧值比较/回滚文本、本规格与计划文档。
3. `make validate-openapi` 退出码 `0`。
4. `make test-migrations` 通过（含新增迁移的全新应用、回滚与重放）。
5. `make server-vet && make server-test && make server-build` 通过。
6. 本机 `~/flutter/bin/flutter`（Flutter 3.50.1）可用，`cd app && ~/flutter/bin/flutter analyze && ~/flutter/bin/flutter test` 均已执行通过；App 测试断言已同步修改。

---

## 4. 风险与缓解

| 风险 | 缓解 |
| :--- | :--- |
| 批量替换误伤内部标识符 | 仅替换中文字面量「喂奶」，白名单文件逐 diff 审查 |
| 覆盖后台已自定义的站点文案/疫苗备注 | 迁移使用 `WHERE 当前值 = 旧默认值` 条件更新 |
| 语音用户仍说「喂奶」 | 保留旧关键词并新增「喂养」 |
| App 本机验证 | 使用 `~/flutter/bin/flutter`（不在 PATH）执行 analyze/test，避免仅凭 PATH 误判工具缺失 |
