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

const (
	maxHealthDocImages  = 12
	maxHealthDocPDFSize = 20 * 1024 * 1024
)

type HealthDocumentService struct {
	healthRepo *repo.HealthDocumentRepo
	careRepo   *repo.CareRepo
	familyRepo *repo.FamilyRepo
	storage    repo.ObjectStore
}

func NewHealthDocumentService(healthRepo *repo.HealthDocumentRepo, careRepo *repo.CareRepo, familyRepo *repo.FamilyRepo, storage repo.ObjectStore) *HealthDocumentService {
	return &HealthDocumentService{healthRepo: healthRepo, careRepo: careRepo, familyRepo: familyRepo, storage: storage}
}

func (s *HealthDocumentService) resolveFileURLs(ctx context.Context, docs []domain.HealthDocument) {
	if s.storage == nil {
		return
	}
	for i := range docs {
		for j := range docs[i].Files {
			f := &docs[i].Files[j]
			if f.StorageObjectID != "" {
				f.URL = MediaURL(f.StorageObjectID)
			}
			if f.MediaKind == "pdf" {
				f.ThumbStatus = domain.ThumbStatusUnavailable
				f.ThumbURL = nil
				continue
			}
			f.ThumbStatus = NormalizeThumbStatus(f.ThumbStatus)
			f.ThumbURL = ThumbURLFor(f.ThumbStatus, f.StorageObjectID)
			EnqueueThumbnailForStatus(f.ThumbStatus, f.StorageObjectID)
		}
	}
}

func (s *HealthDocumentService) checkEditPermission(ctx context.Context, p domain.MemberPrincipal, creatorID string) error {
	if isFamilyAdminRole(p.Role) || creatorID == p.MemberID {
		return nil
	}
	fam, err := s.familyRepo.GetFamilyDetail(ctx, p.FamilyID, p.MemberID, time.Now().UTC())
	if err != nil {
		return err
	}
	if fam.Family.AllowMutualEdit {
		return nil
	}
	return domain.ErrForbidden("当前家庭协同设置仅允许编辑或删除自己创建的健康档案")
}

func (s *HealthDocumentService) RequestUploadURL(ctx context.Context, p domain.MemberPrincipal, babyID, contentType string, sizeBytes int64) (domain.ObjectUploadURLResponse, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.ObjectUploadURLResponse{}, domain.ErrForbidden("只读观察者不能上传健康档案")
	}
	if err := ensureStorageAvailable(s.storage); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	ct := strings.TrimSpace(strings.Split(contentType, ";")[0])
	isPDF := strings.EqualFold(ct, "application/pdf")
	isImage := domain.IsAllowedImageMIME(ct)
	if !isPDF && !isImage {
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("健康档案仅支持 JPG / PNG / WebP 图片或 PDF")
	}
	maxMB, ttlMin := s.healthRepo.GetStorageLimits(ctx)
	maxBytes := int64(maxMB) * 1024 * 1024
	if isPDF {
		maxBytes = maxHealthDocPDFSize
	}
	if sizeBytes < 1 {
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("size_bytes 须大于 0")
	}
	if sizeBytes > maxBytes {
		return domain.ObjectUploadURLResponse{}, domain.ErrPayloadTooLarge(fmt.Sprintf("文件过大，单份上限 %dMB", maxBytes/(1024*1024)))
	}
	objectKey := buildMediaObjectKey(p.FamilyID, babyID, "health-document", ct)
	ttl := resolvePresignedTTL(s.storage, ttlMin)
	uploadURL, err := presignUploadURL(ctx, s.storage, objectKey, ct, sizeBytes, ttl)
	if err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	objID, err := s.healthRepo.CreateStorageObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), s.storage.Backend(), objectKey,
		domain.StoragePurposeHealthDocument, ct, sizeBytes, "health_document", nil)
	if err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	return domain.ObjectUploadURLResponse{
		StorageObjectID:  objID,
		ObjectKey:        objectKey,
		UploadURL:        uploadURL,
		ExpiresInSeconds: int(ttl.Seconds()),
	}, nil
}

