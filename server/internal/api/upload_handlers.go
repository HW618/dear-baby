package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/service"
)

type uploadHandler struct {
	cfg     config.Config
	uploads *service.UploadService
}

func registerUploadRoutes(mux *http.ServeMux, jwtSvc *service.JWTService, authSvc *service.AuthService, uploads *service.UploadService, cfg config.Config) {
	if uploads == nil {
		return
	}
	h := &uploadHandler{cfg: cfg, uploads: uploads}
	auth := func(fn func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return requireMemberAuth(jwtSvc, authSvc, fn)
	}
	mux.HandleFunc("POST /api/v1/babies/{babyId}/uploads", auth(h.postBabyUpload))
	mux.HandleFunc("POST /api/v1/uploads", auth(h.postMemberUpload))
	mux.HandleFunc("HEAD /api/v1/uploads/{uploadId}", h.headUpload)
	mux.HandleFunc("PATCH /api/v1/uploads/{uploadId}", h.patchUpload)
	mux.HandleFunc("DELETE /api/v1/uploads/{uploadId}", h.deleteUpload)
	mux.HandleFunc("POST /api/v1/uploads/{uploadId}/complete", h.completeUpload)
	mux.HandleFunc("GET /api/v1/media/{mediaId}", h.getMedia)
	mux.HandleFunc("POST /api/v1/geo/reverse", auth(h.postGeoReverse))
}

