package service

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

func TestThumbnailServiceStopWaitsForWorkers(t *testing.T) {
	s := &ThumbnailService{
		queue:    make(chan string, thumbQueueSize),
		inflight: make(map[string]struct{}),
		stopCh:   make(chan struct{}),
	}
	s.wg.Add(1)
	go s.worker()

	done := make(chan struct{})
	go func() {
		s.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return after the worker exited")
	}

	// Stop is idempotent: a second call must also return promptly.
	again := make(chan struct{})
	go func() {
		s.Stop()
		close(again)
	}()
	select {
	case <-again:
	case <-time.After(2 * time.Second):
		t.Fatal("second Stop call did not return")
	}

	// A nil service (no uploads/storage configured) must tolerate Stop.
	var nilSvc *ThumbnailService
	nilSvc.Stop()
}

// fakeObjectStore implements only the ObjectStore methods the thumbnail
// pipeline calls; the embedded nil interface panics on any other use.
type fakeObjectStore struct {
	repo.ObjectStore
	objects map[string][]byte
	removed []string
}

func newFakeObjectStore() *fakeObjectStore {
	return &fakeObjectStore{objects: map[string][]byte{}}
}

func (f *fakeObjectStore) OpenObjectRange(_ context.Context, _, key string, _, _ int64) (io.ReadCloser, error) {
	data, ok := f.objects[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (f *fakeObjectStore) PutObjectStream(_ context.Context, key, _ string, body io.Reader, _ int64) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	f.objects[key] = data
	return nil
}

func (f *fakeObjectStore) RemoveObject(_ context.Context, _, key string) error {
	f.removed = append(f.removed, key)
	delete(f.objects, key)
	return nil
}

func solidImage(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func encodeTestJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEncodeScaledJPEGDownscaleAndNoUpscale(t *testing.T) {
	big := solidImage(2000, 1000, color.RGBA{R: 200, G: 10, B: 10, A: 255})
	out, w, h, err := encodeScaledJPEG(big, 960, 80)
	if err != nil {
		t.Fatal(err)
	}
	if w != 960 || h != 480 {
		t.Fatalf("scaled dims = %dx%d, want 960x480", w, h)
	}
	dec, format, err := image.Decode(bytes.NewReader(out))
	if err != nil || format != "jpeg" {
		t.Fatalf("decode scaled thumb: format=%q err=%v", format, err)
	}
	if b := dec.Bounds(); b.Dx() != 960 || b.Dy() != 480 {
		t.Fatalf("decoded dims = %dx%d, want 960x480", b.Dx(), b.Dy())
	}

	small := solidImage(100, 50, color.RGBA{R: 10, G: 200, B: 10, A: 255})
	_, w, h, err = encodeScaledJPEG(small, 960, 80)
	if err != nil {
		t.Fatal(err)
	}
	if w != 100 || h != 50 {
		t.Fatalf("small dims = %dx%d, want no upscale 100x50", w, h)
	}
}

func TestEncodeScaledJPEGTransparentOnWhite(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8)) // fully transparent
	out, _, _, err := encodeScaledJPEG(img, 960, 80)
	if err != nil {
		t.Fatal(err)
	}
	dec, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, a := dec.At(0, 0).RGBA()
	if a>>8 != 255 || uint8(r>>8) < 250 || uint8(g>>8) < 250 || uint8(b>>8) < 250 {
		t.Fatalf("transparent corner composited to (%d,%d,%d,a=%d), want near-white opaque",
			uint8(r>>8), uint8(g>>8), uint8(b>>8), a>>8)
	}
}