func (s *HealthDocumentService) validateFiles(ctx context.Context, familyID, documentID string, objectIDs []string) error {
	if len(objectIDs) < 1 || len(objectIDs) > maxHealthDocImages {
		return domain.ErrValidation("健康档案须包含 1–12 张图片或 1 个 PDF")
	}
	maxMB, _ := s.healthRepo.GetStorageLimits(ctx)
	imageMaxBytes := int64(maxMB) * 1024 * 1024
	seen := make(map[string]struct{}, len(objectIDs))
	for _, id := range objectIDs {
		if _, err := uuid.Parse(id); err != nil {
			return domain.ErrValidation("附件对象 ID 须为合法 UUID")
		}
		if _, dup := seen[id]; dup {
			return domain.ErrValidation("附件对象 ID 不能重复")
		}
		seen[id] = struct{}{}
	}

	// One round trip for all attachments, then HEAD them concurrently; the
	// per-attachment checks below still run in request order.
	metas, err := s.healthRepo.GetStorageObjectsByIDs(ctx, objectIDs)
	if err != nil {
		return err
	}
	targets := make([]mediaStatTarget, 0, len(objectIDs))
	for i, id := range objectIDs {
		// Only HEAD objects this family may bind; the loop below rejects the
		// rest on metadata before they would reach the storage check.
		if meta, ok := metas[id]; ok && meta.FamilyID == familyID {
			targets = append(targets, mediaStatTarget{Index: i, Bucket: meta.Bucket, ObjectKey: meta.ObjectKey})
		}
	}
	stats := statMediaObjectsConcurrently(ctx, s.storage, targets)

	pdfCount := 0
	for i, id := range objectIDs {
		meta, ok := metas[id]
		if !ok {
			return domain.ErrUnprocessable("文件对象元数据不存在")
		}
		if meta.FamilyID != familyID {
			return domain.ErrForbidden("无权绑定其他家庭的存储对象")
		}
		if meta.Purpose != domain.StoragePurposeHealthDocument || meta.Status != domain.StorageStatusActive {
			return domain.ErrUnprocessable("存储对象用途或状态不符合健康档案要求")
		}
		if meta.RefEntityID != nil && *meta.RefEntityID != "" && *meta.RefEntityID != documentID {
			return domain.ErrConflict(domain.ErrCodeConflict, "该文件已被其他健康档案占用，请重新上传")
		}
		ct := strings.TrimSpace(strings.Split(meta.ContentType, ";")[0])
		isPDF := strings.EqualFold(ct, "application/pdf")
		if !isPDF && !domain.IsAllowedImageMIME(ct) {
			return domain.ErrValidation("健康档案附件仅支持 JPG / PNG / WebP 图片或 PDF")
		}
		maxBytes := imageMaxBytes
		if isPDF {
			pdfCount++
			maxBytes = maxHealthDocPDFSize
		}
		if meta.SizeBytes > maxBytes {
			return domain.ErrPayloadTooLarge("健康档案附件超出大小限制")
		}
		if s.storage != nil {
			stat := stats[i]
			if stat.Err != nil {
				return domain.ErrUnprocessable("文件尚未上传至对象存储或已失效")
			}
			if stat.Size < 1 || stat.Size > maxBytes {
				removeObjectWithThumbnail(ctx, s.storage, meta.Bucket, meta.ObjectKey, nil)
				return domain.ErrPayloadTooLarge("健康档案附件超出大小限制")
			}
			if meta.SizeBytes > 0 && stat.Size != meta.SizeBytes {
				return domain.ErrValidation("上传文件大小与申请声明不一致")
			}
		}
	}
	if pdfCount > 0 && len(objectIDs) > 1 {
		return domain.ErrUnprocessable("图片与 PDF 不能混用，PDF 必须是唯一附件")
	}
	return nil
}

func normalizeOptionalText(value *string, max int, label string) (*string, bool, error) {
	if value == nil {
		return nil, false, nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil, true, nil
	}
	if utf8.RuneCountInString(trimmed) > max {
		return nil, false, domain.ErrValidation(label)
	}
	return &trimmed, false, nil
}

