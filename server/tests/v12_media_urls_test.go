package tests

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestV12_ResolveMediaURLsBatch(t *testing.T) {
	h := setupHarness(t)
	tok, _, _, babyID := h.registerTestFamily("v12-media-urls")
	auth := map[string]string{"Authorization": "Bearer " + tok}

	_, albumObjectID := h.createAlbumItem(tok, babyID, map[string]any{"title": "相册照片"})
	diaryBody := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0, 0, 0, 13}
	diaryObjectID := h.uploadDiaryMedia(tok, babyID, "image/png", diaryBody)

	otherTok, _, _, otherBabyID := h.registerTestFamily("v12-media-urls-other")
	_, foreignObjectID := h.createAlbumItem(otherTok, otherBabyID, map[string]any{"title": "他家照片"})
	randomID := uuid.NewString()

	req := map[string]any{
		"storage_object_ids": []string{albumObjectID, diaryObjectID, randomID, foreignObjectID},
	}
	rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/media-urls", req, auth)
	if rec.Code != 200 {
		t.Fatalf("media-urls failed: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			StorageObjectID  string `json:"storage_object_id"`
			URL              string `json:"url"`
			ExpiresInSeconds int    `json:"expires_in_seconds"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode media-urls: %v", err)
	}
	if len(out.Items) != 2 {
		t.Fatalf("expected 2 own objects, got %d: %s", len(out.Items), rec.Body.String())
	}
	got := map[string]bool{}
	for _, it := range out.Items {
		if it.URL == "" {
			t.Fatalf("empty url for %s", it.StorageObjectID)
		}
		if it.ExpiresInSeconds <= 0 {
			t.Fatalf("expected positive expires_in_seconds for %s", it.StorageObjectID)
		}
		got[it.StorageObjectID] = true
	}
	if !got[albumObjectID] || !got[diaryObjectID] {
		t.Fatalf("missing own objects: %v", got)
	}
	if got[randomID] || got[foreignObjectID] {
		t.Fatalf("leaked foreign or unknown object IDs: %v", got)
	}

	empty := h.doReq("POST", "/api/v1/babies/"+babyID+"/media-urls", map[string]any{
		"storage_object_ids": []string{},
	}, auth)
	if empty.Code != 400 {
		t.Fatalf("expected empty list 400, got %d %s", empty.Code, empty.Body.String())
	}

	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = uuid.NewString()
	}
	over := h.doReq("POST", "/api/v1/babies/"+babyID+"/media-urls", map[string]any{
		"storage_object_ids": tooMany,
	}, auth)
	if over.Code != 400 {
		t.Fatalf("expected >100 list 400, got %d %s", over.Code, over.Body.String())
	}
}
