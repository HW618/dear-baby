package service

import (
	"context"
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
	storage    repo.ObjectStore
}

func NewAlbumService(albumRepo *repo.AlbumRepo, careRepo *repo.CareRepo, familyRepo *repo.FamilyRepo, storage repo.ObjectStore) *AlbumService {
	return &AlbumService{
		albumRepo:  albumRepo,
		careRepo:   careRepo,
		familyRepo: familyRepo,
		storage:    storage,
	}
}

func (s *AlbumService) resolveAlbumURL(ctx context.Context, it *domain.BabyAlbumItem) {
	if !it.IsDeleted {
		it.URL = MediaURL(it.StorageObjectID)
		it.ThumbStatus = NormalizeThumbStatus(it.ThumbStatus)
		it.ThumbURL = ThumbURLFor(it.ThumbStatus, it.StorageObjectID)
		EnqueueThumbnailForStatus(it.ThumbStatus, it.StorageObjectID)
	} else {
		it.ThumbStatus = domain.ThumbStatusNone
		it.ThumbURL = nil
	}
}

// ResolveMediaURLs issues short-lived presigned GET URLs for diary and album media in the
// caller's family. Invalid, deleted, foreign, or wrong-purpose object IDs are omitted.
func (s *AlbumService) ResolveMediaURLs(ctx context.Context, p domain.MemberPrincipal, babyID string, objectIDs []string) (domain.BatchMediaURLsResponse, error) {
	resp := domain.BatchMediaURLsResponse{Items: []domain.BatchMediaURLItem{}}
	if err := ensureStorageAvailable(s.storage); err != nil {
		return resp, err
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return resp, err
	}
	seen := make(map[string]struct{}, len(objectIDs))
	ids := make([]string, 0, len(objectIDs))
	for _, raw := range objectIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, err := uuid.Parse(id); err != nil {
			// Invalid IDs are omitted (not rejected) so one stale cached ID
			// never fails a whole batch refresh, matching the endpoint contract.
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return resp, domain.ErrValidation("storage_object_ids 不能为空")
	}
	if len(ids) > 100 {
		return resp, domain.ErrValidation("storage_object_ids 最多 100 个")
	}
	metas, err := s.albumRepo.GetStorageObjectMetas(ctx, p.FamilyID, ids)
	if err != nil {
		return resp, err
	}
	ttl := resolvePresignedTTL(s.storage, 0)
	for _, id := range ids {
		meta, ok := metas[id]
		if !ok {
			continue
		}
		if meta.Status != "active" {
			continue
		}
		if meta.Purpose != domain.StoragePurposeDiaryPhoto && meta.Purpose != domain.StoragePurposeBabyAlbum {
			continue
		}
		if meta.Bucket == "" || meta.ObjectKey == "" {
			continue
		}
		url := MediaURL(id)
		if url == "" {
			continue
		}
		thumbStatus := NormalizeThumbStatus(meta.ThumbStatus)
		EnqueueThumbnailForStatus(thumbStatus, id)
		resp.Items = append(resp.Items, domain.BatchMediaURLItem{
			StorageObjectID:  id,
			URL:              url,
			ThumbURL:         ThumbURLFor(thumbStatus, id),
			ThumbStatus:      thumbStatus,
			ExpiresInSeconds: MediaURLTTLSeconds(),
		})
		_ = ttl
	}
	return resp, nil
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
	_, ttlMin := s.albumRepo.GetStorageLimits(ctx)
	if sizeBytes < 1 || sizeBytes > domain.MaxMediaObjectBytes {
		if sizeBytes > domain.MaxMediaObjectBytes {
			return domain.ObjectUploadURLResponse{}, domain.ErrPayloadTooLarge("文件大小不能超过 50MB")
		}
		return domain.ObjectUploadURLResponse{}, domain.ErrValidation("文件大小不能为空")
	}

	objectKey := buildMediaObjectKey(p.FamilyID, babyID, "album", contentType)
	ttl := resolvePresignedTTL(s.storage, ttlMin)
	uploadURL, err := presignUploadURL(ctx, s.storage, objectKey, contentType, sizeBytes, ttl)
	if err != nil {
		return domain.ObjectUploadURLResponse{}, err
	}
	objID, err := s.albumRepo.CreateStorageObject(ctx, p.FamilyID, p.MemberID, s.storage.Bucket(), s.storage.Backend(), objectKey, domain.StoragePurposeBabyAlbum, contentType, sizeBytes, "baby_album_item", nil)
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

func normalizeAlbumField(value *string, max int, label string) (*string, bool, error) {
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
	title, _, err := normalizeAlbumField(req.Title, 40, "标题最多 40 字")
	if err != nil {
		return domain.BabyAlbumItem{}, false, err
	}
	description, _, err := normalizeAlbumField(req.Description, 500, "说明最多 500 字")
	if err != nil {
		return domain.BabyAlbumItem{}, false, err
	}
	message, _, err := normalizeAlbumField(req.Message, 200, "写给宝宝的话最多 200 字")
	if err != nil {
		return domain.BabyAlbumItem{}, false, err
	}
	req.Title, req.Description, req.Message = title, description, message
	if len(req.Tags) > domain.MaxAlbumTags {
		return domain.BabyAlbumItem{}, false, domain.ErrValidation("每张照片/视频最多 5 个标签")
	}
	if err := normalizeAlbumMetadata(&req); err != nil {
		return domain.BabyAlbumItem{}, false, err
	}

	allowImg := req.MediaType == "image"
	allowVid := req.MediaType == "video"
	if _, _, err := validateOwnedActiveObjects(ctx, s.storage, s.albumRepo.GetStorageObjectsByIDs, p.FamilyID, domain.StoragePurposeBabyAlbum, domain.MaxMediaObjectBytes, allowImg, allowVid, req.ID, []string{req.StorageObjectID}); err != nil {
		return domain.BabyAlbumItem{}, false, err
	}

	if hash, hashErr := s.albumRepo.GetStorageObjectContentHash(ctx, req.StorageObjectID); hashErr == nil && hash != "" {
		req.ContentHash = &hash
		if existingID, found, findErr := s.albumRepo.FindAlbumByContentHash(ctx, p.FamilyID, babyID, hash); findErr == nil && found {
			existing, getErr := s.albumRepo.GetAlbumItemByID(ctx, p.FamilyID, babyID, existingID)
			if getErr != nil {
				return domain.BabyAlbumItem{}, false, getErr
			}
			s.albumRepo.MarkStorageObjectOrphan(ctx, p.FamilyID, req.StorageObjectID)
			s.resolveAlbumURL(ctx, &existing)
			return existing, true, nil
		}
	}

	created, err := s.albumRepo.CreateAlbumItem(ctx, p.FamilyID, babyID, p.MemberID, req)
	if err != nil {
		if constraint, ok := repo.IsUniqueViolation(err); ok && constraint == "uq_baby_album_dedup" {
			if req.ContentHash != nil {
				if existingID, found, findErr := s.albumRepo.FindAlbumByContentHash(ctx, p.FamilyID, babyID, *req.ContentHash); findErr == nil && found {
					existing, getErr := s.albumRepo.GetAlbumItemByID(ctx, p.FamilyID, babyID, existingID)
					if getErr == nil {
						s.albumRepo.MarkStorageObjectOrphan(ctx, p.FamilyID, req.StorageObjectID)
						s.resolveAlbumURL(ctx, &existing)
						return existing, true, nil
					}
				}
			}
		}
		return domain.BabyAlbumItem{}, false, err
	}
	s.resolveAlbumURL(ctx, &created)
	return created, false, nil
}

// normalizeAlbumMetadata validates capture offset, GPS pairs and source enums.
func normalizeAlbumMetadata(req *domain.CreateAlbumItemRequest) error {
	if req.TakenOffsetMinutes != nil && (*req.TakenOffsetMinutes < -720 || *req.TakenOffsetMinutes > 840) {
		return domain.ErrValidation("拍摄时区偏移需在 -720..840 分钟之间")
	}
	if (req.TakenLatitude == nil) != (req.TakenLongitude == nil) {
		return domain.ErrValidation("经纬度必须成对传入")
	}
	if req.TakenLatitude != nil {
		if *req.TakenLatitude < -90 || *req.TakenLatitude > 90 || *req.TakenLongitude < -180 || *req.TakenLongitude > 180 {
			return domain.ErrValidation("经纬度超出范围")
		}
	}
	if req.LocationCity != nil && utf8.RuneCountInString(*req.LocationCity) > 40 {
		return domain.ErrValidation("城市最多 40 字")
	}
	if req.LocationDistrict != nil && utf8.RuneCountInString(*req.LocationDistrict) > 40 {
		return domain.ErrValidation("区县最多 40 字")
	}
	switch req.LocationSource {
	case "", "exif_gps", "offline_geo", "manual", "none":
		if req.LocationSource == "" {
			req.LocationSource = "none"
		}
	default:
		return domain.ErrValidation("location_source 不合法")
	}
	switch req.MetadataSource {
	case "", "exif", "file", "manual", "none":
		if req.MetadataSource == "" {
			req.MetadataSource = "none"
		}
	default:
		return domain.ErrValidation("metadata_source 不合法")
	}
	return nil
}

func (s *AlbumService) ListAlbumItems(ctx context.Context, p domain.MemberPrincipal, babyID string, favoriteOnly bool, tag, month, tz string, limit int, cursor string) ([]domain.BabyAlbumItem, *string, error) {
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return nil, nil, err
	}
	items, nextCursor, err := s.albumRepo.ListAlbumItems(ctx, p.FamilyID, babyID, favoriteOnly, tag, month, tz, limit, cursor)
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
	title, clearTitle, err := normalizeAlbumField(req.Title, 40, "标题最多 40 字")
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	description, clearDescription, err := normalizeAlbumField(req.Description, 500, "说明最多 500 字")
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	message, clearMessage, err := normalizeAlbumField(req.Message, 200, "写给宝宝的话最多 200 字")
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	if req.ClearTitle {
		title, clearTitle = nil, true
	}
	if req.ClearDescription {
		description, clearDescription = nil, true
	}
	if req.ClearMessage {
		message, clearMessage = nil, true
	}
	offset := req.TakenOffsetMinutes
	if req.ClearTakenOffset {
		offset = nil
	} else if offset != nil && (*offset < -720 || *offset > 840) {
		return domain.BabyAlbumItem{}, domain.ErrValidation("拍摄时区偏移需在 -720..840 分钟之间")
	}
	city, clearCity, err := normalizeAlbumField(req.LocationCity, 40, "城市最多 40 字")
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	district, clearDistrict, err := normalizeAlbumField(req.LocationDistrict, 40, "区县最多 40 字")
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	if req.ClearLocationCity {
		city, clearCity = nil, true
	}
	if req.ClearLocationDistrict {
		district, clearDistrict = nil, true
	}
	if req.LocationSource != "" {
		switch req.LocationSource {
		case "exif_gps", "offline_geo", "manual", "none":
		default:
			return domain.BabyAlbumItem{}, domain.ErrValidation("location_source 不合法")
		}
	}
	if req.MetadataSource != "" {
		switch req.MetadataSource {
		case "exif", "file", "manual", "none":
		default:
			return domain.BabyAlbumItem{}, domain.ErrValidation("metadata_source 不合法")
		}
	}

	req.Title, req.ClearTitle = title, clearTitle
	req.Description, req.ClearDescription = description, clearDescription
	req.Message, req.ClearMessage = message, clearMessage
	req.TakenOffsetMinutes = offset
	req.LocationCity, req.ClearLocationCity = city, clearCity
	req.LocationDistrict, req.ClearLocationDistrict = district, clearDistrict

	updated, err := s.albumRepo.UpdateAlbumItem(ctx, p.FamilyID, babyID, itemID, p.MemberID, req, expectedVersion)
	if err != nil {
		return domain.BabyAlbumItem{}, err
	}
	s.resolveAlbumURL(ctx, &updated)
	return updated, nil
}

