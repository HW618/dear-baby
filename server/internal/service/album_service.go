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

type AlbumService struct {
	albumRepo  *repo.AlbumRepo
	careRepo   *repo.CareRepo
	familyRepo *repo.FamilyRepo
	storage    *repo.Storage
}

func NewAlbumService(albumRepo *repo.AlbumRepo, careRepo *repo.CareRepo, familyRepo *repo.FamilyRepo, storage *repo.Storage) *AlbumService {
	return &AlbumService{
		albumRepo:  albumRepo,
		careRepo:   careRepo,
		familyRepo: familyRepo,
		storage:    storage,
	}
}

func (s *AlbumService) resolveAlbumURL(ctx context.Context, it *domain.BabyAlbumItem) {
	if s.storage != nil && it.ObjectKey != "" && !it.IsDeleted {
		if u, err := s.storage.PresignGetObject(ctx, it.Bucket, it.ObjectKey, 0); err == nil {
			it.URL = u
		}
	}
}

func (s *AlbumService) RequestUploadURL(ctx context.Context, p domain.MemberPrincipal, babyID, contentType string, sizeBytes int64) (domain.ObjectUploadURLResponse, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.ObjectUploadURLResponse{}, domain.ErrForbidden("只读观察者不能上传宝贝相册")
	}
	if err := ensureStorageAvailable(s.storage); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	isImg := domain.IsAllowedImageMIME(contentType)
	isVid := domain.IsAllowedAlbumVideoMIME(contentType)
	if !isImg && !isVid {
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("相册仅支持 JPG / PNG / WebP 图片或 MP4 / MOV 视频")
	}
	maxMB, ttlMin := s.albumRepo.GetStorageLimits(ctx)
	maxBytes := int64(maxMB) * 1024 * 1024
	if isVid && int64(domain.MaxAlbumVideoBytes) > maxBytes {
		maxBytes = domain.MaxAlbumVideoBytes
	}
	if sizeBytes < 1 || sizeBytes > maxBytes {
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation(fmt.Sprintf("文件大小须在 1B–%dMB 之间", maxBytes/(1024*1024)))
	}

	objectKey := buildMediaObjectKey(p.FamilyID, babyID, "album", contentType)
	ttl := resolvePresignedTTL(s.storage, ttlMin)
	uploadURL, err := s.storage.PresignPutObject(ctx, objectKey, contentType, sizeBytes, ttl)
	if err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	objID, err := s.albumRepo.CreateStorageObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), objectKey, domain.StoragePurposeBabyAlbum, contentType, sizeBytes, "baby_album_item", nil)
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

func (s *AlbumService) CreateAlbumItem(ctx context.Context, p domain.MemberPrincipal, babyID string, req domain.CreateAlbumItemRequest) (domain.BabyAlbumItem, bool, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.BabyAlbumItem{}, false, domain.ErrForbidden("只读观察者不能发布宝贝相册")
	}
	if _, err := uuid.Parse(req.ID); err != nil {
		return domain.BabyAlbumItem{}, false, domain.ErrValidation("id 须为合法 UUID")
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.BabyAlbumItem{}, false, err
	}
	existing, conflict, err := s.albumRepo.CheckAlbumConflictOrReplay(ctx, p.FamilyID, babyID, req.ID)
	if err != nil {
		return domain.BabyAlbumItem{}, false, err
	}
	if conflict {
		return domain.BabyAlbumItem{}, false, domain.ErrConflict(domain.ErrCodeRecordIDConflict, "相册条目 ID 冲突")
	}
	if existing != nil {
		s.resolveAlbumURL(ctx, existing)
		return *existing, true, nil
	}

	if req.MediaType != "image" && req.MediaType != "video" {
		return domain.BabyAlbumItem{}, false, domain.ErrValidation("media_type 仅支持 image 或 video")
	}
	if req.TakenAt.IsZero() {
		return domain.BabyAlbumItem{}, false, domain.ErrValidation("缺少 taken_at")
	}
	if req.Caption != nil && utf8.RuneCountInString(*req.Caption) > 200 {
		return domain.BabyAlbumItem{}, false, domain.ErrValidation("配文最多 200 字")
	}
	if len(req.Tags) > domain.MaxAlbumTags {
		return domain.BabyAlbumItem{}, false, domain.ErrValidation("每张照片/视频最多 5 个标签")
	}

	maxMB, _ := s.albumRepo.GetStorageLimits(ctx)
	maxBytes := int64(maxMB) * 1024 * 1024
	if req.MediaType == "video" && int64(domain.MaxAlbumVideoBytes) > maxBytes {
		maxBytes = domain.MaxAlbumVideoBytes
	}
	allowImg := req.MediaType == "image"
	allowVid := req.MediaType == "video"
	if err := validateOwnedActiveObjects(ctx, s.storage, s.albumRepo.GetStorageObjectByID, p.FamilyID, domain.StoragePurposeBabyAlbum, maxBytes, allowImg, allowVid, req.ID, []string{req.StorageObjectID}); err != nil {
		return domain.BabyAlbumItem{}, false, err
	}

	created, err := s.albumRepo.CreateAlbumItem(ctx, p.FamilyID, babyID, p.MemberID, req)
	if err != nil {
		return domain.BabyAlbumItem{}, false, err
	}
	s.resolveAlbumURL(ctx, &created)
	return created, false, nil
}