func (h *uploadHandler) postBabyUpload(w http.ResponseWriter, r *http.Request) {
	principal := memberFromCtx(r.Context())
	var req service.UploadSessionCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	created, dedup, err := h.uploads.CreateBabySession(r.Context(), principal, r.PathValue("babyId"), req)
	if err != nil {
		writeError(w, err)
		return
	}
	if dedup != nil {
		w.Header().Set("X-Deduplicated", "true")
		writeJSON(w, http.StatusOK, dedup)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *uploadHandler) postMemberUpload(w http.ResponseWriter, r *http.Request) {
	principal := memberFromCtx(r.Context())
	var req service.UploadSessionCreateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	created, err := h.uploads.CreateMemberSession(r.Context(), principal, req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func requireTus(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("Tus-Resumable")) != "1.0.0" {
		writeError(w, domain.ErrPrecondition("缺少或错误的 Tus-Resumable 请求头"))
		return false
	}
	w.Header().Set("Tus-Resumable", "1.0.0")
	return true
}

func (h *uploadHandler) headUpload(w http.ResponseWriter, r *http.Request) {
	if !requireTus(w, r) {
		return
	}
	info, err := h.uploads.Head(r.Context(), r.Header.Get("Upload-Token"), r.PathValue("uploadId"))
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(info.OffsetBytes, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(info.SizeBytes, 10))
	w.Header().Set("Upload-Status", info.Status)
	w.Header().Set("Upload-Expires", info.ExpiresAt.UTC().Format(time.RFC3339))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

func (h *uploadHandler) patchUpload(w http.ResponseWriter, r *http.Request) {
	if !requireTus(w, r) {
		return
	}
	if ct := strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]); ct != "application/offset+octet-stream" {
		writeError(w, domain.NewAppError(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "分片必须使用 application/offset+octet-stream"))
		return
	}
	offsetRaw := strings.TrimSpace(r.Header.Get("Upload-Offset"))
	offset, err := strconv.ParseInt(offsetRaw, 10, 64)
	if err != nil || offset < 0 {
		writeError(w, domain.ErrValidation("Upload-Offset 请求头缺失或不合法"))
		return
	}
	length := r.ContentLength
	if length <= 0 {
		writeError(w, domain.ErrValidation("缺少 Content-Length"))
		return
	}
	newOffset, err := h.uploads.AppendChunk(r.Context(), r.Header.Get("Upload-Token"), r.PathValue("uploadId"), offset, io.LimitReader(r.Body, length), length)
	if err != nil {
		if appErr, ok := err.(*domain.AppError); ok {
			if appErr.Code == domain.ErrCodeUploadOffsetMismatch {
				if expected, ok := appErr.Details["expected_offset"]; ok {
					w.Header().Set("Upload-Offset", fmt.Sprintf("%v", expected))
				}
			}
		}
		writeError(w, err)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(newOffset, 10))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h *uploadHandler) deleteUpload(w http.ResponseWriter, r *http.Request) {
	if !requireTus(w, r) {
		return
	}
	if err := h.uploads.Cancel(r.Context(), r.Header.Get("Upload-Token"), r.PathValue("uploadId")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *uploadHandler) completeUpload(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SHA256 *string `json:"sha256"`
	}
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, err := h.uploads.Complete(r.Context(), r.Header.Get("Upload-Token"), r.PathValue("uploadId"), req.SHA256)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *uploadHandler) getMedia(w http.ResponseWriter, r *http.Request) {
	mediaID := r.PathValue("mediaId")
	variant := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("variant")))
	expRaw := strings.TrimSpace(r.URL.Query().Get("exp"))
	exp, err := strconv.ParseInt(expRaw, 10, 64)
	if err != nil {
		writeError(w, domain.NewAppError(http.StatusUnauthorized, domain.ErrCodeMediaSignatureInvalid, "媒体签名参数不合法"))
		return
	}
	if err := h.uploads.VerifyMediaURL(mediaID, r.URL.Query().Get("sig"), exp, variant); err != nil {
		writeError(w, err)
		return
	}
	obj, err := h.uploads.OpenMedia(r.Context(), mediaID)
	if err != nil {
		writeError(w, err)
		return
	}
	storage := h.uploads.Storage()
	if storage == nil {
		writeError(w, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "对象存储未配置"))
		return
	}
	if variant == "thumb" {
		if obj.ThumbStatus != domain.ThumbStatusReady || obj.ThumbObjectKey == nil || *obj.ThumbObjectKey == "" {
			if obj.ThumbStatus == domain.ThumbStatusReady {
				// Ready-but-keyless row: reset to none and re-enqueue so it self-heals.
				h.uploads.MarkThumbnailMissing(r.Context(), mediaID, obj.ThumbUpdatedAt)
			} else if obj.ThumbStatus == domain.ThumbStatusNone || obj.ThumbStatus == domain.ThumbStatusFailed {
				h.uploads.EnqueueThumbnail(mediaID)
			}
			w.Header().Set("X-Thumbnail", "unavailable")
			writeError(w, domain.NewAppError(http.StatusNotFound, domain.ErrCodeMediaThumbnailNotReady, "缩略图尚未就绪"))
			return
		}
		// Include size and generation time so a regenerated thumbnail (after
		// the stored file went missing) never matches a stale If-None-Match.
		var thumbSizeVal, thumbUpdatedVal int64
		if obj.ThumbSizeBytes != nil {
			thumbSizeVal = *obj.ThumbSizeBytes
		}
		if obj.ThumbUpdatedAt != nil {
			thumbUpdatedVal = obj.ThumbUpdatedAt.Unix()
		}
		etag := fmt.Sprintf(`"%s-thumb-%d-%d"`, mediaID, thumbSizeVal, thumbUpdatedVal)
		w.Header().Set("ETag", etag)
		w.Header().Set("X-Thumbnail", "ready")
		if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		reader, err := storage.OpenObjectRange(r.Context(), obj.Bucket, *obj.ThumbObjectKey, 0, -1)
		if err != nil {
			if isObjectNotFoundErr(err) {
				// Ready-but-missing self-heal: reset to none + requeue, then let
				// the client fall back instead of caching a broken thumb_url.
				h.uploads.MarkThumbnailMissing(r.Context(), mediaID, obj.ThumbUpdatedAt)
				writeError(w, domain.NewAppError(http.StatusNotFound, domain.ErrCodeMediaThumbnailNotReady, "缩略图暂不可用，正在重新生成"))
				return
			}
			// Transient storage/network error: do not clobber ready state.
			writeError(w, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "缩略图读取暂时失败，请稍后重试"))
			return
		}
		defer reader.Close()
		ct := "image/jpeg"
		if obj.ThumbContentType != nil && *obj.ThumbContentType != "" {
			ct = *obj.ThumbContentType
		}
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", "inline")
		if obj.ThumbSizeBytes != nil && *obj.ThumbSizeBytes > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(*obj.ThumbSizeBytes, 10))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, reader)
		return
	}
	// storage_objects rows are immutable after TUS completion, so the stored
	// size and content type are authoritative. Only fall back to a storage
	// HEAD for legacy rows that predate that metadata, keeping the common
	// media request to one DB query plus the ranged GET.
	size := obj.SizeBytes
	contentType := obj.ContentType
	if size <= 0 || contentType == "" {
		info, err := storage.StatObject(r.Context(), obj.Bucket, obj.ObjectKey)
		if err != nil {
			writeError(w, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "媒体对象暂不可用"))
			return
		}
		if size <= 0 {
			size = info.Size
		}
		if contentType == "" {
			contentType = info.ContentType
		}
	}
	etag := `"` + mediaID + `"`
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "inline")

	start, end, partial, rangeErr := parseByteRange(r.Header.Get("Range"), size)
	if rangeErr != nil {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
		writeError(w, domain.NewAppError(http.StatusRequestedRangeNotSatisfiable, "RANGE_NOT_SATISFIABLE", "请求范围越界"))
		return
	}
	reader, err := storage.OpenObjectRange(r.Context(), obj.Bucket, obj.ObjectKey, start, end)
	if err != nil {
		writeError(w, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeBackendUnavailable, "读取媒体对象失败"))
		return
	}
	defer reader.Close()
	if partial {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.WriteHeader(http.StatusOK)
	}
	_, _ = io.Copy(w, reader)
}

