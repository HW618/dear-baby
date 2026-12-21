package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

type FamilyService struct {
	cfg        config.Config
	familyRepo *repo.FamilyRepo
	authRepo   *repo.AuthRepo
	redis      repo.EphemeralStore
	storage    repo.ObjectStore
}

func NewFamilyService(cfg config.Config, familyRepo *repo.FamilyRepo, authRepo *repo.AuthRepo, redis repo.EphemeralStore, storage repo.ObjectStore) *FamilyService {
	return &FamilyService{
		cfg:        cfg,
		familyRepo: familyRepo,
		authRepo:   authRepo,
		redis:      redis,
		storage:    storage,
	}
}

func isFamilyAdminRole(role string) bool {
	return role == domain.MemberRoleSuperAdmin || role == domain.MemberRoleAdmin
}

func (s *FamilyService) GetFamily(ctx context.Context, p domain.MemberPrincipal) (domain.FamilyDetail, error) {
	detail, err := s.familyRepo.GetFamilyDetail(ctx, p.FamilyID, p.MemberID, time.Now().UTC())
	if err != nil {
		return detail, err
	}
	for i := range detail.Babies {
		resolveBabyAvatarURL(ctx, s.storage, &detail.Babies[i])
	}
	return detail, nil
}

func (s *FamilyService) UpdateFamily(ctx context.Context, p domain.MemberPrincipal, name *string, allowMutualEdit *bool) (domain.FamilySummary, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.FamilySummary{}, domain.ErrForbidden("仅家庭管理员可修改家庭设置")
	}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if n := utf8.RuneCountInString(trimmed); n < 1 || n > 40 {
			return domain.FamilySummary{}, domain.ErrValidation("家庭名称长度需在 1–40 字之间")
		}
		name = &trimmed
	}
	return s.familyRepo.UpdateFamily(ctx, p.FamilyID, name, allowMutualEdit)
}

func (s *FamilyService) PurgeFamily(ctx context.Context, p domain.MemberPrincipal, password, confirmFamilyCode string, ack bool, clientIP string) error {
	if p.Role != domain.MemberRoleSuperAdmin {
		return domain.ErrForbidden("仅家庭超级管理员可注销家庭")
	}
	if !ack || !strings.EqualFold(strings.TrimSpace(confirmFamilyCode), p.FamilyCode) {
		return domain.ErrValidation("请核对家庭 ID 并勾选确认注销")
	}
	passHash, _, err := s.authRepo.GetMemberCredentials(ctx, p.FamilyID, p.MemberID)
	if err != nil {
		return err
	}
	if !domain.VerifyPassword(passHash, password) {
		return domain.ErrUnauthorized("登录密码验证失败")
	}

	memberIDs, objs, err := s.familyRepo.PurgeFamily(ctx, p.FamilyID, p.MemberID, p.Username, clientIP)
	if err != nil {
		return err
	}
	for _, mid := range memberIDs {
		_ = s.redis.SetMemberTokenVersion(ctx, mid, 999999999, s.cfg.JWTAccessTTL)
	}
	if len(objs) > 0 && s.storage != nil {
		go func(refs []repo.StorageObjectRef) {
			bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			for _, ref := range refs {
				removeObjectWithThumbnail(bgCtx, s.storage, ref.Bucket, ref.ObjectKey, ref.ThumbObjectKey)
			}
		}(objs)
	}
	return nil
}

func (s *FamilyService) ListMembers(ctx context.Context, p domain.MemberPrincipal) ([]domain.MemberSummary, []string, []string, error) {
	items, taken, err := s.familyRepo.ListMembers(ctx, p.FamilyID, time.Now().UTC())
	if err != nil {
		return nil, nil, nil, err
	}
	return items, taken, domain.PresetUsernames(), nil
}

