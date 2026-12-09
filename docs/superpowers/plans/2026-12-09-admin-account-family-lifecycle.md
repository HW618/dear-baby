# 管理后台账号生命周期、家庭删除与初始超管重构实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 按 `docs/superpowers/specs/2026-12-09-admin-account-family-lifecycle-design.md` 实现唯一超管、账号自助与重置、无历史硬删、家庭两阶段删除、初始超管强制改密与 break-glass 恢复。

**Architecture:** 先改契约与迁移，再改认证/权限核心，随后补账号与家庭接口，最后接后台 UI 与测试。权限判断收敛到 `domain/permissions.go`；管理员 Access Token 增加 `scope`，密码未改/2FA 未绑定时后端强制限制可访问接口。

**Tech Stack:** Go（`net/http`、pgx v5、Redis）、PostgreSQL 16.2、Go SSR + 原生 JS（`server/internal/web`）。

---

## 任务 0：基线确认

**Files:** 无

- [ ] **Step 1: 确认工作区状态**

Run: `git status --short`
Expected: 看到当前未提交改动；不要覆盖无关文件。

- [ ] **Step 2: 跑一次现有服务端测试，记录基线**

Run: `make server-vet && make server-test`
Expected: 通过，或记录当前已存在的失败；后续不得把既有失败算作本次引入。

---

## 任务 1：更新 OpenAPI 契约

**Files:**
- Modify: `api/openapi.yaml`
- Test: `make validate-openapi`

- [ ] **Step 1: 在 `AdminAuth` 路径区新增改密接口**

在 `/api/v1/admin/auth/logout` 后加入：

```yaml
  /api/v1/admin/auth/change-password:
    post:
      operationId: postAdminAuthChangePassword
      tags: [AdminAuth]
      summary: 修改当前管理员密码
      security:
        - AdminBearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [current_password, new_password]
              properties:
                current_password: { type: string, minLength: 6 }
                new_password: { type: string, minLength: 12, maxLength: 64 }
      responses:
        "200":
          description: 密码已修改，需要重新登录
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
        "429":
          $ref: "#/components/responses/TooManyRequests"
```

- [ ] **Step 2: 新增 `/api/v1/admin/me`**

在 `AdminAuth` 路径区的 login 之前加入：

```yaml
  /api/v1/admin/me:
    get:
      operationId: getAdminMe
      tags: [AdminAuth]
      summary: 获取当前管理员资料
      security:
        - AdminBearerAuth: []
      responses:
        "200":
          description: 当前管理员资料
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AdminUserItem"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
    patch:
      operationId: patchAdminMe
      tags: [AdminAuth]
      summary: 修改当前管理员姓名或登录邮箱
      security:
        - AdminBearerAuth: []
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UpdateAdminMeRequest"
      responses:
        "200":
          description: 资料已更新；修改邮箱后需要重新登录
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AdminUserItem"
        "400":
          $ref: "#/components/responses/BadRequest"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
        "409":
          $ref: "#/components/responses/Conflict"
        "429":
          $ref: "#/components/responses/TooManyRequests"
```

- [ ] **Step 3: 修改创建管理员与角色接口**

在 `POST /api/v1/admin/admins` 的 `role` 枚举中删除 `platform_super`：

```yaml
                role: { type: string, enum: [ops, support] }
```

并在 `responses` 增加：

```yaml
        "409":
          description: 已存在 active 平台超级管理员
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
```

在 `PATCH /api/v1/admin/admins/{adminId}/role` 的 `role` 枚举中删除 `platform_super`，并同样增加 `409`。

- [ ] **Step 4: 新增账号生命周期接口**

在 `AdminAdmins` 区加入：

```yaml
  /api/v1/admin/admins/{adminId}:
    delete:
      operationId: deleteAdminAdminsAdminId
      tags: [AdminAdmins]
      summary: 删除无业务历史的管理员账号
      security:
        - AdminBearerAuth: []
      parameters:
        - name: adminId
          in: path
          required: true
          schema: { type: string, format: uuid }
      responses:
        "204":
          description: 已删除
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
        "404":
          $ref: "#/components/responses/NotFound"
        "409":
          description: 该管理员存在邀请、重置或审批历史，不能硬删
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/ErrorResponse"
        "429":
          $ref: "#/components/responses/TooManyRequests"

  /api/v1/admin/admins/{adminId}/password-reset-link:
    post:
      operationId: postAdminAdminsAdminIdPasswordResetLink
      tags: [AdminAdmins]
      summary: 重新生成管理员初始化链接（旧链接立即失效）
      security:
        - AdminBearerAuth: []
      parameters:
        - name: adminId
          in: path
          required: true
          schema: { type: string, format: uuid }
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/AdminReauthRequest"
      responses:
        "200":
          description: 新的一次性初始化链接
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/AdminCreateResult"
        "400":
          $ref: "#/components/responses/BadRequest"
        "401":
          $ref: "#/components/responses/Unauthorized"
        "403":
          $ref: "#/components/responses/Forbidden"
        "404":
          $ref: "#/components/responses/NotFound"
        "429":
          $ref: "#/components/responses/TooManyRequests"

  /api/v1/admin/admins/{adminId}/transfer-super:
    post:
      operationId: postAdminAdminsAdminIdTransferSuper
      tags: [AdminAdmins]
      summary: 将平台超级管理员转让给目标管理员
      security:
        - AdminBearerAuth: []
      parameters:
        - name: adminId
          in: path
          required: true
          schema: { type: string, format: uuid }
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/AdminReauthRequest"
      responses:
        "200":
          description: 转让完成，双方需要重新登录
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
          $ref: "#/components/responses/NotFound"
        "409":
          $ref: "#/components/responses/Conflict"
        "429":
          $ref: "#/components/responses/TooManyRequests"
```

- [ ] **Step 5: 新增家庭紧急硬删接口**

在 `AdminFamilies` 区加入：

```yaml
  /api/v1/admin/families/{familyCode}/purge:
    post:
      operationId: postAdminFamiliesFamilyCodePurge
      tags: [AdminFamilies]
      summary: 紧急硬删除家庭及其全部业务数据（仅平台超级管理员）
      security:
        - AdminBearerAuth: []
      parameters:
        - $ref: "#/components/parameters/FamilyCodePath"
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/FamilyPurgeRequest"
      responses:
        "200":
          description: 已硬删除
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
          $ref: "#/components/responses/NotFound"
        "429":
          $ref: "#/components/responses/TooManyRequests"
```

- [ ] **Step 6: 扩展 schema**

在 `AdminUserItem` 中增加：

```yaml
        must_change_password: { type: boolean }
        password_updated_at: { type: string, format: date-time, nullable: true }
        has_business_history: { type: boolean }
        can_delete: { type: boolean }
```

并新增：

```yaml
    UpdateAdminMeRequest:
      type: object
      properties:
        name: { type: string, minLength: 1, maxLength: 20 }
        email: { type: string, format: email }
        current_password: { type: string, minLength: 6 }
      description: 修改邮箱时必须提供 current_password；姓名可单独修改。

    AdminReauthRequest:
      type: object
      required: [admin_password, reason, ack]
      properties:
        admin_password: { type: string, minLength: 6 }
        reason: { type: string, minLength: 4, maxLength: 300 }
        ack: { type: boolean, enum: [true] }

    FamilyPurgeRequest:
      type: object
      required: [confirm_family_code, admin_password, reason, ack]
      properties:
        confirm_family_code: { type: string, minLength: 6, maxLength: 20 }
        admin_password: { type: string, minLength: 6 }
        reason:
          type: string
          enum: [user_request, test_data, spam, security, other]
        reason_detail: { type: string, maxLength: 200 }
        ack: { type: boolean, enum: [true] }
```

- [ ] **Step 7: 校验契约**

Run: `make validate-openapi`
Expected: `OK` 或脚本输出通过，退出码 `0`。

- [ ] **Step 8: 提交契约变更**

```bash
git add api/openapi.yaml
git commit -m "feat(contract): add admin lifecycle and family purge endpoints"
```

---

## 任务 2：迁移与约束测试

**Files:**
- Create: `server/migrations/000009_admin_account_lifecycle.up.sql`
- Create: `server/migrations/000009_admin_account_lifecycle.down.sql`
- Modify: `server/tests/run_migration_tests.sh`
- Modify: `server/tests/migrations/constraints_test.sql`

- [ ] **Step 1: 写 up 迁移**

`server/migrations/000009_admin_account_lifecycle.up.sql`：

```sql
BEGIN;

ALTER TABLE admin_users
    ADD COLUMN IF NOT EXISTS must_change_password BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS password_updated_at  TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS disabled_reason      VARCHAR(200);

CREATE UNIQUE INDEX IF NOT EXISTS uq_admin_users_single_active_super
    ON admin_users (role)
    WHERE role = 'platform_super' AND status = 'active';

COMMIT;
```

- [ ] **Step 2: 写 down 迁移**

`server/migrations/000009_admin_account_lifecycle.down.sql`：

```sql
BEGIN;

DROP INDEX IF EXISTS uq_admin_users_single_active_super;

ALTER TABLE admin_users
    DROP COLUMN IF EXISTS disabled_reason,
    DROP COLUMN IF EXISTS password_updated_at,
    DROP COLUMN IF EXISTS must_change_password;

COMMIT;
```

- [ ] **Step 3: 把 000009 加入迁移测试脚本**

在 `server/tests/run_migration_tests.sh` 的两处 apply 列表末尾加入 `000009_admin_account_lifecycle.up.sql`，在回滚列表最前面加入 `000009_admin_account_lifecycle.down.sql`，并在重新 apply 列表末尾加入 000009。

- [ ] **Step 4: 增加约束探针**

在 `server/tests/migrations/constraints_test.sql` 末尾加入：

```sql
\echo 'T42 admin account lifecycle (000009): columns and single active super'
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name='admin_users' AND column_name='must_change_password') THEN
    RAISE EXCEPTION 'FAILED: must_change_password column missing';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name='admin_users' AND column_name='password_updated_at') THEN
    RAISE EXCEPTION 'FAILED: password_updated_at column missing';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_name='admin_users' AND column_name='disabled_reason') THEN
    RAISE EXCEPTION 'FAILED: disabled_reason column missing';
  END IF;

  BEGIN
    INSERT INTO admin_users (name,email,role,password_hash)
    VALUES ('Second Super','second_super_t42@example.com','platform_super','x');
    RAISE EXCEPTION 'FAILED: second active platform_super accepted';
  EXCEPTION WHEN unique_violation THEN
    RAISE NOTICE 'PASS rejected second active platform_super';
  END;

  UPDATE admin_users SET status='disabled' WHERE email='admin@example.com';

  INSERT INTO admin_users (name,email,role,password_hash)
  VALUES ('Replacement Super','replacement_t42@example.com','platform_super','x');
  RAISE NOTICE 'PASS allowed new active super after old disabled';

  BEGIN
    UPDATE admin_users SET status='active' WHERE email='admin@example.com';
    RAISE EXCEPTION 'FAILED: re-enabled second active super accepted';
  EXCEPTION WHEN unique_violation THEN
    RAISE NOTICE 'PASS rejected re-enabling second active super';
  END;
END $$;
```

- [ ] **Step 5: 运行迁移测试**

Run: `make test-migrations`
Expected: 输出 `constraint tests passed` 且 `all migration tests passed`。

- [ ] **Step 6: 提交迁移**

```bash
git add server/migrations/000009_admin_account_lifecycle.up.sql \
        server/migrations/000009_admin_account_lifecycle.down.sql \
        server/tests/run_migration_tests.sh server/tests/migrations/constraints_test.sql
git commit -m "feat(server): add admin account lifecycle migration"
```

---

## 任务 3：权限码、常量、模型与密码策略

**Files:**
- Create: `server/internal/domain/permissions.go`
- Create: `server/internal/domain/admin_password.go`
- Modify: `server/internal/domain/constants.go`
- Modify: `server/internal/domain/models.go`
- Test: `server/internal/domain/domain_test.go`

