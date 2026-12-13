package service

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

type AdminAuthService struct {
	cfg               config.Config
	adminAuthRepo     *repo.AdminAuthRepo
	pg                *repo.Postgres
	redis             repo.EphemeralStore
	jwt               *JWTService
	adminPathResolver func(context.Context) string
}

func (s *AdminAuthService) SetAdminPathResolver(fn func(context.Context) string) {
	s.adminPathResolver = fn
}

func NewAdminAuthService(cfg config.Config, adminAuthRepo *repo.AdminAuthRepo, pg *repo.Postgres, redis repo.EphemeralStore, jwt *JWTService) *AdminAuthService {
	return &AdminAuthService{
		cfg:           cfg,
		adminAuthRepo: adminAuthRepo,
		pg:            pg,
		redis:         redis,
		jwt:           jwt,
	}
}

func (s *AdminAuthService) GenerateCaptcha(ctx context.Context) (captchaID, dataURL string, expiresIn int, err error) {
	code, dataURL, err := domain.GenerateSVGCaptcha()
	if err != nil {
		return "", "", 0, err
	}
	captchaID = uuid.NewString()
	ttl := 5 * time.Minute
	if err := s.redis.StoreCaptcha(ctx, captchaID, code, ttl); err != nil {
		return "", "", 0, err
	}
	return captchaID, dataURL, int(ttl.Seconds()), nil
}

func (s *AdminAuthService) Login(ctx context.Context, email, password, captchaID, captchaCode, totpCode, userAgent, clientIP string) (domain.AdminAuthResponse, error) {
	var out domain.AdminAuthResponse
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || len(password) < 6 {
		return out, domain.ErrValidation("请填写完整登录信息")
	}

	ok, err := s.redis.VerifyAndConsumeCaptcha(ctx, captchaID, captchaCode)
	if err != nil {
		return out, err
	}
	if !ok {
		return out, domain.ErrUnauthorized("图形验证码错误或已过期")
	}

	ipFailKey := "rl:login:admin:" + clientIP
	if cnt, _ := s.redis.GetInt(ctx, ipFailKey); cnt >= 10 {
		return out, domain.ErrRateLimited("管理员登录失败次数过多，请稍后再试")
	}

	rec, err := s.adminAuthRepo.FindAdminByEmail(ctx, email)
	if err != nil || !domain.VerifyPassword(rec.PasswordHash, password) {
		_, _ = s.redis.IncrWithTTL(ctx, ipFailKey, 15*time.Minute)
		return out, domain.ErrUnauthorized("管理员邮箱或密码错误")
	}
	if rec.Item.Status != domain.AdminStatusActive {
		return out, domain.ErrForbidden("管理员账号已停用")
	}

	now := time.Now().UTC()
	if rec.Item.TwoFAEnabled {
		if strings.TrimSpace(totpCode) == "" {
			return out, domain.NewAppError(401, domain.ErrCodeTwoFARequired, "请输入 6 位两步验证码")
		}
		if rec.TwoFASecretEnc == nil {
			return out, domain.ErrInternal("2FA 密钥状态异常")
		}
		secret, err := domain.DecryptString(s.cfg.TOTPEncKey, *rec.TwoFASecretEnc)
		if err != nil || !domain.VerifyTOTP(secret, totpCode, now) {
			return out, domain.ErrUnauthorized("两步验证码错误")
		}
	}

	_ = s.redis.Del(ctx, ipFailKey)
	refreshRaw, err := domain.RandomURLToken(32)
	if err != nil {
		return out, err
	}
	if err := s.adminAuthRepo.CreateAdminSession(ctx, rec.Item.ID, domain.SHA256Hex(refreshRaw), userAgent, clientIP, now.Add(s.cfg.AdminRefreshTTL)); err != nil {
		return out, err
	}

	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &rec.Item.ID,
		ActorLabel:  rec.Item.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    rec.Item.ID,
		TargetLabel: rec.Item.Email,
		Action:      "登录管理后台",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})

	return s.buildAdminAuthResponse(ctx, rec, refreshRaw, now)
}

