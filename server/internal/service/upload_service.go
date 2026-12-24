package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

const (
	uploadTTL       = 24 * time.Hour
	uploadChunkSize = 4 << 20
)

// UploadService implements the TUS-style resumable upload subset and the
// short-lived signed media proxy.
type UploadService struct {
	cfg     config.Config
	uploads *repo.UploadRepo
	babies  *repo.BabyRepo
	album   *repo.AlbumRepo
	auth    *repo.AuthRepo
	storage repo.ObjectStore
	thumbs  *ThumbnailService
	signer  *MediaURLSigner
	now     func() time.Time
}

func NewUploadService(cfg config.Config, uploads *repo.UploadRepo, babies *repo.BabyRepo, album *repo.AlbumRepo, auth *repo.AuthRepo, storage repo.ObjectStore, thumbs *ThumbnailService) *UploadService {
	return &UploadService{cfg: cfg, uploads: uploads, babies: babies, album: album, auth: auth, storage: storage, thumbs: thumbs, signer: NewMediaURLSigner(cfg), now: time.Now}
}

// UploadSessionCreateRequest is the JSON body for both create endpoints.
type UploadSessionCreateRequest struct {
	Purpose     string  `json:"purpose"`
	Filename    string  `json:"filename"`
	ContentType string  `json:"content_type"`
	SizeBytes   int64   `json:"size_bytes"`
	SHA256      *string `json:"sha256"`
}

// UploadSessionCreated is returned when a session is created.
type UploadSessionCreated struct {
	AlreadyExists  bool      `json:"already_exists"`
	UploadID       string    `json:"upload_id"`
	UploadURL      string    `json:"upload_url"`
	UploadToken    string    `json:"upload_token"`
	OffsetBytes    int64     `json:"offset_bytes"`
	SizeBytes      int64     `json:"size_bytes"`
	ChunkSizeBytes int64     `json:"chunk_size_bytes"`
	ExpiresAt      time.Time `json:"expires_at"`
}

// UploadSessionDeduplicated is returned for an album sha256 hit.
type UploadSessionDeduplicated struct {
	AlreadyExists     bool                 `json:"already_exists"`
	ExistingAlbumItem domain.BabyAlbumItem `json:"existing_album_item"`
	UploadID          *string              `json:"upload_id"`
	UploadURL         *string              `json:"upload_url"`
	UploadToken       *string              `json:"upload_token"`
}

// UploadCompleteResponse mirrors components.schemas.UploadCompleteResponse.
type UploadCompleteResponse struct {
	StorageObjectID string  `json:"storage_object_id"`
	Purpose         string  `json:"purpose,omitempty"`
	ContentType     string  `json:"content_type"`
	SizeBytes       int64   `json:"size_bytes"`
	SHA256          string  `json:"sha256"`
	URL             string  `json:"url,omitempty"`
	ThumbURL        *string `json:"thumb_url"`
	ThumbStatus     string  `json:"thumb_status"`
}

// UploadSessionInfo is the HEAD response metadata.
type UploadSessionInfo struct {
	OffsetBytes int64
	SizeBytes   int64
	Status      string
	ExpiresAt   time.Time
}

type purposeRule struct {
	allowImage  bool
	allowVideo  bool
	allowPDF    bool
	maxBytes    int64
	adminOnly   bool
	memberScope bool
}

var purposeRules = map[string]purposeRule{
	domain.StoragePurposeBabyAvatar:         {allowImage: true, maxBytes: 5 << 20, adminOnly: true},
	domain.StoragePurposeDiaperPhoto:        {allowImage: true, maxBytes: 1 << 20},
	domain.StoragePurposeHealthPhoto:        {allowImage: true, maxBytes: 1 << 20},
	domain.StoragePurposeDiaryPhoto:         {allowImage: true, allowVideo: true, maxBytes: 50 << 20},
	domain.StoragePurposeBabyAlbum:          {allowImage: true, allowVideo: true, maxBytes: 50 << 20},
	domain.StoragePurposeHealthDocument:     {allowImage: true, allowPDF: true, maxBytes: 20 << 20},
	domain.StoragePurposeFeedbackScreenshot: {allowImage: true, maxBytes: 5 << 20, memberScope: true},
}