- [ ] **Step 1: 定义权限码**

`server/internal/domain/permissions.go`：

```go
package domain

const (
	PermDashboardRead            = "dashboard.read"
	PermFamilyRead               = "family.read"
	PermFamilyStatusWrite        = "family.status.write"
	PermFamilyExport             = "family.export"
	PermFamilyResetSuperPassword = "family.reset_super_password"
	PermFamilyPurge              = "family.purge"
	PermFeedbackRead             = "feedback.read"
	PermFeedbackWrite            = "feedback.write"
	PermRegistrationRead         = "registration.read"
	PermRegistrationWrite        = "registration.write"
	PermVaccineRead              = "vaccine.read"
	PermVaccineWrite             = "vaccine.write"
	PermInfraRead                = "infra.read"
	PermInfraWrite               = "infra.write"
	PermSettingsRead             = "settings.read"
	PermSettingsWrite            = "settings.write"
	PermAdminRead                = "admin.read"
	PermAdminWrite               = "admin.write"
	PermAdminResetPassword       = "admin.reset_password"
	PermAdminTransferSuper       = "admin.transfer_super"
	PermOpsApprove               = "ops.approve"
	PermAuditRead                = "audit.read"
	PermAuditExport              = "audit.export"
)

var rolePermissions = map[string]map[string]bool{
	AdminRolePlatformSuper: {
		PermDashboardRead: true, PermFamilyRead: true, PermFamilyStatusWrite: true,
		PermFamilyExport: true, PermFamilyResetSuperPassword: true, PermFamilyPurge: true,
		PermFeedbackRead: true, PermFeedbackWrite: true, PermRegistrationRead: true,
		PermRegistrationWrite: true, PermVaccineRead: true, PermVaccineWrite: true,
		PermInfraRead: true, PermInfraWrite: true, PermSettingsRead: true,
		PermSettingsWrite: true, PermAdminRead: true, PermAdminWrite: true,
		PermAdminResetPassword: true, PermAdminTransferSuper: true, PermOpsApprove: true,
		PermAuditRead: true, PermAuditExport: true,
	},
	AdminRoleOps: {
		PermDashboardRead: true, PermFamilyRead: true, PermFamilyStatusWrite: true,
		PermFamilyExport: true, PermFeedbackRead: true, PermRegistrationRead: true,
		PermRegistrationWrite: true, PermVaccineRead: true, PermVaccineWrite: true,
		PermInfraRead: true, PermInfraWrite: true, PermSettingsRead: true,
		PermSettingsWrite: true, PermAdminRead: true, PermOpsApprove: true,
		PermAuditRead: true, PermAuditExport: true,
	},
	AdminRoleSupport: {
		PermDashboardRead: true, PermFamilyRead: true, PermFamilyStatusWrite: true,
		PermFamilyExport: true, PermFamilyResetSuperPassword: true,
		PermFeedbackRead: true, PermFeedbackWrite: true, PermRegistrationRead: true,
		PermVaccineRead: true, PermInfraRead: true, PermSettingsRead: true,
		PermAuditRead: true,
	},
}

func HasPermission(role, permission string) bool {
	perms, ok := rolePermissions[role]
	if !ok {
		return false
	}
	return perms[permission]
}
```

- [ ] **Step 2: 增加错误码与 scope 常量**

在 `server/internal/domain/constants.go` 的错误码区加入：

```go
	ErrCodeMustChangePassword        = "MUST_CHANGE_PASSWORD"
	ErrCodeTwoFASetupRequired        = "TWO_FA_SETUP_REQUIRED"
	ErrCodeSuperAdminExists          = "SUPER_ADMIN_EXISTS"
	ErrCodeLastSuperAdminProtected   = "LAST_SUPER_ADMIN_PROTECTED"
	ErrCodeAdminHasBusinessHistory   = "ADMIN_HAS_BUSINESS_HISTORY"
	ErrCodeFamilyPurgeConfirmMissing = "FAMILY_PURGE_CONFIRMATION_REQUIRED"
```

并加入：

```go
const (
	AdminScopeFull           = "full"
	AdminScopePasswordChange = "password_change"
	AdminScopeTwoFASetup     = "twofa_setup"
)
```

- [ ] **Step 3: 扩展模型**

在 `server/internal/domain/models.go` 的 `AdminUserItem` 中增加：

```go
	MustChangePassword  bool       `json:"must_change_password"`
	PasswordUpdatedAt   *time.Time `json:"password_updated_at"`
	HasBusinessHistory  bool       `json:"has_business_history"`
	CanDelete           bool       `json:"can_delete"`
```

在 `AdminPrincipal` 中增加：

```go
	Scope string
```

新增请求模型：

```go
type UpdateAdminMeRequest struct {
	Name            *string `json:"name"`
	Email           *string `json:"email"`
	CurrentPassword string  `json:"current_password"`
}

type AdminReauthRequest struct {
	AdminPassword string `json:"admin_password"`
	Reason        string `json:"reason"`
	Ack           bool   `json:"ack"`
}

type FamilyPurgeRequest struct {
	ConfirmFamilyCode string `json:"confirm_family_code"`
	AdminPassword     string `json:"admin_password"`
	Reason            string `json:"reason"`
	ReasonDetail      string `json:"reason_detail"`
	Ack               bool   `json:"ack"`
}
```

- [ ] **Step 4: 密码策略**

`server/internal/domain/admin_password.go`：

```go
package domain

import (
	"strings"
	"unicode/utf8"
)

var commonAdminPasswords = map[string]struct{}{
	"password1234": {}, "123456789012": {}, "qwerty123456": {},
	"admin1234567": {}, "dearbaby2026": {}, "qinqinbaby2026": {},
	"111111111111": {}, "000000000000": {}, "abc123456789": {},
}

func ValidateAdminPassword(password, email string) error {
	n := utf8.RuneCountInString(password)
	if n < 12 || n > 64 {
		return ErrValidation("管理员密码长度需在 12–64 个字符之间")
	}
	lower := strings.ToLower(password)
	if _, bad := commonAdminPasswords[lower]; bad {
		return ErrValidation("密码过于常见，请更换")
	}
	local := strings.ToLower(strings.SplitN(strings.TrimSpace(email), "@", 2)[0])
	if local != "" && strings.Contains(lower, local) {
		return ErrValidation("密码不能包含邮箱账号名")
	}
	return nil
}
```

- [ ] **Step 5: 单元测试**

在 `server/internal/domain/domain_test.go` 追加：

```go
func TestHasPermission(t *testing.T) {
	if !HasPermission(AdminRolePlatformSuper, PermFamilyPurge) {
		t.Fatal("platform_super should have family.purge")
	}
	if HasPermission(AdminRoleOps, PermFamilyPurge) {
		t.Fatal("ops must not have family.purge")
	}
	if !HasPermission(AdminRoleOps, PermOpsApprove) {
		t.Fatal("ops should have ops.approve")
	}
	if HasPermission(AdminRoleSupport, PermOpsApprove) {
		t.Fatal("support must not have ops.approve")
	}
}

func TestValidateAdminPassword(t *testing.T) {
	if err := ValidateAdminPassword("short", "a@example.com"); err == nil {
		t.Fatal("expected short password rejection")
	}
	if err := ValidateAdminPassword("dearbaby2026", "a@example.com"); err == nil {
		t.Fatal("expected common password rejection")
	}
	if err := ValidateAdminPassword("AliceStrongPass!2026", "alice@example.com"); err == nil {
		t.Fatal("expected email-derived password rejection")
	}
	if err := ValidateAdminPassword("V7!kQ2#pL9@xN4", "a@example.com"); err != nil {
		t.Fatalf("expected strong password accepted, got %v", err)
	}
}
```

- [ ] **Step 6: 运行 domain 测试**

Run: `cd server && go test ./internal/domain/...`
Expected: PASS。

- [ ] **Step 7: 提交**

```bash
git add server/internal/domain/permissions.go server/internal/domain/admin_password.go \
        server/internal/domain/constants.go server/internal/domain/models.go \
        server/internal/domain/domain_test.go
git commit -m "feat(server): add admin permissions, scopes and password policy"
```

---

## 任务 4：扩展管理员仓储读取字段

**Files:**
- Modify: `server/internal/repo/admin_auth_repo.go`
- Test: `cd server && go test ./internal/repo/...`

- [ ] **Step 1: 扩展 `AdminRecord`**

```go
type AdminRecord struct {
	Item             domain.AdminUserItem
	PasswordHash     string
	TwoFASecretEnc   *string
	ForceTwoFASetup  bool
	TokenVersion     int64
	MustChangePassword bool
}
```

- [ ] **Step 2: 所有查询补字段**

在 `FindAdminByEmail`、`FindAdminByID`、`RotateAdminRefreshToken`、`CompleteAdminSetup` 的 `SELECT` / `RETURNING` 中加入：

```sql
must_change_password, password_updated_at
```

并为 `rec.Item.MustChangePassword`、`rec.Item.PasswordUpdatedAt`、`rec.MustChangePassword` 增加 `Scan` 参数（`FindAdminByEmail/ID/Rotate`）。`CompleteAdminSetup` 的 `RETURNING` 也加入这两列。

- [ ] **Step 3: 编译检查**

Run: `cd server && go build ./...`
Expected: 编译通过。

- [ ] **Step 4: 提交**

```bash
git add server/internal/repo/admin_auth_repo.go
git commit -m "feat(server): expose admin must-change-password fields"
```

---

## 任务 5：JWT scope

**Files:**
- Modify: `server/internal/service/jwt.go`
- Test: `server/internal/domain/domain_test.go` 或新增 `server/internal/service/jwt_test.go`

- [ ] **Step 1: 扩展 claims**

```go
type adminClaims struct {
	...
	TwoFASetupRequired bool   `json:"twofa_req,omitempty"`
	Scope              string `json:"scope,omitempty"`
	...
}
```

`SignAdminAccess`：

```go
scope := p.Scope
if scope == "" {
	scope = domain.AdminScopeFull
}
claims := adminClaims{
	...
	Scope: scope,
}
```

`ParseAdminAccess` 返回 `Scope: c.Scope`。

- [ ] **Step 2: 单元测试**

```go
func TestAdminJWTScopeRoundTrip(t *testing.T) {
	svc := NewJWTService(config.Config{JWTAdminSecret: "test-secret", JWTAccessTTL: time.Hour})
	tok, err := svc.SignAdminAccess(domain.AdminPrincipal{
		AdminID: "a1", Email: "a@example.com", Name: "A",
		Role: domain.AdminRolePlatformSuper, TokenVersion: 1,
		Scope: domain.AdminScopePasswordChange,
	}, time.Now())
	if err != nil { t.Fatal(err) }
	p, err := svc.ParseAdminAccess(tok)
	if err != nil { t.Fatal(err) }
	if p.Scope != domain.AdminScopePasswordChange {
		t.Fatalf("scope = %q", p.Scope)
	}
}
```

- [ ] **Step 3: 运行**

Run: `cd server && go test ./internal/service/ -run TestAdminJWTScopeRoundTrip -v`
Expected: PASS。

---

## 任务 6：登录/刷新响应与 scope 中间件

**Files:**
- Modify: `server/internal/service/admin_auth_service.go`
- Modify: `server/internal/api/middleware.go`
- Modify: `server/internal/domain/models.go`（如未加 `Scope`）
- Test: `server/tests/security_and_bugfix_test.go`（现有 forced 2FA 用例）

- [ ] **Step 1: 计算 scope**

在 `AdminAuthService` 增加：

```go
func adminScope(rec repo.AdminRecord) string {
	if rec.MustChangePassword {
		return domain.AdminScopePasswordChange
	}
	if rec.ForceTwoFASetup && !rec.Item.TwoFAEnabled {
		return domain.AdminScopeTwoFASetup
	}
	return domain.AdminScopeFull
}
```

