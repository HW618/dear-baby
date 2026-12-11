package tests

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (h *testHarness) putSignedObject(uploadURL, contentType string, body []byte) {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodPut, uploadURL, bytes.NewReader(body))
	if err != nil {
		h.t.Fatalf("new signed put req: %v", err)
	}
	req.Header.Set("Content-Type", contentType)
	req.ContentLength = int64(len(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("signed put failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		h.t.Fatalf("signed put status %d", resp.StatusCode)
	}
}

func (h *testHarness) createAlbumItem(token, babyID string, extra map[string]any) (id, storageObjectID string) {
	h.t.Helper()
	up := h.doReq("POST", "/api/v1/babies/"+babyID+"/album/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, map[string]string{"Authorization": "Bearer " + token})
	if up.Code != 200 {
		h.t.Fatalf("album upload-url failed: %d %s", up.Code, up.Body.String())
	}
	var u struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(up.Body.Bytes(), &u)
	h.uploadTinyPNGToSignedURL(u.UploadURL)

	req := map[string]any{
		"id":                uuid.NewString(),
		"storage_object_id": u.StorageObjectID,
		"media_type":        "image",
		"taken_at":          "2026-09-10T09:00:00Z",
	}
	for k, v := range extra {
		req[k] = v
	}
	rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/album", req, map[string]string{"Authorization": "Bearer " + token})
	if rec.Code != 201 {
		h.t.Fatalf("create album item failed: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.ID, u.StorageObjectID
}

func TestV12_AlbumCopyDiaryRefsMilestonesAndBatchDelete(t *testing.T) {
	h := setupHarness(t)
	tok, _, _, babyID := h.registerTestFamily("v12-album")
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// Album copy fields are persisted and echoed; milestone_linked starts false.
	alb1, _ := h.createAlbumItem(tok, babyID, map[string]any{
		"title":       "第一次翻身",
		"description": "下午在爬行垫上完成",
		"message":     "宝贝真棒",
		"caption":     "翻身纪念",
	})
	var albOut struct {
		Title           *string `json:"title"`
		Description     *string `json:"description"`
		Message         *string `json:"message"`
		MilestoneLinked bool    `json:"milestone_linked"`
		Version         int64   `json:"version"`
	}
	lst := h.doReq("GET", "/api/v1/babies/"+babyID+"/album", nil, auth)
	if lst.Code != 200 || !strings.Contains(lst.Body.String(), "第一次翻身") {
		t.Fatalf("list album failed: %d %s", lst.Code, lst.Body.String())
	}
	var albList struct {
		Items []json.RawMessage `json:"items"`
	}
	_ = json.Unmarshal(lst.Body.Bytes(), &albList)
	if len(albList.Items) != 1 {
		t.Fatalf("expected 1 album item, got %d", len(albList.Items))
	}
	_ = json.Unmarshal(albList.Items[0], &albOut)
	if albOut.Title == nil || *albOut.Title != "第一次翻身" || albOut.Description == nil || albOut.Message == nil {
		t.Fatalf("album copy fields missing: %+v", albOut)
	}
	if albOut.MilestoneLinked {
		t.Fatalf("expected milestone_linked=false before diary link")
	}

	// PATCH with explicit null clears the description.
	patch := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/album/"+alb1, map[string]any{
		"description": nil,
	}, map[string]string{
		"Authorization": "Bearer " + tok,
		"If-Match":      `"1"`,
	})
	if patch.Code != 200 {
		t.Fatalf("album patch failed: %d %s", patch.Code, patch.Body.String())
	}
	var patched struct {
		Description *string `json:"description"`
		Version     int64   `json:"version"`
	}
	_ = json.Unmarshal(patch.Body.Bytes(), &patched)
	if patched.Description != nil || patched.Version != 2 {
		t.Fatalf("expected description cleared and version 2, got %+v", patched)
	}

	// Milestone catalog is exposed on the diary list; pick the first enabled code.
	diaryList := h.doReq("GET", "/api/v1/babies/"+babyID+"/diary", nil, auth)
	if diaryList.Code != 200 {
		t.Fatalf("diary list failed: %d %s", diaryList.Code, diaryList.Body.String())
	}
	var dl struct {
		Milestones []struct {
			Code     string `json:"code"`
			Achieved bool   `json:"achieved"`
		} `json:"milestones"`
	}
	_ = json.Unmarshal(diaryList.Body.Bytes(), &dl)
	if len(dl.Milestones) == 0 {
		t.Fatalf("expected seeded milestone catalog")
	}
	code := dl.Milestones[0].Code

	entryID := uuid.NewString()
	entry := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id":           entryID,
		"entry_type":   "milestone",
		"catalog_code": code,
		"entry_date":   "2026-11-20",
		"title":        "第一次翻身",
		"album_refs":   []string{alb1},
	}, auth)
	if entry.Code != 201 {
		t.Fatalf("create diary entry failed: %d %s", entry.Code, entry.Body.String())
	}
	var created struct {
		AlbumRefs []string `json:"album_refs"`
	}
	_ = json.Unmarshal(entry.Body.Bytes(), &created)
	if len(created.AlbumRefs) != 1 || created.AlbumRefs[0] != alb1 {
		t.Fatalf("expected album_refs persisted, got %+v", created.AlbumRefs)
	}

	// Catalog marks the milestone achieved and album item reports milestone_linked.
	after := h.doReq("GET", "/api/v1/babies/"+babyID+"/diary", nil, auth)
	var afterList struct {
		Milestones []struct {
			Code            string  `json:"code"`
			Achieved        bool    `json:"achieved"`
			AchievedEntryID *string `json:"achieved_entry_id"`
		} `json:"milestones"`
	}
	_ = json.Unmarshal(after.Body.Bytes(), &afterList)
	found := false
	for _, m := range afterList.Milestones {
		if m.Code == code {
			found = true
			if !m.Achieved || m.AchievedEntryID == nil || *m.AchievedEntryID != entryID {
				t.Fatalf("expected milestone achieved by %s, got %+v", entryID, m)
			}
		}
	}
	if !found {
		t.Fatalf("milestone %q missing from catalog", code)
	}
	linked := h.doReq("GET", "/api/v1/babies/"+babyID+"/album", nil, auth)
	if !strings.Contains(linked.Body.String(), `"milestone_linked":true`) {
		t.Fatalf("expected album milestone_linked=true, got %s", linked.Body.String())
	}

	// A second active diary entry cannot reference the same album item.
	dup := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id":         uuid.NewString(),
		"entry_type": "wish",
		"entry_date": "2026-11-21",
		"title":      "重复引用",
		"album_refs": []string{alb1},
	}, auth)
	if dup.Code != 409 || !strings.Contains(dup.Body.String(), "entry_id") {
		t.Fatalf("expected 409 on duplicate album ref, got %d %s", dup.Code, dup.Body.String())
	}

	// Batch delete is idempotent and cleans diary album_refs.
	alb2, _ := h.createAlbumItem(tok, babyID, map[string]any{"title": "待删除"})
	bd := h.doReq("POST", "/api/v1/babies/"+babyID+"/album/batch-delete", map[string]any{
		"item_ids": []string{alb1, alb2, uuid.NewString()},
	}, auth)
	if bd.Code != 200 {
		t.Fatalf("batch delete failed: %d %s", bd.Code, bd.Body.String())
	}
	var bdOut struct {
		DeletedCount int      `json:"deleted_count"`
		DeletedIDs   []string `json:"deleted_ids"`
	}
	_ = json.Unmarshal(bd.Body.Bytes(), &bdOut)
	if bdOut.DeletedCount != 2 || len(bdOut.DeletedIDs) != 2 {
		t.Fatalf("expected 2 deleted items, got %+v", bdOut)
	}
	bdAgain := h.doReq("POST", "/api/v1/babies/"+babyID+"/album/batch-delete", map[string]any{
		"item_ids": []string{alb1, alb2},
	}, auth)
	var bdAgainOut struct {
		DeletedCount int `json:"deleted_count"`
	}
	_ = json.Unmarshal(bdAgain.Body.Bytes(), &bdAgainOut)
	if bdAgain.Code != 200 || bdAgainOut.DeletedCount != 0 {
		t.Fatalf("expected idempotent batch delete, got %d %+v", bdAgain.Code, bdAgainOut)
	}

	refs := h.doReq("GET", "/api/v1/babies/"+babyID+"/diary", nil, auth)
	if strings.Contains(refs.Body.String(), alb1) {
		t.Fatalf("expected deleted album id removed from diary album_refs, got %s", refs.Body.String())
	}
}