// CreateBabySession creates a baby-scoped upload, or returns an existing album
// item when the sha256 pre-check hits.
func (s *UploadService) CreateBabySession(ctx context.Context, p domain.MemberPrincipal, babyID string, req UploadSessionCreateRequest) (*UploadSessionCreated, *UploadSessionDeduplicated, error) {
	rule, ok := purposeRules[req.Purpose]
	if !ok || rule.memberScope {
		return nil, nil, domain.ErrValidation("上传用途不合法")
	}
	if err := validateUploadRequest(rule, req); err != nil {
		return nil, nil, err
	}
	if rule.adminOnly && !isFamilyAdmin(p.Role) {
		return nil, nil, domain.ErrForbidden("仅家庭管理员可上传头像")
	}
	if _, err := s.babies.GetBaby(ctx, p.FamilyID, babyID, s.now()); err != nil {
		return nil, nil, err
	}
	if req.Purpose == domain.StoragePurposeBabyAlbum && req.SHA256 != nil && strings.TrimSpace(*req.SHA256) != "" {
		itemID, found, err := s.uploads.FindAlbumDedup(ctx, p.FamilyID, babyID, strings.ToLower(strings.TrimSpace(*req.SHA256)))
		if err != nil {
			return nil, nil, err
		}
		if found {
			item, err := s.album.GetAlbumItemByID(ctx, p.FamilyID, babyID, itemID)
			if err != nil {
				return nil, nil, err
			}
			item.URL = s.signer.URL(item.StorageObjectID)
			item.ThumbStatus = NormalizeThumbStatus(item.ThumbStatus)
			if item.ThumbStatus == domain.ThumbStatusReady {
				u := s.signer.URLWithVariant(item.StorageObjectID, "thumb")
				item.ThumbURL = &u
			} else {
				item.ThumbURL = nil
				if item.ThumbStatus == domain.ThumbStatusNone || item.ThumbStatus == domain.ThumbStatusFailed {
					s.EnqueueThumbnail(item.StorageObjectID)
				}
			}
			return nil, &UploadSessionDeduplicated{AlreadyExists: true, ExistingAlbumItem: item}, nil
		}
	}
	created, err := s.createSession(ctx, p, &babyID, req)
	return created, nil, err
}

// CreateMemberSession creates a member-scoped upload (feedback screenshots).
func (s *UploadService) CreateMemberSession(ctx context.Context, p domain.MemberPrincipal, req UploadSessionCreateRequest) (*UploadSessionCreated, error) {
	rule, ok := purposeRules[req.Purpose]
	if !ok || !rule.memberScope {
		return nil, domain.ErrValidation("上传用途不合法")
	}
	if err := validateUploadRequest(rule, req); err != nil {
		return nil, err
	}
	return s.createSession(ctx, p, nil, req)
}

func (s *UploadService) createSession(ctx context.Context, p domain.MemberPrincipal, babyID *string, req UploadSessionCreateRequest) (*UploadSessionCreated, error) {
	token, err := randomUploadToken()
	if err != nil {
		return nil, domain.ErrInternal("生成上传令牌失败")
	}
	id := uuid.NewString()
	dataDir := strings.TrimSpace(s.cfg.DataDir)
	if dataDir == "" {
		dataDir = filepath.Join(os.TempDir(), "dear-baby")
	}
	stagingDir := filepath.Join(dataDir, "incoming")
	if err := os.MkdirAll(stagingDir, 0o700); err != nil {
		return nil, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "无法创建上传暂存目录")
	}
	stagingPath := filepath.Join(stagingDir, id+".part")
	if err := os.WriteFile(stagingPath, nil, 0o600); err != nil {
		return nil, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "无法创建上传暂存文件")
	}
	expires := s.now().UTC().Add(uploadTTL)
	session := repo.UploadSession{
		ID: id, FamilyID: p.FamilyID, BabyID: babyID, MemberID: p.MemberID,
		Purpose: req.Purpose, Filename: strings.TrimSpace(req.Filename),
		ContentType: strings.TrimSpace(req.ContentType), SizeBytes: req.SizeBytes,
		SHA256: normalizedHash(req.SHA256), UploadTokenHash: hashUploadToken(token),
		Status: "created", StagingPath: stagingPath, ExpiresAt: expires,
	}
	if err := s.uploads.CreateSession(ctx, session); err != nil {
		_ = os.Remove(stagingPath)
		return nil, err
	}
	return &UploadSessionCreated{
		AlreadyExists: false, UploadID: id, UploadURL: "/api/v1/uploads/" + id,
		UploadToken: token, OffsetBytes: 0, SizeBytes: req.SizeBytes,
		ChunkSizeBytes: uploadChunkSize, ExpiresAt: expires,
	}, nil
}

