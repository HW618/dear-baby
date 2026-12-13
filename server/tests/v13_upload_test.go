package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
)

func TestV13_TUSUploadResumeAndMediaRange(t *testing.T) {
	h := setupHarness(t)
	token, _, _, babyID := h.registerTestFamily("tus-v13")
	auth := map[string]string{"Authorization": "Bearer " + token}

	data := bytes.Repeat([]byte("dear-baby-tus-"), 2000) // ~28KB
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	create := h.doReq("POST", "/api/v1/babies/"+babyID+"/uploads", map[string]any{
		"purpose":      "diaper_photo",
		"filename":     "diaper.jpg",
		"content_type": "image/jpeg",
		"size_bytes":   len(data),
		"sha256":       hash,
	}, auth)
	if create.Code != http.StatusCreated {
		t.Fatalf("create upload = %d body=%s", create.Code, create.Body.String())
	}
	var created struct {
		UploadID    string `json:"upload_id"`
		UploadURL   string `json:"upload_url"`
		UploadToken string `json:"upload_token"`
		SizeBytes   int64  `json:"size_bytes"`
		OffsetBytes int64  `json:"offset_bytes"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.UploadID == "" || created.UploadToken == "" || created.UploadURL != "/api/v1/uploads/"+created.UploadID {
		t.Fatalf("unexpected session: %+v", created)
	}

	patch := func(offset int, chunk []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest("PATCH", created.UploadURL, bytes.NewReader(chunk))
		req.Header.Set("Upload-Token", created.UploadToken)
		req.Header.Set("Tus-Resumable", "1.0.0")
		req.Header.Set("Upload-Offset", strconv.Itoa(offset))
		req.Header.Set("Content-Type", "application/offset+octet-stream")
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, req)
		return rec
	}

	head := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest("HEAD", created.UploadURL, nil)
		req.Header.Set("Upload-Token", created.UploadToken)
		req.Header.Set("Tus-Resumable", "1.0.0")
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, req)
		return rec
	}

	// Wrong offset must return 409 with the server's real offset.
	mismatch := patch(10, data[:10])
	if mismatch.Code != http.StatusConflict {
		t.Fatalf("offset mismatch = %d body=%s", mismatch.Code, mismatch.Body.String())
	}
	if mismatch.Header().Get("Upload-Offset") != "0" {
		t.Fatalf("expected Upload-Offset: 0, got %q", mismatch.Header().Get("Upload-Offset"))
	}

	first := data[:len(data)/2]
	if rec := patch(0, first); rec.Code != http.StatusNoContent {
		t.Fatalf("first chunk = %d body=%s", rec.Code, rec.Body.String())
	}
	headRec := head()
	if headRec.Code != http.StatusOK || headRec.Header().Get("Upload-Offset") != strconv.Itoa(len(first)) {
		t.Fatalf("head after first chunk = %d offset=%q", headRec.Code, headRec.Header().Get("Upload-Offset"))
	}

	second := data[len(data)/2:]
	if rec := patch(len(first), second); rec.Code != http.StatusNoContent {
		t.Fatalf("second chunk = %d body=%s", rec.Code, rec.Body.String())
	}

	complete := h.doReq("POST", created.UploadURL+"/complete", map[string]any{"sha256": hash}, map[string]string{
		"Upload-Token": created.UploadToken,
	})
	if complete.Code != http.StatusOK {
		t.Fatalf("complete = %d body=%s", complete.Code, complete.Body.String())
	}
	var done struct {
		StorageObjectID string `json:"storage_object_id"`
		ContentType     string `json:"content_type"`
		SizeBytes       int64  `json:"size_bytes"`
		SHA256          string `json:"sha256"`
		URL             string `json:"url"`
	}
	if err := json.Unmarshal(complete.Body.Bytes(), &done); err != nil {
		t.Fatal(err)
	}
	if done.StorageObjectID == "" || done.SHA256 != hash || done.SizeBytes != int64(len(data)) {
		t.Fatalf("unexpected complete response: %+v", done)
	}
	if !strings.HasPrefix(done.URL, "/api/v1/media/"+done.StorageObjectID+"?exp=") {
		t.Fatalf("media url must be a relative signed proxy URL, got %q", done.URL)
	}

	// Idempotent complete returns the same object.
	again := h.doReq("POST", created.UploadURL+"/complete", map[string]any{}, map[string]string{
		"Upload-Token": created.UploadToken,
	})
	if again.Code != http.StatusOK || !strings.Contains(again.Body.String(), done.StorageObjectID) {
		t.Fatalf("idempotent complete = %d body=%s", again.Code, again.Body.String())
	}

	// Full media read.
	full := httptest.NewRecorder()
	h.handler.ServeHTTP(full, httptest.NewRequest("GET", done.URL, nil))
	if full.Code != http.StatusOK {
		t.Fatalf("media full = %d body=%s", full.Code, full.Body.String())
	}
	if !bytes.Equal(full.Body.Bytes(), data) {
		t.Fatalf("media body mismatch: %d vs %d bytes", full.Body.Len(), len(data))
	}

	// Range read returns 206 with Content-Range.
	rangeReq := httptest.NewRequest("GET", done.URL, nil)
	rangeReq.Header.Set("Range", "bytes=10-29")
	ranged := httptest.NewRecorder()
	h.handler.ServeHTTP(ranged, rangeReq)
	if ranged.Code != http.StatusPartialContent {
		t.Fatalf("media range = %d body=%s", ranged.Code, ranged.Body.String())
	}
	if got := ranged.Header().Get("Content-Range"); got != "bytes 10-29/"+strconv.Itoa(len(data)) {
		t.Fatalf("Content-Range = %q", got)
	}
	if !bytes.Equal(ranged.Body.Bytes(), data[10:30]) {
		t.Fatalf("range body mismatch")
	}

	// Tampered signature is rejected.
	badURL := strings.Replace(done.URL, "sig=", "sig=AAAA", 1)
	bad := httptest.NewRecorder()
	h.handler.ServeHTTP(bad, httptest.NewRequest("GET", badURL, nil))
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("bad signature = %d body=%s", bad.Code, bad.Body.String())
	}
}

func TestV13_UploadTokenIsolationAndGeoUnavailable(t *testing.T) {
	h := setupHarness(t)
	token, _, _, _ := h.registerTestFamily("tus-scope")
	auth := map[string]string{"Authorization": "Bearer " + token}

	// Member-scoped feedback screenshot.
	data := []byte("feedback-image")
	create := h.doReq("POST", "/api/v1/uploads", map[string]any{
		"purpose":      "feedback_screenshot",
		"filename":     "shot.png",
		"content_type": "image/png",
		"size_bytes":   len(data),
	}, auth)
	if create.Code != http.StatusCreated {
		t.Fatalf("member upload create = %d body=%s", create.Code, create.Body.String())
	}
	var created struct {
		UploadID    string `json:"upload_id"`
		UploadToken string `json:"upload_token"`
	}
	_ = json.Unmarshal(create.Body.Bytes(), &created)

	// The upload token cannot access a different session id.
	req := httptest.NewRequest("HEAD", "/api/v1/uploads/"+created.UploadID+"-other", nil)
	req.Header.Set("Upload-Token", created.UploadToken)
	req.Header.Set("Tus-Resumable", "1.0.0")
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-session token = %d body=%s", rec.Code, rec.Body.String())
	}

	// Geo endpoint must fail clearly when the dataset is absent.
	geo := h.doReq("POST", "/api/v1/geo/reverse", map[string]any{
		"points": []map[string]any{{"lat": 31.2, "lng": 121.5}},
	}, auth)
	if geo.Code != http.StatusServiceUnavailable || !strings.Contains(geo.Body.String(), domain.ErrCodeGeoNotAvailable) {
		t.Fatalf("geo = %d body=%s", geo.Code, geo.Body.String())
	}
	if strings.Contains(geo.Body.String(), "address") {
		t.Fatalf("geo error must not invent an address")
	}
}

func uploadViaTUS(t *testing.T, h *testHarness, token, babyID, purpose, filename, contentType string, data []byte) (objectID, hash string) {
	t.Helper()
	sum := sha256.Sum256(data)
	hash = hex.EncodeToString(sum[:])
	auth := map[string]string{"Authorization": "Bearer " + token}
	create := h.doReq("POST", "/api/v1/babies/"+babyID+"/uploads", map[string]any{
		"purpose": purpose, "filename": filename, "content_type": contentType,
		"size_bytes": len(data), "sha256": hash,
	}, auth)
	if create.Code == http.StatusOK {
		var dedup struct {
			ExistingAlbumItem struct {
				StorageObjectID string `json:"storage_object_id"`
			} `json:"existing_album_item"`
		}
		if err := json.Unmarshal(create.Body.Bytes(), &dedup); err != nil {
			t.Fatal(err)
		}
		return dedup.ExistingAlbumItem.StorageObjectID, hash
	}
	if create.Code != http.StatusCreated {
		t.Fatalf("create %s upload = %d body=%s", purpose, create.Code, create.Body.String())
	}
	var created struct {
		UploadURL   string `json:"upload_url"`
		UploadToken string `json:"upload_token"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("PATCH", created.UploadURL, bytes.NewReader(data))
	req.Header.Set("Upload-Token", created.UploadToken)
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Offset", "0")
	req.Header.Set("Content-Type", "application/offset+octet-stream")
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("patch %s upload = %d body=%s", purpose, rec.Code, rec.Body.String())
	}
	done := h.doReq("POST", created.UploadURL+"/complete", map[string]any{"sha256": hash}, map[string]string{"Upload-Token": created.UploadToken})
	if done.Code != http.StatusOK {
		t.Fatalf("complete %s upload = %d body=%s", purpose, done.Code, done.Body.String())
	}
	var out struct {
		StorageObjectID string `json:"storage_object_id"`
		SHA256          string `json:"sha256"`
	}
	if err := json.Unmarshal(done.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.StorageObjectID, out.SHA256
}

func TestV13_AlbumMetadataAndContentHashDedup(t *testing.T) {
	h := setupHarness(t)
	token, _, _, babyID := h.registerTestFamily("album-v13")
	auth := map[string]string{"Authorization": "Bearer " + token}

	data := []byte("same-photo-bytes-for-dedup")
	objectID, _ := uploadViaTUS(t, h, token, babyID, "baby_album", "photo.jpg", "image/jpeg", data)

	offset := 480
	lat, lng := 31.2304, 121.4737
	city, district := "上海市", "黄浦区"
	create := h.doReq("POST", "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id":                   "6f1e6f8a-3d5a-4f0f-9d3e-6f3f1f8a0001",
		"storage_object_id":    objectID,
		"media_type":           "image",
		"taken_at":             "2026-10-03T08:30:00Z",
		"taken_offset_minutes": offset,
		"taken_latitude":       lat,
		"taken_longitude":      lng,
		"location_city":        city,
		"location_district":    district,
		"location_source":      "exif_gps",
		"metadata_source":      "exif",
		"title":                "外滩的早晨",
	}, auth)
	if create.Code != http.StatusCreated {
		t.Fatalf("create album = %d body=%s", create.Code, create.Body.String())
	}
	var item struct {
		ID          string  `json:"id"`
		TakenMonth  string  `json:"taken_month"`
		ContentHash *string `json:"content_hash"`
		City        *string `json:"location_city"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if item.TakenMonth != "2026-10" {
		t.Fatalf("taken_month = %q", item.TakenMonth)
	}
	if item.ContentHash == nil || *item.ContentHash == "" {
		t.Fatalf("content_hash not derived from storage object")
	}
	if item.City == nil || *item.City != city {
		t.Fatalf("location_city not persisted")
	}

	// Precheck: the same sha256 returns the existing album item without a session.
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	precheck := h.doReq("POST", "/api/v1/babies/"+babyID+"/uploads", map[string]any{
		"purpose": "baby_album", "filename": "same.jpg", "content_type": "image/jpeg",
		"size_bytes": len(data), "sha256": hash,
	}, auth)
	if precheck.Code != http.StatusOK || !strings.Contains(precheck.Body.String(), `"already_exists":true`) {
		t.Fatalf("album precheck = %d body=%s", precheck.Code, precheck.Body.String())
	}
	if !strings.Contains(precheck.Body.String(), item.ID) {
		t.Fatalf("precheck did not return the existing item")
	}

	// Concurrent fallback: a second, independently stored object is forced to
	// carry the same content hash, so the partial unique index fires.
	secondData := []byte("second-upload-with-different-bytes")
	secondObject, _ := uploadViaTUS(t, h, token, babyID, "baby_album", "copy.jpg", "image/jpeg", secondData)
	if _, err := h.pg.Pool.Exec(context.Background(), `UPDATE storage_objects SET content_hash = $1 WHERE id = $2`, hash, secondObject); err != nil {
		t.Fatalf("force duplicate content hash: %v", err)
	}
	dup := h.doReq("POST", "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id":                "6f1e6f8a-3d5a-4f0f-9d3e-6f3f1f8a0002",
		"storage_object_id": secondObject,
		"media_type":        "image",
		"taken_at":          "2026-10-03T08:30:00Z",
	}, auth)
	if dup.Code != http.StatusOK {
		t.Fatalf("duplicate album create = %d body=%s", dup.Code, dup.Body.String())
	}
	if !strings.Contains(dup.Body.String(), item.ID) {
		t.Fatalf("duplicate create did not return the existing item")
	}
}