func TestApplyOrientationRotate90CW(t *testing.T) {
	// 3x2 source where R = 10*x + y encodes the pixel coordinates.
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 3; x++ {
			src.Set(x, y, color.RGBA{R: uint8(10*x + y), A: 255})
		}
	}
	out := applyOrientation(src, 6) // rotate 90 CW: (x,y) -> (h-1-y, x)
	if b := out.Bounds(); b.Dx() != 2 || b.Dy() != 3 {
		t.Fatalf("oriented dims = %dx%d, want 2x3", b.Dx(), b.Dy())
	}
	cases := []struct{ dx, dy, wantR int }{
		{1, 0, 0},  // src (0,0)
		{1, 2, 20}, // src (2,0)
		{0, 0, 1},  // src (0,1)
		{0, 2, 21}, // src (2,1)
	}
	for _, tc := range cases {
		r, _, _, _ := out.At(tc.dx, tc.dy).RGBA()
		if got := int(uint8(r >> 8)); got != tc.wantR {
			t.Fatalf("dst(%d,%d) R=%d, want %d", tc.dx, tc.dy, got, tc.wantR)
		}
	}
}

func TestReadJPEGOrientationFromEXIF(t *testing.T) {
	plain := encodeTestJPEG(t, solidImage(4, 4, color.White))
	if got := readJPEGOrientation(plain); got != 1 {
		t.Fatalf("no-EXIF orientation = %d, want 1", got)
	}

	// Little-endian TIFF: one IFD entry, Orientation (0x0112) SHORT = 6.
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0}
	entry := make([]byte, 12)
	binary.LittleEndian.PutUint16(entry[0:2], 0x0112)
	binary.LittleEndian.PutUint16(entry[2:4], 3) // SHORT
	binary.LittleEndian.PutUint32(entry[4:8], 1) // count
	binary.LittleEndian.PutUint16(entry[8:10], 6)
	tiff = append(tiff, entry...)
	tiff = append(tiff, 0, 0, 0, 0)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}
	withEXIF := append([]byte{}, plain[:2]...)
	withEXIF = append(withEXIF, seg...)
	withEXIF = append(withEXIF, payload...)
	withEXIF = append(withEXIF, plain[2:]...)

	if got := readJPEGOrientation(withEXIF); got != 6 {
		t.Fatalf("EXIF orientation = %d, want 6", got)
	}
	// The stdlib decoder must still decode the spliced JPEG.
	if _, _, err := image.Decode(bytes.NewReader(withEXIF)); err != nil {
		t.Fatalf("decode EXIF-spliced JPEG: %v", err)
	}
}

func TestGenerateImageThumbWebPFixtures(t *testing.T) {
	for _, name := range []string{"tiny_lossy.webp", "tiny_lossless.webp"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			store := newFakeObjectStore()
			store.objects["photo.webp"] = data
			svc := &ThumbnailService{storage: store}
			obj := repo.MediaObject{ObjectKey: "photo.webp", ContentType: "image/webp"}
			out, w, h, err := svc.generateImageThumb(context.Background(), obj)
			if err != nil {
				t.Fatalf("generateImageThumb(webp): %v", err)
			}
			if w != 24 || h != 12 {
				t.Fatalf("webp thumb dims = %dx%d, want 24x12 (no upscale)", w, h)
			}
			if _, format, err := image.Decode(bytes.NewReader(out)); err != nil || format != "jpeg" {
				t.Fatalf("webp thumb not jpeg: format=%q err=%v", format, err)
			}
		})
	}
}