`buildAdminAuthResponse` 与 `Refresh` 的 `SignAdminAccess` 都使用 `Scope: adminScope(rec)`。

- [ ] **Step 2: 改 `VerifyAdminTokenActive`**

签名改为：

```go
func (s *AdminAuthService) VerifyAdminTokenActive(ctx context.Context, p domain.AdminPrincipal) (string, error)
```

逻辑：

```go
if !p.TwoFASetupRequired && !p.MustChangePassword {
	cachedVer, ok, err := s.redis.GetAdminTokenVersion(ctx, p.AdminID)
	if err == nil && ok {
		if cachedVer != p.TokenVersion {
			return "", domain.ErrUnauthorized("管理员登录状态已失效")
		}
		return domain.AdminScopeFull, nil
	}
}
dbVer, status, role, twoFAEnabled, forceTwoFA, mustChange, err := s.adminAuthRepo.GetAdminRuntimeStatus(ctx, p.AdminID)
if err != nil || status != domain.AdminStatusActive {
	return "", domain.ErrUnauthorized("管理员凭证无效或已停用")
}
_ = s.redis.SetAdminTokenVersion(ctx, p.AdminID, dbVer, s.cfg.JWTAccessTTL)
if dbVer != p.TokenVersion {
	return "", domain.ErrUnauthorized("管理员登录状态已失效")
}
if mustChange {
	return domain.AdminScopePasswordChange, nil
}
if forceTwoFA && !twoFAEnabled {
	return domain.AdminScopeTwoFASetup, nil
}
_ = role
return domain.AdminScopeFull, nil
```

`GetAdminRuntimeStatus` 增加返回 `mustChange bool`。

- [ ] **Step 3: 中间件按 scope 拦截**

```go
scope, err := adminAuthSvc.VerifyAdminTokenActive(r.Context(), p)
if err != nil { writeError(w, err); return }
if scope == domain.AdminScopePasswordChange && !isAllowedDuringPasswordChange(r.Method, r.URL.Path) {
	writeError(w, domain.NewAppError(http.StatusForbidden, domain.ErrCodeMustChangePassword, "请先修改初始密码后再访问管理后台"))
	return
}
if scope == domain.AdminScopeTwoFASetup && !isAllowedDuringForced2FA(r.Method, r.URL.Path) {
	writeError(w, domain.NewAppError(http.StatusForbidden, domain.ErrCodeTwoFASetupRequired, "请先完成两步验证 (2FA) 绑定后再访问管理后台"))
	return
}
```

新增：

```go
func isAllowedDuringPasswordChange(method, path string) bool {
	switch {
	case method == http.MethodGet && path == "/api/v1/admin/me":
		return true
	case method == http.MethodPost && path == "/api/v1/admin/auth/change-password":
		return true
	case method == http.MethodPost && path == "/api/v1/admin/auth/logout":
		return true
	default:
		return false
	}
}
```

并在 `isAllowedDuringForced2FA` 中加入 `GET /api/v1/admin/me`。

- [ ] **Step 4: 修复现有调用**

`requireAdminAuth` 的调用方已改；搜索 `VerifyAdminTokenActive` 确认没有其他调用。

Run: `cd server && go build ./...`
Expected: 编译通过。

---

## 任务 7：改密与 `/admin/me`

**Files:**
- Modify: `server/internal/repo/admin_auth_repo.go`
- Modify: `server/internal/service/admin_auth_service.go`
- Modify: `server/internal/api/admin_auth_infra_handlers.go`
- Test: 新增 `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: 仓储方法**

```go
func (r *AdminAuthRepo) ChangeAdminPassword(ctx context.Context, adminID, newHash string) (int64, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return 0, err }
	defer func() { _ = tx.Rollback(ctx) }()

	var ver int64
	err = tx.QueryRow(ctx, `
		UPDATE admin_users
		SET password_hash = $2,
		    must_change_password = FALSE,
		    password_updated_at = clock_timestamp(),
		    token_version = token_version + 1
		WHERE id = $1 AND status = 'active'
		RETURNING token_version
	`, adminID, newHash).Scan(&ver)
	if IsNoRows(err) { return 0, domain.ErrNotFound("管理员不存在或已停用") }
	if err != nil { return 0, err }
	if _, err := tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id = $1 AND revoked_at IS NULL`, adminID); err != nil {
		return 0, err
	}
	return ver, tx.Commit(ctx)
}

func (r *AdminAuthRepo) UpdateAdminName(ctx context.Context, adminID, name string) (domain.AdminUserItem, error) {
	var it domain.AdminUserItem
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE admin_users SET name = $2 WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at
	`, adminID, name).Scan(&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled,
		&it.Status, &it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt)
	if IsNoRows(err) { return it, domain.ErrNotFound("管理员不存在") }
	return it, err
}

func (r *AdminAuthRepo) UpdateAdminEmail(ctx context.Context, adminID, email string) (domain.AdminUserItem, int64, error) {
	var it domain.AdminUserItem
	var ver int64
	err := r.pg.Pool.QueryRow(ctx, `
		UPDATE admin_users
		SET email = $2, token_version = token_version + 1
		WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, adminID, email).Scan(&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled,
		&it.Status, &it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword, &it.PasswordUpdatedAt, &ver)
	if IsNoRows(err) { return it, 0, domain.ErrNotFound("管理员不存在") }
	if _, ok := IsUniqueViolation(err); ok {
		return it, 0, domain.ErrConflict(domain.ErrCodeEmailAlreadyExists, "该管理员邮箱已存在")
	}
	return it, ver, err
}
```

- [ ] **Step 2: 服务方法**

```go
func (s *AdminAuthService) ChangePassword(ctx context.Context, p domain.AdminPrincipal, currentPassword, newPassword, clientIP string) error {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil { return err }
	if !domain.VerifyPassword(rec.PasswordHash, currentPassword) {
		return domain.ErrUnauthorized("当前密码不正确")
	}
	if err := domain.ValidateAdminPassword(newPassword, rec.Item.Email); err != nil { return err }
	if domain.VerifyPassword(rec.PasswordHash, newPassword) {
		return domain.ErrValidation("新密码不能与当前密码相同")
	}
	hash, err := domain.HashPassword(newPassword)
	if err != nil { return err }
	newVer, err := s.adminAuthRepo.ChangeAdminPassword(ctx, p.AdminID, hash)
	if err != nil { return err }
	_ = s.redis.SetAdminTokenVersion(ctx, p.AdminID, newVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleAccount, TargetType: "admin_user",
		TargetID: p.AdminID, TargetLabel: p.Email,
		Action: "修改管理员密码", RiskLevel: domain.RiskHigh, IPAddress: clientIP,
	})
	return nil
}

func (s *AdminAuthService) GetMe(ctx context.Context, p domain.AdminPrincipal) (domain.AdminUserItem, error) {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	return rec.Item, err
}

func (s *AdminAuthService) UpdateMe(ctx context.Context, p domain.AdminPrincipal, req domain.UpdateAdminMeRequest, clientIP string) (domain.AdminUserItem, bool, error) {
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if n := utf8.RuneCountInString(name); n < 1 || n > 20 {
			return domain.AdminUserItem{}, false, domain.ErrValidation("管理员姓名长度需在 1–20 字之间")
		}
		item, err := s.adminAuthRepo.UpdateAdminName(ctx, p.AdminID, name)
		if err != nil { return item, false, err }
		p.Name = item.Name
	}
	if req.Email == nil {
		return s.GetMe(ctx, p)
	}
	email := strings.ToLower(strings.TrimSpace(*req.Email))
	if _, err := mail.ParseAddress(email); err != nil {
		return domain.AdminUserItem{}, false, domain.ErrValidation("邮箱格式不正确")
	}
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil { return domain.AdminUserItem{}, false, err }
	if !domain.VerifyPassword(rec.PasswordHash, req.CurrentPassword) {
		return domain.AdminUserItem{}, false, domain.ErrUnauthorized("修改邮箱需要验证当前密码")
	}
	item, ver, err := s.adminAuthRepo.UpdateAdminEmail(ctx, p.AdminID, email)
	if err != nil { return item, false, err }
	_ = s.redis.SetAdminTokenVersion(ctx, p.AdminID, ver, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleAccount, TargetType: "admin_user",
		TargetID: p.AdminID, TargetLabel: email,
		Action: "修改管理员登录邮箱", RiskLevel: domain.RiskHigh, IPAddress: clientIP,
	})
	return item, true, nil
}
```

- [ ] **Step 3: 路由与处理器**

在 `admin_auth_infra_handlers.go` 注册：

```go
mux.HandleFunc("GET /api/v1/admin/me", auth(h.getMe))
mux.HandleFunc("PATCH /api/v1/admin/me", auth(h.patchMe))
mux.HandleFunc("POST /api/v1/admin/auth/change-password", auth(h.postChangePassword))
```

处理器：

```go
func (h *adminAuthInfraHandler) getMe(w http.ResponseWriter, r *http.Request) {
	item, err := h.authSvc.GetMe(r.Context(), adminFromCtx(r.Context()))
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusOK, item)
}

func (h *adminAuthInfraHandler) patchMe(w http.ResponseWriter, r *http.Request) {
	var req domain.UpdateAdminMeRequest
	if err := decodeJSON(r, &req); err != nil { writeError(w, err); return }
	item, emailChanged, err := h.authSvc.UpdateMe(r.Context(), adminFromCtx(r.Context()), req, extractClientIP(r))
	if err != nil { writeError(w, err); return }
	if emailChanged {
		writeJSON(w, http.StatusOK, map[string]any{"admin": item, "relogin_required": true})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *adminAuthInfraHandler) postChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil { writeError(w, err); return }
	if err := h.authSvc.ChangePassword(r.Context(), adminFromCtx(r.Context()), req.CurrentPassword, req.NewPassword, extractClientIP(r)); err != nil {
		writeError(w, err); return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "密码已修改，请重新登录"})
}
```

- [ ] **Step 4: 编译**

Run: `cd server && go build ./...`
Expected: 编译通过。

- [ ] **Step 5: 提交**

```bash
git add server/internal/repo/admin_auth_repo.go server/internal/service/admin_auth_service.go \
        server/internal/api/admin_auth_infra_handlers.go
git commit -m "feat(server): add admin self-service profile and password change"
```

---

## 任务 8：重发初始化链接

**Files:**
- Modify: `server/internal/repo/redis.go`
- Modify: `server/internal/repo/admin_auth_repo.go`
- Modify: `server/internal/service/admin_auth_service.go`
- Modify: `server/internal/api/admin_ops_handlers.go`
- Test: `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: Redis 当前链接索引**

```go
func (r *Redis) StoreAdminSetupCurrent(ctx context.Context, adminID, tokenHash string, ttl time.Duration) error {
	return r.Client.Set(ctx, "admin:setup:current:"+adminID, tokenHash, ttl).Err()
}

func (r *Redis) GetAdminSetupCurrent(ctx context.Context, adminID string) (string, bool, error) {
	val, err := r.Client.Get(ctx, "admin:setup:current:"+adminID).Result()
	if errors.Is(err, redis.Nil) { return "", false, nil }
	if err != nil { return "", false, err }
	return val, true, nil
}

func (r *Redis) DeleteAdminSetupToken(ctx context.Context, tokenHash string) error {
	return r.Client.Del(ctx, "admin:setup:"+tokenHash).Err()
}
```

`ConsumeAdminSetupToken` 在拿到 `val` 后追加：

```go
_ = r.Client.Del(ctx, "admin:setup:current:"+val).Err()
```

- [ ] **Step 2: 服务方法**

```go
func (s *AdminAuthService) ReissueSetupLink(ctx context.Context, p domain.AdminPrincipal, targetID string, req domain.AdminReauthRequest, clientIP string) (domain.AdminCreateResult, error) {
	if !domain.HasPermission(p.Role, domain.PermAdminResetPassword) {
		return domain.AdminCreateResult{}, domain.ErrForbidden("仅平台超级管理员可重置管理员密码")
	}
	if !req.Ack {
		return domain.AdminCreateResult{}, domain.ErrValidation("敏感操作必须勾选二次确认 (ack=true)")
	}
	reason := strings.TrimSpace(req.Reason)
	if n := utf8.RuneCountInString(reason); n < 4 || n > 300 {
		return domain.AdminCreateResult{}, domain.ErrValidation("操作原因长度需在 4–300 字之间")
	}
	actor, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil { return domain.AdminCreateResult{}, err }
	if !domain.VerifyPassword(actor.PasswordHash, req.AdminPassword) {
		return domain.AdminCreateResult{}, domain.ErrUnauthorized("管理员登录密码验证失败")
	}
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil { return domain.AdminCreateResult{}, err }
	if target.Item.Status != domain.AdminStatusActive {
		return domain.AdminCreateResult{}, domain.ErrConflict(domain.ErrCodeConflict, "目标管理员已停用，无法生成初始化链接")
	}

	raw, err := domain.RandomURLToken(24)
	if err != nil { return domain.AdminCreateResult{}, err }
	hash := domain.SHA256Hex(raw)
	if old, ok, _ := s.redis.GetAdminSetupCurrent(ctx, targetID); ok && old != "" {
		_ = s.redis.DeleteAdminSetupToken(ctx, old)
	}
	if err := s.redis.StoreAdminSetupToken(ctx, hash, targetID, 24*time.Hour); err != nil {
		return domain.AdminCreateResult{}, err
	}
	if err := s.redis.StoreAdminSetupCurrent(ctx, targetID, hash, 24*time.Hour); err != nil {
		return domain.AdminCreateResult{}, err
	}
	newVer, err := s.adminAuthRepo.RevokeAllAdminSessions(ctx, targetID)
	if err != nil { return domain.AdminCreateResult{}, err }
	_ = s.redis.SetAdminTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	_ = s.adminAuthRepo.SetAdminMustChangePassword(ctx, targetID, true)

	adminPath := s.resolveAdminPath(ctx)
	setupURL := fmt.Sprintf("%s%s/setup?token=%s", s.cfg.PublicBaseURL, adminPath, raw)
	expiresAt := time.Now().UTC().Add(24 * time.Hour)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleAccount, TargetType: "admin_user",
		TargetID: targetID, TargetLabel: target.Item.Email,
		Action: "重新生成管理员初始化链接", RiskLevel: domain.RiskHigh,
		Reason: &reason, IPAddress: clientIP,
	})
	return domain.AdminCreateResult{Admin: target.Item, SetupURL: setupURL, ExpiresAt: expiresAt}, nil
}
```

新增辅助：

```go
func (s *AdminAuthService) resolveAdminPath(ctx context.Context) string {
	adminPath := s.cfg.AdminPath
	if adminPath == "" { adminPath = "/admin" }
	if s.adminPathResolver != nil {
		if resolved := strings.TrimSpace(s.adminPathResolver(ctx)); resolved != "" { adminPath = resolved }
	}
	return adminPath
}
```

仓储：

```go
func (r *AdminAuthRepo) SetAdminMustChangePassword(ctx context.Context, adminID string, must bool) error {
	_, err := r.pg.Pool.Exec(ctx, `UPDATE admin_users SET must_change_password = $2 WHERE id = $1`, adminID, must)
	return err
}
```

- [ ] **Step 3: 路由与处理器**

在 `admin_ops_handlers.go` 注册：

```go
mux.HandleFunc("POST /api/v1/admin/admins/{adminId}/password-reset-link", auth(h.postAdminPasswordResetLink))
```

处理器：

```go
func (h *adminOpsHandler) postAdminPasswordResetLink(w http.ResponseWriter, r *http.Request) {
	var req domain.AdminReauthRequest
	if err := decodeJSON(r, &req); err != nil { writeError(w, err); return }
	res, err := h.authSvc.ReissueSetupLink(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), req, extractClientIP(r))
	if err != nil { writeError(w, err); return }
	writeJSON(w, http.StatusOK, res)
}
```

- [ ] **Step 4: 编译与提交**

Run: `cd server && go build ./...`
Expected: 编译通过。

```bash
git add server/internal/repo/redis.go server/internal/repo/admin_auth_repo.go \
        server/internal/service/admin_auth_service.go server/internal/api/admin_ops_handlers.go