func (s *HealthDocumentService) Create(ctx context.Context, p domain.MemberPrincipal, babyID string, req domain.CreateHealthDocumentRequest) (domain.HealthDocument, bool, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.HealthDocument{}, false, domain.ErrForbidden("只读观察者不能新建健康档案")
	}
	if _, err := uuid.Parse(req.ID); err != nil {
		return domain.HealthDocument{}, false, domain.ErrValidation("id 须为合法 UUID")
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.HealthDocument{}, false, err
	}
	existing, conflict, err := s.healthRepo.CheckConflictOrReplay(ctx, p.FamilyID, babyID, req.ID)
	if err != nil {
		return domain.HealthDocument{}, false, err
	}
	if conflict {
		return domain.HealthDocument{}, false, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "健康档案 ID 冲突")
	}
	if existing != nil {
		s.resolveFileURLs(ctx, []domain.HealthDocument{*existing})
		return *existing, true, nil
	}
	if !isHealthDocType(req.DocType) {
		return domain.HealthDocument{}, false, domain.ErrValidation("doc_type 仅支持 vaccine_book / lab_report / visit_record / other")
	}
	title := strings.TrimSpace(req.Title)
	if n := utf8.RuneCountInString(title); n < 1 || n > 80 {
		return domain.HealthDocument{}, false, domain.ErrValidation("标题长度需在 1–80 字之间")
	}
	req.Title = title
	if _, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(req.DocumentDate), domain.LoadLocation(domain.DefaultTimeZone)); err != nil {
		return domain.HealthDocument{}, false, domain.ErrValidation("document_date 须为 YYYY-MM-DD")
	}
	org, _, err := normalizeOptionalText(req.Organization, 80, "医院/机构最多 80 字")
	if err != nil {
		return domain.HealthDocument{}, false, err
	}
	note, _, err := normalizeOptionalText(req.Note, 500, "备注最多 500 字")
	if err != nil {
		return domain.HealthDocument{}, false, err
	}
	req.Organization, req.Note = org, note
	if err := s.validateFiles(ctx, p.FamilyID, req.ID, req.FileObjectIDs); err != nil {
		return domain.HealthDocument{}, false, err
	}
	created, err := s.healthRepo.Create(ctx, p.FamilyID, babyID, p.MemberID, req)
	if err != nil {
		return domain.HealthDocument{}, false, err
	}
	s.resolveFileURLs(ctx, []domain.HealthDocument{created})
	return created, false, nil
}

func (s *HealthDocumentService) Update(ctx context.Context, p domain.MemberPrincipal, babyID, documentID string, req domain.UpdateHealthDocumentRequest, expectedVersion *int64) (domain.HealthDocument, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.HealthDocument{}, domain.ErrForbidden("只读观察者不能修改健康档案")
	}
	cur, err := s.healthRepo.GetByID(ctx, p.FamilyID, babyID, documentID)
	if err != nil {
		return domain.HealthDocument{}, err
	}
	if cur.IsDeleted {
		return domain.HealthDocument{}, domain.ErrNotFound("健康档案不存在")
	}
	if err := s.checkEditPermission(ctx, p, cur.CreatorID); err != nil {
		return domain.HealthDocument{}, err
	}
	if req.DocType != nil && !isHealthDocType(*req.DocType) {
		return domain.HealthDocument{}, domain.ErrValidation("doc_type 仅支持 vaccine_book / lab_report / visit_record / other")
	}
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if n := utf8.RuneCountInString(t); n < 1 || n > 80 {
			return domain.HealthDocument{}, domain.ErrValidation("标题长度需在 1–80 字之间")
		}
		req.Title = &t
	}
	if req.Organization != nil || req.ClearOrganization {
		org, clear, err := normalizeOptionalText(req.Organization, 80, "医院/机构最多 80 字")
		if err != nil {
			return domain.HealthDocument{}, err
		}
		req.Organization = org
		req.ClearOrganization = req.ClearOrganization || clear
	}
	if req.Note != nil || req.ClearNote {
		note, clear, err := normalizeOptionalText(req.Note, 500, "备注最多 500 字")
		if err != nil {
			return domain.HealthDocument{}, err
		}
		req.Note = note
		req.ClearNote = req.ClearNote || clear
	}
	if req.DocumentDate != nil {
		if _, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*req.DocumentDate), domain.LoadLocation(domain.DefaultTimeZone)); err != nil {
			return domain.HealthDocument{}, domain.ErrValidation("document_date 须为 YYYY-MM-DD")
		}
	}
	if req.FileObjectIDs != nil {
		if err := s.validateFiles(ctx, p.FamilyID, documentID, *req.FileObjectIDs); err != nil {
			return domain.HealthDocument{}, err
		}
	}
	updated, err := s.healthRepo.Update(ctx, p.FamilyID, babyID, documentID, p.MemberID, req, expectedVersion)
	if err != nil {
		return domain.HealthDocument{}, err
	}
	s.resolveFileURLs(ctx, []domain.HealthDocument{updated})
	return updated, nil
}