func TestGenerateImageThumbCorruptAndTransparentPNG(t *testing.T) {
	store := newFakeObjectStore()
	svc := &ThumbnailService{storage: store}

	store.objects["bad.jpg"] = []byte("this is not an image")
	if _, _, _, err := svc.generateImageThumb(context.Background(), repo.MediaObject{ObjectKey: "bad.jpg"}); err == nil {
		t.Fatal("corrupt image: want error, got nil")
	}

	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.SetNRGBA(4, 4, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	store.objects["t.png"] = buf.Bytes()
	out, w, h, err := svc.generateImageThumb(context.Background(), repo.MediaObject{ObjectKey: "t.png", ContentType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if w != 8 || h != 8 {
		t.Fatalf("png thumb dims = %dx%d, want 8x8", w, h)
	}
	dec, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := dec.At(0, 0).RGBA()
	if uint8(r>>8) < 250 || uint8(g>>8) < 250 || uint8(b>>8) < 250 {
		t.Fatalf("transparent PNG corner = (%d,%d,%d), want near-white", uint8(r>>8), uint8(g>>8), uint8(b>>8))
	}
}

func TestGenerateImageThumbAppliesEXIFOrientation(t *testing.T) {
	// 40x20 JPEG (red left half) with Orientation=6 must come out 20x40
	// with the red half rotated to the top half.
	src := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			c := color.RGBA{B: 255, A: 255}
			if x < 20 {
				c = color.RGBA{R: 255, A: 255}
			}
			src.Set(x, y, c)
		}
	}
	plain := encodeTestJPEG(t, src)
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0}
	entry := make([]byte, 12)
	binary.LittleEndian.PutUint16(entry[0:2], 0x0112)
	binary.LittleEndian.PutUint16(entry[2:4], 3)
	binary.LittleEndian.PutUint32(entry[4:8], 1)
	binary.LittleEndian.PutUint16(entry[8:10], 6)
	tiff = append(tiff, entry...)
	tiff = append(tiff, 0, 0, 0, 0)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	withEXIF := append([]byte{}, plain[:2]...)
	withEXIF = append(withEXIF, 0xFF, 0xE1, byte((len(payload)+2)>>8), byte(len(payload)+2))
	withEXIF = append(withEXIF, payload...)
	withEXIF = append(withEXIF, plain[2:]...)

	store := newFakeObjectStore()
	store.objects["p.jpg"] = withEXIF
	svc := &ThumbnailService{storage: store}
	out, w, h, err := svc.generateImageThumb(context.Background(), repo.MediaObject{ObjectKey: "p.jpg", ContentType: "image/jpeg"})
	if err != nil {
		t.Fatal(err)
	}
	if w != 20 || h != 40 {
		t.Fatalf("oriented thumb dims = %dx%d, want 20x40", w, h)
	}
	dec, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, _, b, _ := dec.At(10, 5).RGBA() // top half center: was left half (red)
	if uint8(r>>8) < 200 || uint8(b>>8) > 80 {
		t.Fatalf("top-half = (%d,_,%d), want reddish after 90CW rotation", uint8(r>>8), uint8(b>>8))
	}
	r, _, b, _ = dec.At(10, 35).RGBA() // bottom half center: was right half (blue)
	if uint8(b>>8) < 200 || uint8(r>>8) > 80 {
		t.Fatalf("bottom-half = (%d,_,%d), want bluish after 90CW rotation", uint8(r>>8), uint8(b>>8))
	}
}

func TestIsThumbnailEligiblePurposeMatrix(t *testing.T) {
	cases := []struct {
		purpose, ct string
		want        bool
	}{
		{"baby_album", "image/jpeg", true},
		{"baby_album", "video/mp4", true},
		{"baby_album", "video/quicktime", true},
		{"diary_photo", "image/webp", true},
		{"diary_photo", "video/mp4", true},
		{"diaper_photo", "image/png", true},
		{"health_photo", "image/jpeg", true},
		{"health_document", "image/jpeg", true},
		{"health_document", "application/pdf", false},
		{"baby_album", "application/pdf", false},
		{"baby_avatar", "image/jpeg", false},
		{"feedback_screenshot", "image/png", false},
		{"medical_export", "application/zip", false},
		{"db_backup", "application/gzip", false},
		{"baby_album", "text/plain", false},
		{"baby_album", "IMAGE/JPEG; charset=binary", true},
	}
	for _, tc := range cases {
		if got := IsThumbnailEligiblePurpose(tc.purpose, tc.ct); got != tc.want {
			t.Fatalf("IsThumbnailEligiblePurpose(%q,%q) = %v, want %v", tc.purpose, tc.ct, got, tc.want)
		}
	}
}

