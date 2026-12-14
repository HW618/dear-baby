package service

import (
	"context"
	"errors"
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

type AuthService struct {
	cfg            config.Config
	authRepo       *repo.AuthRepo
	adminAuthRepo  *repo.AdminAuthRepo
	adminInfra     *repo.AdminInfraRepo
	redis          repo.EphemeralStore
	storage        repo.ObjectStore
	jwt            *JWTService
	wechatResolver WeChatCodeResolver
}

func NewAuthService(cfg config.Config, authRepo *repo.AuthRepo, adminAuthRepo *repo.AdminAuthRepo, adminInfra *repo.AdminInfraRepo, redis repo.EphemeralStore, storage repo.ObjectStore, jwt *JWTService) *AuthService {
	return &AuthService{
		cfg:           cfg,
		authRepo:      authRepo,
		adminAuthRepo: adminAuthRepo,
		adminInfra:    adminInfra,
		redis:         redis,
		storage:       storage,
		jwt:           jwt,
	}
}

func (s *AuthService) GetRegistrationPolicy(ctx context.Context) (domain.PublicRegistrationPolicy, error) {
	return s.authRepo.GetRegistrationPolicy(ctx)
}

func (s *AuthService) GeneratePublicCaptcha(ctx context.Context, clientIP string) (captchaID, dataURL string, expiresIn int, err error) {
	if clientIP != "" {
		cnt, rlErr := s.redis.IncrWithTTL(ctx, "rl:captcha:ip:"+clientIP, time.Minute)
		if rlErr == nil && cnt > 60 {
			return "", "", 0, domain.ErrRateLimited("验证码获取过于频繁，请稍后再试")
		}
	}
	code, dataURL, err := domain.GeneratePNGCaptcha()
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

func (s *AuthService) GetPublicInvitePreview(ctx context.Context, rawToken string) (domain.PublicInvitePreview, error) {
	token := domain.ExtractTokenFromInput(rawToken)
	if token == "" {
		return domain.PublicInvitePreview{}, domain.ErrNotFound("邀请链接无效")
	}
	return s.authRepo.GetPublicInvitePreview(ctx, domain.SHA256Hex(token), time.Now().UTC())
}

func (s *AuthService) GetPublicJoinPreview(ctx context.Context, code string) (repo.PublicJoinPreview, error) {
	c := strings.ToUpper(strings.TrimSpace(code))
	if c == "" {
		return repo.PublicJoinPreview{}, domain.ErrNotFound("注册邀请码无效")
	}
	return s.authRepo.GetPublicJoinPreview(ctx, c, time.Now().UTC())
}

func (s *AuthService) GetPublicPasswordResetInfo(ctx context.Context, rawToken string) (domain.PublicPasswordResetInfo, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return domain.PublicPasswordResetInfo{}, domain.ErrNotFound("重置链接无效")
	}
	return s.authRepo.GetPublicPasswordResetInfo(ctx, domain.SHA256Hex(token), time.Now().UTC())
}

func (s *AuthService) IncrementPasswordResetViews(ctx context.Context, rawToken string) (int, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return 0, domain.ErrNotFound("重置链接无效")
	}
	return s.authRepo.IncrementPasswordResetViews(ctx, domain.SHA256Hex(token), time.Now().UTC())
}

func (s *AuthService) ConfirmPasswordReset(ctx context.Context, rawToken, newPassword, clientIP string) error {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return domain.ErrNotFound("重置链接无效")
	}
	if len(newPassword) < 6 || len(newPassword) > 64 {
		return domain.ErrValidation("新密码长度需在 6–64 个字符之间")
	}
	hash, err := domain.HashPassword(newPassword)
	if err != nil {
		return err
	}
	memberID, newVer, err := s.authRepo.ConfirmPasswordReset(ctx, domain.SHA256Hex(token), hash, clientIP, time.Now().UTC())
	if err != nil {
		return err
	}
	_ = s.redis.SetMemberTokenVersion(ctx, memberID, newVer, s.cfg.JWTAccessTTL)
	return nil
}