func (s *AdminAuthService) Refresh(ctx context.Context, refreshToken, userAgent, clientIP string) (domain.AuthTokens, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return domain.AuthTokens{}, domain.ErrUnauthorized("缺少 refresh_token")
	}
	now := time.Now().UTC()
	newRefresh, err := domain.RandomURLToken(32)
	if err != nil {
		return domain.AuthTokens{}, err
	}
	rec, err := s.adminAuthRepo.RotateAdminRefreshToken(ctx, domain.SHA256Hex(strings.TrimSpace(refreshToken)), domain.SHA256Hex(newRefresh), userAgent, clientIP, now.Add(s.cfg.AdminRefreshTTL))
	if err != nil {
		return domain.AuthTokens{}, err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, rec.Item.ID, rec.TokenVersion, s.cfg.JWTAccessTTL)
	access, err := s.jwt.SignAdminAccess(domain.AdminPrincipal{
		AdminID:            rec.Item.ID,
		Email:              rec.Item.Email,
		Name:               rec.Item.Name,
		Role:               rec.Item.Role,
		TokenVersion:       rec.TokenVersion,
		TwoFASetupRequired: rec.ForceTwoFASetup && !rec.Item.TwoFAEnabled,
		Scope:              adminScope(rec),
	}, now)
	if err != nil {
		return domain.AuthTokens{}, err
	}
	return domain.AuthTokens{
		AccessToken:      access,
		RefreshToken:     newRefresh,
		ExpiresInSeconds: s.jwt.AccessTTLSeconds(),
	}, nil
}

func (s *AdminAuthService) SetupAccount(ctx context.Context, rawToken, newPassword, userAgent, clientIP string) (domain.AdminAuthResponse, error) {
	if err := domain.ValidateAdminPassword(newPassword, ""); err != nil {
		return domain.AdminAuthResponse{}, err
	}
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return domain.AdminAuthResponse{}, domain.ErrGone("初始化链接无效或已过期")
	}
	adminID, ok, err := s.redis.ConsumeAdminSetupToken(ctx, domain.SHA256Hex(token))
	if err != nil {
		return domain.AdminAuthResponse{}, err
	}
	if !ok || adminID == "" {
		return domain.AdminAuthResponse{}, domain.ErrGone("初始化链接已使用或已过期")
	}

	pwdHash, err := domain.HashPassword(newPassword)
	if err != nil {
		return domain.AdminAuthResponse{}, err
	}
	refreshRaw, err := domain.RandomURLToken(32)
	if err != nil {
		return domain.AdminAuthResponse{}, err
	}
	now := time.Now().UTC()
	rec, err := s.adminAuthRepo.CompleteAdminSetup(ctx, adminID, pwdHash, domain.SHA256Hex(refreshRaw), userAgent, clientIP, now.Add(s.cfg.AdminRefreshTTL))
	if err != nil {
		return domain.AdminAuthResponse{}, err
	}

	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &rec.Item.ID,
		ActorLabel:  rec.Item.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    rec.Item.ID,
		TargetLabel: rec.Item.Email,
		Action:      "完成管理员首次密码设置并登录",
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})

	return s.buildAdminAuthResponse(ctx, rec, refreshRaw, now)
}

func (s *AdminAuthService) Logout(ctx context.Context, p domain.AdminPrincipal, clientIP string) error {
	newVer, err := s.adminAuthRepo.RevokeAllAdminSessions(ctx, p.AdminID)
	if err != nil {
		return err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, p.AdminID, newVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    p.AdminID,
		TargetLabel: p.Email,
		Action:      "退出管理后台",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminAuthService) Get2FAStatus(ctx context.Context, p domain.AdminPrincipal) (enabled, forced bool, err error) {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return false, false, err
	}
	return rec.Item.TwoFAEnabled, rec.ForceTwoFASetup, nil
}

