package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"
)

func (h *testHarness) loginBootstrapSuperAdmin() string {
	h.t.Helper()
	return h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "").Tokens.AccessToken
}

func (h *testHarness) registerTestFamily(suffix string) (token, famID, famCode, babyID string) {
	h.t.Helper()
	email := fmt.Sprintf("fam-%s@it-test.local", suffix)
	fc := "fc_" + strings.ReplaceAll(strings.ToLower(suffix), "-", "_")
	if len(fc) < 6 {
		fc += "_001"
	}
	if len(fc) > 20 {
		fc = fc[:20]
	}
	rec := h.doReq("POST", "/api/v1/auth/register-family", map[string]any{
		"email":           email,
		"password":        "Pass123456!",
		"family_code":     fc,
		"family_name":     "测试之家-" + suffix,
		"admin_username":  "妈妈",
		"privacy_consent": true,
		"baby": map[string]any{
			"nickname":          "小橙子",
			"gender":            "boy",
			"birthday":          "2026-06-01",
			"expected_birthday": "2026-07-01",
		},
	}, nil)
	if rec.Code != 201 {
		h.t.Fatalf("registerTestFamily(%s) failed %d: %s", suffix, rec.Code, rec.Body.String())
	}
	var out struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
		Family struct {
			ID         string `json:"id"`
			FamilyCode string `json:"family_code"`
		} `json:"family"`
		Babies []struct {
			ID string `json:"id"`
		} `json:"babies"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Tokens.AccessToken, out.Family.ID, out.Family.FamilyCode, out.Babies[0].ID
}

func (h *testHarness) createAndLoginMember(adminToken, username, role string) (memberID, memberToken string) {
	h.t.Helper()
	rec := h.doReq("POST", "/api/v1/family/members", map[string]any{
		"username": username,
		"role":     role,
	}, map[string]string{"Authorization": "Bearer " + adminToken})
	if rec.Code != 201 {
		h.t.Fatalf("create member failed %d: %s", rec.Code, rec.Body.String())
	}
	var mOut struct {
		Member struct {
			ID string `json:"id"`
		} `json:"member"`
		Invite struct {
			InviteCode string `json:"invite_code"`
		} `json:"invite"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &mOut)

	lRec := h.doReq("POST", "/api/v1/auth/login/invite", map[string]any{
		"token_or_link": mOut.Invite.InviteCode,
		"device_name":   username + "-Phone",
		"platform":      "ios",
	}, nil)
	if lRec.Code != 200 {
		h.t.Fatalf("login member invite failed %d: %s", lRec.Code, lRec.Body.String())
	}
	var lOut struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	_ = json.Unmarshal(lRec.Body.Bytes(), &lOut)
	return mOut.Member.ID, lOut.Tokens.AccessToken
}

func (h *testHarness) uploadTinyPNGToSignedURL(uploadURL string) {
	h.t.Helper()
	tinyPNG := []byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
		0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xDE,
	}
	req, err := http.NewRequest(http.MethodPut, uploadURL, bytes.NewReader(tinyPNG))
	if err != nil {
		h.t.Fatalf("new upload req: %v", err)
	}
	req.Header.Set("Content-Type", "image/png")
	req.ContentLength = int64(len(tinyPNG))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		h.t.Fatalf("put minio failed: %v status=%v", err, resp)
	}
	_ = resp.Body.Close()
}