func TestV12_HealthArchiveCRUD_IndexAndLimits(t *testing.T) {
	h := setupHarness(t)
	tok, _, _, babyID := h.registerTestFamily("v12-health")
	_, viewerTok := h.createAndLoginMember(tok, "姥姥", "viewer")
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// Viewer cannot request upload URLs or create documents.
	viewUp := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, map[string]string{"Authorization": "Bearer " + viewerTok})
	if viewUp.Code != 403 {
		t.Fatalf("expected 403 for viewer upload url, got %d", viewUp.Code)
	}

	// Image upload + document creation.
	up := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, auth)
	if up.Code != 200 {
		t.Fatalf("health upload-url failed: %d %s", up.Code, up.Body.String())
	}
	var imgUp struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(up.Body.Bytes(), &imgUp)
	h.uploadTinyPNGToSignedURL(imgUp.UploadURL)

	docID := uuid.NewString()
	create := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents", map[string]any{
		"id":              docID,
		"doc_type":        "lab_report",
		"title":           "血常规",
		"organization":    "市妇幼保健院",
		"document_date":   "2026-10-12",
		"note":            "复查",
		"file_object_ids": []string{imgUp.StorageObjectID},
	}, auth)
	if create.Code != 201 {
		t.Fatalf("create health doc failed: %d %s", create.Code, create.Body.String())
	}
	var doc struct {
		ID    string `json:"id"`
		Files []struct {
			MediaKind string `json:"media_kind"`
		} `json:"files"`
		Version int64 `json:"version"`
	}
	_ = json.Unmarshal(create.Body.Bytes(), &doc)
	if doc.ID != docID || len(doc.Files) != 1 || doc.Files[0].MediaKind != "image" || doc.Version != 1 {
		t.Fatalf("unexpected created document: %+v", doc)
	}

	// Same id replays instead of creating a duplicate.
	replay := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents", map[string]any{
		"id":              docID,
		"doc_type":        "lab_report",
		"title":           "血常规",
		"document_date":   "2026-10-12",
		"file_object_ids": []string{imgUp.StorageObjectID},
	}, auth)
	if replay.Code != 200 {
		t.Fatalf("expected 200 replay, got %d %s", replay.Code, replay.Body.String())
	}

	// List search by title/organization.
	list := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-documents?doc_type=lab_report&q=妇幼", nil, auth)
	if list.Code != 200 || !strings.Contains(list.Body.String(), docID) {
		t.Fatalf("list health docs failed: %d %s", list.Code, list.Body.String())
	}
	empty := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-documents?q=不存在的关键词", nil, auth)
	if empty.Code != 200 || strings.Contains(empty.Body.String(), docID) {
		t.Fatalf("expected empty search result, got %d %s", empty.Code, empty.Body.String())
	}

	// OCC PATCH clear + version bump.
	bad := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/health-documents/"+docID, map[string]any{"title": "新标题"},
		map[string]string{"Authorization": "Bearer " + tok, "If-Match": `"9"`})
	if bad.Code != 412 {
		t.Fatalf("expected 412 on stale If-Match, got %d", bad.Code)
	}
	patch := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/health-documents/"+docID, map[string]any{
		"title":        "血常规复查",
		"organization": nil,
	}, map[string]string{"Authorization": "Bearer " + tok, "If-Match": `"1"`})
	if patch.Code != 200 {
		t.Fatalf("patch health doc failed: %d %s", patch.Code, patch.Body.String())
	}
	var patched struct {
		Title        string  `json:"title"`
		Organization *string `json:"organization"`
		Version      int64   `json:"version"`
	}
	_ = json.Unmarshal(patch.Body.Bytes(), &patched)
	if patched.Title != "血常规复查" || patched.Organization != nil || patched.Version != 2 {
		t.Fatalf("unexpected patched document: %+v", patched)
	}

	// Sync includes the upserted document.
	sync := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-documents/sync", nil, auth)
	if sync.Code != 200 || !strings.Contains(sync.Body.String(), docID) {
		t.Fatalf("health doc sync failed: %d %s", sync.Code, sync.Body.String())
	}

	// /health-report appends the archive index within the range.
	report := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-report?start_date=2026-10-01&end_date=2026-10-14&tz=Asia/Shanghai", nil, auth)
	if report.Code != 200 {
		t.Fatalf("health report failed: %d %s", report.Code, report.Body.String())
	}
	var rep struct {
		HealthDocuments []struct {
			ID        string `json:"id"`
			FileCount int    `json:"file_count"`
		} `json:"health_documents"`
	}
	_ = json.Unmarshal(report.Body.Bytes(), &rep)
	if len(rep.HealthDocuments) != 1 || rep.HealthDocuments[0].ID != docID || rep.HealthDocuments[0].FileCount != 1 {
		t.Fatalf("expected health report index with doc, got %+v", rep.HealthDocuments)
	}

	// PDF beyond 20MB is rejected at upload-url time with 413.
	pdfBig := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents/upload-url", map[string]any{
		"content_type": "application/pdf",
		"size_bytes":   20*1024*1024 + 1,
	}, auth)
	if pdfBig.Code != 413 || !strings.Contains(pdfBig.Body.String(), "FILE_TOO_LARGE") {
		t.Fatalf("expected 413 FILE_TOO_LARGE, got %d %s", pdfBig.Code, pdfBig.Body.String())
	}

	// PDF + image mixing is rejected.
	pdfUp := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents/upload-url", map[string]any{
		"content_type": "application/pdf",
		"size_bytes":   64,
	}, auth)
	var pdfObj struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(pdfUp.Body.Bytes(), &pdfObj)
	h.putSignedObject(pdfObj.UploadURL, "application/pdf", append([]byte("%PDF-1.4 "), bytes.Repeat([]byte("x"), 55)...))

	mixImg := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, auth)
	var mixImgObj struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(mixImg.Body.Bytes(), &mixImgObj)
	h.uploadTinyPNGToSignedURL(mixImgObj.UploadURL)

	mix := h.doReq("POST", "/api/v1/babies/"+babyID+"/health-documents", map[string]any{
		"id":              uuid.NewString(),
		"doc_type":        "other",
		"title":           "混合附件",
		"document_date":   "2026-10-13",
		"file_object_ids": []string{pdfObj.StorageObjectID, mixImgObj.StorageObjectID},
	}, auth)
	if mix.Code != 422 {
		t.Fatalf("expected 422 on mixed attachments, got %d %s", mix.Code, mix.Body.String())
	}

	// Cross-family storage objects cannot be bound.
	fam2Tok, _, _, baby2 := h.registerTestFamily("v12-health-b")
	cross := h.doReq("POST", "/api/v1/babies/"+baby2+"/health-documents", map[string]any{
		"id":              uuid.NewString(),
		"doc_type":        "other",
		"title":           "跨家庭",
		"document_date":   "2026-10-13",
		"file_object_ids": []string{imgUp.StorageObjectID},
	}, map[string]string{"Authorization": "Bearer " + fam2Tok})
	if cross.Code != 403 {
		t.Fatalf("expected 403 on cross-family object, got %d %s", cross.Code, cross.Body.String())
	}

	// Delete tombstones the document and sync reports the tombstone.
	del := h.doReq("DELETE", "/api/v1/babies/"+babyID+"/health-documents/"+docID, nil, auth)
	if del.Code != 200 {
		t.Fatalf("delete health doc failed: %d %s", del.Code, del.Body.String())
	}
	afterDel := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-documents", nil, auth)
	if afterDel.Code != 200 || strings.Contains(afterDel.Body.String(), docID) {
		t.Fatalf("expected deleted doc hidden from list, got %s", afterDel.Body.String())
	}
}

