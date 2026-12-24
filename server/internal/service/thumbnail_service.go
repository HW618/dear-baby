package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	// Register the pure-Go WebP decoder (lossy VP8 + lossless VP8L) so
	// image.Decode handles WebP uploads with CGO_ENABLED=0.
	_ "golang.org/x/image/webp"
)

// thumbnailObjectKey derives the thumbnail key for an original. V1.5
// originals live under originals/{YYYY}/{MM}/... and their thumbnails under
// the parallel thumbnails/ root (§3.2); legacy keys keep the suffix form.
func thumbnailObjectKey(objectKey string) string {
	if strings.HasPrefix(objectKey, "originals/") {
		rest := strings.TrimPrefix(objectKey, "originals/")
		if ext := filepath.Ext(rest); ext != "" {
			rest = strings.TrimSuffix(rest, ext)
		}
		return "thumbnails/" + rest + ".thumb.jpg"
	}
	return objectKey + ".thumb.jpg"
}

const (
	thumbMaxLongEdge          = 960
	thumbJPEGQuality          = 80
	thumbWorkers              = 2
	thumbQueueSize            = 256
	ffmpegTimeout             = 30 * time.Second
	thumbMaxImagePixels       = 64_000_000       // ~256MB RGBA ceiling against decompression bombs
	thumbMaxFFmpegOutputBytes = 10 * 1024 * 1024 // 10MB cap on a single extracted JPEG frame
	thumbPendingStaleAge      = 2 * time.Minute  // >45s worker timeout; older pending rows are crash-stranded
	thumbFailedRetryCooldown  = 5 * time.Minute  // backoff before retrying a permanently failed media object
	thumbTempStaleAge         = 1 * time.Hour    // stale dearbaby-vid-* temp files left by SIGKILL/OOM
)

// DetectFFmpeg resolves the ffmpeg binary path from FFMPEG_PATH or PATH.
func DetectFFmpeg() string {
	if custom := strings.TrimSpace(os.Getenv("FFMPEG_PATH")); custom != "" {
		if path, err := exec.LookPath(custom); err == nil {
			return path
		}
		return ""
	}
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ""
	}
	return path
}

// IsThumbnailEligiblePurpose reports whether a storage_objects purpose should
// have a server-generated thumbnail.
func IsThumbnailEligiblePurpose(purpose, contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	if ct == "application/pdf" {
		return false
	}
	switch purpose {
	case domain.StoragePurposeBabyAlbum,
		domain.StoragePurposeDiaryPhoto,
		domain.StoragePurposeDiaperPhoto,
		domain.StoragePurposeHealthPhoto,
		domain.StoragePurposeHealthDocument:
		return strings.HasPrefix(ct, "image/") || strings.HasPrefix(ct, "video/")
	default:
		return false
	}
}

// thumbnailStore is the subset of repo.UploadRepo used by the thumbnail
// pipeline, kept narrow so worker recovery paths can be unit-tested.
type thumbnailStore interface {
	GetMediaObject(ctx context.Context, id string) (repo.MediaObject, error)
	UpdateThumbStatus(ctx context.Context, id, status string, objectKey, contentType *string, sizeBytes *int64, width, height *int) (bool, error)
	ResetPendingThumbnail(ctx context.Context, id string) (bool, error)
	ResetAllPendingThumbnails(ctx context.Context) (int64, error)
	MarkIneligibleThumbnailsUnavailable(ctx context.Context) (int64, error)
	ListPendingThumbnailIDs(ctx context.Context, afterID string, limit int) ([]string, error)
}