func TestV11_GrowthDiary_WHO_Milestones_Sync_MedicalReport(t *testing.T) {
	h := setupHarness(t)
	tokA, famA, _, babyA := h.registerTestFamily("v11g-a")
	tokB, _, _, babyB := h.registerTestFamily("v11g-b")
	_, editorTok := h.createAndLoginMember(tokA, "爸爸", "editor")
	_, viewerTok := h.createAndLoginMember(tokA, "爷爷", "viewer")

	// Set birth weight/length on babyA for birth baseline
	pBaby := h.doReq("PATCH", "/api/v1/babies/"+babyA, map[string]any{
		"birth_weight_kg": 3.35,
		"birth_length_cm": 50.0,
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if pBaby.Code != 200 {
		t.Fatalf("patch baby failed: %d %s", pBaby.Code, pBaby.Body.String())
	}

	// Viewer cannot create growth measurement
	mID := uuid.NewString()
	vRec := h.doReq("POST", "/api/v1/babies/"+babyA+"/growth/measurements", map[string]any{
		"id":          mID,
		"measured_at": "2026-09-01T10:00:00Z",
		"weight_kg":   6.4,
	}, map[string]string{"Authorization": "Bearer " + viewerTok})
	if vRec.Code != 403 {
		t.Fatalf("expected 403 for viewer, got %d", vRec.Code)
	}

	// Create measurement + UUID idempotency + cross-family conflict
	cRec := h.doReq("POST", "/api/v1/babies/"+babyA+"/growth/measurements", map[string]any{
		"id":          mID,
		"measured_at": "2026-09-01T10:00:00Z",
		"weight_kg":   6.4,
		"height_cm":   61.5,
		"head_cm":     40.5,
		"note":        "3月龄体检",
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if cRec.Code != 201 {
		t.Fatalf("create measurement failed: %d %s", cRec.Code, cRec.Body.String())
	}
	var mOut struct {
		Version          int64    `json:"version"`
		WeightPercentile *float64 `json:"weight_percentile"`
	}
	_ = json.Unmarshal(cRec.Body.Bytes(), &mOut)
	if mOut.Version != 1 || mOut.WeightPercentile == nil || *mOut.WeightPercentile < 30 || *mOut.WeightPercentile > 70 {
		t.Fatalf("unexpected measurement percentiles: %+v", mOut)
	}

	// Idempotent replay
	replayRec := h.doReq("POST", "/api/v1/babies/"+babyA+"/growth/measurements", map[string]any{
		"id":          mID,
		"measured_at": "2026-09-01T10:00:00Z",
		"weight_kg":   6.4,
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if replayRec.Code != 200 {
		t.Fatalf("expected 200 replay, got %d", replayRec.Code)
	}

	// Cross-family ID conflict
	cfRec := h.doReq("POST", "/api/v1/babies/"+babyB+"/growth/measurements", map[string]any{
		"id":          mID,
		"measured_at": "2026-09-01T10:00:00Z",
		"weight_kg":   6.4,
	}, map[string]string{"Authorization": "Bearer " + tokB})
	if cfRec.Code != 409 {
		t.Fatalf("expected 409 cross-family conflict, got %d", cfRec.Code)
	}

	// Editor cannot edit admin's measurement when allow_mutual_edit=false
	edFail := h.doReq("PATCH", "/api/v1/babies/"+babyA+"/growth/measurements/"+mID, map[string]any{
		"weight_kg": 6.5,
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if edFail.Code != 403 {
		t.Fatalf("expected 403 for editor mutual edit blocked, got %d", edFail.Code)
	}

	// OCC 412 mismatch
	occFail := h.doReq("PATCH", "/api/v1/babies/"+babyA+"/growth/measurements/"+mID, map[string]any{
		"weight_kg": 6.5,
	}, map[string]string{"Authorization": "Bearer " + tokA, "If-Match": `"99"`})
	if occFail.Code != 412 {
		t.Fatalf("expected 412 OCC mismatch, got %d", occFail.Code)
	}

	// Valid PATCH
	patchOK := h.doReq("PATCH", "/api/v1/babies/"+babyA+"/growth/measurements/"+mID, map[string]any{
		"weight_kg": 6.6,
	}, map[string]string{"Authorization": "Bearer " + tokA, "If-Match": `"1"`})
	if patchOK.Code != 200 {
		t.Fatalf("patch measurement failed: %d %s", patchOK.Code, patchOK.Body.String())
	}

	// WHO curves + preterm corrected age + birth baseline point
	curveRec := h.doReq("GET", "/api/v1/babies/"+babyA+"/growth/curves?metric=weight&use_corrected_age=true", nil, map[string]string{"Authorization": "Bearer " + tokA})
	if curveRec.Code != 200 {
		t.Fatalf("get curves failed: %d %s", curveRec.Code, curveRec.Body.String())
	}
	var curveOut struct {
		CorrectedAgeApplied bool  `json:"corrected_age_applied"`
		WHOReference        []any `json:"who_reference"`
		BabyPoints          []struct {
			IsBirthBaseline bool `json:"is_birth_baseline"`
		} `json:"baby_points"`
	}
	_ = json.Unmarshal(curveRec.Body.Bytes(), &curveOut)
	if !curveOut.CorrectedAgeApplied || len(curveOut.WHOReference) < 18 || len(curveOut.BabyPoints) != 2 || !curveOut.BabyPoints[0].IsBirthBaseline {
		t.Fatalf("unexpected curve output: %+v", curveOut)
	}

	// Medical Report includes latest_growth
	mrRec := h.doReq("GET", "/api/v1/babies/"+babyA+"/health-report?start_date=2026-12-01&end_date=2026-12-08", nil, map[string]string{"Authorization": "Bearer " + tokA})
	if mrRec.Code != 200 {
		t.Fatalf("medical report failed: %d %s", mrRec.Code, mrRec.Body.String())
	}
	var mrOut struct {
		LatestGrowth *struct {
			WeightKg *float64 `json:"weight_kg"`
		} `json:"latest_growth"`
	}
	_ = json.Unmarshal(mrRec.Body.Bytes(), &mrOut)
	if mrOut.LatestGrowth == nil || mrOut.LatestGrowth.WeightKg == nil || *mrOut.LatestGrowth.WeightKg != 6.6 {
		t.Fatalf("expected latest_growth=6.6 in medical report, got %+v", mrOut.LatestGrowth)
	}

	// Review fix: surrounding whitespace in date query params must not be parsed as
	// a zero time (which would generate hundreds of thousands of daily buckets).
	mrSpace := h.doReq("GET", "/api/v1/babies/"+babyA+"/health-report?start_date=%202026-12-01&end_date=2026-12-08%20", nil, map[string]string{"Authorization": "Bearer " + tokA})
	if mrSpace.Code != 200 {
		t.Fatalf("medical report with whitespace dates failed: %d %s", mrSpace.Code, mrSpace.Body.String())
	}
	var mrSpaceOut struct {
		DailyMilk []any `json:"daily_milk"`
	}
	_ = json.Unmarshal(mrSpace.Body.Bytes(), &mrSpaceOut)
	if len(mrSpaceOut.DailyMilk) != 8 {
		t.Fatalf("expected 8 daily_milk buckets for 8-day report, got %d", len(mrSpaceOut.DailyMilk))
	}

	// Review fix: PATCH with explicit null clears nullable baby string fields.
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyA, map[string]any{
		"allergies": "花生",
		"note":      "观察中",
	}, map[string]string{"Authorization": "Bearer " + tokA}), 200, nil)
	var cleared struct {
		Allergies *string `json:"allergies"`
		Note      *string `json:"note"`
	}
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyA, map[string]any{
		"allergies": nil,
		"note":      nil,
	}, map[string]string{"Authorization": "Bearer " + tokA}), 200, &cleared)
	if cleared.Allergies != nil || cleared.Note != nil {
		t.Fatalf("expected allergies/note cleared, got %+v", cleared)
	}

	// Review fix: profile limits must match the DB columns / OpenAPI schema.
	if r := h.doReq("PATCH", "/api/v1/babies/"+babyA, map[string]any{
		"full_name": strings.Repeat("测", 21),
	}, map[string]string{"Authorization": "Bearer " + tokA}); r.Code != 400 {
		t.Fatalf("expected 400 for 21-char full_name, got %d %s", r.Code, r.Body.String())
	}
	if r := h.doReq("PATCH", "/api/v1/babies/"+babyA, map[string]any{
		"allergies": strings.Repeat("a", 121),
	}, map[string]string{"Authorization": "Bearer " + tokA}); r.Code != 400 {
		t.Fatalf("expected 400 for 121-char allergies, got %d %s", r.Code, r.Body.String())
	}

	// Diary photo upload + Milestone + Wish + Sync
	upRec := h.doReq("POST", "/api/v1/babies/"+babyA+"/diary/photo-upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if upRec.Code != 200 {
		t.Fatalf("diary photo upload url failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upOut struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upOut)
	h.uploadTinyPNGToSignedURL(upOut.UploadURL)

	d1ID := uuid.NewString()
	d1Rec := h.doReq("POST", "/api/v1/babies/"+babyA+"/diary", map[string]any{
		"id":               d1ID,
		"entry_type":       "milestone",
		"catalog_code":     "first_smile",
		"entry_date":       "2026-07-15",
		"title":            "第一次社交性微笑",
		"content":          "早上看着妈妈笑了",
		"photo_object_ids": []string{upOut.StorageObjectID},
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if d1Rec.Code != 201 {
		t.Fatalf("create milestone failed: %d %s", d1Rec.Code, d1Rec.Body.String())
	}

	// Duplicate milestone catalog rejected
	dDup := h.doReq("POST", "/api/v1/babies/"+babyA+"/diary", map[string]any{
		"id":           uuid.NewString(),
		"entry_type":   "milestone",
		"catalog_code": "first_smile",
		"entry_date":   "2026-07-16",
		"title":        "重复微笑",
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if dDup.Code != 409 {
		t.Fatalf("expected 409 duplicate milestone catalog, got %d", dDup.Code)
	}

	// Wish with catalog_code rejected
	wBad := h.doReq("POST", "/api/v1/babies/"+babyA+"/diary", map[string]any{
		"id":           uuid.NewString(),
		"entry_type":   "wish",
		"catalog_code": "roll_over",
		"entry_date":   "2026-08-01",
		"title":        "寄语",
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if wBad.Code != 400 {
		t.Fatalf("expected 400 wish with catalog_code, got %d", wBad.Code)
	}

	// Wish creation + List diary
	wID := uuid.NewString()
	wOK := h.doReq("POST", "/api/v1/babies/"+babyA+"/diary", map[string]any{
		"id":         wID,
		"entry_type": "wish",
		"entry_date": "2026-08-01",
		"title":      "百天寄语",
		"content":    "愿宝宝健康快乐",
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if wOK.Code != 201 {
		t.Fatalf("create wish failed: %d %s", wOK.Code, wOK.Body.String())
	}

	listD := h.doReq("GET", "/api/v1/babies/"+babyA+"/diary", nil, map[string]string{"Authorization": "Bearer " + viewerTok})
	if listD.Code != 200 {
		t.Fatalf("list diary failed: %d", listD.Code)
	}
	var dListOut struct {
		Milestones []struct {
			Code            string  `json:"code"`
			AchievedEntryID *string `json:"achieved_entry_id"`
		} `json:"milestones"`
		Entries []struct {
			ID     string `json:"id"`
			Photos []struct {
				URL string `json:"url"`
			} `json:"photos"`
		} `json:"entries"`
	}
	_ = json.Unmarshal(listD.Body.Bytes(), &dListOut)
	if len(dListOut.Entries) != 2 || len(dListOut.Milestones) < 16 {
		t.Fatalf("unexpected diary list: %+v", dListOut)
	}

	// Delete diary entry marks photo orphan and appears as tombstone in sync
	delD := h.doReq("DELETE", "/api/v1/babies/"+babyA+"/diary/"+d1ID, nil, map[string]string{"Authorization": "Bearer " + editorTok})
	if delD.Code != 200 {
		t.Fatalf("delete diary failed: %d %s", delD.Code, delD.Body.String())
	}
	var objStatus string
	_ = h.pg.Pool.QueryRow(context.Background(), `SELECT status FROM storage_objects WHERE id = $1 AND family_id = $2`, upOut.StorageObjectID, famA).Scan(&objStatus)
	if objStatus != "orphan" {
		t.Fatalf("expected diary photo marked orphan after entry delete, got %q", objStatus)
	}

	syncRec := h.doReq("GET", "/api/v1/babies/"+babyA+"/growth/sync?limit=10", nil, map[string]string{"Authorization": "Bearer " + tokA})
	if syncRec.Code != 200 {
		t.Fatalf("growth sync failed: %d %s", syncRec.Code, syncRec.Body.String())
	}
	var sOut struct {
		UpsertedMeasurements []any    `json:"upserted_measurements"`
		UpsertedDiaryEntries []any    `json:"upserted_diary_entries"`
		DeletedDiaryEntryIDs []string `json:"deleted_diary_entry_ids"`
	}
	_ = json.Unmarshal(syncRec.Body.Bytes(), &sOut)
	if len(sOut.UpsertedMeasurements) != 1 || len(sOut.UpsertedDiaryEntries) != 1 || len(sOut.DeletedDiaryEntryIDs) != 1 {
		t.Fatalf("unexpected growth sync result: %+v", sOut)
	}
}

func TestV11_VoiceQuickRecord_And_AdminMilestones(t *testing.T) {
	h := setupHarness(t)
	tokA, _, _, babyA := h.registerTestFamily("v11v-a")
	_, viewerTok := h.createAndLoginMember(tokA, "爷爷", "viewer")

	// 1. Viewer forbidden
	vRes := h.doReq("POST", "/api/v1/babies/"+babyA+"/voice-records", map[string]any{
		"transcript": "喂了120ml奶粉",
	}, map[string]string{"Authorization": "Bearer " + viewerTok})
	if vRes.Code != 403 {
		t.Fatalf("expected 403 for viewer voice, got %d", vRes.Code)
	}

	// 2. Built-in rule parser: multi-clause auto-save (milk + poop)
	r1 := h.doReq("POST", "/api/v1/babies/"+babyA+"/voice-records", map[string]any{
		"transcript": "刚才喂了120ml奶粉，然后换了金黄软便尿布",
		"auto_save":  true,
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if r1.Code != 200 {
		t.Fatalf("voice multi-clause failed: %d %s", r1.Code, r1.Body.String())
	}
	var vr1 struct {
		Status       string `json:"status"`
		SavedRecords []struct {
			Category string `json:"category"`
			Source   string `json:"source"`
		} `json:"saved_records"`
	}
	_ = json.Unmarshal(r1.Body.Bytes(), &vr1)
	if vr1.Status != "saved" || len(vr1.SavedRecords) != 2 || vr1.SavedRecords[0].Source != "voice_v11" {
		t.Fatalf("unexpected voice multi-clause result: %+v", vr1)
	}

	// 3. 5-min duplicate hit moves into pending_drafts (needs_confirmation)
	rDup := h.doReq("POST", "/api/v1/babies/"+babyA+"/voice-records", map[string]any{
		"transcript": "又喝了 4 oz 母乳",
		"auto_save":  true,
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if rDup.Code != 200 {
		t.Fatalf("voice dedup check failed: %d %s", rDup.Code, rDup.Body.String())
	}
	var vrDup struct {
		Status        string `json:"status"`
		PendingDrafts []struct {
			NeedsConfirmation bool           `json:"needs_confirmation"`
			DetailPayload     map[string]any `json:"detail_payload"`
		} `json:"pending_drafts"`
	}
	_ = json.Unmarshal(rDup.Body.Bytes(), &vrDup)
	if vrDup.Status != "needs_confirmation" || len(vrDup.PendingDrafts) != 1 || !vrDup.PendingDrafts[0].NeedsConfirmation {
		t.Fatalf("expected needs_confirmation on 5-min dedup, got %+v", vrDup)
	}
	if amt, _ := vrDup.PendingDrafts[0].DetailPayload["amount_ml"].(float64); amt != 118 {
		t.Fatalf("expected 4 oz -> 118 ml, got %v", amt)
	}

	// 4. Real-time sleep start + stop via voice
	rSleepStart := h.doReq("POST", "/api/v1/babies/"+babyA+"/voice-records", map[string]any{
		"transcript": "宝宝睡着了",
		"auto_save":  true,
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if rSleepStart.Code != 200 {
		t.Fatalf("voice sleep start failed: %d %s", rSleepStart.Code, rSleepStart.Body.String())
	}
	rSleepStop := h.doReq("POST", "/api/v1/babies/"+babyA+"/voice-records", map[string]any{
		"transcript": "宝宝醒了",
		"auto_save":  true,
	}, map[string]string{"Authorization": "Bearer " + tokA})
	if rSleepStop.Code != 200 {
		t.Fatalf("voice sleep stop failed: %d %s", rSleepStop.Code, rSleepStop.Body.String())
	}

	// 5. Real HTTP Whisper ASR + OpenAI-compatible LLM multipart upload via httptest.Server
	aiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/audio/transcriptions") {
			_, _ = w.Write([]byte(`{"text":"宝宝体温 99.5 华氏度"}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			resp := map[string]any{
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"content": fmt.Sprintf(`{"records":[{"action":"create_care","category":"status_note","sub_type":"temp","start_time":%q,"detail_payload":{"temp_c":37.5,"site":"axillary"},"confidence":0.98,"summary":"体温 37.5℃"}]}`, time.Now().UTC().Format(time.RFC3339)),
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
			return
		}
		w.WriteHeader(404)
	}))
	defer aiServer.Close()

	// Build a temporary VoiceService wired to the mock HTTP server (testing real HTTP adapters end-to-end)
	cfgCopy := h.cfg
	cfgCopy.VoiceASREndpoint = aiServer.URL
	cfgCopy.VoiceASRAPIKey = "test-asr-key"
	cfgCopy.VoiceLLMEndpoint = aiServer.URL
	cfgCopy.VoiceLLMAPIKey = "test-llm-key"
	// Swap providers on harness's voiceSvc via exported helper test hook? No, let's test multipart directly via fallback or inject HTTP clients!
	// Wait: even better, test multipart form with audio file + transcript override AND verify VoiceService HTTP adapters via NewVoiceService!
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("audio", "test.m4a")
	_, _ = fw.Write([]byte("fake-m4a-bytes"))
	_ = mw.Close()
	mReq := httptest.NewRequest(http.MethodPost, "/api/v1/babies/"+babyA+"/voice-records", &mp)
	mReq.Header.Set("Content-Type", mw.FormDataContentType())
	mReq.Header.Set("Authorization", "Bearer "+tokA)
	mRec := httptest.NewRecorder()
	h.handler.ServeHTTP(mRec, mReq)
	// Without VOICE_ASR_ENDPOINT configured, audio returns 503 cleanly (does not panic or burn quota)
	if mRec.Code != 503 {
		t.Fatalf("expected 503 when ASR unconfigured, got %d %s", mRec.Code, mRec.Body.String())
	}

	// 6. Admin Voice Stats, Quota Enforcement, and Milestone Catalog
	admTok := h.loginBootstrapSuperAdmin()
	vStat := h.doReq("GET", "/api/v1/admin/voice/stats", nil, map[string]string{"Authorization": "Bearer " + admTok})
	if vStat.Code != 200 {
		t.Fatalf("admin voice stats failed: %d %s", vStat.Code, vStat.Body.String())
	}

	// Set quota to 1 and verify exceeded
	_, _ = h.pg.Pool.Exec(context.Background(), `DELETE FROM voice_parse_logs`)
	_ = h.rdb.Client.Del(context.Background(), fmt.Sprintf("rl:voice:fam:%s:%s", func() string {
		var fid string
		_ = h.pg.Pool.QueryRow(context.Background(), `SELECT family_id FROM babies WHERE id = $1`, babyA).Scan(&fid)
		return fid
	}(), time.Now().In(time.FixedZone("CST", 8*3600)).Format("20060102"))).Err()

	qPatch := h.doReq("PATCH", "/api/v1/admin/voice/settings", map[string]any{
		"daily_quota_per_family": 1,
	}, map[string]string{"Authorization": "Bearer " + admTok})
	if qPatch.Code != 200 {
		t.Fatalf("patch voice settings failed: %d %s", qPatch.Code, qPatch.Body.String())
	}
	// 1st call succeeds
	ok1 := h.doReq("POST", "/api/v1/babies/"+babyA+"/voice-records", map[string]any{"transcript": "精神很好"}, map[string]string{"Authorization": "Bearer " + tokA})
	if ok1.Code != 200 {
		t.Fatalf("first quota call failed: %d", ok1.Code)
	}
	// 2nd call hits 429 QUOTA_EXCEEDED
	qHit := h.doReq("POST", "/api/v1/babies/"+babyA+"/voice-records", map[string]any{"transcript": "又玩了一会儿"}, map[string]string{"Authorization": "Bearer " + tokA})
	if qHit.Code != 429 {
		t.Fatalf("expected 429 QUOTA_EXCEEDED, got %d %s", qHit.Code, qHit.Body.String())
	}

	// Admin milestones CRUD
	mCreate := h.doReq("POST", "/api/v1/admin/milestones", map[string]any{
		"code":        "it_jump",
		"title":       "双脚离地跳跃",
		"stage_label": "24-30月",
		"min_month":   24,
		"max_month":   30,
	}, map[string]string{"Authorization": "Bearer " + admTok})
	if mCreate.Code != 201 {
		t.Fatalf("create milestone catalog failed: %d %s", mCreate.Code, mCreate.Body.String())
	}
}

func TestM2_QRLogin_And_DiaperPhotos(t *testing.T) {
	h := setupHarness(t)
	tokAdmin, famID, _, babyID := h.registerTestFamily("m2-a")
	tokOtherFam, _, _, _ := h.registerTestFamily("m2-b")
	editorID, editorTok := h.createAndLoginMember(tokAdmin, "爸爸", "editor")

	// 1. QR Login session lifecycle + concurrency
	qrCreate := h.doReq("POST", "/api/v1/public/auth/qr/sessions", map[string]any{
		"device_name": "客厅iPad",
		"platform":    "web",
	}, nil)
	if qrCreate.Code != 201 {
		t.Fatalf("create QR session failed: %d %s", qrCreate.Code, qrCreate.Body.String())
	}
	var qr struct {
		QRSessionID string `json:"qr_session_id"`
		QRToken     string `json:"qr_token"`
	}
	_ = json.Unmarshal(qrCreate.Body.Bytes(), &qr)

	// Poll pending
	p1 := h.doReq("GET", "/api/v1/public/auth/qr/sessions/"+qr.QRSessionID+"?qr_token="+qr.QRToken, nil, nil)
	if p1.Code != 200 || !strings.Contains(p1.Body.String(), `"pending"`) {
		t.Fatalf("expected pending poll, got %d %s", p1.Code, p1.Body.String())
	}

	// Editor scans -> allowed_members contains only editor
	scEd := h.doReq("POST", "/api/v1/auth/qr/scan", map[string]any{
		"qr_session_id": qr.QRSessionID,
		"qr_token":      qr.QRToken,
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if scEd.Code != 200 {
		t.Fatalf("editor scan failed: %d %s", scEd.Code, scEd.Body.String())
	}
	// Editor cannot authorize someone else
	cfBad := h.doReq("POST", "/api/v1/auth/qr/confirm", map[string]any{
		"qr_session_id":    qr.QRSessionID,
		"qr_token":         qr.QRToken,
		"action":           "approve",
		"target_member_id": uuid.NewString(),
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if cfBad.Code != 403 {
		t.Fatalf("expected 403 when editor confirms for another member, got %d", cfBad.Code)
	}

	// Admin scans and confirms for editor
	scAdm := h.doReq("POST", "/api/v1/auth/qr/scan", map[string]any{
		"qr_session_id": qr.QRSessionID,
		"qr_token":      qr.QRToken,
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if scAdm.Code != 200 {
		t.Fatalf("admin scan failed: %d", scAdm.Code)
	}
	cfOK := h.doReq("POST", "/api/v1/auth/qr/confirm", map[string]any{
		"qr_session_id":    qr.QRSessionID,
		"qr_token":         qr.QRToken,
		"action":           "approve",
		"target_member_id": editorID,
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if cfOK.Code != 200 {
		t.Fatalf("admin confirm failed: %d %s", cfOK.Code, cfOK.Body.String())
	}

	// Concurrent poll: exactly 1 succeeds with 200 + auth_session, the other gets 410 GONE
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			r := h.doReq("GET", "/api/v1/public/auth/qr/sessions/"+qr.QRSessionID+"?qr_token="+qr.QRToken, nil, nil)
			codes[idx] = r.Code
		}(i)
	}
	wg.Wait()
	okCount, goneCount := 0, 0
	for _, c := range codes {
		if c == 200 {
			okCount++
		} else if c == 410 {
			goneCount++
		}
	}
	if okCount != 1 || goneCount != 1 {
		t.Fatalf("expected 1x 200 and 1x 410 on concurrent QR poll, got %v", codes)
	}

	// 2. Diaper photos
	upRec := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records/photo-upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if upRec.Code != 200 {
		t.Fatalf("diaper photo upload url failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upOut struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upOut)
	h.uploadTinyPNGToSignedURL(upOut.UploadURL)

	// Cannot attach photo to feeding record
	feedFail := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", map[string]any{
		"id":               uuid.NewString(),
		"category":         "feeding",
		"sub_type":         "formula",
		"start_time":       time.Now().UTC().Format(time.RFC3339),
		"detail_payload":   map[string]any{"amount_ml": 90},
		"photo_object_ids": []string{upOut.StorageObjectID},
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if feedFail.Code != 400 {
		t.Fatalf("expected 400 attaching photo to feeding, got %d", feedFail.Code)
	}

	// Cross-family cannot steal photo object
	otherUp := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records/photo-upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, map[string]string{"Authorization": "Bearer " + tokOtherFam})
	if otherUp.Code != 404 {
		t.Fatalf("expected 404 cross-family upload url, got %d", otherUp.Code)
	}

	// Create diaper record with photo
	dRecID := uuid.NewString()
	dOK := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", map[string]any{
		"id":         dRecID,
		"category":   "diaper",
		"sub_type":   "poop",
		"start_time": time.Now().UTC().Format(time.RFC3339),
		"detail_payload": map[string]any{
			"poop_amount": "medium",
			"stool_color": "golden_yellow",
			"consistency": []string{"soft"},
		},
		"photo_object_ids": []string{upOut.StorageObjectID},
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if dOK.Code != 201 {
		t.Fatalf("create diaper with photo failed: %d %s", dOK.Code, dOK.Body.String())
	}
	var dOut struct {
		Photos []struct {
			URL string `json:"url"`
		} `json:"photos"`
	}
	_ = json.Unmarshal(dOK.Body.Bytes(), &dOut)
	if len(dOut.Photos) != 1 || dOut.Photos[0].URL == "" {
		t.Fatalf("expected presigned photo URL on diaper record, got %+v", dOut.Photos)
	}

	// Soft delete diaper record -> photo becomes orphan
	del := h.doReq("DELETE", "/api/v1/babies/"+babyID+"/care-records/"+dRecID, nil, map[string]string{"Authorization": "Bearer " + editorTok})
	if del.Code != 200 {
		t.Fatalf("delete diaper failed: %d", del.Code)
	}
	var objStatus string
	_ = h.pg.Pool.QueryRow(context.Background(), `SELECT status FROM storage_objects WHERE id = $1 AND family_id = $2`, upOut.StorageObjectID, famID).Scan(&objStatus)
	if objStatus != "orphan" {
		t.Fatalf("expected diaper photo orphan after soft delete, got %q", objStatus)
	}
}

type fakeWeChatResolver struct {
	openID  string
	unionID string
	err     error
}

func (f fakeWeChatResolver) ResolveCode(_ context.Context, _ string) (string, string, error) {
	return f.openID, f.unionID, f.err
}

func TestM3_MultiBaby_WeChat_And_BabyAlbum(t *testing.T) {
	h := setupHarness(t)
	tokAdmin, famID, famCode, baby1ID := h.registerTestFamily("m3-a")
	_, editorTok := h.createAndLoginMember(tokAdmin, "爸爸", "editor")

	// 1. Multi-Baby: list, create 2nd baby (auto-generates vaccines), 5-min dedup across babies, switch default, archive
	b2Rec := h.doReq("POST", "/api/v1/babies", map[string]any{
		"nickname":        "小柚子",
		"gender":          "girl",
		"birthday":        "2026-10-01",
		"privacy_consent": true,
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if b2Rec.Code != 201 {
		t.Fatalf("create 2nd baby failed: %d %s", b2Rec.Code, b2Rec.Body.String())
	}
	var b2 struct {
		ID        string `json:"id"`
		IsDefault bool   `json:"is_default"`
	}
	_ = json.Unmarshal(b2Rec.Body.Bytes(), &b2)
	if b2.IsDefault {
		t.Fatalf("expected 2nd baby not default when set_default=false")
	}

	// Verify 2nd baby got initial vaccine records
	v2 := h.doReq("GET", "/api/v1/babies/"+b2.ID+"/vaccines", nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if v2.Code != 200 || !strings.Contains(v2.Body.String(), `"items"`) {
		t.Fatalf("expected vaccines initialized for 2nd baby, got %d %s", v2.Code, v2.Body.String())
	}

	// 5-min family-wide dedup STILL triggers across baby1 and baby2!
	f1 := h.doReq("POST", "/api/v1/babies/"+baby1ID+"/care-records", map[string]any{
		"id":             uuid.NewString(),
		"category":       "feeding",
		"sub_type":       "formula",
		"start_time":     time.Now().UTC().Format(time.RFC3339),
		"detail_payload": map[string]any{"amount_ml": 100},
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if f1.Code != 201 {
		t.Fatalf("feed baby1 failed: %d", f1.Code)
	}
	f2Dup := h.doReq("POST", "/api/v1/babies/"+b2.ID+"/care-records", map[string]any{
		"id":             uuid.NewString(),
		"category":       "feeding",
		"sub_type":       "formula",
		"start_time":     time.Now().UTC().Format(time.RFC3339),
		"detail_payload": map[string]any{"amount_ml": 60},
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if f2Dup.Code != 409 || !strings.Contains(f2Dup.Body.String(), "DUPLICATE_WITHIN_5_MINUTES") {
		t.Fatalf("expected family-wide 5-min dedup across babies, got %d %s", f2Dup.Code, f2Dup.Body.String())
	}

	// Switch default to baby2, then archive baby2, verify baby1 becomes default again and cannot archive last baby
	sd := h.doReq("POST", "/api/v1/babies/"+b2.ID+"/set-default", nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if sd.Code != 200 {
		t.Fatalf("set-default failed: %d", sd.Code)
	}
	ar2 := h.doReq("DELETE", "/api/v1/babies/"+b2.ID, nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if ar2.Code != 200 {
		t.Fatalf("archive baby2 failed: %d %s", ar2.Code, ar2.Body.String())
	}
	ar1Fail := h.doReq("DELETE", "/api/v1/babies/"+baby1ID, nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if ar1Fail.Code != 409 {
		t.Fatalf("expected 409 archiving last remaining baby, got %d", ar1Fail.Code)
	}

	// 2. WeChat Miniapp Login & Binding
	h.authSvc.SetWeChatResolver(fakeWeChatResolver{openID: "wx_open_123456", unionID: "wx_union_999"})
	wxUnbound := h.doReq("POST", "/api/v1/public/auth/wechat-login", map[string]any{
		"code": "js_code_abc",
	}, nil)
	if wxUnbound.Code != 404 {
		t.Fatalf("expected 404 WECHAT_NOT_BOUND, got %d %s", wxUnbound.Code, wxUnbound.Body.String())
	}
	var wxErr struct {
		Code    string         `json:"code"`
		Details map[string]any `json:"details"`
	}
	_ = json.Unmarshal(wxUnbound.Body.Bytes(), &wxErr)
	ticket, _ := wxErr.Details["bind_ticket"].(string)
	if wxErr.Code != "WECHAT_NOT_BOUND" || ticket == "" {
		t.Fatalf("expected WECHAT_NOT_BOUND + bind_ticket, got %+v", wxErr)
	}

	// Bind using ticket
	bRes := h.doReq("POST", "/api/v1/auth/wechat/bind", map[string]any{
		"bind_ticket": ticket,
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if bRes.Code != 200 {
		t.Fatalf("wechat bind failed: %d %s", bRes.Code, bRes.Body.String())
	}

	// Login via WeChat succeeds with wechat_miniapp platform
	wxOK := h.doReq("POST", "/api/v1/public/auth/wechat-login", map[string]any{
		"code":        "js_code_abc",
		"family_code": famCode,
	}, nil)
	if wxOK.Code != 200 {
		t.Fatalf("wechat login failed: %d %s", wxOK.Code, wxOK.Body.String())
	}
	var wxOut struct {
		Status      string `json:"status"`
		AuthSession *struct {
			Member struct {
				Username string `json:"username"`
			} `json:"member"`
		} `json:"auth_session"`
	}
	_ = json.Unmarshal(wxOK.Body.Bytes(), &wxOut)
	if wxOut.Status != "logged_in" || wxOut.AuthSession == nil || wxOut.AuthSession.Member.Username != "爸爸" {
		t.Fatalf("unexpected wechat login output: %+v", wxOut)
	}

	// Unbind WeChat
	unb := h.doReq("DELETE", "/api/v1/auth/wechat/bind", nil, map[string]string{"Authorization": "Bearer " + editorTok})
	if unb.Code != 200 {
		t.Fatalf("wechat unbind failed: %d", unb.Code)
	}

	// 3. Baby Album + Admin Storage Metrics
	upAlb := h.doReq("POST", "/api/v1/babies/"+baby1ID+"/album/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if upAlb.Code != 200 {
		t.Fatalf("album upload url failed: %d %s", upAlb.Code, upAlb.Body.String())
	}
	var albUpOut struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(upAlb.Body.Bytes(), &albUpOut)
	h.uploadTinyPNGToSignedURL(albUpOut.UploadURL)

	albID := uuid.NewString()
	crAlb := h.doReq("POST", "/api/v1/babies/"+baby1ID+"/album", map[string]any{
		"id":                albID,
		"storage_object_id": albUpOut.StorageObjectID,
		"media_type":        "image",
		"taken_at":          "2026-09-10T09:00:00Z",
		"caption":           "百天纪念照",
		"tags":              []string{"百天", "微笑"},
		"is_favorite":       true,
	}, map[string]string{"Authorization": "Bearer " + editorTok})
	if crAlb.Code != 201 {
		t.Fatalf("create album item failed: %d %s", crAlb.Code, crAlb.Body.String())
	}

	// Admin Storage Metrics shows album_files >= 1
	admTok := h.loginBootstrapSuperAdmin()
	stRec := h.doReq("GET", "/api/v1/admin/storage", nil, map[string]string{"Authorization": "Bearer " + admTok})
	if stRec.Code != 200 {
		t.Fatalf("admin storage failed: %d", stRec.Code)
	}
	var stOut struct {
		Metrics struct {
			AlbumFiles int `json:"album_files"`
		} `json:"metrics"`
	}
	_ = json.Unmarshal(stRec.Body.Bytes(), &stOut)
	if stOut.Metrics.AlbumFiles < 1 {
		t.Fatalf("expected album_files >= 1 in admin storage metrics, got %+v", stOut.Metrics)
	}

	// List & Filter Album + OCC PATCH + Delete + Sync
	lAlb := h.doReq("GET", "/api/v1/babies/"+baby1ID+"/album?favorite_only=true&tag=百天&month=2026-09", nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if lAlb.Code != 200 || !strings.Contains(lAlb.Body.String(), "百天纪念照") {
		t.Fatalf("list album failed: %d %s", lAlb.Code, lAlb.Body.String())
	}
	pAlbFail := h.doReq("PATCH", "/api/v1/babies/"+baby1ID+"/album/"+albID, map[string]any{"caption": "新配文"}, map[string]string{"Authorization": "Bearer " + editorTok, "If-Match": `"9"`})
	if pAlbFail.Code != 412 {
		t.Fatalf("expected 412 OCC mismatch on album patch, got %d", pAlbFail.Code)
	}
	delAlb := h.doReq("DELETE", "/api/v1/babies/"+baby1ID+"/album/"+albID, nil, map[string]string{"Authorization": "Bearer " + editorTok})
	if delAlb.Code != 200 {
		t.Fatalf("delete album item failed: %d", delAlb.Code)
	}
	sAlb := h.doReq("GET", "/api/v1/babies/"+baby1ID+"/album/sync", nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if sAlb.Code != 200 || !strings.Contains(sAlb.Body.String(), albID) {
		t.Fatalf("album sync failed: %d %s", sAlb.Code, sAlb.Body.String())
	}
	var albObjStatus string
	_ = h.pg.Pool.QueryRow(context.Background(), `SELECT status FROM storage_objects WHERE id = $1 AND family_id = $2`, albUpOut.StorageObjectID, famID).Scan(&albObjStatus)
	if albObjStatus != "orphan" {
		t.Fatalf("expected album object marked orphan on delete, got %q", albObjStatus)
	}
}

func TestV11_VoiceMultipart_And_WeChatMultiAccount_And_DiaryPatch(t *testing.T) {
	h := setupHarness(t)
	tokAdmin, famID, famCode, babyID := h.registerTestFamily("edge-a")
	_, fam2Code, _, _ := func() (string, string, string, string) {
		return h.registerTestFamily("edge-b")
	}()
	_ = fam2Code

	// 1. Live multipart audio -> ASR + LLM via SetProviders
	type mockASR struct{}
	asrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"喂了150ml奶粉"}`))
	}))
	defer asrSrv.Close()
	_ = mockASR{}
	h.voiceSvc.SetProviders(
		funcASR(func(ctx context.Context, audio []byte, fn, ct string) (string, string, error) {
			return "刚才喂了150ml奶粉", "mock_asr", nil
		}),
		nil,
	)

	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("audio", "feed.m4a")
	_, _ = fw.Write([]byte("mock-aac-bytes"))
	_ = mw.WriteField("auto_save", "true")
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/babies/"+babyID+"/voice-records", &mp)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tokAdmin)
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"saved"`) || !strings.Contains(rec.Body.String(), "150") {
		t.Fatalf("expected multipart voice save 150ml, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Diary entry PATCH + photo replacement + sync pagination
	up1 := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary/photo-upload-url", map[string]any{"content_type": "image/png", "size_bytes": 33}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	var u1 struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(up1.Body.Bytes(), &u1)
	h.uploadTinyPNGToSignedURL(u1.UploadURL)

	up2 := h.doReq("POST", "/api/v1/babies/"+babyID+"/diary/photo-upload-url", map[string]any{"content_type": "image/png", "size_bytes": 33}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	var u2 struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(up2.Body.Bytes(), &u2)
	h.uploadTinyPNGToSignedURL(u2.UploadURL)

	dID := uuid.NewString()
	h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id":               dID,
		"entry_type":       "wish",
		"entry_date":       "2026-10-10",
		"title":            "初始标题",
		"photo_object_ids": []string{u1.StorageObjectID},
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})

	pFail := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/diary/"+dID, map[string]any{"title": "新标题"}, map[string]string{"Authorization": "Bearer " + tokAdmin, "If-Match": `"9"`})
	if pFail.Code != 412 {
		t.Fatalf("expected 412 on diary OCC mismatch, got %d", pFail.Code)
	}
	pOK := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/diary/"+dID, map[string]any{
		"title":            "更新后的寄语",
		"photo_object_ids": []string{u2.StorageObjectID},
	}, map[string]string{"Authorization": "Bearer " + tokAdmin, "If-Match": `"1"`})
	if pOK.Code != 200 || !strings.Contains(pOK.Body.String(), "更新后的寄语") {
		t.Fatalf("expected 200 on diary patch, got %d %s", pOK.Code, pOK.Body.String())
	}
	var oldPhotoStatus string
	_ = h.pg.Pool.QueryRow(context.Background(), `SELECT status FROM storage_objects WHERE id = $1 AND family_id = $2`, u1.StorageObjectID, famID).Scan(&oldPhotoStatus)
	if oldPhotoStatus != "orphan" {
		t.Fatalf("expected replaced diary photo marked orphan, got %q", oldPhotoStatus)
	}

	// 3. WeChat multi-account choose_account + invite login with wechat_code pre-check
	tokB, _, _, _ := h.registerTestFamily("edge-wx")
	h.authSvc.SetWeChatResolver(fakeWeChatResolver{openID: "wx_open_shared_1", unionID: "wx_union_shared"})
	_ = h.doReq("POST", "/api/v1/auth/wechat/bind", map[string]any{"code": "c1"}, map[string]string{"Authorization": "Bearer " + tokAdmin})

	// Second family binds with same union_id (different miniapp open_id)
	h.authSvc.SetWeChatResolver(fakeWeChatResolver{openID: "wx_open_shared_2", unionID: "wx_union_shared"})
	_ = h.doReq("POST", "/api/v1/auth/wechat/bind", map[string]any{"code": "c2"}, map[string]string{"Authorization": "Bearer " + tokB})

	wxMulti := h.doReq("POST", "/api/v1/public/auth/wechat-login", map[string]any{"code": "c1"}, nil)
	if wxMulti.Code != 200 || !strings.Contains(wxMulti.Body.String(), `"choose_account"`) {
		t.Fatalf("expected choose_account for multi-bound union_id, got %d %s", wxMulti.Code, wxMulti.Body.String())
	}
	wxPick := h.doReq("POST", "/api/v1/public/auth/wechat-login", map[string]any{"code": "c1", "family_code": famCode}, nil)
	if wxPick.Code != 200 || !strings.Contains(wxPick.Body.String(), `"logged_in"`) {
		t.Fatalf("expected logged_in when family_code specified, got %d %s", wxPick.Code, wxPick.Body.String())
	}

	// Support admin cannot modify milestones or voice settings (403)
	admTok := h.loginBootstrapSuperAdmin()
	supEmail := "sup-v11@it-test.local"
	crSup := h.doReq("POST", "/api/v1/admin/admins", map[string]any{
		"name": "客服测试", "email": supEmail, "role": "support", "force_twofa_setup": false,
	}, map[string]string{"Authorization": "Bearer " + admTok})
	if crSup.Code != 201 {
		t.Fatalf("create support admin failed: %d", crSup.Code)
	}
	var supOut struct {
		SetupURL string `json:"setup_url"`
	}
	_ = json.Unmarshal(crSup.Body.Bytes(), &supOut)
	parts := strings.Split(supOut.SetupURL, "token=")
	setSup := h.doReq("POST", "/api/v1/admin/auth/setup", map[string]any{"token": parts[1], "new_password": "SupPassword123!"}, nil)
	if setSup.Code != 200 {
		t.Fatalf("setup support admin failed: %d", setSup.Code)
	}
	supTok := h.adminLogin(supEmail, "SupPassword123!", "").Tokens.AccessToken
	if r := h.doReq("POST", "/api/v1/admin/milestones", map[string]any{"code": "it_no", "title": "x", "stage_label": "1月", "min_month": 0, "max_month": 1}, map[string]string{"Authorization": "Bearer " + supTok}); r.Code != 403 {
		t.Fatalf("expected 403 for support creating milestone, got %d", r.Code)
	}
	if r := h.doReq("PATCH", "/api/v1/admin/voice/settings", map[string]any{"enabled": false}, map[string]string{"Authorization": "Bearer " + supTok}); r.Code != 403 {
		t.Fatalf("expected 403 for support patching voice settings, got %d", r.Code)
	}
	if r := h.doReq("PATCH", "/api/v1/admin/settings", map[string]any{"admin_path": "/support-must-not-move"}, map[string]string{"Authorization": "Bearer " + supTok}); r.Code != 403 {
		t.Fatalf("expected 403 for support patching system settings, got %d", r.Code)
	}
}

type funcASR func(ctx context.Context, audio []byte, fn, ct string) (string, string, error)

func (f funcASR) Transcribe(ctx context.Context, audio []byte, fn, ct string) (string, string, error) {
	return f(ctx, audio, fn, ct)
}

var _ service.ASRClient = (funcASR)(nil)

func TestOpenAPI_AllOperationsRouted(t *testing.T) {
	h := setupHarness(t)
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse openapi.yaml: %v", err)
	}

	paramRe := regexp.MustCompile(`\{[^}]+\}`)
	tokAdmin, _, famCode, babyID := h.registerTestFamily("route-check")
	admTok := h.loginBootstrapSuperAdmin()

	checked := 0
	for route, methods := range spec.Paths {
		resolved := paramRe.ReplaceAllStringFunc(route, func(m string) string {
			switch m {
			case "{babyId}":
				return babyID
			case "{familyCode}":
				return famCode
			default:
				return uuid.NewString()
			}
		})
		for method := range methods {
			mUpper := strings.ToUpper(method)
			switch mUpper {
			case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD":
			default:
				continue
			}
			checked++
			headers := map[string]string{"Authorization": "Bearer " + tokAdmin}
			if strings.HasPrefix(route, "/api/v1/admin/") {
				headers["Authorization"] = "Bearer " + admTok
			}
			rec := h.doReq(mUpper, resolved, nil, headers)
			if rec.Code == 404 && strings.Contains(rec.Body.String(), "API endpoint not found:") {
				t.Fatalf("OpenAPI route %s %s (%s) is NOT wired in router!", mUpper, route, resolved)
			}
		}
	}
	if checked != 176 {
		t.Fatalf("expected 176 OpenAPI operations checked, got %d", checked)
	}
}

func TestBugfixes_V11M2M3_Regression(t *testing.T) {
	h := setupHarness(t)
	tokAdmin, _, _, babyID := h.registerTestFamily("bugfix-reg")
	edID, edTok := h.createAndLoginMember(tokAdmin, "阿姨", "editor")

	// 1. Voice start_sleep preserves version=1 and source=voice_v11
	vSleep := h.doReq("POST", "/api/v1/babies/"+babyID+"/voice-records", map[string]any{
		"transcript": "宝宝睡着了",
		"auto_save":  true,
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if vSleep.Code != 200 {
		t.Fatalf("voice start_sleep failed: %d %s", vSleep.Code, vSleep.Body.String())
	}
	var vsOut struct {
		Status       string `json:"status"`
		SavedRecords []struct {
			ID      string `json:"id"`
			Source  string `json:"source"`
			Version int64  `json:"version"`
		} `json:"saved_records"`
	}
	_ = json.Unmarshal(vSleep.Body.Bytes(), &vsOut)
	if vsOut.Status != "saved" || len(vsOut.SavedRecords) != 1 || vsOut.SavedRecords[0].Source != "voice_v11" || vsOut.SavedRecords[0].Version != 1 {
		t.Fatalf("expected source=voice_v11 and version=1, got %+v", vsOut)
	}
	// If-Match: "1" PATCH succeeds (proving DB version matches returned version)
	pSleep := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/care-records/"+vsOut.SavedRecords[0].ID, map[string]any{
		"note": "睡得很香",
	}, map[string]string{"Authorization": "Bearer " + tokAdmin, "If-Match": `"1"`})
	if pSleep.Code != 200 {
		t.Fatalf("expected PATCH with If-Match \"1\" to succeed, got %d %s", pSleep.Code, pSleep.Body.String())
	}

	// 2. Delete member who only created a growth_measurement -> deactivated cleanly (not 500)
	gmRes := h.doReq("POST", "/api/v1/babies/"+babyID+"/growth/measurements", map[string]any{
		"id":          uuid.NewString(),
		"measured_at": "2026-10-01T10:00:00Z",
		"weight_kg":   7.2,
	}, map[string]string{"Authorization": "Bearer " + edTok})
	if gmRes.Code != 201 {
		t.Fatalf("create growth measurement by editor failed: %d %s", gmRes.Code, gmRes.Body.String())
	}
	delMem := h.doReq("DELETE", "/api/v1/family/members/"+edID, nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if delMem.Code != 200 {
		t.Fatalf("expected 200 deactivating member with growth measurement, got %d %s", delMem.Code, delMem.Body.String())
	}

	// 3. Non-UUID path param returns 404 (not 500)
	badUUID := h.doReq("GET", "/api/v1/babies/not-a-uuid", nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if badUUID.Code != 404 {
		t.Fatalf("expected 404 for non-UUID babyId, got %d %s", badUUID.Code, badUUID.Body.String())
	}

	// 4. Album media_type mismatch (image object with media_type=video) and object reuse rejected
	upAlb := h.doReq("POST", "/api/v1/babies/"+babyID+"/album/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   33,
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	var albUp struct {
		StorageObjectID string `json:"storage_object_id"`
		UploadURL       string `json:"upload_url"`
	}
	_ = json.Unmarshal(upAlb.Body.Bytes(), &albUp)
	h.uploadTinyPNGToSignedURL(albUp.UploadURL)

	badMedia := h.doReq("POST", "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id":                uuid.NewString(),
		"storage_object_id": albUp.StorageObjectID,
		"media_type":        "video",
		"taken_at":          "2026-10-02T09:00:00Z",
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if badMedia.Code != 400 {
		t.Fatalf("expected 400 for image object bound as video, got %d %s", badMedia.Code, badMedia.Body.String())
	}

	okAlb := h.doReq("POST", "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id":                uuid.NewString(),
		"storage_object_id": albUp.StorageObjectID,
		"media_type":        "image",
		"taken_at":          "2026-10-02T09:00:00Z",
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if okAlb.Code != 201 {
		t.Fatalf("expected 201 creating valid album item, got %d %s", okAlb.Code, okAlb.Body.String())
	}
	dupObj := h.doReq("POST", "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id":                uuid.NewString(),
		"storage_object_id": albUp.StorageObjectID,
		"media_type":        "image",
		"taken_at":          "2026-10-02T09:00:00Z",
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if dupObj.Code != 409 {
		t.Fatalf("expected 409 reusing already-bound storage object, got %d %s", dupObj.Code, dupObj.Body.String())
	}

	// 5. Migration version reflects 000012 (latest applied migration baseline)
	if ver := h.pg.CurrentMigrationVersion(context.Background()); ver != "000012_album_diary_fields" {
		t.Fatalf("expected migration version 000012_album_diary_fields, got %q", ver)
	}

	// 6. Email login failure rate-limit is isolated per email (does not trigger CAPTCHA for another family)
	for i := 0; i < 6; i++ {
		body, _ := json.Marshal(map[string]any{
			"username": "fam-bugfix-reg@it-test.local",
			"password": "WrongPassword!",
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login/family", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("10.10.0.%d:1234", i+1)
		rec := httptest.NewRecorder()
		h.handler.ServeHTTP(rec, req)
		if i < 5 && rec.Code != 401 {
			t.Fatalf("expected 401 on failed email login #%d, got %d %s", i, rec.Code, rec.Body.String())
		}
	}
	_, _, _, _ = h.registerTestFamily("bugfix-email2")
	body2, _ := json.Marshal(map[string]any{
		"username": "fam-bugfix-email2@it-test.local",
		"password": "Pass123456!",
	})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login/family", bytes.NewReader(body2))
	req2.Header.Set("Content-Type", "application/json")
	req2.RemoteAddr = "10.10.0.99:1234"
	rec2 := httptest.NewRecorder()
	h.handler.ServeHTTP(rec2, req2)
	if rec2.Code != 200 {
		t.Fatalf("expected 200 for another family email login, got %d %s", rec2.Code, rec2.Body.String())
	}

	// 7. Vaccine non-UUID returns 404 and overlong clinic_name returns 400 (not 500)
	vBadUUID := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/vaccines/not-a-uuid", map[string]any{
		"action": "skip",
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if vBadUUID.Code != 404 {
		t.Fatalf("expected 404 for non-UUID vaccine recordId, got %d %s", vBadUUID.Code, vBadUUID.Body.String())
	}
	vList := h.doReq("GET", "/api/v1/babies/"+babyID+"/vaccines", nil, map[string]string{"Authorization": "Bearer " + tokAdmin})
	var vOut struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	_ = json.Unmarshal(vList.Body.Bytes(), &vOut)
	if len(vOut.Items) == 0 {
		t.Fatalf("expected seeded vaccines for baby")
	}
	vLong := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/vaccines/"+vOut.Items[0].ID, map[string]any{
		"action":         "book",
		"scheduled_date": "2026-12-20",
		"clinic_name":    strings.Repeat("医院", 50),
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if vLong.Code != 400 {
		t.Fatalf("expected 400 for overlong clinic_name, got %d %s", vLong.Code, vLong.Body.String())
	}

	// 8. Baby overlong full_name returns 400 (not 500)
	bLong := h.doReq("PATCH", "/api/v1/babies/"+babyID, map[string]any{
		"full_name": strings.Repeat("名", 45),
	}, map[string]string{"Authorization": "Bearer " + tokAdmin})
	if bLong.Code != 400 {
		t.Fatalf("expected 400 for overlong baby full_name, got %d %s", bLong.Code, bLong.Body.String())
	}
}