func (s *AuthService) SendVerificationCode(ctx context.Context, channel, target, purpose, clientIP string) (int, error) {
	if purpose != "register_family" {
		return 0, domain.ErrValidation("仅支持注册验证用途")
	}
	if channel != "email" && channel != "sms" {
		return 0, domain.ErrValidation("验证码通道仅支持 email 或 sms")
	}
	target = strings.TrimSpace(target)
	if target == "" || len(target) > 255 {
		return 0, domain.ErrValidation("接收目标格式无效")
	}
	if channel == "email" {
		if _, err := mail.ParseAddress(target); err != nil {
			return 0, domain.ErrValidation("邮箱格式不正确")
		}
		target = strings.ToLower(target)
	}

	ipKey := "rl:otp:ip:" + clientIP
	cnt, err := s.redis.IncrWithTTL(ctx, ipKey, time.Hour)
	if err == nil && cnt > 20 {
		return 0, domain.ErrRateLimited("验证码请求过于频繁，请稍后再试")
	}

	masked := domain.MaskRecipient(channel, target)
	var smtpCfg repo.SMTPRuntimeConfig
	var smtpPass string
	var smsCfg repo.SMSRuntimeConfig
	var smsSecret string

	if channel == "sms" {
		var rErr error
		smsCfg, smsSecret, rErr = resolveSMSCredentials(ctx, s.adminInfra, s.cfg)
		if rErr != nil {
			return 0, rErr
		}
		if !smsConfigured(smsCfg, smsSecret) {
			errMsg := "短信通道未配置完整"
			_ = s.adminInfra.InsertMessagingLog(ctx, channel, masked, "verification_code", "failed", nil, &errMsg)
			return 0, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "短信验证码通道尚未配置，请联系管理员")
		}
	} else {
		var rErr error
		smtpCfg, smtpPass, rErr = resolveSMTPCredentials(ctx, s.adminInfra, s.cfg)
		if rErr != nil {
			return 0, rErr
		}
		if strings.TrimSpace(smtpPass) == "" || strings.TrimSpace(smtpCfg.Host) == "" {
			errMsg := "SMTP_PASSWORD 未配置"
			_ = s.adminInfra.InsertMessagingLog(ctx, channel, masked, "verification_code", "failed", nil, &errMsg)
			return 0, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "邮件验证码通道未配置，请联系管理员")
		}
	}

	code, err := domain.RandomDigits(6)
	if err != nil {
		return 0, err
	}
	targetHash := domain.SHA256Hex(target)
	ok, err := s.redis.StoreOTP(ctx, purpose, channel, targetHash, code, 10*time.Minute, 60*time.Second)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, domain.ErrRateLimited("发送冷却中，请 60 秒后再试")
	}

	if channel == "sms" {
		msg := fmt.Sprintf("【%s】您的注册验证码为 %s，10 分钟内有效。", smsCfg.SignName, code)
		lat, sendErr := sendSMSMessage(ctx, smsCfg, smsSecret, target, code, msg)
		if sendErr != nil {
			s.redis.DeleteOTP(ctx, purpose, channel, targetHash)
			_ = s.adminInfra.InsertMessagingLog(ctx, channel, masked, "verification_code", "failed", &lat, truncateErrSummary(sendErr))
			return 0, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "短信验证码发送失败，请稍后重试")
		}
		_ = s.adminInfra.InsertMessagingLog(ctx, channel, masked, "verification_code", "delivered", &lat, nil)
		return 60, nil
	}

	body := fmt.Sprintf("您的亲亲宝贝注册验证码为：%s，10 分钟内有效。如非本人操作请忽略本邮件。", code)
	lat, sendErr := sendSMTPEmail(ctx, smtpCfg, smtpPass, target, "亲亲宝贝 · 注册验证码", body)
	if sendErr != nil {
		s.redis.DeleteOTP(ctx, purpose, channel, targetHash)
		_ = s.adminInfra.InsertMessagingLog(ctx, channel, masked, "verification_code", "failed", &lat, truncateErrSummary(sendErr))
		return 0, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "验证码邮件发送失败，请稍后重试")
	}
	_ = s.adminInfra.InsertMessagingLog(ctx, channel, masked, "verification_code", "delivered", &lat, nil)
	return 60, nil
}