func validateUploadRequest(rule purposeRule, req UploadSessionCreateRequest) error {
	if strings.TrimSpace(req.Filename) == "" || len(req.Filename) > 255 {
		return domain.ErrValidation("文件名不能为空且不超过 255 字符")
	}
	if len(req.ContentType) < 3 || len(req.ContentType) > 100 {
		return domain.ErrValidation("Content-Type 不合法")
	}
	if req.SizeBytes < 1 || req.SizeBytes > 50<<20 {
		return domain.NewAppError(http.StatusRequestEntityTooLarge, domain.ErrCodeFileTooLarge, "文件大小超出限制",
			map[string]any{"max_bytes": rule.maxBytes, "purpose": req.Purpose})
	}
	maxBytes := rule.maxBytes
	if req.Purpose == domain.StoragePurposeHealthDocument && strings.EqualFold(req.ContentType, "application/pdf") {
		maxBytes = 20 << 20
	}
	if req.Purpose == domain.StoragePurposeHealthDocument && strings.HasPrefix(strings.ToLower(req.ContentType), "image/") {
		maxBytes = 5 << 20
	}
	if req.SizeBytes > maxBytes {
		return domain.NewAppError(http.StatusRequestEntityTooLarge, domain.ErrCodeFileTooLarge, "文件大小超出该用途限制",
			map[string]any{"max_bytes": maxBytes, "purpose": req.Purpose})
	}
	ct := strings.ToLower(strings.Split(req.ContentType, ";")[0])
	switch {
	case rule.allowImage && domain.IsAllowedImageMIME(ct):
	case rule.allowVideo && domain.IsAllowedAlbumVideoMIME(ct):
	case rule.allowPDF && ct == "application/pdf":
	default:
		return domain.NewAppError(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "不支持的文件类型")
	}
	return nil
}

func (s *UploadService) resolveSession(ctx context.Context, token, uploadID string) (repo.UploadSession, error) {
	if strings.TrimSpace(token) == "" {
		return repo.UploadSession{}, domain.NewAppError(http.StatusUnauthorized, domain.ErrCodeUploadSessionNotFound, "缺少 Upload-Token")
	}
	session, err := s.uploads.GetSessionByTokenHash(ctx, hashUploadToken(strings.TrimSpace(token)))
	if err != nil {
		return session, err
	}
	if session.ID != uploadID {
		return session, domain.NewAppError(http.StatusNotFound, domain.ErrCodeUploadSessionNotFound, "上传会话不存在")
	}
	// A completed session never expires: Complete must stay idempotently
	// replayable long after the 24h upload window has closed.
	if session.Status != "completed" && (session.Status == "expired" || s.now().UTC().After(session.ExpiresAt) || session.Status == "cancelled") {
		if session.Status != "cancelled" {
			_ = s.uploads.UpdateProgress(ctx, session.ID, session.OffsetBytes, "expired", session.ExpiresAt)
		}
		return session, domain.NewAppError(http.StatusGone, domain.ErrCodeUploadSessionExpired, "上传会话已过期",
			map[string]any{"expired_at": session.ExpiresAt.UTC().Format(time.RFC3339)})
	}
	tokenVer, active, famStatus, err := s.auth.GetMemberRuntimeStatus(ctx, session.FamilyID, session.MemberID)
	_ = tokenVer
	if err != nil {
		return session, err
	}
	if !active || famStatus == "disabled" {
		return session, domain.ErrForbidden("所属成员或家庭已停用")
	}
	return session, nil
}