func (s *AdminAuthService) Init2FA(ctx context.Context, p domain.AdminPrincipal, adminPassword, totpCode string) (secret, otpauthURL, qrDataURL string, err error) {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return "", "", "", err
	}
	if rec.Item.TwoFAEnabled {
		// Re-binding an enabled 2FA secret must be authorized by the current
		// password or the current authenticator, otherwise a stolen access
		// token alone would be enough to take over the second factor.
		verified := adminPassword != "" && domain.VerifyPassword(rec.PasswordHash, adminPassword)
		if !verified && totpCode != "" && rec.TwoFASecretEnc != nil {
			if currentSecret, derr := domain.DecryptString(s.cfg.TOTPEncKey, *rec.TwoFASecretEnc); derr == nil {
				verified = domain.VerifyTOTP(currentSecret, totpCode, time.Now().UTC())
			}
		}
		if !verified {
			return "", "", "", domain.ErrForbidden("已启用两步验证，重新绑定须先校验当前密码或两步验证码")
		}
	}
	secret, otpauthURL, err = domain.GenerateTOTPSecret("亲亲宝贝管理后台", p.Email)
	if err != nil {
		return "", "", "", err
	}
	qrDataURL, err = domain.GenerateQRCodeDataURL(otpauthURL, 240)
	if err != nil {
		return "", "", "", err
	}
	enc, err := domain.EncryptString(s.cfg.TOTPEncKey, secret)
	if err != nil {
		return "", "", "", err
	}
	if err := s.adminAuthRepo.SetAdminTwoFASecret(ctx, p.AdminID, enc); err != nil {
		return "", "", "", err
	}
	return secret, otpauthURL, qrDataURL, nil
}

func (s *AdminAuthService) Enable2FA(ctx context.Context, p domain.AdminPrincipal, totpCode, clientIP string) error {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return err
	}
	if rec.TwoFASecretEnc == nil || *rec.TwoFASecretEnc == "" {
		return domain.ErrValidation("请先初始化两步验证密钥")
	}
	secret, err := domain.DecryptString(s.cfg.TOTPEncKey, *rec.TwoFASecretEnc)
	if err != nil || !domain.VerifyTOTP(secret, totpCode, time.Now().UTC()) {
		return domain.ErrUnauthorized("两步验证码不正确")
	}
	if err := s.adminAuthRepo.SetAdminTwoFAEnabled(ctx, p.AdminID, true); err != nil {
		return err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    p.AdminID,
		TargetLabel: p.Email,
		Action:      "启用两步验证 (2FA)",
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminAuthService) Disable2FA(ctx context.Context, p domain.AdminPrincipal, adminPassword, totpCode, clientIP string) error {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return err
	}
	if rec.ForceTwoFASetup {
		return domain.ErrForbidden("当前账号已被策略强制开启两步验证，无法关闭")
	}
	if !domain.VerifyPassword(rec.PasswordHash, adminPassword) {
		return domain.ErrUnauthorized("管理员密码不正确")
	}
	if rec.Item.TwoFAEnabled && rec.TwoFASecretEnc != nil {
		secret, err := domain.DecryptString(s.cfg.TOTPEncKey, *rec.TwoFASecretEnc)
		if err != nil || !domain.VerifyTOTP(secret, totpCode, time.Now().UTC()) {
			return domain.ErrUnauthorized("两步验证码不正确")
		}
	}
	if err := s.adminAuthRepo.SetAdminTwoFAEnabled(ctx, p.AdminID, false); err != nil {
		return err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    p.AdminID,
		TargetLabel: p.Email,
		Action:      "关闭两步验证 (2FA)",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminAuthService) ListAdmins(ctx context.Context, p domain.AdminPrincipal) ([]domain.AdminUserItem, error) {
	if !domain.HasPermission(p.Role, domain.PermAdminRead) {
		return nil, domain.ErrForbidden("当前角色无权查看管理员列表")
	}
	return s.adminAuthRepo.ListAdmins(ctx, p.AdminID)
}

