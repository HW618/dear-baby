package service

import (
	"context"
	"fmt"
	"log/slog"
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
	storage  repo.ObjectStore
}

func NewBabyService(cfg config.Config, babyRepo *repo.BabyRepo, storage repo.ObjectStore) *BabyService {
	return &BabyService{cfg: cfg, babyRepo: babyRepo, storage: storage}
}

func resolveBabyAvatarURL(ctx context.Context, storage repo.ObjectStore, b *domain.BabyProfile) {
	if storage == nil || b == nil {
		return
	}
	if b.AvatarStorageObjectID != "" {
		if urlStr := MediaURL(b.AvatarStorageObjectID); urlStr != "" {
			b.AvatarURL = &urlStr
			return
		}
		b.AvatarURL = nil
	}
}

func verifyUploadedImageObject(ctx context.Context, storage repo.ObjectStore, bucket, objectKey string, declaredSize, maxBytes int64) (int64, bool, error) {
	if storage == nil {
		return declaredSize, false, nil
	}
	info, err := storage.StatObject(ctx, bucket, objectKey)
	if err != nil {
		slog.Warn("storage stat image object failed", "bucket", bucket, "object_key", objectKey, "err", err)
		return 0, false, domain.ErrUnprocessable("文件尚未上传至对象存储或已失效")
	}
	if info.Size < 1 || info.Size > maxBytes {
		_ = storage.RemoveObject(ctx, bucket, objectKey)
		return 0, true, domain.ErrValidation("上传文件大小超出限制")
	}
	if declaredSize > 0 && info.Size != declaredSize {
		_ = storage.RemoveObject(ctx, bucket, objectKey)
		return 0, true, domain.ErrValidation("上传文件大小与申请声明不一致")
	}
	ct := strings.TrimSpace(strings.Split(info.ContentType, ";")[0])
	if ct != "" && !domain.IsAllowedImageMIME(ct) {
		_ = storage.RemoveObject(ctx, bucket, objectKey)
		return 0, true, domain.ErrValidation("上传文件类型须为 JPG / PNG / WebP")
	}
	return info.Size, false, nil
}

func (s *BabyService) GetBaby(ctx context.Context, p domain.MemberPrincipal, babyID string) (domain.BabyProfile, error) {
	b, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return b, err
	}
	resolveBabyAvatarURL(ctx, s.storage, &b)
	return b, nil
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
	if req.BirthWeightKg != nil && (*req.BirthWeightKg < 0.3 || *req.BirthWeightKg > 30.0) {
		return domain.BabyProfile{}, domain.ErrValidation("出生体重须在 0.3–30.0 kg 之间")
	}
	if req.BirthLengthCm != nil && (*req.BirthLengthCm < 25.0 || *req.BirthLengthCm > 120.0) {
		return domain.BabyProfile{}, domain.ErrValidation("出生身长须在 25.0–120.0 cm 之间")
	}
	if req.FullName != nil && utf8.RuneCountInString(strings.TrimSpace(*req.FullName)) > 20 {
		return domain.BabyProfile{}, domain.ErrValidation("宝宝姓名最多 20 字")
	}
	if req.BloodType != nil && utf8.RuneCountInString(strings.TrimSpace(*req.BloodType)) > 16 {
		return domain.BabyProfile{}, domain.ErrValidation("血型字段最多 16 字")
	}
	if req.Allergies != nil && utf8.RuneCountInString(strings.TrimSpace(*req.Allergies)) > 120 {
		return domain.BabyProfile{}, domain.ErrValidation("过敏原描述最多 120 字")
	}
	if req.Note != nil && utf8.RuneCountInString(strings.TrimSpace(*req.Note)) > 200 {
		return domain.BabyProfile{}, domain.ErrValidation("照护备注最多 200 字")
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	var bday, expBday *time.Time
	if req.Birthday != nil {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*req.Birthday), loc)
		if err != nil {
			return domain.BabyProfile{}, domain.ErrValidation("出生日期格式需为 YYYY-MM-DD")
		}
		todayLocal := time.Now().In(loc)
		todayDate := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 0, 0, 0, 0, loc)
		if parsed.After(todayDate) {
			return domain.BabyProfile{}, domain.ErrValidation("宝宝出生日期不能晚于今天")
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

	b, err := s.babyRepo.UpdateBaby(ctx, p.FamilyID, babyID, req, bday, expBday, expectedVersion, time.Now().UTC())
	if err != nil {
		return b, err
	}
	resolveBabyAvatarURL(ctx, s.storage, &b)
	return b, nil
}