git commit -m "feat(server): allow reissuing admin setup links"
```

---

## 任务 9：管理员删除与列表资格

**Files:**
- Modify: `server/internal/repo/admin_auth_repo.go`
- Modify: `server/internal/service/admin_auth_service.go`
- Modify: `server/internal/api/admin_ops_handlers.go`
- Test: `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: 仓储查询**

```go
func (r *AdminAuthRepo) AdminHasBusinessHistory(ctx context.Context, adminID string) (bool, error) {
	var has bool
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM registration_invites WHERE created_by = $1)
		    OR EXISTS(SELECT 1 FROM password_reset_links WHERE created_by = $1)
		    OR EXISTS(SELECT 1 FROM ops_requests WHERE requested_by = $1)
	`, adminID).Scan(&has)
	return has, err
}

func (r *AdminAuthRepo) DeleteAdmin(ctx context.Context, adminID string) error {
	cmd, err := r.pg.Pool.Exec(ctx, `DELETE FROM admin_users WHERE id = $1`, adminID)
	if IsForeignKeyViolation(err) {
		return domain.ErrConflict(domain.ErrCodeAdminHasBusinessHistory, "该管理员已产生业务记录，只能停用")
	}
	if err != nil { return err }
	if cmd.RowsAffected() == 0 { return domain.ErrNotFound("管理员不存在") }
	return nil
}
```

`ListAdmins` 改为：

```go
func (r *AdminAuthRepo) ListAdmins(ctx context.Context, currentAdminID string) ([]domain.AdminUserItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT a.id, a.name, a.email, a.role, a.twofa_enabled, a.status,
		       a.last_login_at, host(a.last_login_ip),
		       a.must_change_password, a.password_updated_at,
		       (EXISTS(SELECT 1 FROM registration_invites i WHERE i.created_by = a.id)
		        OR EXISTS(SELECT 1 FROM password_reset_links p WHERE p.created_by = a.id)
		        OR EXISTS(SELECT 1 FROM ops_requests o WHERE o.requested_by = a.id)) AS has_history
		FROM admin_users a
		ORDER BY a.created_at ASC
	`)
	if err != nil { return nil, err }
	defer rows.Close()
	items := make([]domain.AdminUserItem, 0)
	for rows.Next() {
		var it domain.AdminUserItem
		if err := rows.Scan(&it.ID, &it.Name, &it.Email, &it.Role, &it.TwoFAEnabled,
			&it.Status, &it.LastLoginAt, &it.LastLoginIP, &it.MustChangePassword,
			&it.PasswordUpdatedAt, &it.HasBusinessHistory); err != nil {
			return nil, err
		}
		it.CanDelete = !it.HasBusinessHistory && it.ID != currentAdminID && it.Role != domain.AdminRolePlatformSuper
		items = append(items, it)
	}
	return items, rows.Err()
}
```

- [ ] **Step 2: 服务**

```go
func (s *AdminAuthService) DeleteAdmin(ctx context.Context, p domain.AdminPrincipal, targetID, clientIP string) error {
	if !domain.HasPermission(p.Role, domain.PermAdminWrite) {
		return domain.ErrForbidden("当前角色无权删除管理员")
	}
	if targetID == p.AdminID {
		return domain.ErrForbidden("不能删除自己")
	}
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil { return err }
	if target.Item.Role == domain.AdminRolePlatformSuper {
		return domain.NewAppError(http.StatusForbidden, domain.ErrCodeLastSuperAdminProtected, "不能删除唯一平台超级管理员")
	}
	has, err := s.adminAuthRepo.AdminHasBusinessHistory(ctx, targetID)
	if err != nil { return err }
	if has {
		return domain.ErrConflict(domain.ErrCodeAdminHasBusinessHistory, "该管理员已产生业务记录，只能停用")
	}
	if err := s.adminAuthRepo.DeleteAdmin(ctx, targetID); err != nil { return err }
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleAccount, TargetType: "admin_user",
		TargetID: targetID, TargetLabel: fmt.Sprintf("%s (%s)", target.Item.Name, target.Item.Email),
		Action: "删除管理员账号", RiskLevel: domain.RiskHigh, IPAddress: clientIP,
	})
	return nil
}
```

`ListAdmins` 服务改为接收 `currentID`：

```go
func (s *AdminAuthService) ListAdmins(ctx context.Context, p domain.AdminPrincipal) ([]domain.AdminUserItem, error) {
	if !domain.HasPermission(p.Role, domain.PermAdminRead) {
		return nil, domain.ErrForbidden("当前角色无权查看管理员列表")
	}
	return s.adminAuthRepo.ListAdmins(ctx, p.AdminID)
}
```

- [ ] **Step 3: 路由与处理器**

注册 `DELETE /api/v1/admin/admins/{adminId}`：

```go
mux.HandleFunc("DELETE /api/v1/admin/admins/{adminId}", auth(h.deleteAdmin))
```

```go
func (h *adminOpsHandler) deleteAdmin(w http.ResponseWriter, r *http.Request) {
	if err := h.authSvc.DeleteAdmin(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), extractClientIP(r)); err != nil {
		writeError(w, err); return
	}
	w.WriteHeader(http.StatusNoContent)
}
```

- [ ] **Step 4: 编译与提交**

Run: `cd server && go build ./...`
Expected: 编译通过。

```bash
git add server/internal/repo/admin_auth_repo.go server/internal/service/admin_auth_service.go \
        server/internal/api/admin_ops_handlers.go
git commit -m "feat(server): add admin delete and eligibility"
```

---

## 任务 10：转让超管与创建/角色/状态守卫

**Files:**
- Modify: `server/internal/repo/admin_auth_repo.go`
- Modify: `server/internal/service/admin_auth_service.go`
- Modify: `server/internal/api/admin_ops_handlers.go`
- Test: `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: 转让仓储**

```go
func (r *AdminAuthRepo) TransferSuper(ctx context.Context, currentID, targetID string) (domain.AdminUserItem, domain.AdminUserItem, int64, int64, error) {
	var cur, tgt domain.AdminUserItem
	var curVer, tgtVer int64
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return cur, tgt, 0, 0, err }
	defer func() { _ = tx.Rollback(ctx) }()

	var targetRole, targetStatus string
	err = tx.QueryRow(ctx, `SELECT role, status FROM admin_users WHERE id = $1 FOR UPDATE`, targetID).Scan(&targetRole, &targetStatus)
	if IsNoRows(err) { return cur, tgt, 0, 0, domain.ErrNotFound("目标管理员不存在") }
	if err != nil { return cur, tgt, 0, 0, err }
	if targetStatus != domain.AdminStatusActive {
		return cur, tgt, 0, 0, domain.ErrConflict(domain.ErrCodeConflict, "目标管理员已停用")
	}
	if targetRole == domain.AdminRolePlatformSuper {
		return cur, tgt, 0, 0, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "目标管理员已是平台超级管理员")
	}

	err = tx.QueryRow(ctx, `
		UPDATE admin_users SET role = $2, token_version = token_version + 1
		WHERE id = $1 AND role = 'platform_super'
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, currentID, domain.AdminRoleOps).Scan(&cur.ID, &cur.Name, &cur.Email, &cur.Role, &cur.TwoFAEnabled,
		&cur.Status, &cur.LastLoginAt, &cur.LastLoginIP, &cur.MustChangePassword, &cur.PasswordUpdatedAt, &curVer)
	if IsNoRows(err) { return cur, tgt, 0, 0, domain.ErrForbidden("当前账号不是平台超级管理员") }
	if err != nil { return cur, tgt, 0, 0, err }

	err = tx.QueryRow(ctx, `
		UPDATE admin_users SET role = $2, token_version = token_version + 1
		WHERE id = $1
		RETURNING id, name, email, role, twofa_enabled, status, last_login_at, host(last_login_ip),
		          must_change_password, password_updated_at, token_version
	`, targetID, domain.AdminRolePlatformSuper).Scan(&tgt.ID, &tgt.Name, &tgt.Email, &tgt.Role, &tgt.TwoFAEnabled,
		&tgt.Status, &tgt.LastLoginAt, &tgt.LastLoginIP, &tgt.MustChangePassword, &tgt.PasswordUpdatedAt, &tgtVer)
	if err != nil { return cur, tgt, 0, 0, err }

	_, _ = tx.Exec(ctx, `UPDATE admin_sessions SET revoked_at = clock_timestamp() WHERE admin_user_id IN ($1,$2) AND revoked_at IS NULL`, currentID, targetID)
	return cur, tgt, curVer, tgtVer, tx.Commit(ctx)
}
```

- [ ] **Step 2: 服务守卫**

`TransferSuper`：

```go
func (s *AdminAuthService) TransferSuper(ctx context.Context, p domain.AdminPrincipal, targetID string, req domain.AdminReauthRequest, clientIP string) error {
	if !domain.HasPermission(p.Role, domain.PermAdminTransferSuper) {
		return domain.ErrForbidden("仅平台超级管理员可转让超管")
	}
	if targetID == p.AdminID {
		return domain.ErrForbidden("不能转让给自己")
	}
	if !req.Ack { return domain.ErrValidation("敏感操作必须勾选二次确认 (ack=true)") }
	reason := strings.TrimSpace(req.Reason)
	if n := utf8.RuneCountInString(reason); n < 4 || n > 300 {
		return domain.ErrValidation("操作原因长度需在 4–300 字之间")
	}
	actor, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil { return err }
	if !domain.VerifyPassword(actor.PasswordHash, req.AdminPassword) {
		return domain.ErrUnauthorized("管理员登录密码验证失败")
	}
	cur, tgt, curVer, tgtVer, err := s.adminAuthRepo.TransferSuper(ctx, p.AdminID, targetID)
	if err != nil { return err }
	_ = s.redis.SetAdminTokenVersion(ctx, cur.ID, curVer, s.cfg.JWTAccessTTL)
	_ = s.redis.SetAdminTokenVersion(ctx, tgt.ID, tgtVer, s.cfg.JWTAccessTTL)
	for _, item := range []domain.AdminUserItem{cur, tgt} {
		action := "转让平台超级管理员（降为 ops）"
		if item.ID == tgt.ID { action = "接收平台超级管理员转让" }
		_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
			ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
			Module: domain.AuditModuleAccount, TargetType: "admin_user",
			TargetID: item.ID, TargetLabel: item.Email, Action: action,
			RiskLevel: domain.RiskHigh, Reason: &reason, IPAddress: clientIP,
		})
	}
	return nil
}
```

`CreateAdmin` 开头增加：

```go
	if role == domain.AdminRolePlatformSuper {
		return domain.AdminCreateResult{}, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "平台超级管理员唯一，请使用转让超管")
	}
```

`UpdateAdminRole`：

```go
	if role == domain.AdminRolePlatformSuper {
		return domain.AdminUserItem{}, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "平台超级管理员唯一，请使用转让超管")
	}
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil { return domain.AdminUserItem{}, err }
	if target.Item.Role == domain.AdminRolePlatformSuper {
		return domain.AdminUserItem{}, domain.ErrForbidden("不能直接降级平台超级管理员，请先转让超管")
	}
```

`UpdateAdminStatus` 增加：

```go
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil { return domain.AdminUserItem{}, err }
	if target.Item.Role == domain.AdminRolePlatformSuper && status == domain.AdminStatusDisabled {
		return domain.AdminUserItem{}, domain.NewAppError(http.StatusForbidden, domain.ErrCodeLastSuperAdminProtected, "不能停用唯一平台超级管理员")
	}
```

- [ ] **Step 3: 路由与处理器**

注册 `POST /api/v1/admin/admins/{adminId}/transfer-super`：

```go
mux.HandleFunc("POST /api/v1/admin/admins/{adminId}/transfer-super", auth(h.postAdminTransferSuper))
```

```go
func (h *adminOpsHandler) postAdminTransferSuper(w http.ResponseWriter, r *http.Request) {
	var req domain.AdminReauthRequest
	if err := decodeJSON(r, &req); err != nil { writeError(w, err); return }
	if err := h.authSvc.TransferSuper(r.Context(), adminFromCtx(r.Context()), r.PathValue("adminId"), req, extractClientIP(r)); err != nil {
		writeError(w, err); return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "超管已转让，请双方重新登录"})
}
```

- [ ] **Step 4: 编译与提交**

Run: `cd server && go build ./...`
Expected: 编译通过。

```bash
git add server/internal/repo/admin_auth_repo.go server/internal/service/admin_auth_service.go \
        server/internal/api/admin_ops_handlers.go
git commit -m "feat(server): enforce single super admin and transfer"
```

---

## 任务 11：bootstrap 强制改密与 break-glass CLI

**Files:**
- Modify: `server/internal/config/config.go`
- Modify: `server/internal/repo/admin_auth_repo.go`
- Modify: `server/internal/service/bootstrap.go`
- Create: `server/cmd/adminctl/main.go`
- Modify: `Makefile`
- Test: `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: 配置区分“是否设置”**

`config.Config` 增加：

```go
	BootstrapAdminPasswordProvided bool
```

`LoadFromEnv` 中：

```go
	bootstrapPassword := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	bootstrapPasswordProvided := strings.TrimSpace(bootstrapPassword) != ""
	if bootstrapPassword == "" {
		bootstrapPassword = "dearbaby2026"
	}
```

并在返回结构中使用 `BootstrapAdminPassword: bootstrapPassword` 与 `BootstrapAdminPasswordProvided: bootstrapPasswordProvided`。

- [ ] **Step 2: 仓储 bootstrap 方法**

```go
func (r *AdminAuthRepo) CreateBootstrapAdmin(ctx context.Context, name, email, passwordHash string, mustChange, forceTwoFA bool) error {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO admin_users (name, email, role, password_hash, twofa_enabled, force_twofa_setup, must_change_password, status)
		VALUES ($1, $2, 'platform_super', $3, FALSE, $4, $5, 'active')
		ON CONFLICT DO NOTHING
	`, name, email, passwordHash, forceTwoFA, mustChange)
	return err
}
```

- [ ] **Step 3: bootstrap 调用**

```go
	if cnt == 0 {
		hash, err := domain.HashPassword(cfg.BootstrapAdminPassword)
		if err != nil { return err }
		mustChange := !cfg.BootstrapAdminPasswordProvided
		if err := adminAuthRepo.CreateBootstrapAdmin(ctx, cfg.BootstrapAdminName, cfg.BootstrapAdminEmail, hash, mustChange, true); err != nil {
			return err
		}
		if mustChange {
			slog.Warn("bootstrap admin is using the default password; first login must change it", "email", cfg.BootstrapAdminEmail)
		}
		if cfg.AppEnv == "production" && mustChange {
			slog.Error("BOOTSTRAP_ADMIN_PASSWORD is not set in production; default password is active until first login")
		}
	}
```

- [ ] **Step 4: break-glass CLI**

`server/cmd/adminctl/main.go`：

```go
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "reset-super" {
		log.Fatal("usage: adminctl reset-super --email <email> [--name <name>]")
	}
	fs := flag.NewFlagSet("reset-super", flag.ExitOnError)
	email := fs.String("email", "", "target admin email")
	name := fs.String("name", "平台超级管理员", "display name when creating")
	_ = fs.Parse(os.Args[2:])
	if *email == "" { log.Fatal("--email is required") }

	cfg := config.LoadFromEnv()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pg, err := repo.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil { log.Fatal(err) }
	defer pg.Close()
	rdb, err := repo.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil { log.Fatal(err) }
	defer rdb.Close()

	authRepo := repo.NewAdminAuthRepo(pg)
	adminID, err := authRepo.EnsureSuperAdmin(ctx, *email, *name)
	if err != nil { log.Fatal(err) }

	raw, err := domain.RandomURLToken(24)
	if err != nil { log.Fatal(err) }
	hash := domain.SHA256Hex(raw)
	if err := rdb.StoreAdminSetupToken(ctx, hash, adminID, 24*time.Hour); err != nil { log.Fatal(err) }
	if err := rdb.StoreAdminSetupCurrent(ctx, adminID, hash, 24*time.Hour); err != nil { log.Fatal(err) }
	ver, err := authRepo.RevokeAllAdminSessions(ctx, adminID)
	if err != nil { log.Fatal(err) }
	_ = rdb.SetAdminTokenVersion(ctx, adminID, ver, cfg.JWTAccessTTL)
	if err := authRepo.SetAdminMustChangePassword(ctx, adminID, true); err != nil { log.Fatal(err) }

	adminPath := cfg.AdminPath
	if adminPath == "" { adminPath = "/admin" }
	fmt.Printf("setup_url=%s%s/setup?token=%s\nexpires_at=%s\n", cfg.PublicBaseURL, adminPath, raw, time.Now().UTC().Add(24*time.Hour).Format(time.RFC3339))
}
```

仓储 `EnsureSuperAdmin`：

```go
func (r *AdminAuthRepo) EnsureSuperAdmin(ctx context.Context, email, name string) (string, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return "", err }
	defer func() { _ = tx.Rollback(ctx) }()

	var targetID string
	err = tx.QueryRow(ctx, `SELECT id FROM admin_users WHERE lower(email) = lower($1) FOR UPDATE`, email).Scan(&targetID)
	if IsNoRows(err) {
		hash, herr := domain.HashPassword("unusable-" + time.Now().UTC().Format(time.RFC3339Nano))
		if herr != nil { return "", herr }
		err = tx.QueryRow(ctx, `
			INSERT INTO admin_users (name, email, role, password_hash, force_twofa_setup, must_change_password, status)
			VALUES ($1, $2, 'ops', $3, TRUE, TRUE, 'active')
			RETURNING id
		`, name, email, hash).Scan(&targetID)
	}
	if err != nil { return "", err }

	if _, err := tx.Exec(ctx, `UPDATE admin_users SET role = 'ops', token_version = token_version + 1 WHERE role = 'platform_super' AND status = 'active' AND id <> $1`, targetID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE admin_users SET role = 'platform_super', token_version = token_version + 1 WHERE id = $1`, targetID); err != nil {
		return "", err
	}
	return targetID, tx.Commit(ctx)
}
```

`Makefile` 增加：

```make
admin-reset-super: ## 应急重置超级管理员（EMAIL=...）
	cd server && go run ./cmd/adminctl reset-super --email "$(EMAIL)"