// ThumbnailService generates and caches single-tier (≤960px JPEG Q80)
// thumbnails for images (pure Go) and first-frame posters for videos (optional
// ffmpeg). Work runs on a bounded background pool with per-media singleflight.
type ThumbnailService struct {
	uploads    thumbnailStore
	storage    repo.ObjectStore
	ffmpegPath string
	// frameExtractor extracts one JPEG frame at the given seek offset.
	// Nil means runFFmpegFrame; tests inject a fake so CI needs no ffmpeg.
	frameExtractor func(ctx context.Context, inputPath, seek string) ([]byte, error)

	queue      chan string
	mu         sync.Mutex
	inflight   map[string]struct{}
	failedAt   map[string]time.Time
	stopOnce   sync.Once
	stopCh     chan struct{}
	stopCtx    context.Context
	stopCancel context.CancelFunc
	wg         sync.WaitGroup
}

// NewThumbnailService starts the worker pool and the startup backfill sweep.
// It returns nil when uploads or storage is not configured.
func NewThumbnailService(uploads *repo.UploadRepo, storage repo.ObjectStore) *ThumbnailService {
	if uploads == nil || storage == nil {
		return nil
	}
	stopCtx, stopCancel := context.WithCancel(context.Background())
	s := &ThumbnailService{
		uploads:    uploads,
		storage:    storage,
		ffmpegPath: DetectFFmpeg(),
		queue:      make(chan string, thumbQueueSize),
		inflight:   make(map[string]struct{}),
		failedAt:   make(map[string]time.Time),
		stopCh:     make(chan struct{}),
		stopCtx:    stopCtx,
		stopCancel: stopCancel,
	}
	s.wg.Add(thumbWorkers)
	for i := 0; i < thumbWorkers; i++ {
		go s.worker()
	}
	activeThumbService.Store(s)
	ConfigureThumbnailEnqueuer(s.Enqueue)
	go s.backfillExisting()
	return s
}

var activeThumbEnqueuer atomic.Value // stores func(string)
var activeThumbService atomic.Pointer[ThumbnailService]

// HasActiveFFmpeg reports whether the running ThumbnailService has ffmpeg
// available, falling back to DetectFFmpeg() when no service is active.
func HasActiveFFmpeg() bool {
	if svc := activeThumbService.Load(); svc != nil {
		return svc.HasFFmpeg()
	}
	return DetectFFmpeg() != ""
}

// ConfigureThumbnailEnqueuer installs the process-wide thumbnail enqueue hook
// so read paths in other services can lazily schedule generation.
func ConfigureThumbnailEnqueuer(fn func(string)) {
	if fn != nil {
		activeThumbEnqueuer.Store(fn)
	}
}

// EnqueueThumbnailForStatus lazily schedules generation when the stored
// status is none (never attempted) or failed (a transient ffmpeg/storage
// failure must not strand the item forever), per V1.4 §5.5 read-path rules.
// Repeat attempts are bounded by the worker's per-item failure cooldown, so
// corrupt media cannot saturate the pool through frequent list reads.
func EnqueueThumbnailForStatus(status, mediaID string) {
	if strings.TrimSpace(mediaID) == "" {
		return
	}
	switch NormalizeThumbStatus(status) {
	case domain.ThumbStatusNone, domain.ThumbStatusFailed:
		EnqueueThumbnail(mediaID)
	}
}

// HasActiveThumbnailService reports whether a ThumbnailService is running in
// this process, so capability ads only claim thumbnails when generation can
// actually happen.
func HasActiveThumbnailService() bool {
	return activeThumbService.Load() != nil
}

// EnqueueThumbnail schedules thumbnail generation through the active service,
// if any. It never blocks.
func EnqueueThumbnail(mediaID string) {
	if strings.TrimSpace(mediaID) == "" {
		return
	}
	v := activeThumbEnqueuer.Load()
	if v == nil {
		return
	}
	if fn, ok := v.(func(string)); ok && fn != nil {
		fn(mediaID)
	}
}