func (s *AlbumService) BatchDeleteAlbumItems(ctx context.Context, p domain.MemberPrincipal, babyID string, itemIDs []string) (domain.BatchDeleteAlbumItemsResponse, error) {
	if p.Role == domain.MemberRoleViewer {
		return domain.BatchDeleteAlbumItemsResponse{}, domain.ErrForbidden("只读观察者不能删除宝贝相册")
	}
	if err := s.careRepo.VerifyBabyInFamily(ctx, p.FamilyID, babyID); err != nil {
		return domain.BatchDeleteAlbumItemsResponse{}, err
	}
	if len(itemIDs) < 1 || len(itemIDs) > 50 {
		return domain.BatchDeleteAlbumItemsResponse{}, domain.ErrValidation("item_ids 须为 1–50 个 UUID")
	}
	unique := make([]string, 0, len(itemIDs))
	seen := make(map[string]struct{}, len(itemIDs))
	for _, id := range itemIDs {
		if _, err := uuid.Parse(id); err != nil {
			return domain.BatchDeleteAlbumItemsResponse{}, domain.ErrValidation("item_ids 须为合法 UUID")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	metas, err := s.albumRepo.GetAlbumItemMetas(ctx, p.FamilyID, babyID, unique)
	if err != nil {
		return domain.BatchDeleteAlbumItemsResponse{}, err
	}
	var allowMutualEdit *bool
	for _, id := range unique {
		meta, ok := metas[id]
		if !ok || meta.IsDeleted {
			continue
		}
		if isFamilyAdminRole(p.Role) || meta.UploaderID == p.MemberID {
			continue
		}
		if allowMutualEdit == nil {
			fam, err := s.familyRepo.GetFamilyDetail(ctx, p.FamilyID, p.MemberID, time.Now().UTC())
			if err != nil {
				return domain.BatchDeleteAlbumItemsResponse{}, err
			}
			allow := fam.Family.AllowMutualEdit
			allowMutualEdit = &allow
		}
		if !*allowMutualEdit {
			return domain.BatchDeleteAlbumItemsResponse{}, domain.ErrForbidden("当前家庭协同设置仅允许编辑或删除自己上传的相册条目")
		}
	}
	deleted, err := s.albumRepo.BatchSoftDeleteAlbumItems(ctx, p.FamilyID, babyID, unique, p.MemberID)
	if err != nil {
		return domain.BatchDeleteAlbumItemsResponse{}, err
	}
	if deleted == nil {
		deleted = []string{}
	}
	return domain.BatchDeleteAlbumItemsResponse{
		DeletedCount: len(deleted),
		DeletedIDs:   deleted,
		Message:      "已删除所选相册条目",
	}, nil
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