func (s *BabyService) RequestAvatarUploadURL(ctx context.Context, p domain.MemberPrincipal, babyID, contentType string, sizeBytes int64) (uploadURL, objectKey string, expiresIn int, err error) {
	if !isFamilyAdminRole(p.Role) {
		return "", "", 0, domain.ErrForbidden("仅家庭管理员可上传宝宝头像")
	}
	if err := ensureStorageAvailable(s.storage); err != nil {
		return "", "", 0, err
	}
	if !domain.IsAllowedImageMIME(contentType) {
		return "", "", 0, domain.ErrValidation("仅支持 JPG / PNG / WebP 格式图片")
	}
	maxMB, ttlMin := s.babyRepo.GetStorageLimits(ctx)
	maxBytes := int64(maxMB) * 1024 * 1024
	if sizeBytes < 1 || sizeBytes > maxBytes {
		return "", "", 0, domain.ErrValidation(fmt.Sprintf("头像大小须在 1B–%dMB 之间", maxMB))
	}
	if _, err := s.babyRepo.GetBaby(ctx, p.FamilyID, babyID, time.Now().UTC()); err != nil {
		return "", "", 0, err
	}

	ext := mimeExt(contentType)
	objectKey = fmt.Sprintf("families/%s/babies/%s/avatar-%s.%s", p.FamilyID, babyID, uuid.NewString(), ext)
	ttl := time.Duration(ttlMin) * time.Minute
	if cfgTTL := time.Duration(s.storage.SignedTTLSeconds()) * time.Second; cfgTTL > 0 && ttl <= 0 {
		ttl = cfgTTL
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	uploadURL, err = presignUploadURL(ctx, s.storage, objectKey, contentType, sizeBytes, ttl)
	if err != nil {
		return "", "", 0, err
	}
	if _, err := s.babyRepo.CreateStorageObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), s.storage.Backend(), objectKey, domain.StoragePurposeBabyAvatar, contentType, sizeBytes, "baby", &babyID); err != nil {
		return "", "", 0, err
	}
	return uploadURL, objectKey, int(ttl.Seconds()), nil
}

func (s *BabyService) BindAvatar(ctx context.Context, p domain.MemberPrincipal, babyID string, storageObjectID, objectKey *string) (domain.BabyProfile, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.BabyProfile{}, domain.ErrForbidden("仅家庭管理员可修改宝宝头像")
	}
	// V1.3 clients bind the TUS-uploaded object by storage_object_id. Older
	// clients still send the presigned object_key, which stays supported.
	if storageObjectID != nil && strings.TrimSpace(*storageObjectID) != "" {
		meta, err := s.babyRepo.GetStorageObjectByID(ctx, strings.TrimSpace(*storageObjectID))
		if err != nil {
			return domain.BabyProfile{}, err
		}
		objectKey = &meta.ObjectKey
	}
	var actualSize *int64
	if objectKey != nil && strings.TrimSpace(*objectKey) != "" {
		trimmed := strings.TrimSpace(*objectKey)
		objectKey = &trimmed

		meta, err := s.babyRepo.GetStorageObjectByKey(ctx, trimmed)
		if err != nil {
			return domain.BabyProfile{}, err
		}
		if meta.FamilyID != p.FamilyID {
			return domain.BabyProfile{}, domain.ErrForbidden("无权绑定其他家庭的存储对象")
		}
		if meta.Purpose != domain.StoragePurposeBabyAvatar || meta.Status != domain.StorageStatusActive {
			return domain.BabyProfile{}, domain.ErrUnprocessable("对象用途或状态不符合头像绑定要求")
		}
		maxMB, _ := s.babyRepo.GetStorageLimits(ctx)
		maxBytes := int64(maxMB) * 1024 * 1024
		sz, badObj, err := verifyUploadedImageObject(ctx, s.storage, meta.Bucket, meta.ObjectKey, meta.SizeBytes, maxBytes)
		if err != nil {
			if badObj {
				s.babyRepo.MarkStorageObjectOrphan(ctx, meta.ID)
			}
			return domain.BabyProfile{}, err
		}
		actualSize = &sz
	} else {
		objectKey = nil
	}
	b, err := s.babyRepo.BindBabyAvatar(ctx, p.FamilyID, babyID, objectKey, actualSize, time.Now().UTC())
	if err != nil {
		return b, err
	}
	resolveBabyAvatarURL(ctx, s.storage, &b)
	return b, nil
}

func mimeExt(ct string) string {
	switch strings.TrimSpace(strings.Split(ct, ";")[0]) {
	case "image/png":
		return "png"
	case "image/webp":
		return "webp"
	case "image/jpeg", "image/jpg":
		return "jpg"
	case "video/mp4":
		return "mp4"
	case "video/quicktime":
		return "mov"
	default:
		return "bin"
	}
}