func (s *ThumbnailService) backfillExisting() {
	ctx, cancel := context.WithTimeout(s.stopCtx, 30*time.Minute)
	defer cancel()
	SweepStaleVideoTempFiles(thumbTempStaleAge)
	// At startup no in-process worker can own a pending row, so reset every
	// pending row immediately (even one left moments ago by a crashed or
	// restarted process) rather than waiting for the stale-age timeout.
	if n, err := s.uploads.ResetAllPendingThumbnails(ctx); err != nil {
		slog.Warn("reset pending thumbnails failed", "err", err)
	} else if n > 0 {
		slog.Info("reset pending thumbnails", "count", n)
	}
	if _, err := s.uploads.MarkIneligibleThumbnailsUnavailable(ctx); err != nil {
		slog.Warn("mark ineligible thumbnails unavailable failed", "err", err)
	}
	afterID := ""
	for {
		ids, err := s.uploads.ListPendingThumbnailIDs(ctx, afterID, 200)
		if err != nil || len(ids) == 0 {
			return
		}
		for _, id := range ids {
			if !s.enqueueBlocking(ctx, id) {
				return
			}
		}
		afterID = ids[len(ids)-1]
	}
}

// SweepStaleVideoTempFiles removes dearbaby-vid-* temp files older than maxAge
// left behind in os.TempDir() by an ungraceful process termination.
func SweepStaleVideoTempFiles(maxAge time.Duration) {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "dearbaby-vid-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(os.TempDir(), entry.Name()))
	}
}

func (s *ThumbnailService) enqueueBlocking(ctx context.Context, mediaID string) bool {
	if s == nil || s.uploads == nil || s.storage == nil || strings.TrimSpace(mediaID) == "" {
		return true
	}
	s.mu.Lock()
	if _, exists := s.inflight[mediaID]; exists {
		s.mu.Unlock()
		return true
	}
	s.inflight[mediaID] = struct{}{}
	s.mu.Unlock()

	select {
	case <-s.stopCh:
		s.mu.Lock()
		delete(s.inflight, mediaID)
		s.mu.Unlock()
		return false
	default:
	}

	select {
	case s.queue <- mediaID:
		return true
	case <-s.stopCh:
		s.mu.Lock()
		delete(s.inflight, mediaID)
		s.mu.Unlock()
		return false
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.inflight, mediaID)
		s.mu.Unlock()
		return false
	}
}

// HasFFmpeg reports whether video first-frame extraction is available.
func (s *ThumbnailService) HasFFmpeg() bool {
	return s != nil && s.ffmpegPath != ""
}

// Enqueue schedules asynchronous thumbnail generation for mediaID. Duplicate
// in-flight IDs, recently failed IDs within the cooldown window, and full
// queues are dropped non-blockingly.
func (s *ThumbnailService) Enqueue(mediaID string) {
	if s == nil || s.uploads == nil || s.storage == nil || strings.TrimSpace(mediaID) == "" {
		return
	}
	s.mu.Lock()
	if _, exists := s.inflight[mediaID]; exists {
		s.mu.Unlock()
		return
	}
	if s.failedAt != nil {
		if t, failed := s.failedAt[mediaID]; failed && time.Since(t) < thumbFailedRetryCooldown {
			s.mu.Unlock()
			return
		}
	}
	s.inflight[mediaID] = struct{}{}
	s.mu.Unlock()

	select {
	case <-s.stopCh:
		s.mu.Lock()
		delete(s.inflight, mediaID)
		s.mu.Unlock()
		return
	default:
	}

	select {
	case s.queue <- mediaID:
	default:
		s.mu.Lock()
		delete(s.inflight, mediaID)
		s.mu.Unlock()
	}
}

// Stop signals the workers to exit after their current item and waits for
// them to finish. Queued items not yet started are dropped; their
// thumb_status stays 'none' and the startup backfill retries them next boot.
// Safe to call on a nil receiver and more than once.
func (s *ThumbnailService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.stopCancel != nil {
			s.stopCancel()
		}
		close(s.stopCh)
	})
	s.wg.Wait()
}