func (s *FamilyService) CreateMember(ctx context.Context, p domain.MemberPrincipal, username, role string, initialPassword *string) (domain.MemberSummary, domain.MemberInviteResult, string, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.MemberSummary{}, domain.MemberInviteResult{}, "", domain.ErrForbidden("仅家庭管理员可添加成员")
	}
	username = strings.TrimSpace(username)
	if n := utf8.RuneCountInString(username); n < 2 || n > 12 {
		return domain.MemberSummary{}, domain.MemberInviteResult{}, "", domain.ErrValidation("成员称呼长度需在 2–12 字之间")
	}
	if role != domain.MemberRoleAdmin && role != domain.MemberRoleEditor && role != domain.MemberRoleViewer {
		return domain.MemberSummary{}, domain.MemberInviteResult{}, "", domain.ErrValidation("成员角色枚举无效")
	}

	initPwd := ""
	if initialPassword != nil && strings.TrimSpace(*initialPassword) != "" {
		initPwd = strings.TrimSpace(*initialPassword)
		if len(initPwd) < 6 || len(initPwd) > 32 {
			return domain.MemberSummary{}, domain.MemberInviteResult{}, "", domain.ErrValidation("初始密码长度需在 6–32 个字符之间")
		}
	} else {
		var err error
		initPwd, err = domain.RandomDigits(6)
		if err != nil {
			return domain.MemberSummary{}, domain.MemberInviteResult{}, "", err
		}
	}

	pwdHash, err := domain.HashPassword(initPwd)
	if err != nil {
		return domain.MemberSummary{}, domain.MemberInviteResult{}, "", err
	}

	existing, _, err := s.familyRepo.ListMembers(ctx, p.FamilyID, time.Now().UTC())
	if err != nil {
		return domain.MemberSummary{}, domain.MemberInviteResult{}, "", err
	}
	tones := domain.MemberTonePool()
	tone := tones[len(existing)%len(tones)]

	rawToken, err := domain.RandomURLToken(24)
	if err != nil {
		return domain.MemberSummary{}, domain.MemberInviteResult{}, "", err
	}
	inviteCode := "INV-" + rawToken
	now := time.Now().UTC()
	expiresAt := now.Add(72 * time.Hour)

	member, err := s.familyRepo.CreateMemberWithInvite(
		ctx, p.FamilyID, p.MemberID, username, role, pwdHash, tone,
		domain.SHA256Hex(inviteCode), domain.FormatTokenPreview(inviteCode), expiresAt, now,
	)
	if err != nil {
		return domain.MemberSummary{}, domain.MemberInviteResult{}, "", err
	}
	inviteRes := domain.MemberInviteResult{
		InviteURL:  fmt.Sprintf("%s/invite/%s", s.cfg.PublicBaseURL, inviteCode),
		InviteCode: inviteCode,
		ExpiresAt:  expiresAt,
	}
	return member, inviteRes, initPwd, nil
}

func (s *FamilyService) UpdateMember(ctx context.Context, p domain.MemberPrincipal, targetID string, role *string, isActive *bool, expectedVersion *int64) (domain.MemberSummary, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.MemberSummary{}, domain.ErrForbidden("仅家庭管理员可修改成员权限或状态")
	}
	if role != nil && *role != domain.MemberRoleAdmin && *role != domain.MemberRoleEditor && *role != domain.MemberRoleViewer {
		return domain.MemberSummary{}, domain.ErrValidation("无效的成员角色")
	}
	target, err := s.familyRepo.GetMember(ctx, p.FamilyID, targetID, time.Now().UTC())
	if err != nil {
		return domain.MemberSummary{}, err
	}
	if target.Role == domain.MemberRoleSuperAdmin {
		return domain.MemberSummary{}, domain.ErrForbidden("不能修改或停用家庭超级管理员")
	}
	if p.Role == domain.MemberRoleAdmin && target.ID == p.MemberID && isActive != nil && !*isActive {
		return domain.MemberSummary{}, domain.ErrForbidden("不能停用自己")
	}

	updated, newVer, revoked, err := s.familyRepo.UpdateMember(ctx, p.FamilyID, targetID, role, isActive, expectedVersion, time.Now().UTC())
	if err != nil {
		return domain.MemberSummary{}, err
	}
	if revoked {
		_ = s.redis.SetMemberTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	}
	return updated, nil
}

func (s *FamilyService) DeleteMember(ctx context.Context, p domain.MemberPrincipal, targetID string) error {
	if !isFamilyAdminRole(p.Role) {
		return domain.ErrForbidden("仅家庭管理员可移除成员")
	}
	if targetID == p.MemberID {
		return domain.ErrForbidden("不能移除自己")
	}
	target, err := s.familyRepo.GetMember(ctx, p.FamilyID, targetID, time.Now().UTC())
	if err != nil {
		return err
	}
	if target.Role == domain.MemberRoleSuperAdmin {
		return domain.ErrForbidden("不能移除家庭超级管理员")
	}
	newVer, _, err := s.familyRepo.DeleteOrDeactivateMember(ctx, p.FamilyID, targetID)
	if err != nil {
		return err
	}
	_ = s.redis.SetMemberTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	return nil
}