func TestThumbnailEnqueueDedupeAndStatusGate(t *testing.T) {
	svc := &ThumbnailService{
		uploads:  &repo.UploadRepo{},
		storage:  newFakeObjectStore(),
		queue:    make(chan string, 8),
		inflight: make(map[string]struct{}),
		stopCh:   make(chan struct{}),
	}
	svc.Enqueue("id1")
	svc.Enqueue("id1") // duplicate while queued: dropped by singleflight
	svc.Enqueue("id2")
	svc.Enqueue("") // empty ignored
	if got := len(svc.queue); got != 2 {
		t.Fatalf("queue len = %d, want 2 (singleflight dedupe)", got)
	}

	// Status gate: none and failed lazily enqueue on read paths (failed is
	// bounded by the worker's per-item failure cooldown, so a transient
	// failure recovers instead of stranding the thumbnail forever).
	var got []string
	ConfigureThumbnailEnqueuer(func(id string) { got = append(got, id) })
	EnqueueThumbnailForStatus(domain.ThumbStatusNone, "a")
	EnqueueThumbnailForStatus(domain.ThumbStatusFailed, "b")
	EnqueueThumbnailForStatus(domain.ThumbStatusReady, "c")
	EnqueueThumbnailForStatus(domain.ThumbStatusPending, "d")
	EnqueueThumbnailForStatus(domain.ThumbStatusUnavailable, "e")
	EnqueueThumbnailForStatus("", "f")                    // empty normalizes to none
	EnqueueThumbnailForStatus(domain.ThumbStatusNone, "") // empty id ignored
	want := []string{"a", "b", "f"}
	if len(got) != len(want) {
		t.Fatalf("lazy enqueues = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("lazy enqueues = %v, want %v", got, want)
		}
	}
}