func (s *AdminAuthService) CreateAdmin(ctx context.Context, p domain.AdminPrincipal, name, email, role string, forceTwoFA bool, clientIP string) (domain.AdminCreateResult, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.AdminCreateResult{}, domain.ErrForbidden("仅平台超级管理员可创建管理员账号")
	}
	if role == domain.AdminRolePlatformSuper {
		return domain.AdminCreateResult{}, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "平台超级管理员唯一，请使用转让超管")
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 20 {
		return domain.AdminCreateResult{}, domain.ErrValidation("管理员姓名长度需在 1–20 字之间")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if _, err := mail.ParseAddress(email); err != nil {
		return domain.AdminCreateResult{}, domain.ErrValidation("邮箱格式不正确")
	}
	if role != domain.AdminRoleOps && role != domain.AdminRoleSupport {
		return domain.AdminCreateResult{}, domain.ErrValidation("管理员角色无效")
	}

	tempPwd, err := domain.RandomStrongPassword(16)
	if err != nil {
		return domain.AdminCreateResult{}, err
	}
	tempHash, err := domain.HashPassword(tempPwd)
	if err != nil {
		return domain.AdminCreateResult{}, err
	}

	item, err := s.adminAuthRepo.CreateAdmin(ctx, name, email, role, tempHash, forceTwoFA)
	if err != nil {
		return domain.AdminCreateResult{}, err
	}

	rawSetupTok, err := domain.RandomURLToken(24)
	if err != nil {
		return domain.AdminCreateResult{}, err
	}
	ttl := 24 * time.Hour
	setupHash := domain.SHA256Hex(rawSetupTok)
	if err := s.redis.StoreAdminSetupToken(ctx, setupHash, item.ID, ttl); err != nil {
		return domain.AdminCreateResult{}, err
	}
	if err := s.redis.StoreAdminSetupCurrent(ctx, item.ID, setupHash, ttl); err != nil {
		return domain.AdminCreateResult{}, err
	}
	adminPath := s.cfg.AdminPath
	if adminPath == "" {
		adminPath = "/admin"
	}
	if s.adminPathResolver != nil {
		if resolved := strings.TrimSpace(s.adminPathResolver(ctx)); resolved != "" {
			adminPath = resolved
		}
	}
	setupURL := fmt.Sprintf("%s%s/setup?token=%s", s.cfg.PublicBaseURL, adminPath, rawSetupTok)
	expiresAt := time.Now().UTC().Add(ttl)

	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    item.ID,
		TargetLabel: fmt.Sprintf("%s (%s)", item.Name, item.Email),
		Action:      "创建管理员账号并生成 24h 设置链接",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})

	return domain.AdminCreateResult{
		Admin:     item,
		SetupURL:  setupURL,
		ExpiresAt: expiresAt,
	}, nil
}

func (s *AdminAuthService) UpdateAdminRole(ctx context.Context, p domain.AdminPrincipal, targetID, role, clientIP string) (domain.AdminUserItem, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.AdminUserItem{}, domain.ErrForbidden("仅平台超级管理员可修改管理员角色")
	}
	if role == domain.AdminRolePlatformSuper {
		return domain.AdminUserItem{}, domain.ErrConflict(domain.ErrCodeSuperAdminExists, "平台超级管理员唯一，请使用转让超管")
	}
	if role != domain.AdminRoleOps && role != domain.AdminRoleSupport {
		return domain.AdminUserItem{}, domain.ErrValidation("管理员角色无效")
	}
	if targetID == p.AdminID {
		return domain.AdminUserItem{}, domain.ErrForbidden("不能修改自己的角色")
	}
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil {
		return domain.AdminUserItem{}, err
	}
	if target.Item.Role == domain.AdminRolePlatformSuper {
		return domain.AdminUserItem{}, domain.ErrForbidden("不能直接降级平台超级管理员，请先转让超管")
	}
	item, newVer, err := s.adminAuthRepo.UpdateAdminRole(ctx, targetID, role)
	if err != nil {
		return domain.AdminUserItem{}, err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    item.ID,
		TargetLabel: item.Email,
		Action:      "修改管理员角色为 " + role,
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return item, nil
}

