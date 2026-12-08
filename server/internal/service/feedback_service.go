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
	storage      *repo.Storage
}

func NewFeedbackService(feedbackRepo *repo.FeedbackRepo, storage *repo.Storage) *FeedbackService {
	return &FeedbackService{feedbackRepo: feedbackRepo, storage: storage}
}

func (s *FeedbackService) ListFeedback(ctx context.Context, p domain.MemberPrincipal, page, pageSize int) (int, []domain.FeedbackTicket, error) {
	return s.feedbackRepo.ListFamilyFeedback(ctx, p.FamilyID, page, pageSize)
}

func (s *FeedbackService) RequestScreenshotUploadURL(ctx context.Context, p domain.MemberPrincipal, contentType string, sizeBytes int64) (uploadURL, objectKey, storageObjectID string, expiresIn int, err error) {
	if !domain.IsAllowedImageMIME(contentType) {
		return "", "", "", 0, domain.ErrValidation("仅支持 JPG / PNG / WebP 图片")
	}
	if sizeBytes < 1 || sizeBytes > domain.MaxUploadBytes {
		return "", "", "", 0, domain.ErrValidation("截图大小须在 1B–5MB 之间")
	}
	ext := mimeExt(contentType)
	objectKey = fmt.Sprintf("families/%s/feedback/shot-%s.%s", p.FamilyID, uuid.NewString(), ext)
	ttl := time.Duration(s.storage.SignedTTLSeconds()) * time.Second
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	uploadURL, err = s.storage.PresignPutObject(ctx, objectKey, ttl)
	if err != nil {
		return "", "", "", 0, err
	}
	storageObjectID, err = s.feedbackRepo.CreateScreenshotObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), objectKey, contentType, sizeBytes)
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
	if contactName != nil {
		trimmed := strings.TrimSpace(*contactName)
		if utf8.RuneCountInString(trimmed) > 40 {
			return domain.FeedbackTicket{}, domain.ErrValidation("联系人名称最多 40 字")
		}
		contactName = &trimmed
	}
	return s.feedbackRepo.CreateFeedbackTicket(ctx, p.FamilyID, p.MemberID, category, content, contactName, screenshotObjectIDs, time.Now().UTC())
}