func TestGenerateVideoPosterMockExtractorFallback(t *testing.T) {
	frame := encodeTestJPEG(t, solidImage(1600, 900, color.RGBA{R: 10, G: 10, B: 200, A: 255}))
	var seeks []string
	store := newFakeObjectStore()
	store.objects["v.mp4"] = []byte("fake-video-bytes")
	svc := &ThumbnailService{storage: store, ffmpegPath: "/fake/ffmpeg"}
	svc.frameExtractor = func(_ context.Context, _, seek string) ([]byte, error) {
		seeks = append(seeks, seek)
		if seek == "0" {
			return nil, errors.New("no frame at 0")
		}
		return frame, nil
	}
	out, w, h, err := svc.generateVideoPoster(context.Background(), repo.MediaObject{ObjectKey: "v.mp4", ContentType: "video/mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if w != 960 || h != 540 {
		t.Fatalf("poster dims = %dx%d, want 960x540", w, h)
	}
	if _, format, _ := image.Decode(bytes.NewReader(out)); format != "jpeg" {
		t.Fatalf("poster format = %q, want jpeg", format)
	}
	if len(seeks) != 2 || seeks[0] != "0" || seeks[1] != "0.5" {
		t.Fatalf("seeks = %v, want [0 0.5] fallback", seeks)
	}

	svc.frameExtractor = func(_ context.Context, _, _ string) ([]byte, error) {
		return nil, errors.New("decode failed")
	}
	if _, _, _, err := svc.generateVideoPoster(context.Background(), repo.MediaObject{ObjectKey: "v.mp4"}); err == nil {
		t.Fatal("all seeks failing: want error, got nil")
	}
}

func TestGenerateVideoPosterRealFFmpeg(t *testing.T) {
	ffmpeg := DetectFFmpeg()
	if ffmpeg == "" {
		t.Skip("ffmpeg not available; video poster degradation covered by unavailable path")
	}
	tmp := filepath.Join(t.TempDir(), "clip.mp4")
	cmd := exec.Command(ffmpeg, "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=red:s=64x48",
		"-frames:v", "3", "-pix_fmt", "yuv420p", tmp)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg fixture generation failed: %v (%s)", err, out)
	}
	data, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	store := newFakeObjectStore()
	store.objects["clip.mp4"] = data
	svc := &ThumbnailService{storage: store, ffmpegPath: ffmpeg}
	out, w, h, err := svc.generateVideoPoster(context.Background(), repo.MediaObject{ObjectKey: "clip.mp4", ContentType: "video/mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if w != 64 || h != 48 {
		t.Fatalf("real poster dims = %dx%d, want 64x48", w, h)
	}
	if _, format, _ := image.Decode(bytes.NewReader(out)); format != "jpeg" {
		t.Fatalf("real poster format = %q, want jpeg", format)
	}
}

func TestDetectFFmpegEnvOverride(t *testing.T) {
	t.Setenv("FFMPEG_PATH", "/definitely/not/a-real-ffmpeg-binary")
	if got := DetectFFmpeg(); got != "" {
		t.Fatalf("bogus FFMPEG_PATH resolved to %q, want empty", got)
	}
	t.Setenv("FFMPEG_PATH", "true")
	if got := DetectFFmpeg(); got == "" {
		t.Fatal("FFMPEG_PATH=true should resolve via PATH")
	}
}

func TestRemoveObjectWithThumbnail(t *testing.T) {
	ctx := context.Background()

	store := newFakeObjectStore()
	store.objects["a.jpg"] = []byte("orig")
	store.objects["a.jpg.thumb.jpg"] = []byte("thumb")
	removeObjectWithThumbnail(ctx, store, "", "a.jpg", nil)
	if len(store.objects) != 0 {
		t.Fatalf("derived-key cleanup left %v, removed=%v", store.objects, store.removed)
	}

	store2 := newFakeObjectStore()
	store2.objects["b.jpg"] = []byte("orig")
	store2.objects["custom/thumb-b.jpg"] = []byte("thumb")
	thumbKey := "custom/thumb-b.jpg"
	removeObjectWithThumbnail(ctx, store2, "", "b.jpg", &thumbKey)
	if len(store2.objects) != 0 {
		t.Fatalf("recorded-key cleanup left %v, removed=%v", store2.objects, store2.removed)
	}
}

func TestGenerateImageThumbRejectsDecompressionBombHeader(t *testing.T) {
	// Craft a minimal valid PNG IHDR claiming 20000x20000 (400MP > 64MP cap)
	// so image.DecodeConfig rejects it before image.Decode allocates memory.
	var hdr bytes.Buffer
	hdr.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], 20000)
	binary.BigEndian.PutUint32(ihdr[4:8], 20000)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // RGB
	hdr.Write([]byte{0, 0, 0, 13})
	hdr.WriteString("IHDR")
	hdr.Write(ihdr)
	hdr.Write([]byte{0, 0, 0, 0}) // dummy CRC (DecodeConfig reads dimensions before CRC)

	store := newFakeObjectStore()
	store.objects["bomb.png"] = hdr.Bytes()
	svc := &ThumbnailService{storage: store}
	if _, _, _, err := svc.generateImageThumb(context.Background(), repo.MediaObject{ObjectKey: "bomb.png", ContentType: "image/png"}); err == nil {
		t.Fatal("400MP PNG header: want error, got nil")
	}
}

// fakeThumbRepo implements thumbnailStore for deterministic worker failure
// tests without a database.
type fakeThumbRepo struct {
	mu          sync.Mutex
	obj         repo.MediaObject
	status      string
	transitions []string
	readyErr    error
	resetCalls  int
	resetAll    int
}

func (f *fakeThumbRepo) GetMediaObject(_ context.Context, _ string) (repo.MediaObject, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	obj := f.obj
	obj.ThumbStatus = f.status
	return obj, nil
}

func (f *fakeThumbRepo) UpdateThumbStatus(_ context.Context, _ string, status string, _ *string, _ *string, _ *int64, _, _ *int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if status == domain.ThumbStatusReady && f.readyErr != nil {
		return false, f.readyErr
	}
	f.status = status
	f.transitions = append(f.transitions, status)
	return true, nil
}