func (s *AdminAuthService) KickAdmin(ctx context.Context, p domain.AdminPrincipal, targetID, clientIP string) error {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.ErrForbidden("仅平台超级管理员可强制下线管理员")
	}
	newVer, err := s.adminAuthRepo.RevokeAllAdminSessions(ctx, targetID)
	if err != nil {
		return err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    targetID,
		TargetLabel: targetID,
		Action:      "强制下线管理员会话",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminAuthService) UpdateAdminStatus(ctx context.Context, p domain.AdminPrincipal, targetID, status, reason, clientIP string) (domain.AdminUserItem, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.AdminUserItem{}, domain.ErrForbidden("仅平台超级管理员可停用或启用管理员")
	}
	if status != domain.AdminStatusActive && status != domain.AdminStatusDisabled {
		return domain.AdminUserItem{}, domain.ErrValidation("状态枚举无效")
	}
	if targetID == p.AdminID && status == domain.AdminStatusDisabled {
		return domain.AdminUserItem{}, domain.ErrForbidden("不能停用自己")
	}
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil {
		return domain.AdminUserItem{}, err
	}
	if target.Item.Role == domain.AdminRolePlatformSuper && status == domain.AdminStatusDisabled {
		return domain.AdminUserItem{}, domain.NewAppError(http.StatusForbidden, domain.ErrCodeLastSuperProtected, "不能停用唯一平台超级管理员")
	}
	item, newVer, err := s.adminAuthRepo.UpdateAdminStatus(ctx, targetID, status, reason)
	if err != nil {
		return domain.AdminUserItem{}, err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    item.ID,
		TargetLabel: item.Email,
		Action:      "设置管理员状态为 " + status,
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return item, nil
}

func (s *AdminAuthService) VerifyAdminTokenActive(ctx context.Context, p domain.AdminPrincipal) (string, error) {
	// Always read runtime flags from the database. The Redis token-version cache
	// only tells us whether the session was revoked; it cannot express the
	// must-change-password/2FA scopes, and trusting it would let an old full
	// token bypass a freshly enforced password change.
	dbVer, status, _, twoFAEnabled, forceTwoFA, mustChange, err := s.adminAuthRepo.GetAdminRuntimeStatus(ctx, p.AdminID)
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
	return domain.AdminScopeFull, nil
}

func adminScope(rec repo.AdminRecord) string {
	if rec.MustChangePassword {
		return domain.AdminScopePasswordChange
	}
	if rec.ForceTwoFASetup && !rec.Item.TwoFAEnabled {
		return domain.AdminScopeTwoFASetup
	}
	return domain.AdminScopeFull
}

func (s *AdminAuthService) buildAdminAuthResponse(ctx context.Context, rec repo.AdminRecord, refreshRaw string, now time.Time) (domain.AdminAuthResponse, error) {
	_ = s.redis.SetAdminTokenVersion(ctx, rec.Item.ID, rec.TokenVersion, s.cfg.JWTAccessTTL)
	access, err := s.jwt.SignAdminAccess(domain.AdminPrincipal{
		AdminID:            rec.Item.ID,
		Email:              rec.Item.Email,
		Name:               rec.Item.Name,
		Role:               rec.Item.Role,
		TokenVersion:       rec.TokenVersion,
		TwoFASetupRequired: rec.ForceTwoFASetup && !rec.Item.TwoFAEnabled,
		Scope:              adminScope(rec),
	}, now)
	if err != nil {
		return domain.AdminAuthResponse{}, err
	}
	return domain.AdminAuthResponse{
		Tokens: domain.AuthTokens{
			AccessToken:      access,
			RefreshToken:     refreshRaw,
			ExpiresInSeconds: s.jwt.AccessTTLSeconds(),
		},
		Admin: rec.Item,
	}, nil
}

