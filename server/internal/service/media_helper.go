package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

// mediaStatConcurrency bounds parallel object-storage HEAD requests so one
// request with many attachments does not open an unbounded number of sockets.
const mediaStatConcurrency = 8

type mediaStatTarget struct {
	Index     int
	Bucket    string
	ObjectKey string
}

type mediaStatResult struct {
	Size        int64
	ContentType string
	Err         error
}

// statMediaObjectsConcurrently HEADs every target in parallel and returns the
// results keyed by target index so callers can keep deterministic error order.
func statMediaObjectsConcurrently(ctx context.Context, storage repo.ObjectStore, targets []mediaStatTarget) map[int]mediaStatResult {
	results := make(map[int]mediaStatResult, len(targets))
	if storage == nil || len(targets) == 0 {
		return results
	}
	sem := make(chan struct{}, mediaStatConcurrency)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, target := range targets {
		wg.Add(1)
		go func(target mediaStatTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			info, err := storage.StatObject(ctx, target.Bucket, target.ObjectKey)
			mu.Lock()
			results[target.Index] = mediaStatResult{Size: info.Size, ContentType: info.ContentType, Err: err}
			mu.Unlock()
		}(target)
	}
	wg.Wait()
	return results
}

func ensureStorageAvailable(storage repo.ObjectStore) error {
	if storage == nil {
		return domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "对象存储服务尚未配置")
	}
	return nil
}

func resolvePresignedTTL(storage repo.ObjectStore, ttlMin int) time.Duration {
	ttl := time.Duration(ttlMin) * time.Minute
	if ttl <= 0 && storage != nil {
		ttl = time.Duration(storage.SignedTTLSeconds()) * time.Second
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	return ttl
}

// presignUploadURL wraps PresignPutObject so a local backend reports the V1.3
// contract instead of a leaked driver error: direct signed uploads are
// abolished and clients must use TUS.
func presignUploadURL(ctx context.Context, storage repo.ObjectStore, objectKey, contentType string, sizeBytes int64, ttl time.Duration) (string, error) {
	uploadURL, err := storage.PresignPutObject(ctx, objectKey, contentType, sizeBytes, ttl)
	if err != nil {
		if errors.Is(err, repo.ErrPresignUnsupported) {
			return "", domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable,
				"当前对象存储后端不支持直传签名，请使用 /api/v1/uploads TUS 上传")
		}
		return "", err
	}
	return uploadURL, nil
}

func resolveMediaAttachmentURLs(ctx context.Context, storage repo.ObjectStore, attachments []domain.MediaAttachment) {
	if storage == nil {
		return
	}
	for i := range attachments {
		if attachments[i].StorageObjectID != "" {
			attachments[i].URL = MediaURL(attachments[i].StorageObjectID)
			attachments[i].ThumbStatus = NormalizeThumbStatus(attachments[i].ThumbStatus)
			attachments[i].ThumbURL = ThumbURLFor(attachments[i].ThumbStatus, attachments[i].StorageObjectID)
			EnqueueThumbnailForStatus(attachments[i].ThumbStatus, attachments[i].StorageObjectID)
		} else {
			attachments[i].ThumbStatus = NormalizeThumbStatus(attachments[i].ThumbStatus)
		}
	}
}

// removeObjectWithThumbnail deletes an original object together with its
// derived thumbnail. The derived key is deterministic ({object_key}.thumb.jpg);
// when the recorded thumb_object_key is known it is used instead. Missing
// objects are not errors.
func removeObjectWithThumbnail(ctx context.Context, storage repo.ObjectStore, bucket, objectKey string, thumbObjectKey *string) {
	if storage == nil {
		return
	}
	_ = storage.RemoveObject(ctx, bucket, objectKey)
	thumbKey := objectKey + ".thumb.jpg"
	if thumbObjectKey != nil && strings.TrimSpace(*thumbObjectKey) != "" {
		thumbKey = *thumbObjectKey
	}
	if thumbKey != "" && thumbKey != objectKey {
		_ = storage.RemoveObject(ctx, bucket, thumbKey)
	}
}

func isAllowedMediaMIME(ct string, allowImage, allowVideo bool) bool {
	return (allowImage && domain.IsAllowedImageMIME(ct)) || (allowVideo && domain.IsAllowedAlbumVideoMIME(ct))
}

func buildMediaObjectKey(familyID, babyID, scope, contentType string) string {
	ext := mimeExt(contentType)
	if ext == "bin" {
		switch contentType {
		case "video/mp4":
			ext = "mp4"
		case "video/quicktime":
			ext = "mov"
		}
	}
	return fmt.Sprintf("families/%s/babies/%s/%s-%s.%s", familyID, babyID, scope, uuid.NewString(), ext)
}

