package service

import (
	"context"
	"fmt"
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
	redis             *repo.Redis
	jwt               *JWTService
	adminPathResolver func(context.Context) string
}

func (s *AdminAuthService) SetAdminPathResolver(fn func(context.Context) string) {
	s.adminPathResolver = fn
}

func NewAdminAuthService(cfg config.Config, adminAuthRepo *repo.AdminAuthRepo, pg *repo.Postgres, redis *repo.Redis, jwt *JWTService) *AdminAuthService {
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
	if len(newPassword) < 8 || len(newPassword) > 64 {
		return domain.AdminAuthResponse{}, domain.ErrValidation("管理员密码长度需在 8–64 个字符之间")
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
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return nil, domain.ErrForbidden("当前角色无权查看管理员列表")
	}
	return s.adminAuthRepo.ListAdmins(ctx)
}

func (s *AdminAuthService) CreateAdmin(ctx context.Context, p domain.AdminPrincipal, name, email, role string, forceTwoFA bool, clientIP string) (domain.AdminCreateResult, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.AdminCreateResult{}, domain.ErrForbidden("仅平台超级管理员可创建管理员账号")
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 20 {
		return domain.AdminCreateResult{}, domain.ErrValidation("管理员姓名长度需在 1–20 字之间")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if _, err := mail.ParseAddress(email); err != nil {
		return domain.AdminCreateResult{}, domain.ErrValidation("邮箱格式不正确")
	}
	if role != domain.AdminRolePlatformSuper && role != domain.AdminRoleOps && role != domain.AdminRoleSupport {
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
	if err := s.redis.StoreAdminSetupToken(ctx, domain.SHA256Hex(rawSetupTok), item.ID, ttl); err != nil {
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
	if role != domain.AdminRolePlatformSuper && role != domain.AdminRoleOps && role != domain.AdminRoleSupport {
		return domain.AdminUserItem{}, domain.ErrValidation("管理员角色无效")
	}
	if targetID == p.AdminID {
		return domain.AdminUserItem{}, domain.ErrForbidden("不能修改自己的角色")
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

func (s *AdminAuthService) UpdateAdminStatus(ctx context.Context, p domain.AdminPrincipal, targetID, status, clientIP string) (domain.AdminUserItem, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.AdminUserItem{}, domain.ErrForbidden("仅平台超级管理员可停用或启用管理员")
	}
	if status != domain.AdminStatusActive && status != domain.AdminStatusDisabled {
		return domain.AdminUserItem{}, domain.ErrValidation("状态枚举无效")
	}
	if targetID == p.AdminID && status == domain.AdminStatusDisabled {
		return domain.AdminUserItem{}, domain.ErrForbidden("不能停用自己")
	}
	item, newVer, err := s.adminAuthRepo.UpdateAdminStatus(ctx, targetID, status)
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

func (s *AdminAuthService) VerifyAdminTokenActive(ctx context.Context, p domain.AdminPrincipal) (bool, error) {
	if !p.TwoFASetupRequired {
		cachedVer, ok, err := s.redis.GetAdminTokenVersion(ctx, p.AdminID)
		if err == nil && ok {
			if cachedVer != p.TokenVersion {
				return false, domain.ErrUnauthorized("管理员登录状态已失效")
			}
			return false, nil
		}
	}
	dbVer, status, _, twoFAEnabled, forceTwoFA, err := s.adminAuthRepo.GetAdminRuntimeStatus(ctx, p.AdminID)
	if err != nil || status != domain.AdminStatusActive {
		return false, domain.ErrUnauthorized("管理员凭证无效或已停用")
	}
	_ = s.redis.SetAdminTokenVersion(ctx, p.AdminID, dbVer, s.cfg.JWTAccessTTL)
	if dbVer != p.TokenVersion {
		return false, domain.ErrUnauthorized("管理员登录状态已失效")
	}
	return forceTwoFA && !twoFAEnabled, nil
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