```

- [ ] **Step 5: 编译与提交**

Run: `cd server && go build ./...`
Expected: 编译通过。

```bash
git add server/internal/config/config.go server/internal/repo/admin_auth_repo.go \
        server/internal/service/bootstrap.go server/cmd/adminctl/main.go Makefile
git commit -m "feat(server): force bootstrap password change and add break-glass CLI"
```

---

## 任务 12：高风险审批改为 `ops.approve`

**Files:**
- Modify: `server/internal/service/admin_service.go`
- Modify: `server/internal/repo/admin_infra_repo.go`（保持“申请人不能自批”）
- Test: `server/tests/integration_test.go`、`server/tests/security_and_bugfix_test.go`

- [ ] **Step 1: 修改审批权限**

`ApproveOpsRequest` 与 `RejectOpsRequest` 开头：

```go
	if !domain.HasPermission(p.Role, domain.PermOpsApprove) {
		return domain.OpsRequest{}, domain.ErrForbidden("当前角色无权审批运维申请")
	}
```

保留 `verifySensitiveGuard` 与仓储的自批禁止。

- [ ] **Step 2: 更新测试里创建第二个超管的场景**

把 `server/tests/integration_test.go` 约 837 行与 `server/tests/security_and_bugfix_test.go` 约 650 行的：

```go
"role": "platform_super",
```

改为：

```go
"role": "ops",
```

并把变量名 `adm2` 保留即可；审批人现在由 `ops` 担任。

- [ ] **Step 3: 运行相关测试**

Run: `cd server && go test ./tests/ -run 'TestIntegration|TestFinding10' -v`
Expected: PASS；若沙箱无 PostgreSQL/Redis，测试会 skip，记录原因。

- [ ] **Step 4: 提交**

```bash
git add server/internal/service/admin_service.go server/tests/integration_test.go \
        server/tests/security_and_bugfix_test.go