// Head returns the current offset and status.
func (s *UploadService) Head(ctx context.Context, token, uploadID string) (UploadSessionInfo, error) {
	session, err := s.resolveSession(ctx, token, uploadID)
	if err != nil {
		return UploadSessionInfo{}, err
	}
	return UploadSessionInfo{OffsetBytes: session.OffsetBytes, SizeBytes: session.SizeBytes, Status: session.Status, ExpiresAt: session.ExpiresAt}, nil
}

// AppendChunk appends one TUS PATCH chunk.
func (s *UploadService) AppendChunk(ctx context.Context, token, uploadID string, offset int64, body io.Reader, length int64) (int64, error) {
	session, err := s.resolveSession(ctx, token, uploadID)
	if err != nil {
		return 0, err
	}
	if session.Status == "completed" {
		return session.OffsetBytes, domain.ErrConflict(domain.ErrCodeConflict, "上传已完成")
	}
	if offset != session.OffsetBytes {
		return session.OffsetBytes, domain.NewAppError(http.StatusConflict, domain.ErrCodeUploadOffsetMismatch, "上传偏移不一致", map[string]any{
			"expected_offset": session.OffsetBytes, "received_offset": offset,
		})
	}
	if length < 0 || length > uploadChunkSize*4 {
		return session.OffsetBytes, domain.NewAppError(http.StatusRequestEntityTooLarge, domain.ErrCodeFileTooLarge, "分片过大",
			map[string]any{"max_bytes": uploadChunkSize * 4})
	}
	if offset+length > session.SizeBytes {
		return session.OffsetBytes, domain.NewAppError(http.StatusRequestEntityTooLarge, domain.ErrCodeFileTooLarge, "上传超过声明大小",
			map[string]any{"max_bytes": session.SizeBytes, "purpose": session.Purpose})
	}
	fh, err := os.OpenFile(session.StagingPath, os.O_WRONLY, 0o600)
	if err != nil {
		return session.OffsetBytes, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "暂存文件不可写")
	}
	defer fh.Close()
	if _, err := fh.Seek(offset, io.SeekStart); err != nil {
		return session.OffsetBytes, domain.ErrInternal("定位暂存文件失败")
	}
	written, err := io.CopyN(fh, body, length)
	if err != nil && err != io.EOF {
		return session.OffsetBytes, domain.ErrInternal("写入上传分片失败")
	}
	newOffset := offset + written
	status := "uploading"
	expires := s.now().UTC().Add(uploadTTL)
	if err := s.uploads.UpdateProgress(ctx, session.ID, newOffset, status, expires); err != nil {
		return session.OffsetBytes, err
	}
	return newOffset, nil
}

// Cancel marks a session cancelled and removes staging data.
func (s *UploadService) Cancel(ctx context.Context, token, uploadID string) error {
	session, err := s.resolveSession(ctx, token, uploadID)
	if err != nil {
		return err
	}
	if session.Status == "completed" {
		return domain.ErrConflict(domain.ErrCodeConflict, "已完成的上传不能取消")
	}
	if session.Status == "cancelled" {
		return nil
	}
	_ = os.Remove(session.StagingPath)
	return s.uploads.CancelSession(ctx, session.ID)
}

// completedResponse builds the idempotent-replay response for an already
// completed session from its stored media object.
func (s *UploadService) completedResponse(session repo.UploadSession, obj repo.MediaObject) UploadCompleteResponse {
	resp := UploadCompleteResponse{
		StorageObjectID: obj.ID, Purpose: session.Purpose, ContentType: obj.ContentType,
		SizeBytes: obj.SizeBytes, SHA256: derefString(obj.ContentHash),
		URL:         s.signer.URL(obj.ID),
		ThumbStatus: NormalizeThumbStatus(obj.ThumbStatus),
	}
	if resp.ThumbStatus == domain.ThumbStatusReady {
		u := s.signer.URLWithVariant(obj.ID, "thumb")
		resp.ThumbURL = &u
	}
	return resp
}