func (s *ThumbnailService) worker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case id := <-s.queue:
			select {
			case <-s.stopCh:
				return
			default:
			}
			func() {
				// A single decoder panic must never take down the whole
				// single-binary server; the item stays pending and is
				// retried by a later enqueue/backfill.
				defer func() {
					if r := recover(); r != nil {
						slog.Error("thumbnail worker panic recovered", "media_id", id, "panic", r)
						s.resetPendingThumbnail(id)
					}
				}()
				s.process(id)
			}()
			s.mu.Lock()
			delete(s.inflight, id)
			s.mu.Unlock()
		}
	}
}

// resetPendingThumbnail moves a row stuck in 'pending' back to 'none' using a
// fresh context (the worker context may already be cancelled) so a later read
// path or startup backfill can schedule generation again.
func (s *ThumbnailService) resetPendingThumbnail(mediaID string) {
	if s == nil || s.uploads == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.uploads.ResetPendingThumbnail(ctx, mediaID); err != nil {
		slog.Warn("reset pending thumbnail failed", "media_id", mediaID, "err", err)
	}
}

func (s *ThumbnailService) recordFailure(mediaID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failedAt == nil {
		s.failedAt = make(map[string]time.Time)
	}
	// Keep the map bounded in long-running processes.
	if len(s.failedAt) >= 4096 {
		cutoff := time.Now().Add(-thumbFailedRetryCooldown)
		for k, v := range s.failedAt {
			if v.Before(cutoff) {
				delete(s.failedAt, k)
			}
		}
	}
	s.failedAt[mediaID] = time.Now()
}

func (s *ThumbnailService) clearFailure(mediaID string) {
	s.mu.Lock()
	delete(s.failedAt, mediaID)
	s.mu.Unlock()
}

func (s *ThumbnailService) process(mediaID string) {
	baseCtx := s.stopCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 45*time.Second)
	defer cancel()

	obj, err := s.uploads.GetMediaObject(ctx, mediaID)
	if err != nil || obj.Status != domain.StorageStatusActive {
		return
	}
	if !IsThumbnailEligiblePurpose(obj.Purpose, obj.ContentType) {
		if _, err := s.uploads.UpdateThumbStatus(ctx, mediaID, domain.ThumbStatusUnavailable, nil, nil, nil, nil, nil); err != nil {
			slog.Warn("update thumb status unavailable failed", "media_id", mediaID, "err", err)
		}
		return
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(obj.ContentType, ";")[0]))
	isVideo := strings.HasPrefix(ct, "video/")
	if isVideo && !s.HasFFmpeg() {
		if _, err := s.uploads.UpdateThumbStatus(ctx, mediaID, domain.ThumbStatusUnavailable, nil, nil, nil, nil, nil); err != nil {
			slog.Warn("update thumb status unavailable failed", "media_id", mediaID, "err", err)
		}
		return
	}
	if updated, err := s.uploads.UpdateThumbStatus(ctx, mediaID, domain.ThumbStatusPending, nil, nil, nil, nil, nil); err != nil {
		slog.Warn("update thumb status pending failed", "media_id", mediaID, "err", err)
	} else if !updated {
		return
	}

	var jpegBytes []byte
	var w, h int
	if isVideo {
		jpegBytes, w, h, err = s.generateVideoPoster(ctx, obj)
	} else {
		jpegBytes, w, h, err = s.generateImageThumb(ctx, obj)
	}
	if err != nil || len(jpegBytes) == 0 {
		s.recordFailure(mediaID)
		if _, uerr := s.uploads.UpdateThumbStatus(ctx, mediaID, domain.ThumbStatusFailed, nil, nil, nil, nil, nil); uerr != nil {
			slog.Warn("update thumb status failed errored", "media_id", mediaID, "err", uerr)
			s.resetPendingThumbnail(mediaID)
		}
		return
	}

	thumbKey := thumbnailObjectKey(obj.ObjectKey)
	thumbCT := "image/jpeg"
	thumbSize := int64(len(jpegBytes))
	if err := s.storage.PutObjectStream(ctx, thumbKey, thumbCT, bytes.NewReader(jpegBytes), thumbSize); err != nil {
		s.recordFailure(mediaID)
		if _, uerr := s.uploads.UpdateThumbStatus(ctx, mediaID, domain.ThumbStatusFailed, nil, nil, nil, nil, nil); uerr != nil {
			slog.Warn("update thumb status failed after put errored", "media_id", mediaID, "err", uerr)
			s.resetPendingThumbnail(mediaID)
		}
		return
	}
	updated, err := s.uploads.UpdateThumbStatus(ctx, mediaID, domain.ThumbStatusReady, &thumbKey, &thumbCT, &thumbSize, &w, &h)
	if err != nil {
		slog.Warn("update thumb status ready failed", "media_id", mediaID, "err", err)
		// Leave the row stuck in pending is fatal until restart: reset it so
		// the next read path can reschedule generation.
		s.resetPendingThumbnail(mediaID)
		return
	}
	if !updated {
		// The original object was deleted or marked orphan concurrently while we
		// were generating; remove the derived file so it does not leak.
		_ = s.storage.RemoveObject(ctx, obj.Bucket, thumbKey)
		return
	}
	s.clearFailure(mediaID)
}