git commit -m "feat(server): allow ops to approve high-risk requests"
```

---

## 任务 13：家庭硬删服务与仓储

**Files:**
- Modify: `server/internal/repo/family_repo.go`
- Modify: `server/internal/repo/admin_ops_repo.go`
- Modify: `server/internal/service/admin_service.go`
- Test: `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: 抽出共享事务函数**

把 `FamilyRepo.PurgeFamily` 的事务体抽成：

```go
func purgeFamilyTx(
	ctx context.Context,
	tx pgx.Tx,
	familyID, actorType, actorID, actorLabel, action, reason, clientIP string,
) (memberIDs []string, objs []StorageObjectRef, famName, famCode string, err error) {
	err = tx.QueryRow(ctx, `SELECT name, family_code FROM families WHERE id = $1 FOR UPDATE`, familyID).Scan(&famName, &famCode)
	if IsNoRows(err) { return nil, nil, "", "", domain.ErrNotFound("家庭不存在") }
	if err != nil { return }
	// ... existing member/object collection ...
	if _, err = tx.Exec(ctx, `DELETE FROM families WHERE id = $1`, familyID); err != nil { return }
	reasonPtr := &reason
	if strings.TrimSpace(reason) == "" { reasonPtr = nil }
	if err = InsertAuditLog(ctx, tx, AuditEntry{
		ActorType: actorType, ActorID: actorIDPtr(actorID), ActorLabel: actorLabel,
		Module: domain.AuditModuleFamily, TargetType: "family",
		TargetID: familyID, TargetLabel: fmt.Sprintf("%s (%s)", famName, famCode),
		Action: action, RiskLevel: domain.RiskHigh, Reason: reasonPtr, IPAddress: clientIP,
	}); err != nil { return }
	return memberIDs, objs, famName, famCode, nil
}
```

`actorIDPtr` 辅助：

```go
func actorIDPtr(id string) *string {
	if strings.TrimSpace(id) == "" { return nil }
	return &id
}
```

`FamilyRepo.PurgeFamily` 调用：

```go
	return purgeFamilyTx(ctx, tx, familyID, "member", actorID, actorLabel, "超级管理员注销并硬删除家庭", "", clientIP)
```

- [ ] **Step 2: 后台按 family_code 硬删**

`AdminOpsRepo`：

```go
func (r *AdminOpsRepo) PurgeFamilyByCode(ctx context.Context, familyCode, actorID, actorLabel, reason, clientIP string) ([]string, []StorageObjectRef, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return nil, nil, err }
	defer func() { _ = tx.Rollback(ctx) }()

	var familyID string
	err = tx.QueryRow(ctx, `SELECT id FROM families WHERE lower(family_code) = lower($1) FOR UPDATE`, familyCode).Scan(&familyID)
	if IsNoRows(err) { return nil, nil, domain.ErrNotFound("家庭不存在") }
	if err != nil { return nil, nil, err }

	members, objs, _, _, err := purgeFamilyTx(ctx, tx, familyID, "admin", actorID, actorLabel, "平台超管紧急硬删除家庭", reason, clientIP)
	if err != nil { return nil, nil, err }
	return members, objs, tx.Commit(ctx)
}
```

- [ ] **Step 3: 服务方法**

```go
func (s *AdminService) PurgeFamily(ctx context.Context, p domain.AdminPrincipal, familyCode string, req domain.FamilyPurgeRequest, clientIP string) error {
	if !domain.HasPermission(p.Role, domain.PermFamilyPurge) {
		return domain.ErrForbidden("仅平台超级管理员可硬删除家庭")
	}
	if !req.Ack {
		return domain.NewAppError(http.StatusBadRequest, domain.ErrCodeFamilyPurgeConfirmMissing, "必须勾选二次确认")
	}
	if !strings.EqualFold(strings.TrimSpace(req.ConfirmFamilyCode), strings.TrimSpace(familyCode)) {
		return domain.NewAppError(http.StatusBadRequest, domain.ErrCodeFamilyPurgeConfirmMissing, "家庭 ID 核对不一致")
	}
	switch req.Reason {
	case "user_request", "test_data", "spam", "security", "other":
	default:
		return domain.ErrValidation("删除原因枚举无效")
	}
	actor, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil { return err }
	if !domain.VerifyPassword(actor.PasswordHash, req.AdminPassword) {
		return domain.ErrUnauthorized("管理员登录密码验证失败")
	}
	reason := req.Reason
	if d := strings.TrimSpace(req.ReasonDetail); d != "" { reason += ": " + d }
	members, objs, err := s.adminOpsRepo.PurgeFamilyByCode(ctx, familyCode, p.AdminID, p.Name, reason, clientIP)
	if err != nil { return err }
	for _, mid := range members {
		_ = s.redis.SetMemberTokenVersion(ctx, mid, 999999999, s.cfg.JWTAccessTTL)
	}
	if len(objs) > 0 && s.storage != nil {
		go func(refs []repo.StorageObjectRef) {
			bg, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			for _, ref := range refs {
				_ = s.storage.RemoveObject(bg, ref.Bucket, ref.ObjectKey)
			}
		}(objs)
	}
	return nil
}
```

- [ ] **Step 4: 路由与处理器**

注册：

```go
mux.HandleFunc("POST /api/v1/admin/families/{familyCode}/purge", auth(h.postFamilyPurge))
```

```go
func (h *adminOpsHandler) postFamilyPurge(w http.ResponseWriter, r *http.Request) {
	var req domain.FamilyPurgeRequest
	if err := decodeJSON(r, &req); err != nil { writeError(w, err); return }
	if err := h.adminSvc.PurgeFamily(r.Context(), adminFromCtx(r.Context()), r.PathValue("familyCode"), req, extractClientIP(r)); err != nil {
		writeError(w, err); return
	}
	writeJSON(w, http.StatusOK, domain.MessageResponse{Message: "家庭已硬删除"})
}
```

- [ ] **Step 5: 编译与提交**

Run: `cd server && go build ./...`
Expected: 编译通过。

```bash
git add server/internal/repo/family_repo.go server/internal/repo/admin_ops_repo.go \
        server/internal/service/admin_service.go server/internal/api/admin_ops_handlers.go
git commit -m "feat(server): add admin family hard purge"
```

---

## 任务 14：保留期自动硬删任务

**Files:**
- Modify: `server/internal/repo/admin_ops_repo.go`
- Modify: `server/internal/service/cron.go`
- Modify: `server/cmd/server/main.go`
- Modify: `server/tests/integration_test.go`（harness 注入）
- Test: `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: 查询到期家庭**

`AdminOpsRepo`：

```go
func (r *AdminOpsRepo) ListExpiredDisabledFamilies(ctx context.Context, retentionDays int) ([]string, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT family_code
		FROM families
		WHERE status = 'disabled' AND disabled_at IS NOT NULL
		  AND disabled_at < clock_timestamp() - make_interval(days => $1)
		ORDER BY disabled_at ASC
		LIMIT 100
	`, retentionDays)
	if err != nil { return nil, err }
	defer rows.Close()
	codes := make([]string, 0)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err == nil { codes = append(codes, code) }
	}
	return codes, rows.Err()
}
```

- [ ] **Step 2: CronScheduler 注入依赖**

在 `CronScheduler` 增加：

```go
	redis       *repo.Redis
	adminOpsRepo *repo.AdminOpsRepo
	retentionDays int
	lastRetention time.Time
	lastRetention mu sync.Mutex
```

> 用单独的 `retentionMu sync.Mutex` 字段，避免复用 `mu` 导致锁粒度混乱。

新增 setter：

```go
func (c *CronScheduler) SetRetentionDeps(redis *repo.Redis, ops *repo.AdminOpsRepo, days int) {
	c.redis = redis
	c.adminOpsRepo = ops
	if days <= 0 { days = 180 }
	c.retentionDays = days
}
```

- [ ] **Step 3: 保留期执行**

```go
func (c *CronScheduler) runRetentionPass(ctx context.Context) {
	if c.adminOpsRepo == nil || c.redis == nil { return }
	c.retentionMu.Lock()
	defer c.retentionMu.Unlock()
	if time.Since(c.lastRetention) < 24*time.Hour { return }
	c.lastRetention = time.Now().UTC()

	codes, err := c.adminOpsRepo.ListExpiredDisabledFamilies(ctx, c.retentionDays)
	if err != nil { slog.Warn("retention scan failed", "err", err); return }
	for _, code := range codes {
		members, objs, err := c.adminOpsRepo.PurgeFamilyByCode(ctx, code, "", "system:retention", "停用家庭保留期到期自动清理", "")
		if err != nil { slog.Warn("retention purge failed", "family_code", code, "err", err); continue }
		for _, mid := range members {
			_ = c.redis.SetMemberTokenVersion(ctx, mid, 999999999, 2*time.Hour)
		}
		go func(refs []repo.StorageObjectRef) {
			bg, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			for _, ref := range refs { _ = c.storage.RemoveObject(bg, ref.Bucket, ref.ObjectKey) }
		}(objs)
	}
}
```

在 `Start` 的 `runMaintenancePass(ctx)` 后调用 `c.runRetentionPass(ctx)`，并在 ticker 分支内调用。

- [ ] **Step 4: 注入依赖**

`server/cmd/server/main.go` 在创建 cron 后：

```go
	adminOpsRepo := repo.NewAdminOpsRepo(pg) // 已存在则复用
	cronSched.SetRetentionDeps(rdb, adminOpsRepo, 180)
```

注意：`main.go` 当前先创建 `adminOpsRepo` 再创建 `cronSched` 的顺序需要调整，确保 setter 在 `Start` 之前调用。

`server/tests/integration_test.go` 的 harness 同样在 `cronSched.Start` 前调用 `SetRetentionDeps`。

- [ ] **Step 5: 编译与提交**

Run: `cd server && go build ./...`
Expected: 编译通过。

```bash
git add server/internal/repo/admin_ops_repo.go server/internal/service/cron.go \
        server/cmd/server/main.go server/tests/integration_test.go
git commit -m "feat(server): purge expired disabled families"
```

---

## 任务 15：后台 UI——账号、设置、首次登录

**Files:**
- Modify: `server/internal/web/static/admin.js`
- Modify: `server/internal/web/templates/admin.html`
- Modify: `server/internal/web/templates/admin_setup.html`

- [ ] **Step 1: 账号表格增加按钮**

在 `loadAdmins` 的按钮区加入：

```js
(isSuper && !isSelf
  ? `<button ... data-adm-role>改角色</button>` +
    `<button ... data-adm-kick>强踢</button>` +
    `<button class="btn btn-ghost btn-sm" type="button" data-adm-reset="${esc(a.id)}">重置密码</button>` +
    `<button class="btn ${a.status === 'active' ? 'btn-danger' : 'btn-soft'} btn-sm" type="button" data-adm-status="${esc(a.id)}" data-next="${a.status === 'active' ? 'disabled' : 'active'}">${a.status === 'active' ? '停用' : '启用'}</button>` +
    (a.can_delete ? `<button class="btn btn-danger btn-sm" type="button" data-adm-delete="${esc(a.id)}">删除</button>` : '')
  : '')
```

- [ ] **Step 2: 事件委托**

在全局 click 委托中加入：

```js
const admReset = e.target.closest('[data-adm-reset]');
if (admReset) return openAdminResetModal(admReset.dataset.admReset);

const admDelete = e.target.closest('[data-adm-delete]');
if (admDelete) return openAdminDeleteModal(admDelete.dataset.admDelete);

const admTransfer = e.target.closest('[data-adm-transfer]');
if (admTransfer) return openAdminTransferModal(admTransfer.dataset.admTransfer);
```

- [ ] **Step 3: 重置密码弹窗**

```js
function openAdminResetModal(adminId) {
  openModal(
    '重置管理员密码',
    '生成新的一次性初始化链接，旧链接立即失效，目标账号全部会话将被踢下线。',
    `<form id="admResetForm" class="guard-form">` +
      `<div class="field"><label class="field-label">当前管理员密码<span class="req">*</span></label><input class="input" type="password" name="admin_password" required /></div>` +
      `<div class="field"><label class="field-label">操作原因<span class="req">*</span></label><input class="input" name="reason" maxlength="300" required placeholder="例如：管理员遗失初始化链接" /></div>` +
      `<label class="check-line"><input type="checkbox" name="ack" required /><span>我确认重置该账号密码并踢下线</span></label>` +
      `<div class="inline-error" id="modalErr" hidden></div></form>`,
    `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
      `<button class="btn btn-primary" type="submit" form="admResetForm">生成新链接</button>`,
  );
  $('#admResetForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      const res = await apiFetch(`/api/v1/admin/admins/${adminId}/password-reset-link`, {
        method: 'POST',
        body: { admin_password: fd.get('admin_password'), reason: fd.get('reason'), ack: true },
      });
      openModal('新初始化链接已生成', '仅本次显示，请立即复制并发送给管理员。',
        `<div class="invite-box"><div class="invite-top"><span class="invite-token truncate">${esc(res.setup_url)}</span><button class="copy-btn" type="button" id="copyResetSetupBtn">${icon('copy')}复制链接</button></div><div class="invite-meta"><span>有效期至 ${fmtDateTime(res.expires_at)}</span></div></div>`,
        `<button class="btn btn-primary" type="button" data-modal-close>完成</button>`);
      $('#copyResetSetupBtn').addEventListener('click', () => copyText(res.setup_url, '已复制新初始化链接'));
      loadAdmins();
    } catch (err) {
      $('#modalErr').textContent = err.message;
      $('#modalErr').hidden = false;
    }
  });
}
```

- [ ] **Step 4: 删除与转让弹窗**

```js
function openAdminDeleteModal(adminId) {
  openModal('删除管理员账号', '仅从未创建邀请、重置或审批记录的管理员可删除；删除后不可恢复。',
    `<p class="confirm-copy">确定删除该管理员？该账号的全部会话将立即失效，审计日志会保留。</p>`,
    `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
      `<button class="btn btn-danger" type="button" id="confirmAdmDelete">确认删除</button>`);
  $('#confirmAdmDelete').addEventListener('click', async () => {
    try {
      await apiFetch(`/api/v1/admin/admins/${adminId}`, { method: 'DELETE' });
      closeModal();
      showToast('管理员已删除');
      loadAdmins();
    } catch (err) { showToast(err.message, 'warn'); }
  });
}

function openAdminTransferModal(adminId) {
  openModal('转让平台超级管理员', '当前超管将降为运维，目标管理员成为唯一超管；双方都需要重新登录。',
    `<form id="admTransferForm" class="guard-form">` +
      `<div class="field"><label class="field-label">当前管理员密码<span class="req">*</span></label><input class="input" type="password" name="admin_password" required /></div>` +
      `<div class="field"><label class="field-label">转让原因<span class="req">*</span></label><input class="input" name="reason" maxlength="300" required /></div>` +
      `<label class="check-line"><input type="checkbox" name="ack" required /><span>我确认转让超管并降级当前账号</span></label>` +
      `<div class="inline-error" id="modalErr" hidden></div></form>`,
    `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
      `<button class="btn btn-danger" type="submit" form="admTransferForm">确认转让</button>`);
  $('#admTransferForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      await apiFetch(`/api/v1/admin/admins/${adminId}/transfer-super`, {
        method: 'POST',
        body: { admin_password: fd.get('admin_password'), reason: fd.get('reason'), ack: true },
      });
      closeModal();
      showToast('超管已转让，请重新登录');
      forceLogout('超管已转让，请使用新超管账号登录');
    } catch (err) {
      $('#modalErr').textContent = err.message;
      $('#modalErr').hidden = false;
    }
  });
}
```

- [ ] **Step 5: 设置页自助改密**

在 `loadSettings` 的 `settingsAccountCard` 中加入：

```js
`<div class="config-actions" style="margin-top:12px">` +
  `<button class="btn btn-ghost btn-sm" type="button" id="changeNameBtn">修改姓名</button>` +
  `<button class="btn btn-ghost btn-sm" type="button" id="changePasswordBtn">修改密码</button>` +
