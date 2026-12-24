package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/google/uuid"
)

// derivedThumbKey mirrors service.thumbnailObjectKey (V1.5 layout):
// originals/{YYYY}/{MM}/... thumbs live under the parallel thumbnails/
// root; legacy keys keep the ".thumb.jpg" suffix form.
func derivedThumbKey(objectKey string) string {
	if strings.HasPrefix(objectKey, "originals/") {
		rest := strings.TrimPrefix(objectKey, "originals/")
		if ext := filepath.Ext(rest); ext != "" {
			rest = strings.TrimSuffix(rest, ext)
		}
		return "thumbnails/" + rest + ".thumb.jpg"
	}
	return objectKey + ".thumb.jpg"
}

func testPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 220, G: 40, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func pollThumbStatus(t *testing.T, h *testHarness, objectID, want string) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var status string
		err := h.pg.Pool.QueryRow(ctx, `SELECT thumb_status FROM storage_objects WHERE id = $1`, objectID).Scan(&status)
		if err == nil && status == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("thumb_status for %s never became %q within deadline", objectID, want)
}

// TestV14ThumbnailLifecycle covers the V1.4-B server thumbnail system on the
// offline SQLite harness: TUS complete enqueues generation, album/batch
// responses carry thumb_url once ready, the media proxy serves variants with
// signature compatibility, and ready-but-missing files self-heal.
func TestV14ThumbnailLifecycle(t *testing.T) {
	h := setupSQLiteHarness(t)
	ctx := context.Background()
	suffix := fmt.Sprintf("v14thumb_%d", time.Now().UnixNano()%1e9)
	reg := h.doReq(http.MethodPost, "/api/v1/auth/register-family", map[string]any{
		"email": suffix + "@example.com", "password": "Smoke-Pass-123!", "family_code": suffix,
		"family_name": "缩略图测试之家", "admin_username": "妈妈", "privacy_consent": true,
		"baby": map[string]any{"nickname": "小橙子", "gender": "boy", "birthday": "2026-06-01"},
	}, nil)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", reg.Code, reg.Body.String())
	}
	var regOut struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
		Babies []struct{ ID string } `json:"babies"`
	}
	if err := json.Unmarshal(reg.Body.Bytes(), &regOut); err != nil {
		t.Fatal(err)
	}
	tok := regOut.Tokens.AccessToken
	babyID := regOut.Babies[0].ID
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// --- TUS upload of a real PNG; complete must report pending + null thumb.
	data := testPNGBytes(t, 6, 4)
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	create := h.doReq("POST", "/api/v1/babies/"+babyID+"/uploads", map[string]any{
		"purpose": "baby_album", "filename": "a.png", "content_type": "image/png",
		"size_bytes": len(data), "sha256": hash,
	}, auth)
	if create.Code != http.StatusCreated {
		t.Fatalf("create upload = %d %s", create.Code, create.Body.String())
	}
	var created struct {
		UploadURL   string `json:"upload_url"`
		UploadToken string `json:"upload_token"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	patchReq := httptest.NewRequest("PATCH", created.UploadURL, bytes.NewReader(data))
	patchReq.Header.Set("Upload-Token", created.UploadToken)
	patchReq.Header.Set("Tus-Resumable", "1.0.0")
	patchReq.Header.Set("Upload-Offset", "0")
	patchReq.Header.Set("Content-Type", "application/offset+octet-stream")
	patchRec := httptest.NewRecorder()
	h.handler.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusNoContent {
		t.Fatalf("patch = %d %s", patchRec.Code, patchRec.Body.String())
	}
	completeRec := h.doReq("POST", created.UploadURL+"/complete", map[string]any{"sha256": hash},
		map[string]string{"Upload-Token": created.UploadToken})
	if completeRec.Code != http.StatusOK {
		t.Fatalf("complete = %d %s", completeRec.Code, completeRec.Body.String())
	}
	var completeRaw map[string]any
	if err := json.Unmarshal(completeRec.Body.Bytes(), &completeRaw); err != nil {
		t.Fatal(err)
	}
	objID, _ := completeRaw["storage_object_id"].(string)
	if objID == "" {
		t.Fatalf("complete missing storage_object_id: %s", completeRec.Body.String())
	}
	if got := completeRaw["thumb_status"]; got != "pending" {
		t.Fatalf("complete thumb_status = %v, want pending (async generation)", got)
	}
	if v, ok := completeRaw["thumb_url"]; !ok || v != nil {
		t.Fatalf("complete thumb_url = %v (present=%v), want explicit null", v, ok)
	}

	// Complete replay is idempotent, and a completed session stays
	// replayable after its 24h upload window has expired. The status-guarded
	// MarkCompleted must also refuse to re-point a completed session.
	replay := h.doReq("POST", created.UploadURL+"/complete", map[string]any{"sha256": hash},
		map[string]string{"Upload-Token": created.UploadToken})
	if replay.Code != http.StatusOK {
		t.Fatalf("complete replay = %d %s", replay.Code, replay.Body.String())
	}
	sessionID := created.UploadURL[strings.LastIndex(created.UploadURL, "/")+1:]
	if won, err := repo.NewUploadRepo(h.pg).MarkCompleted(ctx, sessionID, uuid.NewString()); err != nil || won {
		t.Fatalf("MarkCompleted on completed session = (%v, %v), want (false, nil)", won, err)
	}
	if _, err := h.pg.Pool.Exec(ctx, `UPDATE upload_sessions SET expires_at = $2 WHERE id = $1`,
		sessionID, time.Now().UTC().Add(-48*time.Hour)); err != nil {
		t.Fatalf("expire session: %v", err)
	}
	replay = h.doReq("POST", created.UploadURL+"/complete", map[string]any{"sha256": hash},
		map[string]string{"Upload-Token": created.UploadToken})
	if replay.Code != http.StatusOK {
		t.Fatalf("complete replay after expiry = %d %s", replay.Code, replay.Body.String())
	}

	// --- Album item carries thumb fields; poll list until ready.
	albumRec := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id": uuid.NewString(), "storage_object_id": objID, "media_type": "image",
		"taken_at": "2026-09-10T09:00:00Z", "taken_offset_minutes": 480,
	}, auth)
	if albumRec.Code != http.StatusCreated {
		t.Fatalf("create album = %d %s", albumRec.Code, albumRec.Body.String())
	}
	var albumItem struct {
		URL         string  `json:"url"`
		ThumbURL    *string `json:"thumb_url"`
		ThumbStatus string  `json:"thumb_status"`
	}
	if err := json.Unmarshal(albumRec.Body.Bytes(), &albumItem); err != nil {
		t.Fatal(err)
	}
	originalURL := albumItem.URL
	if originalURL == "" {
		t.Fatalf("album url missing: %s", albumRec.Body.String())
	}

	pollThumbStatus(t, h, objID, "ready")

	listRec := h.doReq(http.MethodGet, "/api/v1/babies/"+babyID+"/album", nil, auth)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list album = %d %s", listRec.Code, listRec.Body.String())
	}
	var listOut struct {
		Items []struct {
			URL         string  `json:"url"`
			ThumbURL    *string `json:"thumb_url"`
			ThumbStatus string  `json:"thumb_status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listOut); err != nil {
		t.Fatal(err)
	}
	if len(listOut.Items) != 1 {
		t.Fatalf("album list items = %d, want 1 (%s)", len(listOut.Items), listRec.Body.String())
	}
	item := listOut.Items[0]
	if item.ThumbStatus != "ready" || item.ThumbURL == nil || *item.ThumbURL == "" {
		t.Fatalf("album item thumb = status %q url %v, want ready + url", item.ThumbStatus, item.ThumbURL)
	}
	thumbURL := *item.ThumbURL
	if !strings.Contains(thumbURL, "&variant=thumb") {
		t.Fatalf("thumb_url = %q, want variant=thumb", thumbURL)
	}
	originalURL = item.URL

	// --- Thumb proxy: full 200 JPEG, ignores Range, ETag/304 semantics.
	thumbRec := h.doReq(http.MethodGet, thumbURL, nil, map[string]string{"Range": "bytes=0-3"})
	if thumbRec.Code != http.StatusOK {
		t.Fatalf("get thumb = %d %s", thumbRec.Code, thumbRec.Body.String())
	}
	if ct := thumbRec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("thumb content-type = %q, want image/jpeg", ct)
	}
	etag := thumbRec.Header().Get("ETag")
	if !strings.HasPrefix(etag, `"`+objID+`-thumb-`) {
		t.Fatalf("thumb ETag = %q, want %q prefix", etag, `"`+objID+`-thumb-`)
	}
	if _, format, err := image.Decode(bytes.NewReader(thumbRec.Body.Bytes())); err != nil || format != "jpeg" {
		t.Fatalf("thumb body format = %q err=%v, want jpeg", format, err)
	}
	condRec := h.doReq(http.MethodGet, thumbURL, nil, map[string]string{"If-None-Match": etag})
	if condRec.Code != http.StatusNotModified {
		t.Fatalf("thumb If-None-Match = %d, want 304", condRec.Code)
	}

	// --- Original proxy unchanged: Range 206 with PNG magic.
	origRec := h.doReq(http.MethodGet, originalURL, nil, map[string]string{"Range": "bytes=0-3"})
	if origRec.Code != http.StatusPartialContent || origRec.Body.String() != "\x89PNG" {
		t.Fatalf("original range = %d %q, want 206 PNG magic", origRec.Code, origRec.Body.String())
	}

	// --- Signature tampering across variants is rejected.
	stripped := strings.Replace(thumbURL, "&variant=thumb", "", 1)
	if rec := h.doReq(http.MethodGet, stripped, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("thumb sig without variant = %d, want 401", rec.Code)
	}
	if rec := h.doReq(http.MethodGet, originalURL+"&variant=thumb", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("legacy sig with variant=thumb = %d, want 401", rec.Code)
	}
	if rec := h.doReq(http.MethodGet, originalURL+"&variant=bogus", nil, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown variant = %d, want 422", rec.Code)
	}

	// --- Batch media-urls carries thumb fields once ready.
	batchRec := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/media-urls", map[string]any{
		"storage_object_ids": []string{objID},
	}, auth)
	if batchRec.Code != http.StatusOK {
		t.Fatalf("media-urls = %d %s", batchRec.Code, batchRec.Body.String())
	}
	var batchOut struct {
		Items []struct {
			StorageObjectID string  `json:"storage_object_id"`
			ThumbURL        *string `json:"thumb_url"`
			ThumbStatus     string  `json:"thumb_status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(batchRec.Body.Bytes(), &batchOut); err != nil {
		t.Fatal(err)
	}
	if len(batchOut.Items) != 1 || batchOut.Items[0].ThumbStatus != "ready" || batchOut.Items[0].ThumbURL == nil {
		t.Fatalf("batch item = %+v, want ready thumb_url", batchOut.Items)
	}

	// --- Ready-but-missing self-heal: delete derived file, expect 404 then
	// regeneration back to ready.
	var objectKey string
	if err := h.pg.Pool.QueryRow(ctx, `SELECT object_key FROM storage_objects WHERE id = $1`, objID).Scan(&objectKey); err != nil {
		t.Fatal(err)
	}
	thumbPath := filepath.Join(h.cfg.LocalStorageRoot, derivedThumbKey(objectKey))
	if _, err := os.Stat(thumbPath); err != nil {
		t.Fatalf("derived thumb missing before heal test: %v", err)
	}
	if err := os.Remove(thumbPath); err != nil {
		t.Fatal(err)
	}
	healRec := h.doReq(http.MethodGet, thumbURL, nil, nil)
	if healRec.Code != http.StatusNotFound || !strings.Contains(healRec.Body.String(), "MEDIA_THUMBNAIL_NOT_READY") {
		t.Fatalf("missing thumb file = %d %s, want 404 MEDIA_THUMBNAIL_NOT_READY", healRec.Code, healRec.Body.String())
	}
	pollThumbStatus(t, h, objID, "ready")
	if rec := h.doReq(http.MethodGet, thumbURL, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("thumb after self-heal = %d %s, want 200", rec.Code, rec.Body.String())
	}

	// --- Not-ready object: thumb variant answers 404 with the stable code.
	pendingID := uuid.NewString()
	var familyID string
	if err := h.pg.Pool.QueryRow(ctx, `SELECT COALESCE(family_id::text,'') FROM storage_objects WHERE id = $1`, objID).Scan(&familyID); err != nil {
		t.Fatal(err)
	}
	pendingKey := "families/" + familyID + "/baby_album/pending-thumb-" + pendingID[:8] + ".png"
	if _, err := h.storage.PutObjectBytes(ctx, pendingKey, "image/png", []byte("not-a-real-png")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pg.Pool.Exec(ctx, `
		INSERT INTO storage_objects (id, family_id, bucket, object_key, purpose, content_type, size_bytes, status, storage_backend, thumb_status)
		SELECT $1, family_id, bucket, $3, purpose, content_type, 15, 'active', storage_backend, 'none'
		FROM storage_objects WHERE id = $2`, pendingID, objID, pendingKey); err != nil {
		t.Fatalf("insert pending object: %v", err)
	}
	// Startup backfill query (ListPendingThumbnailIDs) must surface the new
	// none row on the SQLite engine before any request touches it.
	pendingIDs, err := repo.NewUploadRepo(h.pg).ListPendingThumbnailIDs(ctx, "", 10)
	if err != nil {
		t.Fatalf("ListPendingThumbnailIDs: %v", err)
	}
	foundPending := false
	for _, id := range pendingIDs {
		if id == pendingID {
			foundPending = true
		}
	}
	if !foundPending {
		t.Fatalf("ListPendingThumbnailIDs = %v, want %s included", pendingIDs, pendingID)
	}
	pendingThumbURL := service.MediaThumbURL(pendingID)
	if pendingThumbURL == "" {
		t.Fatal("MediaThumbURL returned empty (signer not configured)")
	}
	pendingRec := h.doReq(http.MethodGet, pendingThumbURL, nil, nil)
	if pendingRec.Code != http.StatusNotFound || !strings.Contains(pendingRec.Body.String(), "MEDIA_THUMBNAIL_NOT_READY") {
		t.Fatalf("pending thumb = %d %s, want 404 MEDIA_THUMBNAIL_NOT_READY", pendingRec.Code, pendingRec.Body.String())
	}

	// --- server-info capabilities.
	infoRec := h.doReq(http.MethodGet, "/api/v1/public/server-info", nil, nil)
	if infoRec.Code != http.StatusOK {
		t.Fatalf("server-info = %d %s", infoRec.Code, infoRec.Body.String())
	}
	var infoRaw map[string]any
	if err := json.Unmarshal(infoRec.Body.Bytes(), &infoRaw); err != nil {
		t.Fatal(err)
	}
	caps, _ := infoRaw["capabilities"].(map[string]any)
	if caps["media_thumbnails"] != true {
		t.Fatalf("capabilities.media_thumbnails = %v, want true", caps["media_thumbnails"])
	}
	if _, ok := caps["video_poster"]; !ok {
		t.Fatalf("capabilities.video_poster missing: %v", caps)
	}
}

// TestV14ThumbnailOrphanCleanDeletesDerived verifies §5.6: the admin orphan
// listing never surfaces .thumb.jpg derived files as standalone orphans, and
// cleaning an orphaned original removes its derived thumbnail too.
func TestV14ThumbnailOrphanCleanDeletesDerived(t *testing.T) {
	h := setupSQLiteHarness(t)
	ctx := context.Background()
	suffix := fmt.Sprintf("v14orphan_%d", time.Now().UnixNano()%1e9)
	reg := h.doReq(http.MethodPost, "/api/v1/auth/register-family", map[string]any{
		"email": suffix + "@example.com", "password": "Smoke-Pass-123!", "family_code": suffix,
		"family_name": "孤儿清理之家", "admin_username": "妈妈", "privacy_consent": true,
		"baby": map[string]any{"nickname": "小橙子", "gender": "boy", "birthday": "2026-06-01"},
	}, nil)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", reg.Code, reg.Body.String())
	}
	var regOut struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
		Babies []struct{ ID string } `json:"babies"`
	}
	if err := json.Unmarshal(reg.Body.Bytes(), &regOut); err != nil {
		t.Fatal(err)
	}
	tok := regOut.Tokens.AccessToken
	babyID := regOut.Babies[0].ID

	objID, _ := uploadViaTUS(t, h, tok, babyID, "baby_album", "orphan.png", "image/png", testPNGBytes(t, 6, 4))
	pollThumbStatus(t, h, objID, "ready")

	var objectKey string
	if err := h.pg.Pool.QueryRow(ctx, `SELECT object_key FROM storage_objects WHERE id = $1`, objID).Scan(&objectKey); err != nil {
		t.Fatal(err)
	}
	origPath := filepath.Join(h.cfg.LocalStorageRoot, objectKey)
	thumbPath := filepath.Join(h.cfg.LocalStorageRoot, derivedThumbKey(objectKey))
	if _, err := os.Stat(origPath); err != nil {
		t.Fatalf("original missing: %v", err)
	}
	if _, err := os.Stat(thumbPath); err != nil {
		t.Fatalf("derived thumb missing: %v", err)
	}

	// Orphan the original (as soft-delete does), then clean via admin API.
	if _, err := h.pg.Pool.Exec(ctx, `UPDATE storage_objects SET status = 'orphan' WHERE id = $1`, objID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.pg.Pool.Exec(ctx, `UPDATE admin_users SET force_twofa_setup = 0`); err != nil {
		t.Fatalf("disable forced 2fa: %v", err)
	}
	login := h.sqliteAdminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword)
	ah := map[string]string{"Authorization": "Bearer " + login.Tokens.AccessToken}

	orphansRec := h.doReq(http.MethodGet, "/api/v1/admin/storage/orphans", nil, ah)
	if orphansRec.Code != http.StatusOK {
		t.Fatalf("list orphans = %d %s", orphansRec.Code, orphansRec.Body.String())
	}
	var orphans struct {
		TotalCount int `json:"total_count"`
		Items      []struct {
			ID        string `json:"id"`
			ObjectKey string `json:"object_key"`
		} `json:"items"`
	}
	if err := json.Unmarshal(orphansRec.Body.Bytes(), &orphans); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range orphans.Items {
		if strings.HasSuffix(it.ObjectKey, ".thumb.jpg") {
			t.Fatalf("orphan listing leaked derived file %q as standalone orphan", it.ObjectKey)
		}
		if it.ID == objID {
			found = true
		}
	}
	if !found {
		t.Fatalf("orphan %s not listed: %s", objID, orphansRec.Body.String())
	}

	cleanRec := h.doReq(http.MethodPost, "/api/v1/admin/storage/orphans/clean", map[string]any{
		"reason":         "V1.4 缩略图孤儿清理验证",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"object_ids":     []string{objID},
	}, ah)
	if cleanRec.Code != http.StatusOK {
		t.Fatalf("clean orphans = %d %s", cleanRec.Code, cleanRec.Body.String())
	}
	if _, err := os.Stat(origPath); !os.IsNotExist(err) {
		t.Fatalf("original still present after clean (stat err=%v)", err)
	}
	if _, err := os.Stat(thumbPath); !os.IsNotExist(err) {
		t.Fatalf("derived thumb still present after clean (stat err=%v)", err)
	}

	// Legacy PDF health_document row stuck at 'none' must be settled to
	// 'unavailable' in DB by MarkIneligibleThumbnailsUnavailable.
	pdfID := uuid.NewString()
	if _, err := h.pg.Pool.Exec(ctx, `
		INSERT INTO storage_objects (id, family_id, bucket, object_key, purpose, content_type, size_bytes, status, storage_backend, thumb_status)
		SELECT $1, family_id, bucket, object_key || '.pdf', 'health_document', 'application/pdf', 100, 'active', storage_backend, 'none'
		FROM storage_objects WHERE id = $2`, pdfID, objID); err != nil {
		t.Fatalf("insert legacy pdf object: %v", err)
	}
	if n, err := repo.NewUploadRepo(h.pg).MarkIneligibleThumbnailsUnavailable(ctx); err != nil || n < 1 {
		t.Fatalf("MarkIneligibleThumbnailsUnavailable = (%d, %v), want >= 1", n, err)
	}
	var pdfStatus string
	if err := h.pg.Pool.QueryRow(ctx, `SELECT thumb_status FROM storage_objects WHERE id = $1`, pdfID).Scan(&pdfStatus); err != nil {
		t.Fatal(err)
	}
	if pdfStatus != "unavailable" {
		t.Fatalf("legacy pdf thumb_status = %q, want unavailable", pdfStatus)
	}
}

// TestV14ThumbnailResetGuardsConcurrentRegeneration verifies the conditional
// thumbnail resets added for the V1.4 Bugbot findings: a missing-thumbnail
// reset only clears the exact ready generation observed, and startup recovery
// resets pending rows of any age.
func TestV14ThumbnailResetGuardsConcurrentRegeneration(t *testing.T) {
	h := setupSQLiteHarness(t)
	_, famID, _, _ := h.registerTestFamily(fmt.Sprintf("v14reset_%d", time.Now().UnixNano()%1e9))
	ctx := context.Background()
	uploads := repo.NewUploadRepo(h.pg)
	id := uuid.NewString()
	if _, err := h.pg.Pool.Exec(ctx, `
		INSERT INTO storage_objects (id, family_id, bucket, object_key, purpose, content_type, size_bytes, status, storage_backend, thumb_status, thumb_object_key, thumb_updated_at)
		VALUES ($1, $2, 'bucket', $3, 'baby_album', 'image/jpeg', 10, 'active', 's3', 'ready', $4, $5)`,
		id, famID, "families/"+famID+"/reset.jpg", "families/"+famID+"/reset.jpg.thumb.jpg", "2026-06-06T01:02:03.456Z"); err != nil {
		t.Fatalf("insert storage object: %v", err)
	}
	obj, err := uploads.GetMediaObject(ctx, id)
	if err != nil {
		t.Fatalf("GetMediaObject: %v", err)
	}
	if obj.ThumbUpdatedAt == nil {
		t.Fatal("ThumbUpdatedAt is nil")
	}
	// A stale generation token must not overwrite a ready row (e.g. after a
	// concurrent request regenerated the thumbnail).
	wrongGen := obj.ThumbUpdatedAt.Add(time.Second)
	if updated, err := uploads.ResetReadyThumbnail(ctx, id, &wrongGen); err != nil || updated {
		t.Fatalf("ResetReadyThumbnail(wrong generation) = (%v, %v), want (false, nil)", updated, err)
	}
	if got, _ := uploads.GetMediaObject(ctx, id); got.ThumbStatus != "ready" {
		t.Fatalf("status after stale reset = %q, want ready", got.ThumbStatus)
	}
	// The exact observed generation resets to none.
	if updated, err := uploads.ResetReadyThumbnail(ctx, id, obj.ThumbUpdatedAt); err != nil || !updated {
		t.Fatalf("ResetReadyThumbnail(current generation) = (%v, %v), want (true, nil)", updated, err)
	}
	// ResetPendingThumbnail must not touch a non-pending row.
	if updated, err := uploads.ResetPendingThumbnail(ctx, id); err != nil || updated {
		t.Fatalf("ResetPendingThumbnail(none row) = (%v, %v), want (false, nil)", updated, err)
	}
	// A freshly-written pending row (younger than the 2-minute stale age) is
	// still reset at startup because no worker from this process owns it.
	if _, err := h.pg.Pool.Exec(ctx, `UPDATE storage_objects SET thumb_status = 'pending', thumb_updated_at = clock_timestamp() WHERE id = $1`, id); err != nil {
		t.Fatalf("set pending: %v", err)
	}
	if n, err := uploads.ResetAllPendingThumbnails(ctx); err != nil || n < 1 {
		t.Fatalf("ResetAllPendingThumbnails = (%d, %v), want >= 1", n, err)
	}
	if got, _ := uploads.GetMediaObject(ctx, id); got.ThumbStatus != "none" {
		t.Fatalf("status after startup pending reset = %q, want none", got.ThumbStatus)
	}
}
