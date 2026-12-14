package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// TestV13SQLiteContractFixes covers the front/back contract gaps fixed for
// V1.3: avatar binding by storage_object_id, album PATCH metadata, diary
// content clearing, and month filtering by taken_month with a tz fallback.
func TestV13SQLiteContractFixes(t *testing.T) {
	h := setupSQLiteHarness(t)
	token, _, _, babyID := h.registerTestFamily("sqlite-fixes")
	auth := map[string]string{"Authorization": "Bearer " + token}

	// ---------------------------------------------------------------- Avatar
	avatarObj, _ := uploadViaTUS(t, h, token, babyID, "baby_avatar", "avatar.png", "image/png",
		[]byte("\x89PNG\r\n\x1a\navatar-image"))
	bind := h.doReq(http.MethodPut, "/api/v1/babies/"+babyID+"/avatar", map[string]any{
		"storage_object_id": avatarObj,
	}, auth)
	if bind.Code != http.StatusOK {
		t.Fatalf("bind avatar = %d body=%s", bind.Code, bind.Body.String())
	}
	var bound struct {
		AvatarURL *string `json:"avatar_url"`
	}
	_ = json.Unmarshal(bind.Body.Bytes(), &bound)
	if bound.AvatarURL == nil || *bound.AvatarURL == "" {
		t.Fatalf("avatar_url missing after binding storage_object_id: %s", bind.Body.String())
	}

	// A second family cannot bind the first family's object.
	otherToken, _, _, otherBabyID := h.registerTestFamily("sqlite-fixes-b")
	otherObj, _ := uploadViaTUS(t, h, otherToken, otherBabyID, "baby_avatar", "other.png", "image/png",
		[]byte("\x89PNG\r\n\x1a\nother-avatar"))
	cross := h.doReq(http.MethodPut, "/api/v1/babies/"+babyID+"/avatar", map[string]any{
		"storage_object_id": otherObj,
	}, auth)
	if cross.Code != http.StatusForbidden {
		t.Fatalf("cross-family avatar bind = %d body=%s", cross.Code, cross.Body.String())
	}

	// Explicit null restores the default illustration.
	clear := h.doReq(http.MethodPut, "/api/v1/babies/"+babyID+"/avatar", map[string]any{
		"storage_object_id": nil,
	}, auth)
	if clear.Code != http.StatusOK {
		t.Fatalf("clear avatar = %d body=%s", clear.Code, clear.Body.String())
	}
	var cleared struct {
		AvatarURL *string `json:"avatar_url"`
	}
	_ = json.Unmarshal(clear.Body.Bytes(), &cleared)
	if cleared.AvatarURL != nil {
		t.Fatalf("avatar_url should be null after clearing, got %q", *cleared.AvatarURL)
	}

	// ----------------------------------------------------------- Album PATCH
	albumObj, _ := uploadViaTUS(t, h, token, babyID, "baby_album", "album.png", "image/png",
		[]byte("\x89PNG\r\n\x1a\nalbum-image"))
	albumID := uuidNew()
	createAlbum := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id":                   albumID,
		"storage_object_id":    albumObj,
		"media_type":           "image",
		"taken_at":             "2026-10-02T02:30:00Z",
		"taken_offset_minutes": 480,
		"location_city":        "上海市",
		"location_district":    "黄浦区",
		"location_source":      "exif_gps",
		"metadata_source":      "exif",
	}, auth)
	if createAlbum.Code != http.StatusCreated {
		t.Fatalf("create album = %d body=%s", createAlbum.Code, createAlbum.Body.String())
	}
	var albumOut struct {
		ID                 string  `json:"id"`
		TakenMonth         string  `json:"taken_month"`
		Version            int64   `json:"version"`
		City               *string `json:"location_city"`
		District           *string `json:"location_district"`
		LocationSource     string  `json:"location_source"`
		MetadataSource     string  `json:"metadata_source"`
		TakenOffsetMinutes *int    `json:"taken_offset_minutes"`
	}
	_ = json.Unmarshal(createAlbum.Body.Bytes(), &albumOut)
	if albumOut.TakenMonth != "2026-10" {
		t.Fatalf("taken_month = %q", albumOut.TakenMonth)
	}

	patchAlbum := h.doReq(http.MethodPatch, "/api/v1/babies/"+babyID+"/album/"+albumOut.ID, map[string]any{
		"taken_at":             "2026-09-30T17:00:00Z",
		"taken_offset_minutes": 540,
		"location_city":        "北京市",
		"location_district":    "朝阳区",
		"location_source":      "manual",
		"metadata_source":      "manual",
	}, map[string]string{
		"Authorization": "Bearer " + token,
		"If-Match":      fmt.Sprintf(`"%d"`, albumOut.Version),
	})
	if patchAlbum.Code != http.StatusOK {
		t.Fatalf("patch album = %d body=%s", patchAlbum.Code, patchAlbum.Body.String())
	}
	var patched struct {
		Version            int64   `json:"version"`
		TakenMonth         string  `json:"taken_month"`
		City               *string `json:"location_city"`
		District           *string `json:"location_district"`
		LocationSource     string  `json:"location_source"`
		MetadataSource     string  `json:"metadata_source"`
		TakenOffsetMinutes *int    `json:"taken_offset_minutes"`
	}
	_ = json.Unmarshal(patchAlbum.Body.Bytes(), &patched)
	if patched.City == nil || *patched.City != "北京市" ||
		patched.District == nil || *patched.District != "朝阳区" ||
		patched.LocationSource != "manual" || patched.MetadataSource != "manual" ||
		patched.TakenOffsetMinutes == nil || *patched.TakenOffsetMinutes != 540 {
		t.Fatalf("album PATCH did not persist metadata: %s", patchAlbum.Body.String())
	}
	if patched.TakenMonth != "2026-10" {
		t.Fatalf("taken_month not recomputed on PATCH: %q", patched.TakenMonth)
	}

	clearAlbum := h.doReq(http.MethodPatch, "/api/v1/babies/"+babyID+"/album/"+albumOut.ID, map[string]any{
		"taken_offset_minutes": nil,
		"location_city":        nil,
		"location_district":    nil,
		"location_source":      "none",
	}, map[string]string{
		"Authorization": "Bearer " + token,
		"If-Match":      fmt.Sprintf(`"%d"`, patched.Version),
	})
	if clearAlbum.Code != http.StatusOK {
		t.Fatalf("clear album metadata = %d body=%s", clearAlbum.Code, clearAlbum.Body.String())
	}
	var clearedAlbum struct {
		City               *string `json:"location_city"`
		District           *string `json:"location_district"`
		TakenOffsetMinutes *int    `json:"taken_offset_minutes"`
	}
	_ = json.Unmarshal(clearAlbum.Body.Bytes(), &clearedAlbum)
	if clearedAlbum.City != nil || clearedAlbum.District != nil || clearedAlbum.TakenOffsetMinutes != nil {
		t.Fatalf("album metadata not cleared: %s", clearAlbum.Body.String())
	}

	// Month filtering reads taken_month for offset rows and falls back to the
	// requested tz only for rows without an offset.
	offsetObj, _ := uploadViaTUS(t, h, token, babyID, "baby_album", "offset.png", "image/png",
		[]byte("\x89PNG\r\n\x1a\noffset-image"))
	offsetID := uuidNew()
	if rec := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id": offsetID, "storage_object_id": offsetObj, "media_type": "image",
		"taken_at": "2026-09-30T17:00:00Z", "taken_offset_minutes": 480,
	}, auth); rec.Code != http.StatusCreated {
		t.Fatalf("create offset album = %d body=%s", rec.Code, rec.Body.String())
	}
	noOffsetObj, _ := uploadViaTUS(t, h, token, babyID, "baby_album", "nooffset.png", "image/png",
		[]byte("\x89PNG\r\n\x1a\nnooffset-image"))
	noOffsetID := uuidNew()
	if rec := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id": noOffsetID, "storage_object_id": noOffsetObj, "media_type": "image",
		"taken_at": "2026-09-30T17:00:00Z",
	}, auth); rec.Code != http.StatusCreated {
		t.Fatalf("create no-offset album = %d body=%s", rec.Code, rec.Body.String())
	}
	october := h.doReq(http.MethodGet, "/api/v1/babies/"+babyID+"/album?month=2026-10&tz=Asia/Shanghai&limit=100", nil, auth)
	if october.Code != http.StatusOK {
		t.Fatalf("list album month = %d body=%s", october.Code, october.Body.String())
	}
	var octOut struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(october.Body.Bytes(), &octOut)
	got := map[string]bool{}
	for _, it := range octOut.Items {
		got[it.ID] = true
	}
	if !got[offsetID] || !got[noOffsetID] {
		t.Fatalf("October tz fallback did not include both items: %s", october.Body.String())
	}

	// ------------------------------------------------------------ Diary clear
	diaryID := uuidNew()
	createDiary := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id": diaryID, "entry_type": "wish", "entry_date": "2026-10-10",
		"title": "第一次去公园", "content": "原始正文",
	}, auth)
	if createDiary.Code != http.StatusCreated {
		t.Fatalf("create diary = %d body=%s", createDiary.Code, createDiary.Body.String())
	}
	var diaryOut struct {
		Version int64   `json:"version"`
		Content *string `json:"content"`
	}
	_ = json.Unmarshal(createDiary.Body.Bytes(), &diaryOut)
	if diaryOut.Content == nil || *diaryOut.Content != "原始正文" {
		t.Fatalf("diary content not created: %s", createDiary.Body.String())
	}
	clearDiary := h.doReq(http.MethodPatch, "/api/v1/babies/"+babyID+"/diary/"+diaryID, map[string]any{
		"content": nil,
	}, map[string]string{
		"Authorization": "Bearer " + token,
		"If-Match":      fmt.Sprintf(`"%d"`, diaryOut.Version),
	})
	if clearDiary.Code != http.StatusOK {
		t.Fatalf("clear diary content = %d body=%s", clearDiary.Code, clearDiary.Body.String())
	}
	var clearDiaryOut struct {
		Content *string `json:"content"`
	}
	_ = json.Unmarshal(clearDiary.Body.Bytes(), &clearDiaryOut)
	if clearDiaryOut.Content != nil {
		t.Fatalf("diary content not cleared: %s", clearDiary.Body.String())
	}
	listDiary := h.doReq(http.MethodGet, "/api/v1/babies/"+babyID+"/diary", nil, auth)
	if listDiary.Code != http.StatusOK {
		t.Fatalf("list diary = %d body=%s", listDiary.Code, listDiary.Body.String())
	}
	var listOut struct {
		Entries []struct {
			ID      string  `json:"id"`
			Content *string `json:"content"`
		} `json:"entries"`
	}
	_ = json.Unmarshal(listDiary.Body.Bytes(), &listOut)
	for _, it := range listOut.Entries {
		if it.ID == diaryID && it.Content != nil {
			t.Fatalf("diary content resurrected after clear: %q", *it.Content)
		}
	}
}
