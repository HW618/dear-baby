package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
)

// appReleaseHandler serves the public OTA manifest/download endpoints and the
// admin release management API. The service may be nil in setup-only routers;
// public reads then degrade to "no release" while admin routes are never
// registered without a service.
type appReleaseHandler struct {
	svc       *service.ReleaseService
	ephemeral repo.EphemeralStore
	mu        sync.Mutex
	downloads map[string]int
}

func newAppReleaseHandler(svc *service.ReleaseService, ephemeral repo.EphemeralStore) *appReleaseHandler {
	return &appReleaseHandler{svc: svc, ephemeral: ephemeral, downloads: map[string]int{}}
}

func registerPublicAppReleaseRoutes(mux *http.ServeMux, h *appReleaseHandler) {
	mux.HandleFunc("GET /api/v1/public/app-releases/latest", h.getLatest)
	mux.HandleFunc("GET /api/v1/public/app-releases/{releaseId}/download", h.download)
}

func registerAdminAppReleaseRoutes(mux *http.ServeMux, auth func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc, h *appReleaseHandler) {
	mux.HandleFunc("GET /api/v1/admin/system/app-releases", auth(h.adminList))
	mux.HandleFunc("POST /api/v1/admin/system/app-releases", auth(h.adminCreate))
	mux.HandleFunc("PUT /api/v1/admin/system/app-releases/policy", auth(h.adminPolicy))
	mux.HandleFunc("POST /api/v1/admin/system/app-releases/{releaseId}/publish", auth(h.adminPublish))
	mux.HandleFunc("POST /api/v1/admin/system/app-releases/{releaseId}/delete", auth(h.adminDelete))
}

func (h *appReleaseHandler) getLatest(w http.ResponseWriter, r *http.Request) {
	platform := strings.TrimSpace(r.URL.Query().Get("platform"))
	if platform != domain.AppReleasePlatformAndroid && platform != domain.AppReleasePlatformIOS {
		writeError(w, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidPlatform, "platform 必须是 android 或 ios"))
		return
	}
	if !h.allow(r.Context(), "rl:apprel:ip:"+extractClientIP(r), 60, time.Minute) {
		writeError(w, domain.ErrRateLimited("请求过于频繁，请稍后再试"))
		return
	}
	currentVersion := strings.TrimSpace(r.URL.Query().Get("current_version"))
	currentBuild, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("current_build")), 10, 64)

	status := domain.AppReleaseStatus{
		Platform:            platform,
		Channel:             domain.AppReleaseChannelStable,
		MinSupportedVersion: "1.3.0",
	}
	if h.svc != nil {
		full, err := h.svc.Status(r.Context(), platform, currentVersion, currentBuild)
		if err != nil {
			writeError(w, err)
			return
		}
		status = full
	} else if currentVersion != "" && domain.CompareSemver(currentVersion, status.MinSupportedVersion) < 0 {
		status.Mandatory = true
	}
	// The manifest must never be cached: a freshly published release has to be
	// visible to clients on their next check.
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, status)
}

func (h *appReleaseHandler) download(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.NewAppError(404, domain.ErrCodeAppReleaseFileNotFound, "当前没有可下载的安装包"))
		return
	}
	ip := extractClientIP(r)
	if !h.allow(r.Context(), "rl:apprel:dl:"+ip, 20, time.Hour) {
		writeError(w, domain.ErrRateLimited("下载请求过于频繁，请稍后再试"))
		return
	}
	if !h.acquire(ip) {
		writeError(w, domain.ErrRateLimited("同一网络下载连接过多，请稍后再试"))
		return
	}
	defer h.release(ip)

	rel, err := h.svc.Content(r.Context(), r.PathValue("releaseId"))
	if err != nil {
		writeError(w, err)
		return
	}
	storage := h.svc.Storage()
	info, err := storage.StatObject(r.Context(), storage.Bucket(), rel.StorageObjectID)
	if err != nil {
		writeError(w, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "安装包文件不可用"))
		return
	}
	size := info.Size
	etag := `"sha256:` + rel.SHA256 + `"`

	start, end := int64(0), size-1
	status := http.StatusOK
	if raw := strings.TrimSpace(r.Header.Get("Range")); raw != "" && ifRangeMatches(r.Header.Get("If-Range"), etag) {
		s, e, ok := parseSingleRange(raw, size)
		if !ok {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			writeError(w, domain.NewAppError(http.StatusRequestedRangeNotSatisfiable, domain.ErrCodeAppReleaseRange, "请求的字节范围不可满足"))
			return
		}
		start, end, status = s, e, http.StatusPartialContent
	}

	header := w.Header()
	header.Set("Accept-Ranges", "bytes")
	header.Set("ETag", etag)
	header.Set("X-Content-Type-Options", "nosniff")

	// payloadHeaders are written only once the response is guaranteed to carry
	// APK bytes (or a HEAD response describing them), so error paths stay as
	// uncached JSON without an APK Content-Length or immutable caching.
	payloadHeaders := func() {
		header.Set("Content-Type", "application/vnd.android.package-archive")
		header.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", rel.FileName))
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
		if status == http.StatusPartialContent {
			header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		}
		header.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	}

	// Empty objects and HEAD requests have no bytes to stream. GET opens the
	// object before committing payload headers so a storage failure still
	// returns a clean JSON 503.
	if size <= 0 || r.Method == http.MethodHead {
		payloadHeaders()
		w.WriteHeader(status)
		return
	}
	rc, err := storage.OpenObjectRange(r.Context(), storage.Bucket(), rel.StorageObjectID, start, end)
	if err != nil {
		writeError(w, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "安装包读取失败"))
		return
	}
	defer rc.Close()
	payloadHeaders()
	w.WriteHeader(status)
	_, _ = io.Copy(w, rc)
}