func validateOwnedActiveObjects(
	ctx context.Context,
	storage repo.ObjectStore,
	lookup func(context.Context, []string) (map[string]repo.StorageObjectMeta, error),
	familyID, expectedPurpose string,
	maxBytes int64,
	allowImage, allowVideo bool,
	currentEntityID string,
	objectIDs []string,
) (imageCount, videoCount int, err error) {
	if len(objectIDs) == 0 {
		return 0, 0, nil
	}
	seen := make(map[string]struct{}, len(objectIDs))
	for _, id := range objectIDs {
		if _, err := uuid.Parse(id); err != nil {
			return 0, 0, domain.ErrValidation("附件对象 ID 须为合法 UUID")
		}
		if _, dup := seen[id]; dup {
			return 0, 0, domain.ErrValidation("附件对象 ID 不能重复")
		}
		seen[id] = struct{}{}
	}

	metas, err := lookup(ctx, objectIDs)
	if err != nil {
		return 0, 0, err
	}

	var stats map[int]mediaStatResult
	if storage != nil {
		targets := make([]mediaStatTarget, 0, len(objectIDs))
		for i, id := range objectIDs {
			meta, ok := metas[id]
			if !ok || meta.FamilyID != familyID || meta.Purpose != expectedPurpose || meta.Status != domain.StorageStatusActive {
				continue
			}
			if meta.RefEntityID != nil && *meta.RefEntityID != "" && *meta.RefEntityID != currentEntityID {
				continue
			}
			targets = append(targets, mediaStatTarget{Index: i, Bucket: meta.Bucket, ObjectKey: meta.ObjectKey})
		}
		stats = statMediaObjectsConcurrently(ctx, storage, targets)
	}

	for i, id := range objectIDs {
		meta, ok := metas[id]
		if !ok {
			return 0, 0, domain.ErrUnprocessable("文件对象元数据不存在")
		}
		if meta.FamilyID != familyID {
			return 0, 0, domain.ErrForbidden("无权绑定其他家庭的存储对象")
		}
		if meta.Purpose != expectedPurpose || meta.Status != domain.StorageStatusActive {
			return 0, 0, domain.ErrUnprocessable("存储对象用途或状态不符合要求")
		}
		if meta.RefEntityID != nil && *meta.RefEntityID != "" && *meta.RefEntityID != currentEntityID {
			return 0, 0, domain.ErrConflict(domain.ErrCodeConflict, "该存储对象已被其他记录占用，请重新上传")
		}
		metaCT := strings.TrimSpace(strings.Split(meta.ContentType, ";")[0])
		if metaCT != "" && !isAllowedMediaMIME(metaCT, allowImage, allowVideo) {
			return 0, 0, domain.ErrValidation("文件 MIME 类型与目标媒体类型不匹配")
		}
		verifiedCT := ""
		if storage != nil {
			stat := stats[i]
			if stat.Err != nil {
				slog.Warn("storage stat media object failed", "bucket", meta.Bucket, "object_key", meta.ObjectKey, "err", stat.Err)
				return 0, 0, domain.ErrUnprocessable("文件尚未上传至对象存储或已失效")
			}
			if stat.Size < 1 || stat.Size > maxBytes {
				removeObjectWithThumbnail(ctx, storage, meta.Bucket, meta.ObjectKey, nil)
				return 0, 0, domain.ErrValidation("上传文件大小超出限制")
			}
			if meta.SizeBytes > 0 && stat.Size != meta.SizeBytes {
				removeObjectWithThumbnail(ctx, storage, meta.Bucket, meta.ObjectKey, nil)
				return 0, 0, domain.ErrValidation("上传文件大小与申请声明不一致")
			}
			verifiedCT = strings.TrimSpace(strings.Split(stat.ContentType, ";")[0])
			if verifiedCT != "" && !isAllowedMediaMIME(verifiedCT, allowImage, allowVideo) {
				removeObjectWithThumbnail(ctx, storage, meta.Bucket, meta.ObjectKey, nil)
				return 0, 0, domain.ErrValidation("上传文件格式不支持或与媒体类型不匹配")
			}
		}
		ct := verifiedCT
		if ct == "" {
			ct = metaCT
		}
		if strings.HasPrefix(ct, "video/") {
			videoCount++
		} else {
			imageCount++
		}
	}
	return imageCount, videoCount, nil
}