// parseByteRange parses a single RFC 7233 range. It returns start/end
// inclusive, partial=false when no range was requested, and an error on an
// unsatisfiable range.
func parseByteRange(header string, size int64) (start, end int64, partial bool, err error) {
	raw := strings.TrimSpace(header)
	if raw == "" || size <= 0 {
		return 0, size - 1, false, nil
	}
	if !strings.HasPrefix(raw, "bytes=") {
		return 0, 0, false, fmt.Errorf("unsupported range unit")
	}
	spec := strings.TrimSpace(strings.TrimPrefix(raw, "bytes="))
	if strings.Contains(spec, ",") {
		return 0, 0, false, fmt.Errorf("multiple ranges are not supported")
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false, fmt.Errorf("invalid range")
	}
	if parts[0] == "" {
		n, convErr := strconv.ParseInt(parts[1], 10, 64)
		if convErr != nil || n <= 0 {
			return 0, 0, false, fmt.Errorf("invalid suffix range")
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true, nil
	}
	start, convErr := strconv.ParseInt(parts[0], 10, 64)
	if convErr != nil || start < 0 || start >= size {
		return 0, 0, false, fmt.Errorf("invalid start")
	}
	end = size - 1
	if parts[1] != "" {
		end, convErr = strconv.ParseInt(parts[1], 10, 64)
		if convErr != nil || end < start {
			return 0, 0, false, fmt.Errorf("invalid end")
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true, nil
}

func (h *uploadHandler) postGeoReverse(w http.ResponseWriter, _ *http.Request) {
	// The offline GeoNames dataset is not bundled in this build. The contract
	// requires a clear 503 instead of calling any online geocoder.
	writeError(w, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeGeoNotAvailable, "离线地名库不可用"))
}

// isObjectNotFoundErr distinguishes missing-object errors (local ENOENT or
// S3 NoSuchKey/NotFound) from transient storage or network failures so
// ready-but-missing self-healing does not clobber ready thumbnails on blips.
func isObjectNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "NoSuchKey") ||
		strings.Contains(msg, "NotFound") ||
		strings.Contains(msg, "no such file")
}