func (f *fakeThumbRepo) ResetPendingThumbnail(_ context.Context, _ string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resetCalls++
	if f.status != domain.ThumbStatusPending {
		return false, nil
	}
	f.status = domain.ThumbStatusNone
	f.transitions = append(f.transitions, "reset-pending")
	return true, nil
}

func (f *fakeThumbRepo) ResetAllPendingThumbnails(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resetAll++
	if f.status != domain.ThumbStatusPending {
		return 0, nil
	}
	f.status = domain.ThumbStatusNone
	return 1, nil
}

func (f *fakeThumbRepo) MarkIneligibleThumbnailsUnavailable(_ context.Context) (int64, error) {
	return 0, nil
}

func (f *fakeThumbRepo) ListPendingThumbnailIDs(_ context.Context, _ string, _ int) ([]string, error) {
	return nil, nil
}

func waitForThumbStatus(t *testing.T, repo *fakeThumbRepo, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		repo.mu.Lock()
		got := repo.status
		repo.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("thumb status never became %q", want)
}

func TestThumbnailReadyUpdateErrorResetsPending(t *testing.T) {
	img := solidImage(16, 12, color.RGBA{R: 120, G: 40, B: 20, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	store := newFakeObjectStore()
	store.objects["p.png"] = buf.Bytes()
	fake := &fakeThumbRepo{
		obj: repo.MediaObject{
			ID: "m1", ObjectKey: "p.png", Bucket: "b", Status: "active",
			Purpose: domain.StoragePurposeBabyAlbum, ContentType: "image/png",
		},
		readyErr: errors.New("ready update failed"),
	}
	svc := &ThumbnailService{uploads: fake, storage: store}
	svc.process("m1")

	if fake.status != domain.ThumbStatusNone {
		t.Fatalf("status after ready-update failure = %q, want none", fake.status)
	}
	if fake.resetCalls != 1 {
		t.Fatalf("resetPendingThumbnail calls = %d, want 1", fake.resetCalls)
	}
}

func TestThumbnailWorkerPanicResetsPending(t *testing.T) {
	store := newFakeObjectStore()
	store.objects["v.mp4"] = []byte("fake-video")
	fake := &fakeThumbRepo{
		obj: repo.MediaObject{
			ID: "v1", ObjectKey: "v.mp4", Bucket: "b", Status: "active",
			Purpose: domain.StoragePurposeBabyAlbum, ContentType: "video/mp4",
		},
	}
	svc := &ThumbnailService{
		uploads:    fake,
		storage:    store,
		ffmpegPath: "/fake/ffmpeg",
		queue:      make(chan string, 4),
		inflight:   make(map[string]struct{}),
		stopCh:     make(chan struct{}),
	}
	svc.frameExtractor = func(context.Context, string, string) ([]byte, error) {
		panic("boom")
	}
	svc.wg.Add(1)
	go svc.worker()
	svc.Enqueue("v1")
	waitForThumbStatus(t, fake, domain.ThumbStatusNone)
	svc.Stop()

	fake.mu.Lock()
	defer fake.mu.Unlock()
	sawPending := false
	for _, st := range fake.transitions {
		if st == domain.ThumbStatusPending {
			sawPending = true
		}
	}
	if !sawPending || fake.resetCalls != 1 {
		t.Fatalf("transitions=%v resetCalls=%d, want pending then reset", fake.transitions, fake.resetCalls)
	}
}

func TestThumbnailBackfillResetsAllPendingOnStartup(t *testing.T) {
	fake := &fakeThumbRepo{status: domain.ThumbStatusPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := &ThumbnailService{
		uploads:  fake,
		storage:  newFakeObjectStore(),
		queue:    make(chan string, 4),
		inflight: make(map[string]struct{}),
		stopCh:   make(chan struct{}),
		stopCtx:  ctx,
	}
	svc.backfillExisting()
	if fake.resetAll != 1 {
		t.Fatalf("ResetAllPendingThumbnails calls = %d, want 1", fake.resetAll)
	}
	if fake.status != domain.ThumbStatusNone {
		t.Fatalf("status after startup backfill = %q, want none", fake.status)
	}
}