func (s *AlbumService) ListAlbumItems(ctx context.Context, p domain.MemberPrincipal, babyID string, favoriteOnly bool, tag, month string, limit int, cursor string) ([]domain.BabyAlbumItem, *string, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return nil, nil, err
	}
	items, nextCursor, err := s.albumRepo.ListAlbumItems(ctx, p.FamilyID, babyID, favoriteOnly, tag, month, limit, cursor)
	if err != nil {
		return nil, nil, err
	}
	for i := range items {
		s.resolveAlbumURL(ctx, &items[i])
	}
	return items, nextCursor, nil
}

func (s *AlbumService) checkAlbumEditPermission(ctx context.Context, p domain.MemberPrincipal, uploaderID string) error {
	if isFamilyAdminRole(p.Role) || uploaderID == p.MemberID {
		return nil
	}
	fam, err := s.familyRepo.GetFamilyDetail(ctx, p.FamilyID, p.MemberID, time.Now().UTC())
	if err != nil {
		return err
	}
	if fam.Family.AllowMutualEdit {
		return nil
	}
	return domain.ErrForbidden("当前家庭协同设置仅允许编辑或删除自己上传的相册条目")
}

func (s *AlbumService) UpdateAlbumItem(ctx context.Context, p domain.MemberPrincipal, babyID, itemID string, req domain.UpdateAlbumItemRequest, expectedVersion *int64) (domain.BabyAlbumItem, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.BabyAlbumItem{}, domain.ErrForbidden("只读观察者不能修改宝贝相册")
	}
	cur, err := s.albumRepo.GetAlbumItemByID(ctx, p.FamilyID, babyID, itemID)
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	if cur.IsDeleted {
		return domain.BabyAlbumItem{}, domain.ErrNotFound("相册条目不存在")
	}
	if err := s.checkAlbumEditPermission(ctx, p, cur.UploaderID); err != nil {
		return domain.BabyAlbumItem{}, err
	}
	if req.Caption != nil && utf8.RuneCountInString(*req.Caption) > 200 {
		return domain.BabyAlbumItem{}, domain.ErrValidation("配文最多 200 字")
	}
	if req.Tags != nil && len(*req.Tags) > domain.MaxAlbumTags {
		return domain.BabyAlbumItem{}, domain.ErrValidation("每张照片/视频最多 5 个标签")
	}

	updated, err := s.albumRepo.UpdateAlbumItem(ctx, p.FamilyID, babyID, itemID, p.MemberID, req.TakenAt, req.Caption, req.Tags, req.IsFavorite, expectedVersion)
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	s.resolveAlbumURL(ctx, &updated)
	return updated, nil
}

func (s *AlbumService) DeleteAlbumItem(ctx context.Context, p domain.MemberPrincipal, babyID, itemID string) error {
	if p.Role == domain.MemberRoleViewer {
		return domain.ErrForbidden("只读观察者不能删除宝贝相册")
	}
	cur, err := s.albumRepo.GetAlbumItemByID(ctx, p.FamilyID, babyID, itemID)
	if err != nil {
		return err
	}
	if cur.IsDeleted {
		return domain.ErrNotFound("相册条目不存在")
	}
	if err := s.checkAlbumEditPermission(ctx, p, cur.UploaderID); err != nil {
		return err
	}
	return s.albumRepo.SoftDeleteAlbumItem(ctx, p.FamilyID, babyID, itemID, p.MemberID)
}

func (s *AlbumService) SyncAlbumItems(ctx context.Context, p domain.MemberPrincipal, babyID, sinceStr, sinceIDStr string, limit int) (domain.AlbumSyncResponse, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.AlbumSyncResponse{}, err
	}
	since := time.Unix(0, 0).UTC()
	if strings.TrimSpace(sinceStr) != "" {
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(sinceStr))
		if err != nil {
			t, err = time.Parse(time.RFC3339, strings.TrimSpace(sinceStr))
			if err != nil {
				return domain.AlbumSyncResponse{}, domain.ErrBadRequest("since 须为 RFC3339 时间")
			}
		}
		since = t.UTC()
	}
	sinceID := uuid.Nil.String()
	if strings.TrimSpace(sinceIDStr) != "" {
		if _, err := uuid.Parse(sinceIDStr); err != nil {
			return domain.AlbumSyncResponse{}, domain.ErrBadRequest("since_id 须为合法 UUID")
		}
		sinceID = sinceIDStr
	}

	res, err := s.albumRepo.SyncAlbumItems(ctx, p.FamilyID, babyID, since, sinceID, limit)
	if err != nil {
		return res, err
	}
	for i := range res.UpsertedItems {
		s.resolveAlbumURL(ctx, &res.UpsertedItems[i])
	}
	return res, nil
}