func (s *AuthService) CheckFamilyCodeAvailability(ctx context.Context, rawCode, clientIP string) (domain.FamilyCodeCheckResponse, error) {
	if clientIP != "" {
		cnt, err := s.redis.IncrWithTTL(ctx, "rl:fccheck:ip:"+clientIP, time.Minute)
		if err == nil && cnt > 30 {
			return domain.FamilyCodeCheckResponse{}, domain.ErrRateLimited("家庭 ID 校验请求过于频繁，请稍后再试")
		}
	}
	trimmed := strings.TrimSpace(rawCode)
	if trimmed == "" {
		return domain.FamilyCodeCheckResponse{}, domain.ErrBadRequest("请提供 family_code 参数")
	}

	norm, reason, msg := domain.ValidateFamilyCode(trimmed)
	if reason != "" {
		suggestions, _ := s.suggestAvailableFamilyCodes(ctx, norm)
		return domain.FamilyCodeCheckResponse{
			Available:      false,
			NormalizedCode: norm,
			Reason:         &reason,
			Message:        msg,
			Suggestions:    suggestions,
		}, nil
	}

	taken, err := s.authRepo.IsFamilyCodeTaken(ctx, norm)
	if err != nil {
		return domain.FamilyCodeCheckResponse{}, err
	}
	if taken {
		conflictReason := "CONFLICT"
		suggestions, _ := s.suggestAvailableFamilyCodes(ctx, norm)
		return domain.FamilyCodeCheckResponse{
			Available:      false,
			NormalizedCode: norm,
			Reason:         &conflictReason,
			Message:        "该家庭 ID 已被使用，可选择以下可用推荐",
			Suggestions:    suggestions,
		}, nil
	}

	return domain.FamilyCodeCheckResponse{
		Available:      true,
		NormalizedCode: norm,
		Message:        "该家庭 ID 可以使用",
		Suggestions:    []string{},
	}, nil
}

func (s *AuthService) suggestAvailableFamilyCodes(ctx context.Context, raw string) ([]string, error) {
	candidates := domain.BuildFamilyCodeCandidates(raw, 24)
	taken, err := s.authRepo.FilterTakenFamilyCodes(ctx, candidates)
	if err != nil {
		// Fallback to first 3 candidates if lookup fails; never block UX on suggestion query error.
		if len(candidates) > 3 {
			return candidates[:3], nil
		}
		return candidates, nil
	}
	out := make([]string, 0, 3)
	for _, cand := range candidates {
		if _, exists := taken[cand]; !exists {
			out = append(out, cand)
			if len(out) == 3 {
				break
			}
		}
	}
	return out, nil
}