func (s *ThumbnailService) generateImageThumb(ctx context.Context, obj repo.MediaObject) ([]byte, int, int, error) {
	rc, err := s.storage.OpenObjectRange(ctx, obj.Bucket, obj.ObjectKey, 0, -1)
	if err != nil {
		return nil, 0, 0, err
	}
	raw, readErr := io.ReadAll(io.LimitReader(rc, domain.MaxMediaObjectBytes+1))
	rc.Close()
	if readErr != nil {
		return nil, 0, 0, readErr
	}
	if int64(len(raw)) > domain.MaxMediaObjectBytes {
		return nil, 0, 0, os.ErrInvalid
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > thumbMaxImagePixels {
		return nil, 0, 0, os.ErrInvalid
	}

	src, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, err
	}
	orient := readImageOrientation(format, raw)
	raw = nil // release compressed bytes before orientation/scaling allocations
	if orient > 1 && orient <= 8 {
		src = applyOrientation(src, orient)
	}
	return encodeScaledJPEG(src, thumbMaxLongEdge, thumbJPEGQuality)
}

// readImageOrientation extracts EXIF Orientation (1..8) for JPEG, PNG (eXIf),
// and WebP (EXIF RIFF chunk). Returns 1 when absent or malformed.
func readImageOrientation(format string, data []byte) int {
	switch format {
	case "jpeg":
		return readJPEGOrientation(data)
	case "png":
		return readPNGOrientation(data)
	case "webp":
		return readWebPOrientation(data)
	default:
		return 1
	}
}

func readPNGOrientation(data []byte) int {
	if len(data) < 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
		return 1
	}
	pos := 8
	for pos+12 <= len(data) {
		chunkLen := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		chunkType := string(data[pos+4 : pos+8])
		dataStart := pos + 8
		dataEnd := dataStart + chunkLen
		if chunkLen < 0 || dataEnd+4 > len(data) {
			return 1
		}
		if chunkType == "eXIf" {
			return parseTIFFOrientation(data[dataStart:dataEnd])
		}
		if chunkType == "IEND" {
			return 1
		}
		pos = dataEnd + 4
	}
	return 1
}

func readWebPOrientation(data []byte) int {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 1
	}
	pos := 12
	for pos+8 <= len(data) {
		fourCC := string(data[pos : pos+4])
		chunkLen := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		dataStart := pos + 8
		dataEnd := dataStart + chunkLen
		if chunkLen < 0 || dataEnd > len(data) {
			return 1
		}
		if fourCC == "EXIF" {
			payload := data[dataStart:dataEnd]
			if len(payload) >= 6 && string(payload[:6]) == "Exif\x00\x00" {
				payload = payload[6:]
			}
			return parseTIFFOrientation(payload)
		}
		pos = dataEnd + (chunkLen & 1) // RIFF chunks are padded to even byte boundaries
	}
	return 1
}