func (s *FamilyService) IssueMemberInviteToken(ctx context.Context, p domain.MemberPrincipal, targetID string) (domain.MemberInviteResult, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.MemberInviteResult{}, domain.ErrForbidden("仅家庭管理员可生成成员邀请链接")
	}
	target, err := s.familyRepo.GetMember(ctx, p.FamilyID, targetID, time.Now().UTC())
	if err != nil {
		return domain.MemberInviteResult{}, err
	}
	if target.Role == domain.MemberRoleSuperAdmin && p.Role != domain.MemberRoleSuperAdmin {
		return domain.MemberInviteResult{}, domain.ErrForbidden("普通管理员不可为超级管理员签发邀请链接")
	}
	if !target.IsActive {
		return domain.MemberInviteResult{}, domain.ErrForbidden("已停用成员无法生成邀请链接")
	}
	rawToken, err := domain.RandomURLToken(24)
	if err != nil {
		return domain.MemberInviteResult{}, err
	}
	inviteCode := "INV-" + rawToken
	expiresAt := time.Now().UTC().Add(72 * time.Hour)
	if err := s.familyRepo.CreateMemberInviteToken(
		ctx, p.FamilyID, targetID, p.MemberID, p.Role,
		domain.SHA256Hex(inviteCode), domain.FormatTokenPreview(inviteCode), expiresAt,
	); err != nil {
		return domain.MemberInviteResult{}, err
	}
	return domain.MemberInviteResult{
		InviteURL:  fmt.Sprintf("%s/invite/%s", s.cfg.PublicBaseURL, inviteCode),
		InviteCode: inviteCode,
		ExpiresAt:  expiresAt,
	}, nil
}

func (s *FamilyService) ResetMemberPassword(ctx context.Context, p domain.MemberPrincipal, targetID string) (string, error) {
	if !isFamilyAdminRole(p.Role) {
		return "", domain.ErrForbidden("仅家庭管理员可重置成员密码")
	}
	target, err := s.familyRepo.GetMember(ctx, p.FamilyID, targetID, time.Now().UTC())
	if err != nil {
		return "", err
	}
	if target.Role == domain.MemberRoleSuperAdmin && p.Role != domain.MemberRoleSuperAdmin {
		return "", domain.ErrForbidden("普通管理员不可重置超级管理员密码")
	}
	tempPwd, err := domain.RandomDigits(6)
	if err != nil {
		return "", err
	}
	pwdHash, err := domain.HashPassword(tempPwd)
	if err != nil {
		return "", err
	}
	newVer, err := s.familyRepo.ResetMemberPassword(ctx, p.FamilyID, targetID, pwdHash)
	if err != nil {
		return "", err
	}
	_ = s.redis.SetMemberTokenVersion(ctx, targetID, newVer, s.cfg.JWTAccessTTL)
	return tempPwd, nil
}

func (s *FamilyService) GetTags(ctx context.Context, p domain.MemberPrincipal) ([]string, []domain.CustomTag, int, error) {
	custom, err := s.familyRepo.ListCustomTags(ctx, p.FamilyID)
	if err != nil {
		return nil, nil, 0, err
	}
	return domain.PresetTags(), custom, domain.MaxCustomTagsPerFamily, nil
}

func (s *FamilyService) CreateTag(ctx context.Context, p domain.MemberPrincipal, name string) (domain.CustomTag, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.CustomTag{}, domain.ErrForbidden("只读成员无权新增自定义标签")
	}
	trimmed := strings.TrimSpace(name)
	if n := utf8.RuneCountInString(trimmed); n < 1 || n > 8 {
		return domain.CustomTag{}, domain.ErrValidation("自定义标签长度需在 1–8 字之间")
	}
	if domain.IsPresetTag(trimmed) {
		return domain.CustomTag{}, domain.ErrConflict(domain.ErrCodeConflict, "不能与预设标签重名")
	}
	return s.familyRepo.CreateCustomTag(ctx, p.FamilyID, p.MemberID, trimmed)
}

func (s *FamilyService) DeleteTag(ctx context.Context, p domain.MemberPrincipal, tagID string) error {
	if !isFamilyAdminRole(p.Role) {
		return domain.ErrForbidden("仅家庭管理员可删除自定义标签")
	}
	return s.familyRepo.DeleteCustomTag(ctx, p.FamilyID, tagID)
}