func (s *AdminAuthService) ChangePassword(ctx context.Context, p domain.AdminPrincipal, currentPassword, newPassword, clientIP string) error {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return err
	}
	if !domain.VerifyPassword(rec.PasswordHash, currentPassword) {
		return domain.ErrUnauthorized("当前密码不正确")
	}
	if err := domain.ValidateAdminPassword(newPassword, rec.Item.Email); err != nil {
		return err
	}
	if domain.VerifyPassword(rec.PasswordHash, newPassword) {
		return domain.ErrValidation("新密码不能与当前密码相同")
	}
	hash, err := domain.HashPassword(newPassword)
	if err != nil {
		return err
	}
	newVer, err := s.adminAuthRepo.ChangeAdminPassword(ctx, p.AdminID, hash)
	if err != nil {
		return err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, p.AdminID, newVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    p.AdminID,
		TargetLabel: p.Email,
		Action:      "修改管理员密码",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminAuthService) GetMe(ctx context.Context, p domain.AdminPrincipal) (domain.AdminUserItem, error) {
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return domain.AdminUserItem{}, err
	}
	return rec.Item, nil
}

func (s *AdminAuthService) UpdateMe(ctx context.Context, p domain.AdminPrincipal, req domain.UpdateAdminMeRequest, clientIP string) (domain.AdminUserItem, bool, error) {
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if n := utf8.RuneCountInString(name); n < 1 || n > 20 {
			return domain.AdminUserItem{}, false, domain.ErrValidation("管理员姓名长度需在 1–20 字之间")
		}
		if _, err := s.adminAuthRepo.UpdateAdminName(ctx, p.AdminID, name); err != nil {
			return domain.AdminUserItem{}, false, err
		}
	}
	if req.Email == nil {
		item, err := s.GetMe(ctx, p)
		return item, false, err
	}
	email := strings.ToLower(strings.TrimSpace(*req.Email))
	if _, err := mail.ParseAddress(email); err != nil {
		return domain.AdminUserItem{}, false, domain.ErrValidation("邮箱格式不正确")
	}
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return domain.AdminUserItem{}, false, err
	}
	if !domain.VerifyPassword(rec.PasswordHash, req.CurrentPassword) {
		return domain.AdminUserItem{}, false, domain.ErrUnauthorized("修改邮箱需要验证当前密码")
	}
	item, _, err := s.adminAuthRepo.UpdateAdminEmail(ctx, p.AdminID, email)
	if err != nil {
		return item, false, err
	}
	newVer, err := s.adminAuthRepo.RevokeAllAdminSessions(ctx, p.AdminID)
	if err != nil {
		return item, false, err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, p.AdminID, newVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    p.AdminID,
		TargetLabel: email,
		Action:      "修改管理员登录邮箱",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return item, true, nil
}

func (s *AdminAuthService) resolveAdminPath(ctx context.Context) string {
	adminPath := s.cfg.AdminPath
	if adminPath == "" {
		adminPath = "/admin"
	}
	if s.adminPathResolver != nil {
		if resolved := strings.TrimSpace(s.adminPathResolver(ctx)); resolved != "" {
			adminPath = resolved
		}
	}
	return adminPath
}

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
	if err != nil {
		return domain.AdminCreateResult{}, err
	}
	if !domain.VerifyPassword(actor.PasswordHash, req.AdminPassword) {
		return domain.AdminCreateResult{}, domain.ErrUnauthorized("管理员登录密码验证失败")
	}
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil {
		return domain.AdminCreateResult{}, err
	}
	if target.Item.Status != domain.AdminStatusActive {
		return domain.AdminCreateResult{}, domain.ErrConflict(domain.ErrCodeConflict, "目标管理员已停用，无法生成初始化链接")
	}

	raw, err := domain.RandomURLToken(24)
	if err != nil {
		return domain.AdminCreateResult{}, err
	}
	hash := domain.SHA256Hex(raw)
	if old, ok, _ := s.redis.GetAdminSetupCurrent(ctx, targetID); ok && old != "" {
		_ = s.redis.DeleteAdminSetupToken(ctx, old)
	}
	ttl := 24 * time.Hour
	if err := s.redis.StoreAdminSetupToken(ctx, hash, targetID, ttl); err != nil {
		return domain.AdminCreateResult{}, err
	}
	if err := s.redis.StoreAdminSetupCurrent(ctx, targetID, hash, ttl); err != nil {
		return domain.AdminCreateResult{}, err
	}
	newVer, err := s.adminAuthRepo.RevokeAllAdminSessions(ctx, targetID)
	if err != nil {
		return domain.AdminCreateResult{}, err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	_ = s.adminAuthRepo.SetAdminMustChangePassword(ctx, targetID, true)

	setupURL := fmt.Sprintf("%s%s/setup?token=%s", s.cfg.PublicBaseURL, s.resolveAdminPath(ctx), raw)
	expiresAt := time.Now().UTC().Add(ttl)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    targetID,
		TargetLabel: target.Item.Email,
		Action:      "重新生成管理员初始化链接",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return domain.AdminCreateResult{Admin: target.Item, SetupURL: setupURL, ExpiresAt: expiresAt}, nil
}