func (s *BabyService) ListBabies(ctx context.Context, p domain.MemberPrincipal, includeArchived bool) ([]domain.BabyProfile, error) {
	items, err := s.babyRepo.ListBabies(ctx, p.FamilyID, includeArchived, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	for i := range items {
		resolveBabyAvatarURL(ctx, s.storage, &items[i])
	}
	return items, nil
}

func (s *BabyService) CreateBaby(ctx context.Context, p domain.MemberPrincipal, req domain.CreateBabyRequest) (domain.BabyProfile, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.BabyProfile{}, domain.ErrForbidden("仅家庭管理员可新增宝宝档案")
	}
	if !req.PrivacyConsent {
		return domain.BabyProfile{}, domain.ErrValidation("必须同意《儿童个人信息保护规则及监护人须知》")
	}
	req.Nickname = strings.TrimSpace(req.Nickname)
	if n := utf8.RuneCountInString(req.Nickname); n < 1 || n > 12 {
		return domain.BabyProfile{}, domain.ErrValidation("宝宝小名长度需在 1–12 字之间")
	}
	if req.Gender == "" {
		req.Gender = "unknown"
	}
	if req.Gender != "boy" && req.Gender != "girl" && req.Gender != "unknown" {
		return domain.BabyProfile{}, domain.ErrValidation("宝宝性别枚举无效")
	}
	if req.FeedingMode != nil && *req.FeedingMode != "mixed" && *req.FeedingMode != "breast" && *req.FeedingMode != "formula" && *req.FeedingMode != "solid_milk" {
		return domain.BabyProfile{}, domain.ErrValidation("喂养方式枚举无效")
	}
	if req.BirthWeightKg != nil && (*req.BirthWeightKg < 0.3 || *req.BirthWeightKg > 30.0) {
		return domain.BabyProfile{}, domain.ErrValidation("出生体重须在 0.3–30.0 kg 之间")
	}
	if req.BirthLengthCm != nil && (*req.BirthLengthCm < 25.0 || *req.BirthLengthCm > 120.0) {
		return domain.BabyProfile{}, domain.ErrValidation("出生身长须在 25.0–120.0 cm 之间")
	}
	if req.FullName != nil && utf8.RuneCountInString(strings.TrimSpace(*req.FullName)) > 20 {
		return domain.BabyProfile{}, domain.ErrValidation("宝宝姓名最多 20 字")
	}
	if req.BloodType != nil && utf8.RuneCountInString(strings.TrimSpace(*req.BloodType)) > 16 {
		return domain.BabyProfile{}, domain.ErrValidation("血型字段最多 16 字")
	}
	if req.Allergies != nil && utf8.RuneCountInString(strings.TrimSpace(*req.Allergies)) > 120 {
		return domain.BabyProfile{}, domain.ErrValidation("过敏原描述最多 120 字")
	}
	if req.Note != nil && utf8.RuneCountInString(strings.TrimSpace(*req.Note)) > 200 {
		return domain.BabyProfile{}, domain.ErrValidation("照护备注最多 200 字")
	}

	loc := domain.LoadLocation(domain.DefaultTimeZone)
	bday, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.Birthday), loc)
	if err != nil {
		return domain.BabyProfile{}, domain.ErrValidation("出生日期格式需为 YYYY-MM-DD")
	}
	todayLocal := time.Now().In(loc)
	todayDate := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 0, 0, 0, 0, loc)
	if bday.After(todayDate) {
		return domain.BabyProfile{}, domain.ErrValidation("宝宝出生日期不能晚于今天")
	}

	var expBday *time.Time
	if req.ExpectedBirthday != nil && strings.TrimSpace(*req.ExpectedBirthday) != "" {
		parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*req.ExpectedBirthday), loc)
		if err != nil {
			return domain.BabyProfile{}, domain.ErrValidation("预产期格式需为 YYYY-MM-DD")
		}
		expBday = &parsed
	}

	b, err := s.babyRepo.CreateBaby(ctx, p.FamilyID, p.MemberID, req, bday, expBday, time.Now().UTC())
	if err != nil {
		return b, err
	}
	resolveBabyAvatarURL(ctx, s.storage, &b)
	return b, nil
}

func (s *BabyService) SetDefaultBaby(ctx context.Context, p domain.MemberPrincipal, babyID string) (domain.BabyProfile, error) {
	if !isFamilyAdminRole(p.Role) {
		return domain.BabyProfile{}, domain.ErrForbidden("仅家庭管理员可切换默认宝宝")
	}
	b, err := s.babyRepo.SetDefaultBaby(ctx, p.FamilyID, babyID, time.Now().UTC())
	if err != nil {
		return b, err
	}
	resolveBabyAvatarURL(ctx, s.storage, &b)
	return b, nil
}

func (s *BabyService) ArchiveBaby(ctx context.Context, p domain.MemberPrincipal, babyID string) error {
	if !isFamilyAdminRole(p.Role) {
		return domain.ErrForbidden("仅家庭管理员可归档宝宝档案")
	}
	return s.babyRepo.ArchiveBaby(ctx, p.FamilyID, babyID)
}