// Complete verifies size/hash, stores the object and is idempotent.
func (s *UploadService) Complete(ctx context.Context, token, uploadID string, declaredHash *string) (UploadCompleteResponse, error) {
	session, err := s.resolveSession(ctx, token, uploadID)
	if err != nil {
		return UploadCompleteResponse{}, err
	}
	if session.Status == "completed" && session.StorageObjectID != nil {
		obj, err := s.uploads.GetMediaObject(ctx, *session.StorageObjectID)
		if err != nil {
			return UploadCompleteResponse{}, err
		}
		// A replay is a chance to recover thumbnails whose first attempt
		// never ran (status none) or failed transiently (cooldown-gated).
		EnqueueThumbnailForStatus(obj.ThumbStatus, obj.ID)
		return s.completedResponse(session, obj), nil
	}
	if session.OffsetBytes != session.SizeBytes {
		return UploadCompleteResponse{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeUploadOffsetMismatch, "上传字节未传满", map[string]any{
			"expected_offset": session.SizeBytes, "received_offset": session.OffsetBytes,
		})
	}
	actualHash, err := fileSHA256(session.StagingPath)
	if err != nil {
		return UploadCompleteResponse{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "读取暂存文件失败")
	}
	expected := ""
	if session.SHA256 != nil {
		expected = *session.SHA256
	}
	if declaredHash != nil && strings.TrimSpace(*declaredHash) != "" {
		expected = strings.ToLower(strings.TrimSpace(*declaredHash))
	}
	if expected != "" && expected != actualHash {
		return UploadCompleteResponse{}, domain.NewAppError(http.StatusUnprocessableEntity, domain.ErrCodeUploadHashMismatch, "文件哈希校验失败", map[string]any{
			"expected_sha256": expected, "actual_sha256": actualHash,
		})
	}
	if s.storage == nil {
		return UploadCompleteResponse{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "对象存储未配置")
	}
	fh, err := os.Open(session.StagingPath)
	if err != nil {
		return UploadCompleteResponse{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "暂存文件不存在")
	}
	defer fh.Close()
	objectKey := buildUploadObjectKey(session.FamilyID, session.Purpose, session.ContentType)
	if err := s.storage.PutObjectStream(ctx, objectKey, session.ContentType, fh, session.SizeBytes); err != nil {
		return UploadCompleteResponse{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "写入对象存储失败",
			map[string]any{"reason": err.Error()})
	}
	objectID := uuid.NewString()
	if err := s.uploads.CreateUploadedObject(ctx, objectID, session.FamilyID, session.MemberID,
		s.storage.Bucket(), objectKey, session.Purpose, session.ContentType, session.SizeBytes, actualHash, s.storage.Backend()); err != nil {
		return UploadCompleteResponse{}, err
	}
	won, err := s.uploads.MarkCompleted(ctx, session.ID, objectID)
	if err != nil {
		return UploadCompleteResponse{}, err
	}
	if !won {
		// A concurrent Complete already finished this session. Discard the
		// duplicate bytes and row just written, then replay the winner.
		_ = s.storage.RemoveObject(ctx, s.storage.Bucket(), objectKey)
		_ = s.uploads.DeleteUploadedObject(ctx, objectID, session.FamilyID)
		winner, werr := s.uploads.GetSessionByTokenHash(ctx, hashUploadToken(strings.TrimSpace(token)))
		if werr != nil || winner.StorageObjectID == nil {
			return UploadCompleteResponse{}, domain.NewAppError(http.StatusConflict, domain.ErrCodeConflict, "上传已完成，请重试")
		}
		wobj, werr := s.uploads.GetMediaObject(ctx, *winner.StorageObjectID)
		if werr != nil {
			return UploadCompleteResponse{}, werr
		}
		return s.completedResponse(winner, wobj), nil
	}
	_ = os.Remove(session.StagingPath)
	thumbStatus := domain.ThumbStatusUnavailable
	if IsThumbnailEligiblePurpose(session.Purpose, session.ContentType) {
		ct := strings.ToLower(strings.TrimSpace(strings.Split(session.ContentType, ";")[0]))
		if strings.HasPrefix(ct, "video/") && !s.thumbs.HasFFmpeg() {
			thumbStatus = domain.ThumbStatusUnavailable
		} else {
			thumbStatus = domain.ThumbStatusPending
		}
	}
	// Always enqueue: the worker resolves eligibility authoritatively
	// (ineligible purposes and ffmpeg-less videos settle as unavailable in
	// DB), while the synchronous status above only describes this response.
	s.EnqueueThumbnail(objectID)
	return UploadCompleteResponse{
		StorageObjectID: objectID, Purpose: session.Purpose, ContentType: session.ContentType,
		SizeBytes: session.SizeBytes, SHA256: actualHash, URL: s.signer.URL(objectID),
		ThumbStatus: thumbStatus,
	}, nil
}

