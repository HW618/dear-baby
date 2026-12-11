package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func registerHealthPhotoFamily(t *testing.T, h *testHarness, prefix string) (map[string]string, string) {
	t.Helper()
	suffix := stringsSuffix()
	reg := h.doReq("POST", "/api/v1/auth/register-family", map[string]any{
		"email":           prefix + "-" + suffix + "@it-test.local",
		"password":        "secret123",
		"family_code":     prefix[:2] + "_" + suffix,
		"family_name":     "健康拍照测试之家",
		"admin_username":  "妈妈",
		"privacy_consent": true,
		"baby": map[string]any{
			"nickname": "小豆",
			"gender":   "boy",
			"birthday": "2026-06-01",
		},
	}, map[string]string{
		"X-Forwarded-For": fmt.Sprintf("10.98.%d.%d", rand.Intn(250)+1, rand.Intn(250)+1),
	})
	if reg.Code != 201 {
		t.Fatalf("register-family: %d %s", reg.Code, reg.Body.String())
	}
	var out struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
		Babies []struct {
			ID string `json:"id"`
		} `json:"babies"`
	}
	_ = json.Unmarshal(reg.Body.Bytes(), &out)
	if out.Tokens.AccessToken == "" || len(out.Babies) == 0 {
		t.Fatalf("unexpected register response: %s", reg.Body.String())
	}
	return map[string]string{"Authorization": "Bearer " + out.Tokens.AccessToken}, out.Babies[0].ID
}

func TestHealthPhotoUploadURLRequiresKnownCategory(t *testing.T) {
	h := setupHarness(t)
	auth, babyID := registerHealthPhotoFamily(t, h, "health-cat")

	rec := h.doReq("POST", fmt.Sprintf("/api/v1/babies/%s/care-records/photo-upload-url", babyID), map[string]any{
		"content_type": "image/jpeg",
		"size_bytes":   16,
		"category":     "status_note",
	}, auth)
	if rec.Code != 200 {
		t.Fatalf("status_note upload-url: %d %s", rec.Code, rec.Body.String())
	}
	var meta struct {
		StorageObjectID string `json:"storage_object_id"`
		ObjectKey       string `json:"object_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &meta)
	if meta.StorageObjectID == "" || meta.ObjectKey == "" {
		t.Fatalf("missing upload metadata: %s", rec.Body.String())
	}
	var purpose string
	if err := h.pg.Pool.QueryRow(context.Background(),
		`SELECT purpose FROM storage_objects WHERE id = $1`, meta.StorageObjectID).Scan(&purpose); err != nil {
		t.Fatalf("query purpose: %v", err)
	}
	if purpose != "health_photo" {
		t.Fatalf("expected health_photo purpose, got %q", purpose)
	}

	def := h.doReq("POST", fmt.Sprintf("/api/v1/babies/%s/care-records/photo-upload-url", babyID), map[string]any{
		"content_type": "image/jpeg",
		"size_bytes":   16,
	}, auth)
	if def.Code != 200 {
		t.Fatalf("default upload-url: %d %s", def.Code, def.Body.String())
	}
	var defMeta struct {
		StorageObjectID string `json:"storage_object_id"`
	}
	_ = json.Unmarshal(def.Body.Bytes(), &defMeta)
	if err := h.pg.Pool.QueryRow(context.Background(),
		`SELECT purpose FROM storage_objects WHERE id = $1`, defMeta.StorageObjectID).Scan(&purpose); err != nil {
		t.Fatalf("query default purpose: %v", err)
	}
	if purpose != "diaper_photo" {
		t.Fatalf("expected diaper_photo default, got %q", purpose)
	}

	bad := h.doReq("POST", fmt.Sprintf("/api/v1/babies/%s/care-records/photo-upload-url", babyID),
		map[string]any{"content_type": "image/jpeg", "size_bytes": 16, "category": "feeding"}, auth)
	if bad.Code != 400 {
		t.Fatalf("expected 400 for invalid category, got %d %s", bad.Code, bad.Body.String())
	}
}

func uploadCarePhotoBytes(t *testing.T, h *testHarness, auth map[string]string, babyID, category string) string {
	t.Helper()
	meta := h.doReq("POST", fmt.Sprintf("/api/v1/babies/%s/care-records/photo-upload-url", babyID), map[string]any{
		"content_type": "image/jpeg",
		"size_bytes":   16,
		"category":     category,
	}, auth)
	if meta.Code != 200 {
		t.Fatalf("upload-url(%s): %d %s", category, meta.Code, meta.Body.String())
	}
	var out struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(meta.Body.Bytes(), &out)
	req, _ := http.NewRequest(http.MethodPut, out.UploadURL, bytes.NewReader(bytes.Repeat([]byte("J"), 16)))
	req.Header.Set("Content-Type", "image/jpeg")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("presigned PUT(%s): %v", category, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		t.Fatalf("presigned PUT(%s) status %d", category, resp.StatusCode)
	}
	return out.StorageObjectID
}

func TestCareRecordPhotoPurposeMustMatchCategory(t *testing.T) {
	h := setupHarness(t)
	auth, babyID := registerHealthPhotoFamily(t, h, "health-purpose")

	diaperObj := uploadCarePhotoBytes(t, h, auth, babyID, "diaper")
	healthObj := uploadCarePhotoBytes(t, h, auth, babyID, "status_note")

	newRecord := func(category, subType string, payload map[string]any, objects []string) *httptest.ResponseRecorder {
		return h.doReq("POST", fmt.Sprintf("/api/v1/babies/%s/care-records", babyID), map[string]any{
			"id":               uuid.NewString(),
			"category":         category,
			"sub_type":         subType,
			"start_time":       time.Now().UTC().Format(time.RFC3339),
			"detail_payload":   payload,
			"photo_object_ids": objects,
		}, auth)
	}

	bad := newRecord("status_note", "skin", map[string]any{"skin_status": "红疹"}, []string{diaperObj})
	if bad.Code != 422 {
		t.Fatalf("expected 422 for diaper_photo on status_note, got %d %s", bad.Code, bad.Body.String())
	}

	ok := newRecord("status_note", "skin", map[string]any{"skin_status": "红疹"}, []string{healthObj})
	if ok.Code != 201 {
		t.Fatalf("expected 201 for health_photo on status_note, got %d %s", ok.Code, ok.Body.String())
	}
	var created struct {
		Photos []struct {
			StorageObjectID string `json:"storage_object_id"`
		} `json:"photos"`
	}
	_ = json.Unmarshal(ok.Body.Bytes(), &created)
	if len(created.Photos) != 1 || created.Photos[0].StorageObjectID != healthObj {
		t.Fatalf("expected health photo bound, got %s", ok.Body.String())
	}

	badDiaper := newRecord("diaper", "pee", map[string]any{"pee_amount": "medium"}, []string{healthObj})
	if badDiaper.Code != 422 {
		t.Fatalf("expected 422 for health_photo on diaper, got %d %s", badDiaper.Code, badDiaper.Body.String())
	}
}