func (s *AuthService) RegisterFamily(ctx context.Context, req domain.RegisterFamilyRequest, clientIP string) (domain.AuthSessionResponse, error) {
	var out domain.AuthSessionResponse
	if !req.PrivacyConsent {
		return out, domain.ErrValidation("必须同意《儿童个人信息保护规则及监护人须知》")
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if _, err := mail.ParseAddress(req.Email); err != nil {
		return out, domain.ErrValidation("邮箱格式不正确")
	}
	if len(req.Password) < 6 || len(req.Password) > 64 {
		return out, domain.ErrValidation("密码长度需在 6–64 个字符之间")
	}
	normCode, reason, codeMsg := domain.ValidateFamilyCode(req.FamilyCode)
	if reason != "" {
		suggestions, _ := s.suggestAvailableFamilyCodes(ctx, normCode)
		return out, domain.ErrValidation(codeMsg, map[string]any{
			"reason":      reason,
			"suggestions": suggestions,
		})
	}
	req.FamilyCode = normCode
	req.FamilyName = strings.TrimSpace(req.FamilyName)
	if n := utf8.RuneCountInString(req.FamilyName); n < 1 || n > 40 {
		return out, domain.ErrValidation("家庭名称长度需在 1–40 字之间")
	}
	req.AdminUsername = strings.TrimSpace(req.AdminUsername)
	if n := utf8.RuneCountInString(req.AdminUsername); n < 2 || n > 12 {
		return out, domain.ErrValidation("管理员称呼长度需在 2–12 字之间")
	}
	req.Baby.Nickname = strings.TrimSpace(req.Baby.Nickname)
	if n := utf8.RuneCountInString(req.Baby.Nickname); n < 1 || n > 12 {
		return out, domain.ErrValidation("宝宝小名长度需在 1–12 字之间")
	}
	if req.Baby.FullName != nil && utf8.RuneCountInString(strings.TrimSpace(*req.Baby.FullName)) > 20 {
		return out, domain.ErrValidation("宝宝姓名最多 20 字")
	}
	if req.Baby.Allergies != nil && utf8.RuneCountInString(strings.TrimSpace(*req.Baby.Allergies)) > 120 {
		return out, domain.ErrValidation("过敏原描述最多 120 字")
	}
	if req.Baby.Gender == "" {
		req.Baby.Gender = "unknown"
	}
	if req.Baby.Gender != "boy" && req.Baby.Gender != "girl" && req.Baby.Gender != "unknown" {
		return out, domain.ErrValidation("宝宝性别枚举无效")
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	bday, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.Baby.Birthday), loc)
	if err != nil {
		return out, domain.ErrValidation("宝宝出生日期格式需为 YYYY-MM-DD")
	}
	todayLocal := time.Now().In(loc)
	todayDate := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 0, 0, 0, 0, loc)
	if bday.After(todayDate) {
		return out, domain.ErrValidation("宝宝出生日期不能晚于今天")
	}
	var expBday *time.Time
	if req.Baby.ExpectedBirthday != nil && strings.TrimSpace(*req.Baby.ExpectedBirthday) != "" {
		eb, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*req.Baby.ExpectedBirthday), loc)
		if err != nil {
			return out, domain.ErrValidation("预产期格式需为 YYYY-MM-DD")
		}
		expBday = &eb
	}

	taken, err := s.authRepo.IsFamilyCodeTaken(ctx, req.FamilyCode)
	if err != nil {
		return out, err
	}
	if taken {
		suggestions, _ := s.suggestAvailableFamilyCodes(ctx, req.FamilyCode)
		return out, domain.ErrConflict(
			domain.ErrCodeFamilyCodeConflict,
			"该家庭 ID 已被使用，请更换或选择推荐 ID",
			map[string]any{"suggestions": suggestions},
		)
	}

	policy, err := s.authRepo.GetRegistrationPolicy(ctx)
	if err != nil {
		return out, err
	}
	if !policy.OpenRegistration {
		if !policy.KeepIssuedInvites || req.RegistrationInviteCode == nil || strings.TrimSpace(*req.RegistrationInviteCode) == "" {
			return out, domain.NewAppError(403, domain.ErrCodeRegistrationClosed, policy.ClosedTip)
		}
	}

	if policy.EmailVerifyEnabled {
		if req.EmailCode == nil || strings.TrimSpace(*req.EmailCode) == "" {
			return out, domain.ErrValidation("已开启邮箱验证，请填写邮箱验证码")
		}
		ok, err := s.redis.VerifyAndConsumeOTP(ctx, "register_family", "email", domain.SHA256Hex(req.Email), *req.EmailCode)
		if err != nil {
			return out, err
		}
		if !ok {
			return out, domain.ErrValidation("邮箱验证码错误或已过期")
		}
	}

	if policy.SMSVerifyEnabled {
		if req.Phone == nil || strings.TrimSpace(*req.Phone) == "" || req.SMSCode == nil || strings.TrimSpace(*req.SMSCode) == "" {
			return out, domain.ErrValidation("已开启短信验证，请填写手机号与短信验证码")
		}
		ok, err := s.redis.VerifyAndConsumeOTP(ctx, "register_family", "sms", domain.SHA256Hex(strings.TrimSpace(*req.Phone)), *req.SMSCode)
		if err != nil {
			return out, err
		}
		if !ok {
			return out, domain.ErrValidation("短信验证码错误或已过期")
		}
	}

	// Rate limit: configurable registration rate limit policy
	rlPolicy, err := s.authRepo.GetRegistrationRateLimit(ctx)
	if err != nil {
		return out, err
	}
	if rlPolicy.Enabled {
		window := time.Duration(rlPolicy.WindowHours) * time.Hour
		if clientIP != "" {
			ipCnt, err := s.redis.IncrWithTTL(ctx, "rl:reg:ip:"+clientIP, window)
			if err == nil && ipCnt > int64(rlPolicy.MaxPerIP) {
				return out, domain.ErrRateLimited(fmt.Sprintf("同一 IP %d 小时内最多创建 %d 个家庭", rlPolicy.WindowHours, rlPolicy.MaxPerIP))
			}
		}
		if policy.EmailVerifyEnabled {
			emailCnt, err := s.redis.IncrWithTTL(ctx, "rl:reg:email:"+domain.SHA256Hex(req.Email), window)
			if err == nil && emailCnt > int64(rlPolicy.MaxPerEmail) {
				return out, domain.ErrRateLimited(fmt.Sprintf("同一邮箱 %d 小时内注册次数过多（上限 %d 次）", rlPolicy.WindowHours, rlPolicy.MaxPerEmail))
			}
		}
	}

	passHash, err := domain.HashPassword(req.Password)
	if err != nil {
		return out, err
	}
	refreshRaw, err := domain.RandomURLToken(32)
	if err != nil {
		return out, err
	}
	now := time.Now().UTC()
	res, err := s.authRepo.RegisterFamily(ctx, repo.RegisterFamilyParams{
		Email:                  req.Email,
		PasswordHash:           passHash,
		FamilyCode:             req.FamilyCode,
		FamilyName:             req.FamilyName,
		AdminUsername:          req.AdminUsername,
		RegistrationInviteCode: req.RegistrationInviteCode,
		BabyNickname:           req.Baby.Nickname,
		BabyFullName:           req.Baby.FullName,
		BabyGender:             req.Baby.Gender,
		BabyBirthday:           bday,
		BabyExpectedBirthday:   expBday,
		BabyAllergies:          req.Baby.Allergies,
		RefreshTokenHash:       domain.SHA256Hex(refreshRaw),
		RefreshExpiresAt:       now.Add(s.cfg.JWTRefreshTTL),
		DeviceName:             strings.TrimSpace(req.DeviceName),
		Platform:               normalizePlatform(req.Platform),
		ClientIP:               clientIP,
	})
	if err != nil {
		var appErr *domain.AppError
		if errors.As(err, &appErr) && appErr.Code == domain.ErrCodeFamilyCodeConflict {
			suggestions, _ := s.suggestAvailableFamilyCodes(ctx, req.FamilyCode)
			appErr.Message = "该家庭 ID 已被使用，请更换或选择推荐 ID"
			appErr.Details = map[string]any{"suggestions": suggestions}
			return out, appErr
		}
		return out, err
	}

	_ = s.redis.SetMemberTokenVersion(ctx, res.Member.ID, res.Ver, s.cfg.JWTAccessTTL)
	accessTok, err := s.jwt.SignMemberAccess(domain.MemberPrincipal{
		MemberID:     res.Member.ID,
		FamilyID:     res.Family.ID,
		FamilyCode:   res.Family.FamilyCode,
		Username:     res.Member.Username,
		Role:         res.Member.Role,
		TokenVersion: res.Ver,
	}, now)
	if err != nil {
		return out, err
	}

	return domain.AuthSessionResponse{
		Tokens: domain.AuthTokens{
			AccessToken:      accessTok,
			RefreshToken:     refreshRaw,
			ExpiresInSeconds: s.jwt.AccessTTLSeconds(),
		},
		Member:             res.Member,
		Family:             res.Family,
		Babies:             []domain.BabyProfile{res.Baby},
		MustChangePassword: false,
	}, nil
}

