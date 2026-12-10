package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

// WeChatCodeResolver exchanges a WeChat miniapp js_code for openid/unionid.
type WeChatCodeResolver interface {
	ResolveCode(ctx context.Context, code string) (openID, unionID string, err error)
}

type httpWeChatCodeResolver struct {
	appID     string
	appSecret string
	client    *http.Client
}

func (r *httpWeChatCodeResolver) ResolveCode(ctx context.Context, code string) (string, string, error) {
	if strings.TrimSpace(r.appID) == "" || strings.TrimSpace(r.appSecret) == "" {
		return "", "", domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "微信小程序凭证尚未配置（WECHAT_MINIAPP_APPID / WECHAT_MINIAPP_SECRET）")
	}
	u := fmt.Sprintf(
		"https://api.weixin.qq.com/sns/jscode2session?appid=%s&secret=%s&js_code=%s&grant_type=authorization_code",
		url.QueryEscape(r.appID), url.QueryEscape(r.appSecret), url.QueryEscape(code),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", "", domain.NewAppError(http.StatusBadGateway, domain.ErrCodeInternal, "微信登录服务连接失败")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	var parsed struct {
		OpenID  string `json:"openid"`
		UnionID string `json:"unionid"`
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", "", domain.NewAppError(http.StatusBadGateway, domain.ErrCodeInternal, "微信登录响应解析失败")
	}
	if parsed.ErrCode != 0 || strings.TrimSpace(parsed.OpenID) == "" {
		return "", "", domain.ErrUnauthorized("微信授权 code 无效或已过期")
	}
	return parsed.OpenID, parsed.UnionID, nil
}

func (s *AuthService) SetWeChatResolver(r WeChatCodeResolver) {
	s.wechatResolver = r
}

func (s *AuthService) getWeChatResolver() WeChatCodeResolver {
	if s.wechatResolver != nil {
		return s.wechatResolver
	}
	return &httpWeChatCodeResolver{
		appID:     s.cfg.WeChatMiniAppID,
		appSecret: s.cfg.WeChatMiniAppSecret,
		client:    &http.Client{Timeout: 10 * time.Second},
	}
}

// -----------------------------------------------------------------------------
// M2 QR Scan Login Flow
// -----------------------------------------------------------------------------

type qrSessionState struct {
	TokenHash         string    `json:"token_hash"`
	Status            string    `json:"status"` // pending | scanned | confirmed | rejected
	DeviceName        string    `json:"device_name"`
	Platform          string    `json:"platform"`
	ScannedByMemberID string    `json:"scanned_by_member_id,omitempty"`
	ScannedByUsername string    `json:"scanned_by_username,omitempty"`
	ConfirmedFamilyID string    `json:"confirmed_family_id,omitempty"`
	ConfirmedMemberID string    `json:"confirmed_member_id,omitempty"`
	ExpiresAt         time.Time `json:"expires_at"`
}

func qrTokenMatches(expectedHash, rawToken string) bool {
	gotHash := domain.SHA256Hex(strings.TrimSpace(rawToken))
	return len(expectedHash) == len(gotHash) && subtle.ConstantTimeCompare([]byte(expectedHash), []byte(gotHash)) == 1
}

func (s *AuthService) CreateQRSession(ctx context.Context, deviceName, platform string) (domain.QRLoginSessionCreated, error) {
	if s.redis == nil {
		return domain.QRLoginSessionCreated{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "Redis 服务不可用")
	}
	sidRaw, err := domain.RandomURLToken(16)
	if err != nil {
		return domain.QRLoginSessionCreated{}, err
	}
	tokRaw, err := domain.RandomURLToken(24)
	if err != nil {
		return domain.QRLoginSessionCreated{}, err
	}
	qrID := "qr_" + sidRaw
	ttl := 3 * time.Minute
	now := time.Now().UTC()
	exp := now.Add(ttl)
	plat := normalizePlatform(platform)
	if strings.TrimSpace(platform) == "" {
		plat = "web"
	}
	if strings.TrimSpace(deviceName) == "" {
		deviceName = "扫码设备"
	}

	st := qrSessionState{
		TokenHash:  domain.SHA256Hex(tokRaw),
		Status:     "pending",
		DeviceName: strings.TrimSpace(deviceName),
		Platform:   plat,
		ExpiresAt:  exp,
	}
	rawJSON, _ := json.Marshal(st)
	if err := s.redis.StoreQRSession(ctx, qrID, string(rawJSON), ttl); err != nil {
		return domain.QRLoginSessionCreated{}, err
	}
	return domain.QRLoginSessionCreated{
		QRSessionID:      qrID,
		QRToken:          tokRaw,
		QRPayload:        fmt.Sprintf("dearbaby://qr-login?sid=%s&t=%s", qrID, tokRaw),
		Status:           "pending",
		ExpiresInSeconds: int(ttl.Seconds()),
		ExpiresAt:        exp,
	}, nil
}

