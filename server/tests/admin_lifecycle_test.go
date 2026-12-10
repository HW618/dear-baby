package tests

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
)

const (
	lifecycleOpsPassword     = "V7!kQ2#pL9@xN4"
	lifecycleSupportPassword = "R4$mW8&tY2!pQ6"
	lifecycleFamilyPassword  = "FamilyStrongPass!2026"
)

func uniqueAdminEmail(prefix string) string {
	return fmt.Sprintf("it_lc_%s_%d@example.com", prefix, time.Now().UnixNano())
}

func adminAuthHeader(t *testing.T, h *testHarness, email, password string) (domain.AdminAuthResponse, map[string]string) {
	t.Helper()
	resp := h.adminLogin(email, password, "")
	return resp, map[string]string{"Authorization": "Bearer " + resp.Tokens.AccessToken}
}

func TestAdminSingleSuperTransferAndForcedPassword(t *testing.T) {
	h := setupHarness(t)
	admin, auth := adminAuthHeader(t, h, h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword)

	opsEmail := uniqueAdminEmail("ops")
	var created domain.AdminCreateResult
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "运维甲", "email": opsEmail, "role": "ops", "force_twofa_setup": false,
	}, auth), http.StatusCreated, &created)
	t.Cleanup(func() {
		_, _ = h.pg.Pool.Exec(context.Background(), `DELETE FROM admin_users WHERE id = $1`, created.Admin.ID)
	})

	// A second platform_super must be rejected.
	rec := h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "第二超管", "email": uniqueAdminEmail("super"), "role": "platform_super",
	}, auth)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 creating second super, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Complete the ops account setup.
	setupToken := strings.Split(created.SetupURL, "token=")[1]
	var opsAuth domain.AdminAuthResponse
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/auth/setup", map[string]any{
		"token": setupToken, "new_password": lifecycleOpsPassword,
	}, nil), http.StatusOK, &opsAuth)

	// Transfer super from the bootstrap admin to ops.
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins/"+created.Admin.ID+"/transfer-super", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword,
		"reason":         "IT-转让超管测试",
		"ack":            true,
	}, auth), http.StatusOK, nil)

	// Old super token is now invalid.
	if rec := h.doReq(http.MethodGet, "/api/v1/admin/me", nil, auth); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old super token invalid, got %d", rec.Code)
	}

	// The target is now the only super.
	_, opsSuperAuth := adminAuthHeader(t, h, opsEmail, lifecycleOpsPassword)
	var me domain.AdminUserItem
	h.mustJSON(h.doReq(http.MethodGet, "/api/v1/admin/me", nil, opsSuperAuth), http.StatusOK, &me)
	if me.Role != domain.AdminRolePlatformSuper {
		t.Fatalf("expected target role platform_super, got %s", me.Role)
	}

	// Transfer back so shared test state keeps the bootstrap admin as super.
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins/"+admin.Admin.ID+"/transfer-super", map[string]any{
		"admin_password": lifecycleOpsPassword,
		"reason":         "IT-归还超管测试",
		"ack":            true,
	}, opsSuperAuth), http.StatusOK, nil)
}

