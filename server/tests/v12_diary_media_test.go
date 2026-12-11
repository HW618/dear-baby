package tests

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func (h *testHarness) uploadDiaryMedia(token, babyID, contentType string, body []byte) string {
	h.t.Helper()
	up := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary/photo-upload-url", map[string]any{
		"content_type": contentType,
		"size_bytes":   len(body),
	}, map[string]string{"Authorization": "Bearer " + token})
	if up.Code != 200 {
		h.t.Fatalf("diary upload-url %s failed: %d %s", contentType, up.Code, up.Body.String())
	}
	var u struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	if err := json.Unmarshal(up.Body.Bytes(), &u); err != nil {
		h.t.Fatalf("decode diary upload url: %v", err)
	}
	h.putSignedObject(u.UploadURL, contentType, body)
	return u.StorageObjectID
}

func TestV12_DiaryMediaImagesAndVideo(t *testing.T) {
	h := setupHarness(t)
	token, _, _, babyID := h.registerTestFamily("v12-diary-media")
	auth := map[string]string{"Authorization": "Bearer " + token}

	// The diary upload endpoint accepts both images and videos and rejects other MIME types.
	rejected := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary/photo-upload-url", map[string]any{
		"content_type": "text/plain",
		"size_bytes":   10,
	}, auth)
	if rejected.Code != 400 {
		t.Fatalf("expected text/plain upload url rejected with 400, got %d %s", rejected.Code, rejected.Body.String())
	}

	imageBody := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0, 0, 0, 13}
	videoBody := bytes.Repeat([]byte("v"), 24)

	imageIDs := []string{
		h.uploadDiaryMedia(token, babyID, "image/png", imageBody),
		h.uploadDiaryMedia(token, babyID, "image/png", imageBody),
		h.uploadDiaryMedia(token, babyID, "image/png", imageBody),
	}
	videoIDs := []string{
		h.uploadDiaryMedia(token, babyID, "video/mp4", videoBody),
	}

	create := func(title string, ids []string) (int, string) {
		rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
			"id":               uuid.NewString(),
			"entry_type":       "wish",
			"entry_date":       "2026-12-11",
			"title":            title,
			"photo_object_ids": ids,
		}, auth)
		return rec.Code, rec.Body.String()
	}

	all := append(append([]string{}, imageIDs...), videoIDs...)
	code, body := create("三图一视频", all)
	if code != 201 {
		t.Fatalf("create diary with 3 images + 1 video failed: %d %s", code, body)
	}
	var created struct {
		Photos []struct {
			MediaType   string `json:"media_type"`
			ContentType string `json:"content_type"`
		} `json:"photos"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatalf("decode created diary: %v", err)
	}
	var images, videos int
	for _, p := range created.Photos {
		switch p.MediaType {
		case "image":
			images++
		case "video":
			videos++
		default:
			t.Fatalf("unexpected media_type %q (content_type %q)", p.MediaType, p.ContentType)
		}
	}
	if len(created.Photos) != 4 || images != 3 || videos != 1 {
		t.Fatalf("expected 3 images + 1 video, got %d photos (images=%d videos=%d)", len(created.Photos), images, videos)
	}

	fourImages := []string{
		h.uploadDiaryMedia(token, babyID, "image/png", imageBody),
		h.uploadDiaryMedia(token, babyID, "image/png", imageBody),
		h.uploadDiaryMedia(token, babyID, "image/png", imageBody),
		h.uploadDiaryMedia(token, babyID, "image/png", imageBody),
	}
	if code, body := create("四张图片", fourImages); code != 400 {
		t.Fatalf("expected 4 images rejected with 400, got %d %s", code, body)
	}

	twoVideos := []string{
		h.uploadDiaryMedia(token, babyID, "video/mp4", videoBody),
		h.uploadDiaryMedia(token, babyID, "video/mp4", videoBody),
	}
	if code, body := create("两段视频", twoVideos); code != 400 {
		t.Fatalf("expected 2 videos rejected with 400, got %d %s", code, body)
	}
}