func (s *AuthService) ScanQRSession(ctx context.Context, p domain.MemberPrincipal, qrSessionID, qrToken string) (domain.QRScanPreviewResponse, error) {
	raw, found, err := s.redis.GetQRSession(ctx, strings.TrimSpace(qrSessionID))
	if err != nil {
		return domain.QRScanPreviewResponse{}, err
	}
	if !found {
		return domain.QRScanPreviewResponse{}, domain.ErrGone("二维码已过期或不存在")
	}
	var st qrSessionState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return domain.QRScanPreviewResponse{}, domain.ErrGone("二维码会话无效")
	}
	if !qrTokenMatches(st.TokenHash, qrToken) {
		return domain.QRScanPreviewResponse{}, domain.ErrGone("二维码校验失败")
	}
	if st.Status == "confirmed" || st.Status == "rejected" {
		return domain.QRScanPreviewResponse{}, domain.ErrGone("该二维码已处理，请刷新重试")
	}

	now := time.Now().UTC()
	var allowed []domain.MemberSummary
	if isFamilyAdminRole(p.Role) {
		allowed, err = s.authRepo.ListActiveFamilyMembers(ctx, p.FamilyID, now)
		if err != nil {
			return domain.QRScanPreviewResponse{}, err
		}
	} else {
		rec, err := s.authRepo.GetMemberAuthRecordByID(ctx, p.FamilyID, p.MemberID, now)
		if err != nil {
			return domain.QRScanPreviewResponse{}, err
		}
		allowed = []domain.MemberSummary{rec.Member}
	}

	st.Status = "scanned"
	st.ScannedByMemberID = p.MemberID
	st.ScannedByUsername = p.Username
	remTTL := time.Until(st.ExpiresAt)
	if remTTL < 30*time.Second {
		remTTL = 30 * time.Second
	}
	updatedRaw, _ := json.Marshal(st)
	if err := s.redis.StoreQRSession(ctx, strings.TrimSpace(qrSessionID), string(updatedRaw), remTTL); err != nil {
		return domain.QRScanPreviewResponse{}, err
	}

	return domain.QRScanPreviewResponse{
		QRSessionID:    qrSessionID,
		Status:         st.Status,
		DeviceName:     st.DeviceName,
		Platform:       st.Platform,
		AllowedMembers: allowed,
	}, nil
}

func (s *AuthService) ConfirmQRSession(ctx context.Context, p domain.MemberPrincipal, qrSessionID, qrToken, action, targetMemberID string) error {
	if action != "approve" && action != "reject" {
		return domain.ErrValidation("action 仅支持 approve 或 reject")
	}
	raw, found, err := s.redis.GetQRSession(ctx, strings.TrimSpace(qrSessionID))
	if err != nil {
		return err
	}
	if !found {
		return domain.ErrGone("二维码已过期或不存在")
	}
	var st qrSessionState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return domain.ErrGone("二维码会话无效")
	}
	if !qrTokenMatches(st.TokenHash, qrToken) {
		return domain.ErrGone("二维码校验失败")
	}
	if st.Status == "confirmed" || st.Status == "rejected" {
		return domain.ErrGone("该二维码已处理")
	}

	if action == "reject" {
		st.Status = "rejected"
		updatedRaw, _ := json.Marshal(st)
		return s.redis.StoreQRSession(ctx, strings.TrimSpace(qrSessionID), string(updatedRaw), 60*time.Second)
	}

	targetID := p.MemberID
	if strings.TrimSpace(targetMemberID) != "" && strings.TrimSpace(targetMemberID) != p.MemberID {
		if !isFamilyAdminRole(p.Role) {
			return domain.ErrForbidden("仅家庭管理员可代其他家庭成员扫码授权")
		}
		targetID = strings.TrimSpace(targetMemberID)
	}
	// Verify target member is active and belongs to the same family
	if _, err := s.authRepo.GetMemberAuthRecordByID(ctx, p.FamilyID, targetID, time.Now().UTC()); err != nil {
		return err
	}

	st.Status = "confirmed"
	st.ConfirmedFamilyID = p.FamilyID
	st.ConfirmedMemberID = targetID
	updatedRaw, _ := json.Marshal(st)
	return s.redis.StoreQRSession(ctx, strings.TrimSpace(qrSessionID), string(updatedRaw), 90*time.Second)
}