// readJPEGOrientation extracts EXIF Orientation (1..8) from raw JPEG bytes.
// Returns 1 when absent or malformed.
func readJPEGOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return 1
		}
		marker := data[pos+1]
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 && segLen >= 16 {
			payload := data[pos+4 : pos+2+segLen]
			if len(payload) >= 14 && string(payload[:6]) == "Exif\x00\x00" {
				return parseTIFFOrientation(payload[6:])
			}
		}
		pos += 2 + segLen
	}
	return 1
}

func parseTIFFOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 0x002A {
		return 1
	}
	ifdOff := int(bo.Uint32(tiff[4:8]))
	if ifdOff < 8 || ifdOff+2 > len(tiff) {
		return 1
	}
	count := int(bo.Uint16(tiff[ifdOff : ifdOff+2]))
	entryPos := ifdOff + 2
	for i := 0; i < count && entryPos+12 <= len(tiff); i++ {
		tag := bo.Uint16(tiff[entryPos : entryPos+2])
		if tag == 0x0112 {
			val := int(bo.Uint16(tiff[entryPos+8 : entryPos+10]))
			if val >= 1 && val <= 8 {
				return val
			}
			return 1
		}
		entryPos += 12
	}
	return 1
}

// applyOrientation transforms src pixels according to EXIF Orientation (2..8).
func applyOrientation(src image.Image, orient int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	var dst *image.RGBA
	if orient >= 5 && orient <= 8 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	} else {
		dst = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := src.At(b.Min.X+x, b.Min.Y+y)
			switch orient {
			case 2: // flip horizontal
				dst.Set(w-1-x, y, c)
			case 3: // rotate 180
				dst.Set(w-1-x, h-1-y, c)
			case 4: // flip vertical
				dst.Set(x, h-1-y, c)
			case 5: // transpose
				dst.Set(y, x, c)
			case 6: // rotate 90 CW
				dst.Set(h-1-y, x, c)
			case 7: // transverse
				dst.Set(h-1-y, w-1-x, c)
			case 8: // rotate 270 CW
				dst.Set(y, w-1-x, c)
			default:
				dst.Set(x, y, c)
			}
		}
	}
	return dst
}

func (s *ThumbnailService) generateVideoPoster(ctx context.Context, obj repo.MediaObject) ([]byte, int, int, error) {
	rc, err := s.storage.OpenObjectRange(ctx, obj.Bucket, obj.ObjectKey, 0, -1)
	if err != nil {
		return nil, 0, 0, err
	}
	tmpIn, err := os.CreateTemp("", "dearbaby-vid-*")
	if err != nil {
		rc.Close()
		return nil, 0, 0, err
	}
	inPath := tmpIn.Name()
	defer os.Remove(inPath)
	written, copyErr := io.Copy(tmpIn, io.LimitReader(rc, domain.MaxMediaObjectBytes+1))
	rc.Close()
	tmpIn.Close()
	if copyErr != nil {
		return nil, 0, 0, copyErr
	}
	if written > domain.MaxMediaObjectBytes {
		return nil, 0, 0, os.ErrInvalid
	}

	for _, seek := range []string{"0", "0.5"} {
		out, err := s.extractFrame(ctx, inPath, seek)
		if err == nil && len(out) > 0 {
			cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(out))
			if cfgErr != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > thumbMaxImagePixels {
				continue
			}
			src, _, decErr := image.Decode(bytes.NewReader(out))
			if decErr == nil {
				return encodeScaledJPEG(src, thumbMaxLongEdge, thumbJPEGQuality)
			}
		}
	}
	return nil, 0, 0, os.ErrInvalid
}