func TestV12_IllnessPayloadAndASRProvider(t *testing.T) {
	h := setupHarness(t)
	tok, _, _, babyID := h.registerTestFamily("v12-care")
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// Illness accepts symptoms with optional temperature/visited/note.
	ok := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", map[string]any{
		"id":         uuid.NewString(),
		"category":   "status_note",
		"sub_type":   "illness",
		"start_time": time.Now().UTC().Format(time.RFC3339),
		"detail_payload": map[string]any{
			"symptoms":      []string{"流鼻涕", "轻微咳嗽"},
			"temperature_c": 37.8,
			"visited":       false,
			"note":          "先观察",
		},
	}, auth)
	if ok.Code != 201 {
		t.Fatalf("illness create failed: %d %s", ok.Code, ok.Body.String())
	}
	if !strings.Contains(ok.Body.String(), "流鼻涕") {
		t.Fatalf("expected symptoms echoed, got %s", ok.Body.String())
	}

	// Missing both symptoms and temperature is rejected.
	none := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", map[string]any{
		"id":             uuid.NewString(),
		"category":       "status_note",
		"sub_type":       "illness",
		"start_time":     time.Now().UTC().Format(time.RFC3339),
		"detail_payload": map[string]any{"note": "无症状"},
	}, auth)
	if none.Code != 400 {
		t.Fatalf("expected 400 for empty illness payload, got %d %s", none.Code, none.Body.String())
	}

	// Symptom item longer than 20 chars and more than 10 items are rejected.
	long := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", map[string]any{
		"id":             uuid.NewString(),
		"category":       "status_note",
		"sub_type":       "illness",
		"start_time":     time.Now().UTC().Format(time.RFC3339),
		"detail_payload": map[string]any{"symptoms": []string{strings.Repeat("咳", 21)}},
	}, auth)
	if long.Code != 400 {
		t.Fatalf("expected 400 for long symptom, got %d", long.Code)
	}

	// JSON voice request is system ASR mode and reports system_asr.
	voice := h.doReq("POST", "/api/v1/babies/"+babyID+"/voice-records", map[string]any{
		"transcript":   "刚才换了尿布",
		"asr_provider": "system",
	}, auth)
	if voice.Code != 200 {
		t.Fatalf("system voice failed: %d %s", voice.Code, voice.Body.String())
	}
	if !strings.Contains(voice.Body.String(), `"provider":"system_asr"`) {
		t.Fatalf("expected provider system_asr, got %s", voice.Body.String())
	}

	// Multipart without an audio part in server mode is rejected.
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	_ = mw.WriteField("asr_provider", "server")
	_ = mw.WriteField("transcript", "ignored")
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/babies/"+babyID+"/voice-records", &mp)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("expected 400 for server mode without audio, got %d %s", rec.Code, rec.Body.String())
	}

	// system mode refuses uploaded audio.
	var mp2 bytes.Buffer
	mw2 := multipart.NewWriter(&mp2)
	fw, _ := mw2.CreateFormFile("audio", "a.m4a")
	_, _ = fw.Write([]byte("bytes"))
	_ = mw2.WriteField("asr_provider", "system")
	_ = mw2.Close()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/babies/"+babyID+"/voice-records", &mp2)
	req2.Header.Set("Content-Type", mw2.FormDataContentType())
	req2.Header.Set("Authorization", "Bearer "+tok)
	rec2 := httptest.NewRecorder()
	h.handler.ServeHTTP(rec2, req2)
	if rec2.Code != 400 {
		t.Fatalf("expected 400 when audio sent in system mode, got %d %s", rec2.Code, rec2.Body.String())
	}
}