func (s *AdminAuthService) DeleteAdmin(ctx context.Context, p domain.AdminPrincipal, targetID, clientIP string) error {
	if !domain.HasPermission(p.Role, domain.PermAdminWrite) {
		return domain.ErrForbidden("当前角色无权删除管理员")
	}
	if targetID == p.AdminID {
		return domain.ErrForbidden("不能删除自己")
	}
	target, err := s.adminAuthRepo.FindAdminByID(ctx, targetID)
	if err != nil {
		return err
	}
	if target.Item.Role == domain.AdminRolePlatformSuper {
		return domain.NewAppError(http.StatusForbidden, domain.ErrCodeLastSuperProtected, "不能删除唯一平台超级管理员")
	}
	has, err := s.adminAuthRepo.AdminHasBusinessHistory(ctx, targetID)
	if err != nil {
		return err
	}
	if has {
		return domain.ErrConflict(domain.ErrCodeAdminHasHistory, "该管理员已产生业务记录，只能停用")
	}
	if err := s.adminAuthRepo.DeleteAdmin(ctx, targetID); err != nil {
		return err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "admin_user",
		TargetID:    targetID,
		TargetLabel: fmt.Sprintf("%s (%s)", target.Item.Name, target.Item.Email),
		Action:      "删除管理员账号",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminAuthService) TransferSuper(ctx context.Context, p domain.AdminPrincipal, targetID string, req domain.AdminReauthRequest, clientIP string) error {
	if !domain.HasPermission(p.Role, domain.PermAdminTransferSuper) {
		return domain.ErrForbidden("仅平台超级管理员可转让超管")
	}
	if targetID == p.AdminID {
		return domain.ErrForbidden("不能转让给自己")
	}
	if !req.Ack {
		return domain.ErrValidation("敏感操作必须勾选二次确认 (ack=true)")
	}
	reason := strings.TrimSpace(req.Reason)
	if n := utf8.RuneCountInString(reason); n < 4 || n > 300 {
		return domain.ErrValidation("操作原因长度需在 4–300 字之间")
	}
	actor, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return err
	}
	if !domain.VerifyPassword(actor.PasswordHash, req.AdminPassword) {
		return domain.ErrUnauthorized("管理员登录密码验证失败")
	}
	cur, tgt, curVer, tgtVer, err := s.adminAuthRepo.TransferSuper(ctx, p.AdminID, targetID)
	if err != nil {
		return err
	}
	_ = s.redis.SetAdminTokenVersion(ctx, cur.ID, curVer, s.cfg.JWTAccessTTL)
	_ = s.redis.SetAdminTokenVersion(ctx, tgt.ID, tgtVer, s.cfg.JWTAccessTTL)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleAccount, TargetType: "admin_user",
		TargetID: cur.ID, TargetLabel: cur.Email,
		Action: "转让平台超级管理员（降为 ops）", RiskLevel: domain.RiskHigh,
		Reason: &reason, IPAddress: clientIP,
	})
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleAccount, TargetType: "admin_user",
		TargetID: tgt.ID, TargetLabel: tgt.Email,
		Action: "接收平台超级管理员转让", RiskLevel: domain.RiskHigh,
		Reason: &reason, IPAddress: clientIP,
	})
	return nil
}
