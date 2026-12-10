# P0「喂奶 → 喂养」全端统一实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 按 `docs/superpowers/specs/2026-12-10-feeding-terminology-design.md` 将全端用户可见与文档术语「喂奶」统一为「喂养」，并通过契约、迁移与服务端检查。

**Architecture:** 仅做中文字面量替换与一条数据迁移；不动 API 枚举、内部标识符和数据库结构。

**Tech Stack:** Flutter（`app/`）、Go（`server/`）、PostgreSQL 16.2、OpenAPI 3。

---

## 任务 0：基线确认

**Files:** 无

- [ ] **Step 1: 确认分支与工作区**

Run: `git branch --show-current && git status --short`
Expected: `feat/contract-feeding-terminology`，工作区仅含本规格/计划文档。

- [ ] **Step 2: 记录运行时文案基线**

Run: `rg -n '喂奶' app server api docs design AGENTS.md`
Expected: 84 处命中，作为替换前基线。

---

## 任务 1：App 运行时文案与测试

**Files:**
- Modify: `app/lib/core/quick_actions.dart`
- Modify: `app/lib/features/home/home_page.dart`
- Modify: `app/lib/features/care/record_utils.dart`
- Modify: `app/lib/features/family/settings_page.dart`
- Modify: `app/lib/features/auth/login_page.dart`
- Modify: `app/lib/features/care/diaper_sheet.dart`
- Modify: `app/lib/features/family/export_page.dart`
- Modify: `app/lib/features/family/visit_report_builder.dart`
- Modify: `app/test/fixes_test.dart`

- [ ] **Step 1: 替换上述文件中的「喂奶」为用户展示的「喂养」**
- [ ] **Step 2: 同步更新 `fixes_test.dart` 的两处断言**
- [ ] **Step 3: 静态确认该批文件无「喂奶」残留**

Run: `rg -n '喂奶' app/lib app/test`
Expected: 无输出。

---

## 任务 2：Go SSR 与默认文案

**Files:**
- Modify: `server/internal/web/templates/home.html`
- Modify: `server/internal/web/templates/invite.html`
- Modify: `server/internal/web/handlers.go`
- Modify: `server/internal/repo/admin_ops_repo.go`

- [ ] **Step 1: 替换模板与默认文案中的「喂奶」**
- [ ] **Step 2: 运行 `gofmt` 与编译检查**

Run: `cd server && gofmt -w internal/web/handlers.go internal/repo/admin_ops_repo.go && go build ./...`
Expected: 退出码 `0`。

---

## 任务 3：OpenAPI、文档与原型

**Files:**
- Modify: `api/openapi.yaml`
- Modify: `docs/PRD.md`
- Modify: `docs/MOBILE-UX-REFINEMENT-SUGGESTIONS.md`
- Modify: `AGENTS.md`
- Modify: `app/AGENTS.md`
- Modify: `design/prototypes/README.md`
- Modify: `design/prototypes/index.html`
- Modify: `design/prototypes/site/index.html`
- Modify: `design/prototypes/mobile/index.html`
- Modify: `design/prototypes/admin/index.html`

- [ ] **Step 1: 替换全部文档与原型中的「喂奶」**
- [ ] **Step 2: 校验契约**

Run: `make validate-openapi`
Expected: 校验通过，退出码 `0`。

---

## 任务 4：数据迁移与迁移测试脚本

**Files:**
- Create: `server/migrations/000010_feeding_terminology.up.sql`
- Create: `server/migrations/000010_feeding_terminology.down.sql`
- Modify: `server/tests/run_migration_tests.sh`

- [ ] **Step 1: 编写条件更新迁移（只覆盖仍为旧默认值的行）**
- [ ] **Step 2: 编写可逆 down 迁移**
- [ ] **Step 3: 将 `000010` 加入全新应用、回滚与重放清单**
- [ ] **Step 4: 运行迁移测试**

Run: `make test-migrations`
Expected: `all migration tests passed`。

---

## 任务 5：语音识别别名

**Files:**
- Modify: `server/internal/service/voice_service.go`

- [ ] **Step 1: 在喂养分支新增「喂养」关键词，保留「喂奶」**
- [ ] **Step 2: 运行服务端测试**

Run: `make server-vet && make server-test`
Expected: 全部通过。

---

## 任务 6：总体验收与提交

- [ ] **Step 1: 残留审计**

Run: `rg -n '喂奶' app server api docs design AGENTS.md`
Expected: 仅语音别名、`000010` 迁移中的旧值比较/回滚文本、规格与计划文档。

- [ ] **Step 2: 服务端完整门禁**

Run: `make server-vet && make server-test && make server-build`
Expected: 全部通过。

- [ ] **Step 3: 契约与迁移门禁**

Run: `make validate-openapi && make test-migrations`
Expected: 全部通过。

- [x] **Step 4: 运行 Flutter 门禁**

Run: `cd app && ~/flutter/bin/flutter analyze && ~/flutter/bin/flutter test`
Expected: 均通过。本机 Flutter 位于 `~/flutter/bin`（不在 PATH），不可仅用 `command -v flutter` 判断工具缺失。

- [ ] **Step 5: 提交**

Run: `git add ... && git commit -m "feat(contract): unify feeding terminology across app and server"`
Expected: 提交成功，工作区干净。