// EnqueueThumbnail schedules asynchronous thumbnail generation for mediaID.
func (s *UploadService) EnqueueThumbnail(mediaID string) {
	if s.thumbs != nil {
		s.thumbs.Enqueue(mediaID)
	}
}

// MarkThumbnailMissing implements ready-but-missing self-healing (V1.4 §5.5):
// the derived file vanished while status stayed ready, so reset the status to
// none and queue regeneration. The media handler then answers 404
// MEDIA_THUMBNAIL_NOT_READY instead of serving a stale signed thumb_url.
// The reset only matches the exact ready generation that was observed missing,
// so a concurrent regeneration is never overwritten back to none.
func (s *UploadService) MarkThumbnailMissing(ctx context.Context, mediaID string, expectedUpdatedAt *time.Time) {
	if s == nil || s.uploads == nil {
		return
	}
	updated, err := s.uploads.ResetReadyThumbnail(ctx, mediaID, expectedUpdatedAt)
	if err != nil {
		slog.Warn("reset missing thumbnail status failed", "media_id", mediaID, "err", err)
		return
	}
	if !updated {
		return
	}
	s.EnqueueThumbnail(mediaID)
}

// VerifyMediaURL validates the media proxy exp/sig for the requested variant.
func (s *UploadService) VerifyMediaURL(mediaID, sig string, exp int64, variant string) error {
	return s.signer.Verify(mediaID, sig, exp, variant)
}

// OpenMedia loads an active media object for the proxy.
func (s *UploadService) OpenMedia(ctx context.Context, mediaID string) (repo.MediaObject, error) {
	obj, err := s.uploads.GetMediaObject(ctx, mediaID)
	if err != nil {
		return obj, err
	}
	if obj.Status != domain.StorageStatusActive || obj.FamilyStatus == "disabled" {
		return obj, domain.ErrNotFound("媒体对象不存在")
	}
	return obj, nil
}

// Storage exposes the S3 client for the media proxy.
func (s *UploadService) Storage() repo.ObjectStore { return s.storage }

func isFamilyAdmin(role string) bool {
	return role == domain.MemberRoleSuperAdmin || role == domain.MemberRoleAdmin
}

func randomUploadToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashUploadToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func fileSHA256(path string) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func normalizedHash(v *string) *string {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil
	}
	s := strings.ToLower(strings.TrimSpace(*v))
	return &s
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func buildUploadObjectKey(familyID, purpose, contentType string) string {
	ext := mimeExt(strings.ToLower(strings.Split(contentType, ";")[0]))
	if ext == "bin" {
		switch strings.ToLower(strings.Split(contentType, ";")[0]) {
		case "video/mp4":
			ext = "mp4"
		case "video/quicktime":
			ext = "mov"
		case "application/pdf":
			ext = "pdf"
		}
	}
	// V1.5 (§3.2): real storage is rooted at originals/{YYYY}/{MM} with the
	// archive (ingest) month; the same logical prefix applies to S3. Legacy
	// families/... keys remain readable through their stored object_key.
	month := time.Now().In(shanghaiLocation).Format("2006/01")
	return fmt.Sprintf("originals/%s/%s/%s/%s.%s", month, familyID, purpose, uuid.NewString(), ext)
}