`</div>`
```

事件：

```js
$('#changeNameBtn')?.addEventListener('click', () => {
  openModal('修改姓名', '姓名长度 1–20 字。',
    `<form id="changeNameForm" class="guard-form"><div class="field"><label class="field-label">新姓名</label><input class="input" name="name" maxlength="20" value="${esc(state.auth.admin.name)}" required /></div><div class="inline-error" id="modalErr" hidden></div></form>`,
    `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="changeNameForm">保存</button>`);
  $('#changeNameForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      const item = await apiFetch('/api/v1/admin/me', { method: 'PATCH', body: { name: fd.get('name') } });
      state.auth.admin.name = item.name;
      saveAuth(state.auth);
      closeModal();
      showToast('姓名已更新');
      loadSettings();
    } catch (err) { $('#modalErr').textContent = err.message; $('#modalErr').hidden = false; }
  });
});

$('#changePasswordBtn')?.addEventListener('click', () => {
  openModal('修改密码', '密码 12–64 位，修改后需要重新登录。',
    `<form id="changePwdForm" class="guard-form">` +
      `<div class="field"><label class="field-label">当前密码</label><input class="input" type="password" name="current_password" required /></div>` +
      `<div class="field"><label class="field-label">新密码</label><input class="input" type="password" name="new_password" minlength="12" maxlength="64" required /></div>` +
      `<div class="field"><label class="field-label">确认新密码</label><input class="input" type="password" name="confirm_password" minlength="12" maxlength="64" required /></div>` +
      `<div class="inline-error" id="modalErr" hidden></div></form>`,
    `<button class="btn btn-ghost" type="button" data-modal-close>取消</button><button class="btn btn-primary" type="submit" form="changePwdForm">保存并重新登录</button>`);
  $('#changePwdForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    if (fd.get('new_password') !== fd.get('confirm_password')) {
      $('#modalErr').textContent = '两次输入的新密码不一致';
      $('#modalErr').hidden = false;
      return;
    }
    try {
      await apiFetch('/api/v1/admin/auth/change-password', {
        method: 'POST',
        body: { current_password: fd.get('current_password'), new_password: fd.get('new_password') },
      });
      forceLogout('密码已修改，请重新登录');
    } catch (err) { $('#modalErr').textContent = err.message; $('#modalErr').hidden = false; }
  });
});
```

- [ ] **Step 6: 首次登录强制改密**

在 `handleLoginSubmit` 的 `saveAuth(data);` 之后加入：

```js
if (data.admin && data.admin.must_change_password) {
  openForcedPasswordChange();
  return;
}
```

新增：

```js
function openForcedPasswordChange() {
  openModal('首次登录必须修改密码', '当前账号仍使用初始密码，修改后才能进入管理后台。',
    `<form id="forcedPwdForm" class="guard-form">` +
      `<div class="field"><label class="field-label">当前密码</label><input class="input" type="password" name="current_password" required /></div>` +
      `<div class="field"><label class="field-label">新密码（12–64 位）</label><input class="input" type="password" name="new_password" minlength="12" maxlength="64" required /></div>` +
      `<div class="field"><label class="field-label">确认新密码</label><input class="input" type="password" name="confirm_password" minlength="12" maxlength="64" required /></div>` +
      `<div class="inline-error" id="modalErr" hidden></div></form>`,
    `<button class="btn btn-primary" type="submit" form="forcedPwdForm">修改并重新登录</button>`,
    { locked: true });
  $('#forcedPwdForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    if (fd.get('new_password') !== fd.get('confirm_password')) {
      $('#modalErr').textContent = '两次输入的新密码不一致';
      $('#modalErr').hidden = false;
      return;
    }
    try {
      await apiFetch('/api/v1/admin/auth/change-password', {
        method: 'POST',
        body: { current_password: fd.get('current_password'), new_password: fd.get('new_password') },
      });
      forceLogout('密码已修改，请重新登录');
    } catch (err) { $('#modalErr').textContent = err.message; $('#modalErr').hidden = false; }
  });
}
```

- [ ] **Step 7: 更新初始化页面密码长度**

`admin_setup.html` 把 `minlength="8"` 改为 `minlength="12"`，文案改为 12–64 位，并更新 JS 校验：

```js
if (p1.length < 12 || p1.length > 64) {
  errBox.textContent = '密码长度需在 12–64 个字符之间';
  ...
}
```

- [ ] **Step 8: 手工冒烟**

Run: `make server-build`
Expected: 编译通过。启动后按第 10.3 节手工流程验证。

- [ ] **Step 9: 提交**

```bash
git add server/internal/web/static/admin.js server/internal/web/templates/admin.html \
        server/internal/web/templates/admin_setup.html
git commit -m "feat(web): add admin lifecycle UI and forced password change"
```

---

## 任务 16：后台 UI——家庭紧急删除

**Files:**
- Modify: `server/internal/web/static/admin.js`

- [ ] **Step 1: 家庭详情抽屉增加危险区**

在家庭详情抽屉的操作按钮区加入（仅超管可见）：

```js
(hasRole('platform_super')
  ? `<button class="btn btn-danger btn-sm" type="button" id="purgeFamilyBtn">紧急删除家庭</button>`
  : '')