func TestV12_DeleteDiaryLinkedPhotosAndMonthValidation(t *testing.T) {
	h := setupHarness(t)
	tok, _, _, babyID := h.registerTestFamily("v12-linked")
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// album month filter rejects malformed values instead of silently ignoring them.
	badMonth := h.doReq("GET", "/api/v1/babies/"+babyID+"/album?month=2026-13", nil, auth)
	if badMonth.Code != 400 {
		t.Fatalf("expected 400 for malformed month, got %d %s", badMonth.Code, badMonth.Body.String())
	}

	// Deleting an entry with delete_linked_photos=false keeps the album item.
	keepID, _ := h.createAlbumItem(tok, babyID, nil)
	keepEntry := uuid.NewString()
	if rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id":         keepEntry,
		"entry_type": "wish",
		"entry_date": "2026-11-20",
		"title":      "保留照片",
		"album_refs": []string{keepID},
	}, auth); rec.Code != 201 {
		t.Fatalf("create keep entry failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("DELETE", "/api/v1/babies/"+babyID+"/diary/"+keepEntry, nil, auth); rec.Code != 200 {
		t.Fatalf("delete keep entry failed: %d %s", rec.Code, rec.Body.String())
	}
	listed := h.doReq("GET", "/api/v1/babies/"+babyID+"/album", nil, auth)
	if !strings.Contains(listed.Body.String(), keepID) {
		t.Fatalf("expected album item to survive default diary delete, got %s", listed.Body.String())
	}

	// delete_linked_photos=true tombstones the referenced album item.
	dropID, _ := h.createAlbumItem(tok, babyID, nil)
	dropEntry := uuid.NewString()
	if rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id":         dropEntry,
		"entry_type": "wish",
		"entry_date": "2026-11-21",
		"title":      "同时删除照片",
		"album_refs": []string{dropID},
	}, auth); rec.Code != 201 {
		t.Fatalf("create drop entry failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("DELETE", "/api/v1/babies/"+babyID+"/diary/"+dropEntry+"?delete_linked_photos=true", nil, auth); rec.Code != 200 {
		t.Fatalf("delete with linked photos failed: %d %s", rec.Code, rec.Body.String())
	}
	listed = h.doReq("GET", "/api/v1/babies/"+babyID+"/album", nil, auth)
	if strings.Contains(listed.Body.String(), dropID) {
		t.Fatalf("expected linked album item hidden after delete_linked_photos=true, got %s", listed.Body.String())
	}
}

