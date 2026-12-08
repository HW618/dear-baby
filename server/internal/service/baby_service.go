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
	"github.com/google/uuid"
)

type BabyService struct {
	cfg      config.Config
	babyRepo *repo.BabyRepo
	storage  *repo.Storage
}

func NewBabyService(cfg config.Config, babyRepo *repo.BabyRepo, storage *repo.Storage) *BabyService {
	return &BabyService{cfg: cfg, babyRepo: babyRepo, storage: storage}
}

func (s *BabyService) GetBaby(ctx context.Context, p domain.MemberPrincipal, babyID string) (domain.BabyProfile, error) {
	return s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
}

func (s *BabyService) UpdateBaby(ctx context.Context, p domain.MemberPrincipal, babyID string, req domain.UpdateBabyRequest, expectedVersion *int64) (domain.BabyProfile, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.BabyProfile{}, domain.ErrForbidden("仅家庭管理员可修改宝宝档案")
	}
	if req.Nickname != nil {
		trimmed := strings.TrimSpace(*req.Nickname)
		if n := utf8.RuneCountInString(trimmed); n < 1 || n > 12 {
			return domain.BabyProfile{}, domain.ErrValidation("宝宝小名长度需在 1–12 字之间")
		}
		req.Nickname = &trimmed
	}
	if req.Gender != nil && *req.Gender != "boy" && *req.Gender != "girl" && *req.Gender != "unknown" {
		return domain.BabyProfile{}, domain.ErrValidation("宝宝性别枚举无效")
	}
	if req.FeedingMode != nil && *req.FeedingMode != "mixed" && *req.FeedingMode != "breast" && *req.FeedingMode != "formula" && *req.FeedingMode != "solid_milk" {
		return domain.BabyProfile{}, domain.ErrValidation("喂养方式枚举无效")
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	var bday, expBday *time.Time
	if req.Birthday != nil {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*req.Birthday), loc)
		if err != nil {
			return domain.BabyProfile{}, domain.ErrValidation("出生日期格式需为 YYYY-MM-DD")
		}
		bday = &parsed
	}
	if req.ExpectedBirthday != nil && strings.TrimSpace(*req.ExpectedBirthday) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*req.ExpectedBirthday), loc)
		if err != nil {
			return domain.BabyProfile{}, domain.ErrValidation("预产期格式需为 YYYY-MM-DD")
		}
		expBday = &parsed
	}

	return s.babyRepo.UpdateBaby(ctx, p.FamilyID, babyID, req, bday, expBday, expectedVersion, time.Now().UTC())
}

func (s *BabyService) RequestAvatarUploadURL(ctx context.Context, p domain.MemberPrincipal, babyID, contentType string, sizeBytes int64) (uploadURL, objectKey string, expiresIn int, err error) {
	if !isFamilyAdminRole(p.Role) {
		return "", "", 0, domain.ErrForbidden("仅家庭管理员可上传宝宝头像")
	}
	if !domain.IsAllowedImageMIME(contentType) {
		return "", "", 0, domain.ErrValidation("仅支持 JPG / PNG / WebP 格式图片")
	}
	if sizeBytes < 1 || sizeBytes > domain.MaxUploadBytes {
		return "", "", 0, domain.ErrValidation("头像大小须在 1B–5MB 之间")
	}
	if _, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC()); err != nil {
		return "", "", 0, err
	}

	ext := mimeExt(contentType)
	objectKey = fmt.Sprintf("families/%s/babies/%s/avatar-%s.%s", p.FamilyID, babyID, uuid.NewString(), ext)
	ttl := time.Duration(s.storage.SignedTTLSeconds()) * time.Second
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	uploadURL, err = s.storage.PresignPutObject(ctx, objectKey, ttl)
	if err != nil {
		return "", "", 0, err
	}
	if _, err := s.babyRepo.CreateStorageObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), objectKey, domain.StoragePurposeBabyAvatar, contentType, sizeBytes, "baby", &babyID); err != nil {
		return "", "", 0, err
	}
	return uploadURL, objectKey, int(ttl.Seconds()), nil
}

func (s *BabyService) BindAvatar(ctx context.Context, p domain.MemberPrincipal, babyID string, objectKey *string) (domain.BabyProfile, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.BabyProfile{}, domain.ErrForbidden("仅家庭管理员可修改宝宝头像")
	}
	var avatarURL *string
	if objectKey != nil && strings.TrimSpace(*objectKey) != "" {
		trimmed := strings.TrimSpace(*objectKey)
		objectKey = &trimmed
		// Generate presigned read URL valid for 7 days (or CDN URL if desired)
		urlStr, err := s.storage.PresignGetObject(ctx, s.storage.Bucket(), trimmed, 7*24*time.Hour)
		if err != nil {
			return domain.BabyProfile{}, err
		}
		avatarURL = &urlStr
	} else {
		objectKey = nil
	}
	return s.babyRepo.BindBabyAvatar(ctx, p.FamilyID, babyID, objectKey, avatarURL, time.Now().UTC())
}

func mimeExt(ct string) string {
	switch ct {
	case "image/png":
		return "png"
	case "image/webp":
		return "webp"
	default:
		return "jpg"
	}
}