func (s *HealthDocumentService) Delete(ctx context.Context, p domain.MemberPrincipal, babyID, documentID string) error {
	if p.Role == domain.MemberRoleViewer {
		return domain.ErrForbidden("只读观察者不能删除健康档案")
	}
	cur, err := s.healthRepo.GetByID(ctx, p.FamilyID, babyID, documentID)
	if err != nil {
		return err
	}
	if cur.IsDeleted {
		return domain.ErrNotFound("健康档案不存在")
	}
	if err := s.checkEditPermission(ctx, p, cur.CreatorID); err != nil {
		return err
	}
	return s.healthRepo.SoftDelete(ctx, p.FamilyID, babyID, documentID, p.MemberID)
}

func (s *HealthDocumentService) List(ctx context.Context, p domain.MemberPrincipal, babyID, docType, query string, limit int, cursor string) (domain.HealthDocumentListResponse, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.HealthDocumentListResponse{}, err
	}
	docs, next, err := s.healthRepo.List(ctx, p.FamilyID, babyID, docType, query, limit, cursor)
	if err != nil {
		return domain.HealthDocumentListResponse{}, err
	}
	s.resolveFileURLs(ctx, docs)
	return domain.HealthDocumentListResponse{Items: docs, NextCursor: next}, nil
}

func (s *HealthDocumentService) Sync(ctx context.Context, p domain.MemberPrincipal, babyID, sinceStr, sinceIDStr string, limit int) (domain.HealthDocumentSyncResponse, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.HealthDocumentSyncResponse{}, err
	}
	since := time.Unix(0, 0).UTC()
	if strings.TrimSpace(sinceStr) != "" {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(sinceStr))
		if err != nil {
			t, err = time.Parse(time.RFC3339, strings.TrimSpace(sinceStr))
			if err != nil {
				return domain.HealthDocumentSyncResponse{}, domain.ErrBadRequest("since 须为 RFC3339 时间")
			}
		}
		since = t.UTC()
	}
	sinceID := uuid.Nil.String()
	if strings.TrimSpace(sinceIDStr) != "" {
		if _, err := uuid.Parse(sinceIDStr); err != nil {
			return domain.HealthDocumentSyncResponse{}, domain.ErrBadRequest("since_id 须为合法 UUID")
		}
		sinceID = sinceIDStr
	}
	res, err := s.healthRepo.Sync(ctx, p.FamilyID, babyID, since, sinceID, limit)
	if err != nil {
		return res, err
	}
	s.resolveFileURLs(ctx, res.UpsertedDocuments)
	return res, nil
}

func (s *HealthDocumentService) ReportIndex(ctx context.Context, familyID, babyID, startDate, endDate string) ([]domain.HealthReportDocumentItem, error) {
	return s.healthRepo.ReportIndex(ctx, familyID, babyID, startDate, endDate)
}

func isHealthDocType(value string) bool {
	switch value {
	case "vaccine_book", "lab_report", "visit_record", "other":
		return true
	}
	return false
}