func (s *AuthService) PollQRSession(ctx context.Context, qrSessionID, qrToken, clientIP string) (domain.QRLoginPollResponse, error) {
	if strings.TrimSpace(qrToken) == "" {
		return domain.QRLoginPollResponse{}, domain.ErrBadRequest("缺少 qr_token")
	}
	raw, found, err := s.redis.GetQRSession(ctx, strings.TrimSpace(qrSessionID))
	if err != nil {
		return domain.QRLoginPollResponse{}, err
	}
	if !found {
		return domain.QRLoginPollResponse{}, domain.ErrGone("二维码已过期或已使用")
	}
	var st qrSessionState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return domain.QRLoginPollResponse{}, domain.ErrGone("二维码会话无效")
	}
	if !qrTokenMatches(st.TokenHash, qrToken) {
		return domain.QRLoginPollResponse{}, domain.ErrNotFound("二维码会话不存在")
	}

	res := domain.QRLoginPollResponse{
		QRSessionID: qrSessionID,
		Status:      st.Status,
	}
	if st.ScannedByUsername != "" {
		u := st.ScannedByUsername
		res.ScannedByUsername = &u
	}

	if st.Status == "confirmed" {
		// Atomically consume so concurrent polls cannot mint duplicate sessions
		consumedRaw, ok, err := s.redis.ConsumeQRSession(ctx, strings.TrimSpace(qrSessionID))
		if err != nil {
			return domain.QRLoginPollResponse{}, err
		}
		if !ok {
			return domain.QRLoginPollResponse{}, domain.ErrGone("二维码已被其他请求消费")
		}
		var cst qrSessionState
		_ = json.Unmarshal([]byte(consumedRaw), &cst)
		now := time.Now().UTC()
		rec, err := s.authRepo.GetMemberAuthRecordByID(ctx, cst.ConfirmedFamilyID, cst.ConfirmedMemberID, now)
		if err != nil {
			return domain.QRLoginPollResponse{}, err
		}
		session, err := s.issueMemberSession(ctx, rec, cst.DeviceName, cst.Platform, clientIP, now)
		if err != nil {
			return domain.QRLoginPollResponse{}, err
		}
		res.AuthSession = &session
		return res, nil
	}
	if st.Status == "rejected" {
		_, _, _ = s.redis.ConsumeQRSession(ctx, strings.TrimSpace(qrSessionID))
	}
	return res, nil
}

// -----------------------------------------------------------------------------
// M3 WeChat Ecosystem Login & Binding
// -----------------------------------------------------------------------------