func (h *appReleaseHandler) adminList(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	resp, err := h.svc.List(r.Context(), strings.TrimSpace(r.URL.Query().Get("platform")))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *appReleaseHandler) adminCreate(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxAppReleaseBytes+(2<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, domain.NewAppError(413, domain.ErrCodeAppReleasePayloadTooLarge, "安装包超过 300MB"))
			return
		}
		writeError(w, domain.ErrBadRequest("multipart 表单解析失败"))
		return
	}
	defer r.MultipartForm.RemoveAll()

	platform := strings.TrimSpace(r.FormValue("platform"))
	version := strings.TrimSpace(r.FormValue("version"))
	build, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("build_number")), 10, 64)
	notes := r.FormValue("release_notes")
	p := adminFromCtx(r.Context())
	ip := extractClientIP(r)

	var (
		rel domain.AppRelease
		err error
	)
	switch platform {
	case domain.AppReleasePlatformAndroid:
		file, header, ferr := r.FormFile("file")
		if ferr != nil {
			if errors.Is(ferr, http.ErrMissingFile) {
				writeError(w, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "Android 发布必须上传 APK"))
				return
			}
			writeError(w, domain.ErrBadRequest("读取上传文件失败"))
			return
		}
		defer file.Close()
		rel, err = h.svc.CreateAndroid(r.Context(), p, service.AndroidReleaseInput{
			Version: version, BuildNumber: build, ReleaseNotes: notes,
			FileName: header.Filename, SizeBytes: header.Size,
		}, file, ip)
	case domain.AppReleasePlatformIOS:
		rel, err = h.svc.CreateIOS(r.Context(), p, service.IOSReleaseInput{
			Version: version, BuildNumber: build, ReleaseNotes: notes,
			ExternalURL: r.FormValue("external_url"),
		}, ip)
	default:
		writeError(w, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidPlatform, "platform 必须是 android 或 ios"))
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rel)
}

func (h *appReleaseHandler) adminPolicy(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	var body struct {
		domain.SensitiveActionGuard
		MinSupportedVersion string `json:"min_supported_version"`
		DownloadEnabled     bool   `json:"download_enabled"`
		IOSStoreURL         string `json:"ios_store_url"`
		Retention           int    `json:"retention"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := h.svc.SavePolicy(r.Context(), adminFromCtx(r.Context()), body.SensitiveActionGuard, domain.AppUpdatePolicy{
		MinSupportedVersion: body.MinSupportedVersion,
		DownloadEnabled:     body.DownloadEnabled,
		IOSStoreURL:         body.IOSStoreURL,
		Retention:           body.Retention,
	}, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	pol, err := h.svc.Policy(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (h *appReleaseHandler) adminPublish(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	rel, err := h.svc.Publish(r.Context(), adminFromCtx(r.Context()), r.PathValue("releaseId"), guard, extractClientIP(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}

func (h *appReleaseHandler) adminDelete(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		writeError(w, domain.ErrInternal("发布服务未初始化"))
		return
	}
	var guard domain.SensitiveActionGuard
	if err := decodeJSON(r, &guard); err != nil {
		writeError(w, err)
		return
	}
	if err := h.svc.Delete(r.Context(), adminFromCtx(r.Context()), r.PathValue("releaseId"), guard, extractClientIP(r)); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "发布记录已删除"})
}

// allow applies a fixed-window rate limit, failing open when the ephemeral
// store is absent or unavailable so OTA checks never hard-depend on Redis.
func (h *appReleaseHandler) allow(ctx context.Context, key string, limit int64, window time.Duration) bool {
	if h.ephemeral == nil {
		return true
	}
	n, err := h.ephemeral.IncrWithTTL(ctx, key, window)
	if err != nil {
		return true
	}
	return n <= limit
}

// acquire caps concurrent downloads per client IP so one host cannot exhaust
// server file descriptors. Every successful acquire is paired with release.
func (h *appReleaseHandler) acquire(ip string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.downloads[ip] >= 2 {
		return false
	}
	h.downloads[ip]++
	return true
}

func (h *appReleaseHandler) release(ip string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.downloads[ip] <= 1 {
		delete(h.downloads, ip)
		return
	}
	h.downloads[ip]--
}

// ifRangeMatches reports whether a Range request may be honored: an absent
// If-Range always allows it, and a present one must equal the current ETag.
func ifRangeMatches(value, etag string) bool {
	value = strings.TrimSpace(value)
	return value == "" || value == etag
}

// parseSingleRange parses a single inclusive byte range. Multi-range and
// unsatisfiable ranges report false so the caller can answer 416.
func parseSingleRange(raw string, size int64) (int64, int64, bool) {
	if size <= 0 || !strings.HasPrefix(raw, "bytes=") || strings.Contains(raw, ",") {
		return 0, 0, false
	}
	spec := strings.TrimPrefix(raw, "bytes=")
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	if strings.TrimSpace(parts[0]) == "" {
		suffix, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		if suffix > size {
			suffix = size
		}
		return size - suffix, size - 1, true
	}
	start, err := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if strings.TrimSpace(parts[1]) != "" {
		end, err = strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true
}