func TestV12_DeleteDiaryLinkedPhotosRespectsAlbumPermissions(t *testing.T) {
	h := setupHarness(t)
	tok, _, _, babyID := h.registerTestFamily("v12-linked-perm")
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// Admin uploads the photo; a non-admin editor links it from their own diary.
	photoID, _ := h.createAlbumItem(tok, babyID, nil)
	_, editorTok := h.createAndLoginMember(tok, "编辑甲", "editor")
	entryID := uuid.NewString()
	if rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id":         entryID,
		"entry_type": "wish",
		"entry_date": "2026-11-22",
		"title":      "引用他人照片",
		"album_refs": []string{photoID},
	}, map[string]string{"Authorization": "Bearer " + editorTok}); rec.Code != 201 {
		t.Fatalf("create editor entry failed: %d %s", rec.Code, rec.Body.String())
	}

	// allow_mutual_edit=false: deleting the entry may not remove the admin's photo.
	denied := h.doReq("DELETE", "/api/v1/babies/"+babyID+"/diary/"+entryID+"?delete_linked_photos=true", nil,
		map[string]string{"Authorization": "Bearer " + editorTok})
	if denied.Code != 403 {
		t.Fatalf("expected 403 deleting another member's photo, got %d %s", denied.Code, denied.Body.String())
	}
	listed := h.doReq("GET", "/api/v1/babies/"+babyID+"/album", nil, auth)
	if !strings.Contains(listed.Body.String(), photoID) {
		t.Fatalf("expected album item to survive denied delete, got %s", listed.Body.String())
	}

	// With mutual editing enabled the same delete removes both.
	h.mustJSON(h.doReq("PATCH", "/api/v1/family", map[string]any{"allow_mutual_edit": true}, auth), 200, nil)
	if rec := h.doReq("DELETE", "/api/v1/babies/"+babyID+"/diary/"+entryID+"?delete_linked_photos=true", nil,
		map[string]string{"Authorization": "Bearer " + editorTok}); rec.Code != 200 {
		t.Fatalf("expected 200 with mutual edit enabled, got %d %s", rec.Code, rec.Body.String())
	}
	listed = h.doReq("GET", "/api/v1/babies/"+babyID+"/album", nil, auth)
	if strings.Contains(listed.Body.String(), photoID) {
		t.Fatalf("expected album item removed with mutual edit enabled, got %s", listed.Body.String())
	}
}