type FamilyLoginInput struct {
	FamilyCode  string `json:"family_code"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	CaptchaID   string `json:"captcha_id"`
	CaptchaCode string `json:"captcha_code"`
	DeviceName  string `json:"device_name"`
	Platform    string `json:"platform"`
}

func (s *AuthService) LoginFamily(ctx context.Context, in FamilyLoginInput, clientIP string) (domain.AuthSessionResponse, error) {
	var out domain.AuthSessionResponse
	in.FamilyCode = domain.NormalizeFamilyCode(in.FamilyCode)
	in.Username = strings.TrimSpace(in.Username)
	in.Platform = normalizePlatform(in.Platform)

	if in.Username == "" || len(in.Password) < 6 {
		return out, domain.ErrValidation("请填写完整登录凭证")
	}

	ipFailKey := "rl:login:member:" + clientIP
	famFailKey := "rl:login:email:" + domain.SHA256Hex(strings.ToLower(in.Username))
	if in.FamilyCode != "" {
		famFailKey = "rl:login:family:" + in.FamilyCode
	}
	ipFails, _ := s.redis.GetInt(ctx, ipFailKey)
	famFails, _ := s.redis.GetInt(ctx, famFailKey)
	maxFails := ipFails
	if famFails > maxFails {
		maxFails = famFails
	}

	if maxFails >= 10 {
		return out, domain.ErrRateLimited("登录失败次数过多，请 15 分钟后再试")
	}
	if maxFails >= 5 {
		ok, err := s.redis.VerifyAndConsumeCaptcha(ctx, in.CaptchaID, in.CaptchaCode)
		if err != nil {
			return out, err
		}
		if !ok {
			return out, domain.NewAppError(401, domain.ErrCodeCaptchaRequired, "连续登录失败，请输入图形验证码")
		}
	}

	now := time.Now().UTC()
	var rec repo.MemberAuthRecord
	var err error
	if in.FamilyCode == "" && strings.Contains(in.Username, "@") {
		rec, err = s.authRepo.FindSuperAdminForEmailLogin(ctx, in.Username, now)
	} else {
		if _, reason, msg := domain.ValidateFamilyCode(in.FamilyCode); reason == "INVALID_FORMAT" {
			return out, domain.ErrValidation(msg)
		}
		rec, err = s.authRepo.FindMemberForLogin(ctx, in.FamilyCode, in.Username, now)
	}

	if err != nil || !domain.VerifyPassword(rec.PasswordHash, in.Password) {
		_, _ = s.redis.IncrWithTTL(ctx, ipFailKey, 15*time.Minute)
		_, _ = s.redis.IncrWithTTL(ctx, famFailKey, 15*time.Minute)
		return out, domain.ErrUnauthorized("家庭 ID、身份称呼或密码错误")
	}
	if !rec.Member.IsActive || rec.Family.Status == domain.FamilyStatusDisabled {
		return out, domain.ErrForbidden("账号或家庭已被停用，请联系管理员")
	}

	_ = s.redis.Del(ctx, ipFailKey, famFailKey)
	return s.issueMemberSession(ctx, rec, in.DeviceName, in.Platform, clientIP, now)
}

func (s *AuthService) LoginInvite(ctx context.Context, tokenOrLink, deviceName, platform, clientIP string) (domain.AuthSessionResponse, error) {
	return s.LoginInviteWithWeChat(ctx, tokenOrLink, deviceName, platform, "", clientIP)
}

func (s *AuthService) LoginInviteWithWeChat(ctx context.Context, tokenOrLink, deviceName, platform, wechatCode, clientIP string) (domain.AuthSessionResponse, error) {
	token := domain.ExtractTokenFromInput(tokenOrLink)
	if len(token) < 6 {
		return domain.AuthSessionResponse{}, domain.ErrValidation("无效的邀请链接或口令")
	}
	var openID, unionID string
	if strings.TrimSpace(wechatCode) != "" {
		var err error
		openID, unionID, err = s.getWeChatResolver().ResolveCode(ctx, strings.TrimSpace(wechatCode))
		if err != nil {
			return domain.AuthSessionResponse{}, err
		}
		existingBindings, bErr := s.authRepo.FindWeChatBindings(ctx, "wechat_miniapp", openID, "")
		if bErr != nil {
			return domain.AuthSessionResponse{}, bErr
		}
		if len(existingBindings) > 0 {
			return domain.AuthSessionResponse{}, domain.ErrConflict(domain.ErrCodeConflict, "该微信号已绑定其他家庭成员账号")
		}
	}
	platform = normalizePlatform(platform)
	now := time.Now().UTC()
	refreshRaw, err := domain.RandomURLToken(32)
	if err != nil {
		return domain.AuthSessionResponse{}, err
	}
	rec, err := s.authRepo.ConsumeInviteAndLogin(
		ctx, domain.SHA256Hex(token), domain.SHA256Hex(refreshRaw),
		deviceName, platform, clientIP, now.Add(s.cfg.JWTRefreshTTL), now,
	)
	if err != nil {
		return domain.AuthSessionResponse{}, err
	}
	if openID != "" {
		if _, bErr := s.authRepo.BindMemberOAuth(ctx, rec.Family.ID, rec.Member.ID, "wechat_miniapp", s.cfg.WeChatMiniAppID, openID, unionID); bErr != nil {
			return domain.AuthSessionResponse{}, bErr
		}
	}
	return s.buildMemberSessionResponse(ctx, rec, refreshRaw, now)
}

func (s *AuthService) RefreshMember(ctx context.Context, refreshToken, clientIP string) (domain.AuthTokens, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return domain.AuthTokens{}, domain.ErrUnauthorized("缺少 refresh_token")
	}
	now := time.Now().UTC()
	newRefresh, err := domain.RandomURLToken(32)
	if err != nil {
		return domain.AuthTokens{}, err
	}
	rec, err := s.authRepo.RotateMemberRefreshToken(
		ctx, domain.SHA256Hex(strings.TrimSpace(refreshToken)),
		domain.SHA256Hex(newRefresh), clientIP, now.Add(s.cfg.JWTRefreshTTL), now,
	)
	if err != nil {
		return domain.AuthTokens{}, err
	}
	_ = s.redis.SetMemberTokenVersion(ctx, rec.Member.ID, rec.TokenVersion, s.cfg.JWTAccessTTL)
	access, err := s.jwt.SignMemberAccess(domain.MemberPrincipal{
		MemberID:     rec.Member.ID,
		FamilyID:     rec.Family.ID,
		FamilyCode:   rec.Family.FamilyCode,
		Username:     rec.Member.Username,
		Role:         rec.Member.Role,
		TokenVersion: rec.TokenVersion,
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

func (s *AuthService) LogoutMember(ctx context.Context, principal domain.MemberPrincipal, refreshToken string) error {
	var hash string
	if strings.TrimSpace(refreshToken) != "" {
		hash = domain.SHA256Hex(strings.TrimSpace(refreshToken))
	}
	newVer, err := s.authRepo.RevokeMemberSession(ctx, principal.FamilyID, principal.MemberID, hash)
	if err != nil {
		return err
	}
	_ = s.redis.SetMemberTokenVersion(ctx, principal.MemberID, newVer, s.cfg.JWTAccessTTL)
	return nil
}

func (s *AuthService) ChangeMemberPassword(ctx context.Context, principal domain.MemberPrincipal, currentPassword, newPassword string) error {
	if len(newPassword) < 6 || len(newPassword) > 64 {
		return domain.ErrValidation("新密码长度需在 6–64 个字符之间")
	}
	curHash, mustChange, err := s.authRepo.GetMemberCredentials(ctx, principal.FamilyID, principal.MemberID)
	if err != nil {
		return err
	}
	if !mustChange || strings.TrimSpace(currentPassword) != "" {
		if !domain.VerifyPassword(curHash, currentPassword) {
			return domain.ErrUnauthorized("当前密码不正确")
		}
	}
	newHash, err := domain.HashPassword(newPassword)
	if err != nil {
		return err
	}
	newVer, err := s.authRepo.ChangeMemberPassword(ctx, principal.FamilyID, principal.MemberID, newHash)
	if err != nil {
		return err
	}
	_ = s.redis.SetMemberTokenVersion(ctx, principal.MemberID, newVer, s.cfg.JWTAccessTTL)
	return nil
}

func (s *AuthService) issueMemberSession(ctx context.Context, rec repo.MemberAuthRecord, deviceName, platform, clientIP string, now time.Time) (domain.AuthSessionResponse, error) {
	refreshRaw, err := domain.RandomURLToken(32)
	if err != nil {
		return domain.AuthSessionResponse{}, err
	}
	if err := s.authRepo.CreateLoginSession(
		ctx, rec.Member.ID, rec.Family.ID, domain.SHA256Hex(refreshRaw),
		deviceName, platform, clientIP, now.Add(s.cfg.JWTRefreshTTL),
	); err != nil {
		return domain.AuthSessionResponse{}, err
	}
	rec.Member.LastActiveAt = &now
	rec.Member.StatusLabel = domain.MemberStatusLabel(rec.Member.IsActive, rec.Member.LastActiveAt, now)
	return s.buildMemberSessionResponse(ctx, rec, refreshRaw, now)
}

func (s *AuthService) buildMemberSessionResponse(ctx context.Context, rec repo.MemberAuthRecord, refreshRaw string, now time.Time) (domain.AuthSessionResponse, error) {
	_ = s.redis.SetMemberTokenVersion(ctx, rec.Member.ID, rec.TokenVersion, s.cfg.JWTAccessTTL)
	accessTok, err := s.jwt.SignMemberAccess(domain.MemberPrincipal{
		MemberID:     rec.Member.ID,
		FamilyID:     rec.Family.ID,
		FamilyCode:   rec.Family.FamilyCode,
		Username:     rec.Member.Username,
		Role:         rec.Member.Role,
		TokenVersion: rec.TokenVersion,
	}, now)
	if err != nil {
		return domain.AuthSessionResponse{}, err
	}
	babies, err := s.authRepo.ListBabiesByFamily(ctx, rec.Family.ID, now)
	if err != nil {
		return domain.AuthSessionResponse{}, err
	}
	for i := range babies {
		resolveBabyAvatarURL(ctx, s.storage, &babies[i])
	}
	return domain.AuthSessionResponse{
		Tokens: domain.AuthTokens{
			AccessToken:      accessTok,
			RefreshToken:     refreshRaw,
			ExpiresInSeconds: s.jwt.AccessTTLSeconds(),
		},
		Member:             rec.Member,
		Family:             rec.Family,
		Babies:             babies,
		MustChangePassword: rec.MustChangePassword,
	}, nil
}

func (s *AuthService) VerifyMemberTokenActive(ctx context.Context, p domain.MemberPrincipal) error {
	cachedVer, ok, err := s.redis.GetMemberTokenVersion(ctx, p.MemberID)
	if err == nil && ok {
		if cachedVer != p.TokenVersion {
			return domain.ErrUnauthorized("登录状态已失效，请重新登录")
		}
		return nil
	}
	dbVer, isActive, famStatus, err := s.authRepo.GetMemberRuntimeStatus(ctx, p.FamilyID, p.MemberID)
	if err != nil {
		return domain.ErrUnauthorized("登录凭证无效")
	}
	if !isActive || famStatus == domain.FamilyStatusDisabled {
		return domain.ErrForbidden("账号或家庭已被停用")
	}
	_ = s.redis.SetMemberTokenVersion(ctx, p.MemberID, dbVer, s.cfg.JWTAccessTTL)
	if dbVer != p.TokenVersion {
		return domain.ErrUnauthorized("登录状态已失效，请重新登录")
	}
	return nil
}

func normalizePlatform(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "android":
		return "android"
	case "web":
		return "web"
	case "wechat_miniapp":
		return "wechat_miniapp"
	default:
		return "ios"
	}
}

func fmtJoinURL(baseURL, code string) string {
	return fmt.Sprintf("%s/join/%s", baseURL, code)
}