```

事件：

```js
$('#purgeFamilyBtn')?.addEventListener('click', () => openPurgeFamilyModal(s.family_code, s.name));
```

- [ ] **Step 2: 删除弹窗**

```js
function openPurgeFamilyModal(familyCode, familyName) {
  openModal(
    '紧急删除家庭',
    '此操作不可恢复：家庭资料、成员账号、宝宝档案、照护记录、成长记录、S3 文件都会被删除；审计日志保留 180 天，备份按 14 天策略自然过期。',
    `<form id="purgeFamilyForm" class="guard-form">` +
      `<div class="guard-warn">${icon('alert')}<div>请输入家庭 ID <strong class="mono">${esc(familyCode)}</strong> 以确认。</div></div>` +
      `<div class="field"><label class="field-label">确认家庭 ID<span class="req">*</span></label><input class="input mono" name="confirm_family_code" required /></div>` +
      `<div class="field"><label class="field-label">当前管理员密码<span class="req">*</span></label><input class="input" type="password" name="admin_password" required /></div>` +
      `<div class="field"><label class="field-label">删除原因<span class="req">*</span></label><select class="select" name="reason">` +
        `<option value="user_request">用户申请注销</option><option value="test_data">测试数据清理</option>` +
        `<option value="spam">垃圾/滥用家庭</option><option value="security">安全事件</option><option value="other">其他</option>` +
      `</select></div>` +
      `<div class="field"><label class="field-label">补充说明</label><input class="input" name="reason_detail" maxlength="200" /></div>` +
      `<label class="check-line"><input type="checkbox" name="ack" required /><span>我确认已了解删除范围与不可恢复性</span></label>` +
      `<div class="inline-error" id="modalErr" hidden></div></form>`,
    `<button class="btn btn-ghost" type="button" data-modal-close>取消</button>` +
      `<button class="btn btn-danger" type="submit" form="purgeFamilyForm">确认硬删除</button>`,
  );
  $('#purgeFamilyForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(e.target);
    try {
      await apiFetch(`/api/v1/admin/families/${encodeURIComponent(familyCode)}/purge`, {
        method: 'POST',
        body: {
          confirm_family_code: String(fd.get('confirm_family_code') || '').trim(),
          admin_password: fd.get('admin_password'),
          reason: fd.get('reason'),
          reason_detail: String(fd.get('reason_detail') || '').trim(),
          ack: true,
        },
      });
      closeModal();
      closeDrawer();
      showToast('家庭已硬删除');
      loadFamilies();
    } catch (err) {
      $('#modalErr').textContent = err.message;
      $('#modalErr').hidden = false;
    }
  });
}
```

- [ ] **Step 3: 提交**

```bash
git add server/internal/web/static/admin.js
git commit -m "feat(web): add family emergency purge UI"
```

---

## 任务 17：更新现有测试与 harness

**Files:**
- Modify: `server/tests/integration_test.go`
- Modify: `server/tests/security_and_bugfix_test.go`
- Modify: `server/tests/v11_m2_m3_test.go`（如创建超管）

- [ ] **Step 1: harness 归一化 bootstrap 管理员**

在 `setupHarness` 的 `service.Bootstrap` 之后加入：

```go
_, _ = pg.Pool.Exec(ctx, `UPDATE admin_users SET must_change_password = FALSE WHERE lower(email) = lower($1)`, cfg.BootstrapAdminEmail)
```

这样既有测试继续使用普通 token；首次登录强制改密由独立测试覆盖。

- [ ] **Step 2: 把创建第二个 `platform_super` 的测试改为 `ops`**

Run: `grep -rn '"role": *"platform_super"' server/tests`
Expected: 找到所有位置。把“为了审批而创建第二超管”的用例改为 `ops`；真正测试“创建超管被拒绝”的用例保留并断言 `409`。

- [ ] **Step 3: 更新 `adminLogin` helper**

如果登录响应带 `must_change_password=true`，helper 不应继续访问后台。保持 helper 原样，由 harness 归一化；新增测试直接断言受限 token。

- [ ] **Step 4: 运行现有测试**

Run: `cd server && go test ./tests/ -v`
Expected: 通过；外部依赖不可达时 skip。

- [ ] **Step 5: 提交**

```bash
git add server/tests/
git commit -m "test(server): align admin tests with single super admin"
```

---

## 任务 18：新增集成测试

**Files:**
- Create: `server/tests/admin_lifecycle_test.go`

- [ ] **Step 1: 写测试骨架**

```go
package tests

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
)

func TestAdminSingleSuperTransferAndForcedPassword(t *testing.T) {
	h := setupHarness(t)
	ctx := context.Background()
	admin := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	auth := map[string]string{"Authorization": "Bearer " + admin.Tokens.AccessToken}

	// create ops
	var created domain.AdminCreateResult
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "运维甲", "email": "it_ops_t42@example.com", "role": "ops",
	}, auth), http.StatusCreated, &created)

	// creating super must fail
	rec := h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "第二超管", "email": "it_super_t42@example.com", "role": "platform_super",
	}, auth)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 creating second super, got %d body=%s", rec.Code, rec.Body.String())
	}

	// transfer super to ops
	targetID := created.Admin.ID
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins/"+targetID+"/transfer-super", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword, "reason": "IT-转让超管测试", "ack": true,
	}, auth), http.StatusOK, nil)

	// old token invalid
	if rec := h.doReq(http.MethodGet, "/api/v1/admin/me", nil, auth); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old super token invalid, got %d", rec.Code)
	}

	_ = ctx
}
```

- [ ] **Step 2: 首次登录强制改密测试**

使用独立 harness 时，bootstrap 管理员已被归一化。先直接把当前超管置为 `must_change_password=TRUE`，再登录：

```go
func TestForcedPasswordChangeScope(t *testing.T) {
	h := setupHarness(t)
	_, err := h.pg.Pool.Exec(context.Background(),
		`UPDATE admin_users SET must_change_password = TRUE WHERE lower(email)=lower($1)`, h.cfg.BootstrapAdminEmail)
	if err != nil { t.Fatal(err) }

	resp := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	auth := map[string]string{"Authorization": "Bearer " + resp.Tokens.AccessToken}

	if rec := h.doReq(http.MethodGet, "/api/v1/admin/dashboard", nil, auth); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 before password change, got %d", rec.Code)
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/auth/change-password", map[string]any{
		"current_password": h.cfg.BootstrapAdminPassword,
		"new_password":     "NewStrongPass!2026",
	}, auth), http.StatusOK, nil)

	// old token invalid after token_version bump
	if rec := h.doReq(http.MethodGet, "/api/v1/admin/me", nil, auth); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old token invalid, got %d", rec.Code)
	}
	// restore password for cleanup
	_, _ = h.pg.Pool.Exec(context.Background(),
		`UPDATE admin_users SET password_hash = (SELECT password_hash FROM admin_users WHERE lower(email)=lower($1)) WHERE FALSE`, h.cfg.BootstrapAdminEmail)
}
```

> 第二段“恢复密码”不完整；实际实现时改为在测试结束时直接调用 `domain.HashPassword(h.cfg.BootstrapAdminPassword)` 并 `UPDATE admin_users SET password_hash=$1, must_change_password=FALSE`。计划执行时写完整，不留占位。

- [ ] **Step 3: 重发链接与删除资格测试**

```go
func TestResetLinkInvalidatesOldAndDeleteEligibility(t *testing.T) {
	h := setupHarness(t)
	admin := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	auth := map[string]string{"Authorization": "Bearer " + admin.Tokens.AccessToken}

	var created domain.AdminCreateResult
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "客服乙", "email": "it_support_t43@example.com", "role": "support",
	}, auth), http.StatusCreated, &created)

	oldToken := strings.Split(created.SetupURL, "token=")[1]

	var reset domain.AdminCreateResult
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins/"+created.Admin.ID+"/password-reset-link", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword, "reason": "IT-重发链接测试", "ack": true,
	}, auth), http.StatusOK, &reset)
	newToken := strings.Split(reset.SetupURL, "token=")[1]

	if rec := h.doReq(http.MethodPost, "/api/v1/admin/auth/setup", map[string]any{
		"token": oldToken, "new_password": "NewStrongPass!2026",
	}, nil); rec.Code != http.StatusGone {
		t.Fatalf("expected old setup token 410, got %d", rec.Code)
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/auth/setup", map[string]any{
		"token": newToken, "new_password": "NewStrongPass!2026",
	}, nil), http.StatusOK, nil)

	// no business history -> can delete
	h.mustJSON(h.doReq(http.MethodDelete, "/api/v1/admin/admins/"+created.Admin.ID, nil, auth), http.StatusNoContent, nil)
}
```

- [ ] **Step 4: 家庭硬删测试**

```go
func TestAdminPurgeFamily(t *testing.T) {
	h := setupHarness(t)
	admin := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	auth := map[string]string{"Authorization": "Bearer " + admin.Tokens.AccessToken}

	code, _ := h.createFamily(t, "it_purge_t44@example.com", "妈妈")
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/families/"+code+"/purge", map[string]any{
		"confirm_family_code": code,
		"admin_password":      h.cfg.BootstrapAdminPassword,
		"reason":              "test_data",
		"reason_detail":       "IT-硬删测试",
		"ack":                 true,
	}, auth), http.StatusOK, nil)

	if rec := h.doReq(http.MethodGet, "/api/v1/admin/families/"+code, nil, auth); rec.Code != http.StatusNotFound {
		t.Fatalf("expected family 404 after purge, got %d", rec.Code)
	}
}
```

`createFamily` 若不存在，在测试文件中实现：复用现有注册 helper 或直接调用 `POST /api/v1/auth/register-family`，返回 `family_code`。

- [ ] **Step 5: 运行新测试**

Run: `cd server && go test ./tests/ -run 'TestAdmin|TestForced|TestReset' -v`
Expected: PASS 或外部依赖不可达时 skip。

- [ ] **Step 6: 提交**

```bash
git add server/tests/admin_lifecycle_test.go
git commit -m "test(server): cover admin lifecycle and family purge"
```

---

## 任务 19：同步 API-SPEC 与 PRD

**Files:**
- Modify: `docs/API-SPEC.md`
- Modify: `docs/PRD.md`

- [ ] **Step 1: API-SPEC 5.2 权限矩阵**

增加行：

```markdown
| 高风险运维申请审批 | ✅ | ✅ | ❌ |
| 紧急硬删家庭 | ✅ | ❌ | ❌ |
| 重置管理员密码 / 重发初始化链接 | ✅ | ❌ | ❌ |
| 转让平台超级管理员 | ✅ | ❌ | ❌ |
```

并注明“唯一 active 超管；审批人 ≠ 申请人”。

- [ ] **Step 2: 新增管理员生命周期章节**

写入：自助改密、修改姓名/邮箱、重发链接、硬删条件、唯一超管、受限 token、`MUST_CHANGE_PASSWORD`/`TWO_FA_SETUP_REQUIRED` 错误码。

- [ ] **Step 3: Redis Key 表增加**

```markdown
| 管理员当前初始化链接索引 | `admin:setup:current:{admin_id}` | 24 小时 | 重发链接时删除旧 `admin:setup:{token_hash}` |
```

- [ ] **Step 4: PRD 管理后台章节**

写入：账号页“重置密码/删除/转让超管”、设置页“修改姓名/密码”、首次登录强制改密、家庭详情“紧急删除家庭”、初始超管环境变量与默认口令策略。

- [ ] **Step 5: 提交**

```bash
git add docs/API-SPEC.md docs/PRD.md
git commit -m "docs: document admin lifecycle and family purge"
```

---

## 任务 20：全量验证与收尾

**Files:** 无新增

- [ ] **Step 1: 契约校验**

Run: `make validate-openapi`
Expected: 退出码 `0`。

- [ ] **Step 2: 迁移测试**

Run: `make test-migrations`
Expected: `all migration tests passed`。

- [ ] **Step 3: Go 静态检查与测试**

Run: `make server-vet && make server-test && make server-build`
Expected: 全部通过；若本机缺少 PostgreSQL/Redis/MinIO，集成测试 skip，单元测试必须通过。

- [ ] **Step 4: 综合检查**

Run: `make check-all`
Expected: 退出码 `0`。

- [ ] **Step 5: 手工冒烟**

按 spec 第 10.3 节执行：

1. 全新数据库启动 → 默认超管登录 → 强制改密 → 重新登录 → 强制 2FA → 进入后台。
2. 创建 ops → 复制链接 → 完成设置 → 超管重发链接 → 旧链接失效。
3. 创建测试家庭 → 停用 → 紧急硬删 → 列表/详情 404，审计可见。
4. ops 审批超管提交的重启申请通过；超管自批 403；support 审批 403。

- [ ] **Step 6: 最终提交**

```bash
git status --short
git add -A
git commit -m "feat(server): complete admin lifecycle family purge and bootstrap hardening"
```

---

## 自检记录

- **Spec 覆盖：** 唯一超管/转让/break-glass（任务 10、11）、自助改密与资料（任务 7）、重发链接（任务 8）、无历史硬删（任务 9）、家庭两阶段与紧急硬删（任务 13、14）、初始超管强制改密（任务 11）、权限码（任务 3）、ops 审批（任务 12）、UI（任务 15、16）、契约与文档（任务 1、19）、测试（任务 2、17、18、20）。
- **类型一致性：** `AdminPrincipal.Scope` 在 JWT、服务、中间件统一使用；`AdminRecord.MustChangePassword` 在仓储与服务统一；`FamilyPurgeRequest` 在契约、domain、handler、service 统一。
- **无占位：** 所有新增接口、迁移、关键函数、测试命令均已给出；任务 18 的测试恢复密码片段需在执行时补全为实际 SQL，已特别标注。