func TestForcedPasswordChangeScope(t *testing.T) {
	h := setupHarness(t)
	ctx := context.Background()
	email := uniqueAdminEmail("force")
	var created domain.AdminCreateResult
	_, auth := adminAuthHeader(t, h, h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword)
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "客服丙", "email": email, "role": "support",
	}, auth), http.StatusCreated, &created)
	t.Cleanup(func() {
		_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM admin_users WHERE id = $1`, created.Admin.ID)
	})

	setupToken := strings.Split(created.SetupURL, "token=")[1]
	var scoped domain.AdminAuthResponse
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/auth/setup", map[string]any{
		"token": setupToken, "new_password": lifecycleSupportPassword,
	}, nil), http.StatusOK, &scoped)

	// Force a password change and invalidate the setup token.
	var ver int64
	if err := h.pg.Pool.QueryRow(ctx, `
		UPDATE admin_users
		SET must_change_password = TRUE, token_version = token_version + 1
		WHERE id = $1
		RETURNING token_version
	`, created.Admin.ID).Scan(&ver); err != nil {
		t.Fatal(err)
	}
	_ = h.rdb.SetAdminTokenVersion(ctx, created.Admin.ID, ver, 2*time.Hour)

	scopedLogin := h.adminLogin(email, lifecycleSupportPassword, "")
	if !scopedLogin.Admin.MustChangePassword {
		t.Fatal("expected must_change_password in login response")
	}
	scopedAuth := map[string]string{"Authorization": "Bearer " + scopedLogin.Tokens.AccessToken}
	if rec := h.doReq(http.MethodGet, "/api/v1/admin/dashboard", nil, scopedAuth); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 before password change, got %d", rec.Code)
	}

	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/auth/change-password", map[string]any{
		"current_password": lifecycleSupportPassword,
		"new_password":     "NewSupportPass!2026",
	}, scopedAuth), http.StatusOK, nil)

	if rec := h.doReq(http.MethodGet, "/api/v1/admin/me", nil, scopedAuth); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old token invalid after change, got %d", rec.Code)
	}
}

func TestAdminResetLinkInvalidatesOldAndDeleteEligibility(t *testing.T) {
	h := setupHarness(t)
	_, auth := adminAuthHeader(t, h, h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword)

	email := uniqueAdminEmail("support")
	var created domain.AdminCreateResult
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins", map[string]any{
		"name": "客服乙", "email": email, "role": "support",
	}, auth), http.StatusCreated, &created)

	oldToken := strings.Split(created.SetupURL, "token=")[1]

	var reset domain.AdminCreateResult
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/admins/"+created.Admin.ID+"/password-reset-link", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword,
		"reason":         "IT-重发链接测试",
		"ack":            true,
	}, auth), http.StatusOK, &reset)
	newToken := strings.Split(reset.SetupURL, "token=")[1]

	if rec := h.doReq(http.MethodPost, "/api/v1/admin/auth/setup", map[string]any{
		"token": oldToken, "new_password": lifecycleSupportPassword,
	}, nil); rec.Code != http.StatusGone {
		t.Fatalf("expected old setup token 410, got %d body=%s", rec.Code, rec.Body.String())
	}
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/auth/setup", map[string]any{
		"token": newToken, "new_password": lifecycleSupportPassword,
	}, nil), http.StatusOK, nil)

	// No business history -> hard delete is allowed.
	h.mustJSON(h.doReq(http.MethodDelete, "/api/v1/admin/admins/"+created.Admin.ID, nil, auth), http.StatusNoContent, nil)
}

func TestAdminPurgeFamily(t *testing.T) {
	h := setupHarness(t)
	_, auth := adminAuthHeader(t, h, h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword)

	suffix := time.Now().UnixNano() % 1_000_000_000
	familyCode := fmt.Sprintf("it_lc_%d", suffix)
	email := fmt.Sprintf("it_lc_family_%d@example.com", time.Now().UnixNano())
	var sess domain.AuthSessionResponse
	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          email,
		Password:       lifecycleFamilyPassword,
		FamilyCode:     familyCode,
		FamilyName:     "IT家庭",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby: domain.RegisterBabyInput{
			Nickname: "测试宝宝",
			Gender:   "girl",
			Birthday: "2026-01-01",
		},
	}, nil), http.StatusCreated, &sess)
	code := sess.Family.FamilyCode

	h.mustJSON(h.doReq(http.MethodPost, "/api/v1/admin/families/"+code+"/purge", map[string]any{
		"confirm_family_code": code,
		"admin_password":      h.cfg.BootstrapAdminPassword,
		"reason":              "test_data",
		"reason_detail":       "IT-硬删测试",
		"ack":                 true,
	}, auth), http.StatusOK, nil)

	if rec := h.doReq(http.MethodGet, "/api/v1/admin/families/"+code, nil, auth); rec.Code != http.StatusNotFound {
		t.Fatalf("expected family 404 after purge, got %d body=%s", rec.Code, rec.Body.String())
	}
}