func (s *ThumbnailService) extractFrame(ctx context.Context, inPath, seek string) ([]byte, error) {
	if s.frameExtractor != nil {
		return s.frameExtractor(ctx, inPath, seek)
	}
	return s.runFFmpegFrame(ctx, inPath, seek)
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, io.ErrShortBuffer
	}
	return l.buf.Write(p)
}

func (s *ThumbnailService) runFFmpegFrame(ctx context.Context, inPath, seek string) ([]byte, error) {
	fctx, cancel := context.WithTimeout(ctx, ffmpegTimeout)
	defer cancel()
	cmd := exec.CommandContext(
		fctx,
		s.ffmpegPath,
		"-hide_banner",
		"-loglevel", "error",
		"-ss", seek,
		"-i", inPath,
		"-frames:v", "1",
		"-vf", "scale='min(960,iw)':'min(960,ih)':force_original_aspect_ratio=decrease",
		"-f", "image2pipe",
		"-vcodec", "mjpeg",
		"pipe:1",
	)
	out := &limitedBuffer{max: thumbMaxFFmpegOutputBytes}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.buf.Bytes(), nil
}

// encodeScaledJPEG composites src onto a white background, downscales so the
// long edge is <= maxLongEdge (without upscaling), and encodes JPEG.
func encodeScaledJPEG(src image.Image, maxLongEdge, quality int) ([]byte, int, int, error) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, 0, 0, os.ErrInvalid
	}
	dw, dh := sw, sh
	if sw >= sh && sw > maxLongEdge {
		dw = maxLongEdge
		dh = max(1, sh*maxLongEdge/sw)
	} else if sh > sw && sh > maxLongEdge {
		dh = maxLongEdge
		dw = max(1, sw*maxLongEdge/sh)
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	if dw == sw && dh == sh {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	} else {
		scaleBilinear(dst, src)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), dw, dh, nil
}

func scaleBilinear(dst *image.RGBA, src image.Image) {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dw, dh := dst.Bounds().Dx(), dst.Bounds().Dy()
	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)*float64(sh)/float64(dh) - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := min(y0+1, sh-1)
		wy := sy - float64(y0)
		for x := 0; x < dw; x++ {
			sx := (float64(x)+0.5)*float64(sw)/float64(dw) - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := min(x0+1, sw-1)
			wx := sx - float64(x0)

			c00 := src.At(sb.Min.X+x0, sb.Min.Y+y0)
			c10 := src.At(sb.Min.X+x1, sb.Min.Y+y0)
			c01 := src.At(sb.Min.X+x0, sb.Min.Y+y1)
			c11 := src.At(sb.Min.X+x1, sb.Min.Y+y1)

			r00, g00, b00, a00 := c00.RGBA()
			r10, g10, b10, a10 := c10.RGBA()
			r01, g01, b01, a01 := c01.RGBA()
			r11, g11, b11, a11 := c11.RGBA()

			blend := func(v00, v10, v01, v11 uint32) uint8 {
				top := float64(v00)*(1-wx) + float64(v10)*wx
				bot := float64(v01)*(1-wx) + float64(v11)*wx
				val := (top*(1-wy) + bot*wy) / 257.0
				if val < 0 {
					return 0
				}
				if val > 255 {
					return 255
				}
				return uint8(val + 0.5)
			}
			a := blend(a00, a10, a01, a11)
			r := blend(r00, r10, r01, r11)
			g := blend(g00, g10, g01, g11)
			bl := blend(b00, b10, b01, b11)
			// Composite premultiplied RGBA over white background.
			invA := 255 - int(a)
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(min(255, int(r)+invA)),
				G: uint8(min(255, int(g)+invA)),
				B: uint8(min(255, int(bl)+invA)),
				A: 255,
			})
		}
	}
}