func (s *AuthService) WeChatMiniappLogin(ctx context.Context, code, familyCode, memberID, deviceName, clientIP string) (domain.WechatLoginResponse, error) {
	if strings.TrimSpace(code) == "" {
		return domain.WechatLoginResponse{}, domain.ErrValidation("缺少微信登录 code")
	}
	openID, unionID, err := s.getWeChatResolver().ResolveCode(ctx, strings.TrimSpace(code))
	if err != nil {
		return domain.WechatLoginResponse{}, err
	}
	matches, err := s.authRepo.FindWeChatBindings(ctx, "wechat_miniapp", openID, unionID)
	if err != nil {
		return domain.WechatLoginResponse{}, err
	}
	if len(matches) == 0 {
		ticket, err := domain.RandomURLToken(24)
		if err != nil {
			return domain.WechatLoginResponse{}, err
		}
		raw, _ := json.Marshal(map[string]string{"open_id": openID, "union_id": unionID})
		if s.redis != nil {
			_ = s.redis.StoreWeChatBindTicket(ctx, ticket, string(raw), 10*time.Minute)
		}
		return domain.WechatLoginResponse{}, domain.NewAppError(
			http.StatusNotFound,
			domain.ErrCodeWeChatNotBound,
			"当前微信尚未绑定亲亲宝贝账号，请先使用家庭口令或账号登录后绑定",
			map[string]any{"bind_ticket": ticket},
		)
	}

	var chosen *repo.WeChatMatchRow
	if len(matches) == 1 && strings.TrimSpace(familyCode) == "" && strings.TrimSpace(memberID) == "" {
		chosen = &matches[0]
	} else if strings.TrimSpace(familyCode) != "" || strings.TrimSpace(memberID) != "" {
		normFC := domain.NormalizeFamilyCode(familyCode)
		for i := range matches {
			if (normFC == "" || strings.EqualFold(matches[i].FamilyCode, normFC)) && (memberID == "" || matches[i].MemberID == memberID) {
				chosen = &matches[i]
				break
			}
		}
		if chosen == nil {
			return domain.WechatLoginResponse{}, domain.ErrForbidden("指定的家庭成员未绑定当前微信号")
		}
	}

	if chosen == nil {
		cands := make([]domain.WechatLoginCandidate, 0, len(matches))
		for _, m := range matches {
			cands = append(cands, domain.WechatLoginCandidate{
				FamilyID:   m.FamilyID,
				FamilyCode: m.FamilyCode,
				FamilyName: m.FamilyName,
				MemberID:   m.MemberID,
				Username:   m.Username,
				Role:       m.Role,
			})
		}
		return domain.WechatLoginResponse{
			Status:     "choose_account",
			Candidates: cands,
		}, nil
	}

	now := time.Now().UTC()
	rec, err := s.authRepo.GetMemberAuthRecordByID(ctx, chosen.FamilyID, chosen.MemberID, now)
	if err != nil {
		return domain.WechatLoginResponse{}, err
	}
	if strings.TrimSpace(deviceName) == "" {
		deviceName = "微信小程序"
	}
	session, err := s.issueMemberSession(ctx, rec, deviceName, "wechat_miniapp", clientIP, now)
	if err != nil {
		return domain.WechatLoginResponse{}, err
	}
	return domain.WechatLoginResponse{
		Status:      "logged_in",
		AuthSession: &session,
	}, nil
}

func (s *AuthService) ListWeChatBindings(ctx context.Context, p domain.MemberPrincipal) ([]domain.WechatBindingItem, error) {
	return s.authRepo.ListMemberOAuthBindings(ctx, p.FamilyID, p.MemberID)
}

func (s *AuthService) BindWeChatAccount(ctx context.Context, p domain.MemberPrincipal, code, bindTicket string) (domain.WechatBindingItem, error) {
	var openID, unionID string
	if strings.TrimSpace(bindTicket) != "" {
		if s.redis == nil {
			return domain.WechatBindingItem{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "Redis 服务不可用")
		}
		raw, ok, err := s.redis.ConsumeWeChatBindTicket(ctx, strings.TrimSpace(bindTicket))
		if err != nil {
			return domain.WechatBindingItem{}, err
		}
		if !ok {
			return domain.WechatBindingItem{}, domain.ErrGone("微信绑定票据已失效，请重新授权")
		}
		var parsed map[string]string
		_ = json.Unmarshal([]byte(raw), &parsed)
		openID = strings.TrimSpace(parsed["open_id"])
		unionID = strings.TrimSpace(parsed["union_id"])
		if openID == "" {
			return domain.WechatBindingItem{}, domain.ErrGone("微信绑定票据无效，请重新授权")
		}
	} else if strings.TrimSpace(code) != "" {
		var err error
		openID, unionID, err = s.getWeChatResolver().ResolveCode(ctx, strings.TrimSpace(code))
		if err != nil {
			return domain.WechatBindingItem{}, err
		}
	} else {
		return domain.WechatBindingItem{}, domain.ErrValidation("请提供微信 code 或 bind_ticket")
	}

	return s.authRepo.BindMemberOAuth(ctx, p.FamilyID, p.MemberID, "wechat_miniapp", s.cfg.WeChatMiniAppID, openID, unionID)
}

func (s *AuthService) UnbindWeChatAccount(ctx context.Context, p domain.MemberPrincipal) error {
	return s.authRepo.UnbindMemberOAuth(ctx, p.FamilyID, p.MemberID, "wechat_miniapp")
}
