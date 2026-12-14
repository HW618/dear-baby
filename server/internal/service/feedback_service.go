package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

type FeedbackService struct {
	feedbackRepo *repo.FeedbackRepo
	storage      repo.ObjectStore
}

func NewFeedbackService(feedbackRepo *repo.FeedbackRepo, storage repo.ObjectStore) *FeedbackService {
	return &FeedbackService{feedbackRepo: feedbackRepo, storage: storage}
}

func (s *FeedbackService) ListFeedback(ctx context.Context, p domain.MemberPrincipal, page, pageSize int) (int, []domain.FeedbackTicket, error) {
	return s.feedbackRepo.ListFamilyFeedback(ctx, p.FamilyID, page, pageSize)
}

func (s *FeedbackService) RequestScreenshotUploadURL(ctx context.Context, p domain.MemberPrincipal, contentType string, sizeBytes int64) (uploadURL, objectKey, storageObjectID string, expiresIn int, err error) {
	if err := ensureStorageAvailable(s.storage); err != nil {
		return "", "", "", 0, err
	}
	if !domain.IsAllowedImageMIME(contentType) {
		return "", "", "", 0, domain.ErrValidation("仅支持 JPG / PNG / WebP 图片")
	}
	maxMB, ttlMin := s.feedbackRepo.GetStorageLimits(ctx)
	maxBytes := int64(maxMB) * 1024 * 1024
	if sizeBytes < 1 || sizeBytes > maxBytes {
		return "", "", "", 0, domain.ErrValidation(fmt.Sprintf("截图大小须在 1B–%dMB 之间", maxMB))
	}
	ext := mimeExt(contentType)
	objectKey = fmt.Sprintf("families/%s/feedback/shot-%s.%s", p.FamilyID, uuid.NewString(), ext)
	ttl := time.Duration(ttlMin) * time.Minute
	if ttl <= 0 {
		ttl = time.Duration(s.storage.SignedTTLSeconds()) * time.Second
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	uploadURL, err = presignUploadURL(ctx, s.storage, objectKey, contentType, sizeBytes, ttl)
	if err != nil {
		return "", "", "", 0, err
	}
	storageObjectID, err = s.feedbackRepo.CreateScreenshotObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), s.storage.Backend(), objectKey, contentType, sizeBytes)
	if err != nil {
		return "", "", "", 0, err
	}
	return uploadURL, objectKey, storageObjectID, int(ttl.Seconds()), nil
}

func (s *FeedbackService) CreateFeedback(ctx context.Context, p domain.MemberPrincipal, category, content string, contactName *string, screenshotObjectIDs []string) (domain.FeedbackTicket, error) {
	switch category {
	case "record_bug", "feature_request", "usage_question", "vaccine_reminder", "data_export", "account_issue", "other":
	default:
		return domain.FeedbackTicket{}, domain.ErrValidation("反馈分类枚举无效")
	}
	content = strings.TrimSpace(content)
	if n := utf8.RuneCountInString(content); n < 2 || n > 1000 {
		return domain.FeedbackTicket{}, domain.ErrValidation("反馈内容需在 2–1000 字之间")
	}
	if len(screenshotObjectIDs) > 4 {
		return domain.FeedbackTicket{}, domain.ErrValidation("最多上传 4 张反馈截图")
	}
	if len(screenshotObjectIDs) > 0 {
		maxMB, _ := s.feedbackRepo.GetStorageLimits(ctx)
		maxBytes := int64(maxMB) * 1024 * 1024
		for _, objID := range screenshotObjectIDs {
			if _, err := uuid.Parse(objID); err != nil {
				return domain.FeedbackTicket{}, domain.ErrValidation("截图对象 ID 须为合法 UUID")
			}
			meta, err := s.feedbackRepo.GetStorageObjectByID(ctx, objID)
			if err != nil {
				return domain.FeedbackTicket{}, err
			}
			if meta.FamilyID != p.FamilyID || meta.Purpose != domain.StoragePurposeFeedbackScreenshot || meta.Status != domain.StorageStatusActive {
				return domain.FeedbackTicket{}, domain.ErrForbidden("无权绑定该截图对象")
			}
			if meta.RefEntityID != nil && *meta.RefEntityID != "" {
				return domain.FeedbackTicket{}, domain.ErrConflict(domain.ErrCodeConflict, "该截图对象已被其他反馈占用")
			}
			if _, _, err := verifyUploadedImageObject(ctx, s.storage, meta.Bucket, meta.ObjectKey, meta.SizeBytes, maxBytes); err != nil {
				return domain.FeedbackTicket{}, err
			}
		}
	}
	if contactName != nil {
		trimmed := strings.TrimSpace(*contactName)
		if utf8.RuneCountInString(trimmed) > 40 {
			return domain.FeedbackTicket{}, domain.ErrValidation("联系人名称最多 40 字")
		}
		contactName = &trimmed
	}
	return s.feedbackRepo.CreateFeedbackTicket(ctx, p.FamilyID, p.MemberID, category, content, contactName, screenshotObjectIDs, time.Now().UTC())
}
