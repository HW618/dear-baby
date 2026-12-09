package tests

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/google/uuid"
)

// TestReviewFix_IncrWithTTLDoesNotRefreshWindow guards the fixed-window rate
// limiter: later increments must not extend the expiry of an existing counter.
func TestReviewFix_IncrWithTTLDoesNotRefreshWindow(t *testing.T) {
	h := setupHarness(t)
	ctx := context.Background()
	key := "rl:test:review_fix:" + uuid.NewString()
	t.Cleanup(func() { _ = h.rdb.Del(context.Background(), key) })

	n, err := h.rdb.IncrWithTTL(ctx, key, 250*time.Millisecond)
	if err != nil || n != 1 {
		t.Fatalf("first increment: n=%d err=%v", n, err)
	}
	// Keep incrementing while the window is still open; the TTL should not move.
	time.Sleep(150 * time.Millisecond)
	if n, err = h.rdb.IncrWithTTL(ctx, key, 250*time.Millisecond); err != nil || n != 2 {
		t.Fatalf("second increment: n=%d err=%v", n, err)
	}
	time.Sleep(200 * time.Millisecond) // total > original 250ms TTL
	n, err = h.rdb.IncrWithTTL(ctx, key, 250*time.Millisecond)
	if err != nil {
		t.Fatalf("third increment: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected window to have rolled over, got counter=%d", n)
	}
}

func TestReviewFix_GrowthNullClear_DeletedCustomTagEdit_RegisterPlatform_GrowthSyncIncludeDiary(t *testing.T) {
	h := setupHarness(t)

	// 1. Register family with explicit platform="android" and device_name
	suffix := stringsSuffix()
	regRec := h.doReq("POST", "/api/v1/auth/register-family", map[string]any{
		"email":           "rf-" + suffix + "@it-test.local",
		"password":        "Pass123456!",
		"family_code":     "rf_" + suffix,
		"family_name":     "修复测试之家",
		"admin_username":  "妈妈",
		"privacy_consent": true,
		"device_name":     "Pixel 9",
		"platform":        "android",
		"baby": map[string]any{
			"nickname": "小丸子",
			"gender":   "girl",
			"birthday": "2026-06-01",
		},
	}, nil)
	if regRec.Code != 201 {
		t.Fatalf("register-family failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var regOut struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
		Family struct {
			ID string `json:"id"`
		} `json:"family"`
		Babies []struct {
			ID string `json:"id"`
		} `json:"babies"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &regOut)
	tok := regOut.Tokens.AccessToken
	famID := regOut.Family.ID
	babyID := regOut.Babies[0].ID
	auth := map[string]string{"Authorization": "Bearer " + tok}

	var plat string
	var devName *string
	if err := h.pg.Pool.QueryRow(context.Background(), `
		SELECT platform, device_name FROM member_sessions WHERE family_id = $1 ORDER BY created_at DESC LIMIT 1
	`, famID).Scan(&plat, &devName); err != nil {
		t.Fatalf("query member_sessions failed: %v", err)
	}
	if plat != "android" || devName == nil || *devName != "Pixel 9" {
		t.Fatalf("expected platform=android device_name='Pixel 9', got plat=%q dev=%v", plat, devName)
	}

	// 2. Growth measurement PATCH clears weight_kg / height_cm / note when null,
	//    and rejects clearing all three metrics.
	mID := uuid.NewString()
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/growth/measurements", map[string]any{
		"id":          mID,
		"measured_at": "2026-09-01T10:00:00Z",
		"weight_kg":   6.4,
		"height_cm":   61.5,
		"head_cm":     40.5,
		"note":        "初始备注",
	}, auth), 201, nil)

	var cleared domain.GrowthMeasurement
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyID+"/growth/measurements/"+mID, map[string]any{
		"weight_kg": nil,
		"height_cm": nil,
		"note":      nil,
	}, auth), 200, &cleared)
	if cleared.WeightKg != nil || cleared.HeightCm != nil || cleared.Note != nil {
		t.Fatalf("expected weight_kg/height_cm/note cleared to nil, got %+v", cleared)
	}
	if cleared.HeadCm == nil || *cleared.HeadCm != 40.5 {
		t.Fatalf("expected head_cm=40.5 preserved, got %v", cleared.HeadCm)
	}
	if r := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/growth/measurements/"+mID, map[string]any{
		"head_cm": nil,
	}, auth); r.Code != 400 {
		t.Fatalf("expected 400 when clearing last remaining metric, got %d %s", r.Code, r.Body.String())
	}

	// 3. Deleted custom tag on historical care_record remains editable,
	//    while adding a deleted tag to a new/other record is still rejected.
	var createdTag domain.CustomTag
	h.mustJSON(h.doReq("POST", "/api/v1/family/tags", map[string]any{"name": "湿疹"}, auth), 201, &createdTag)

	recID := uuid.NewString()
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", domain.CreateCareRecordRequest{
		ID:            recID,
		Category:      domain.CareCategoryDiaper,
		SubType:       domain.SubTypePee,
		StartTime:     time.Now().UTC(),
		DetailPayload: map[string]any{"pee_amount": "medium", "pee_color": "light_yellow", "red_butt": false, "diaper_cream": false},
		Tags:          []string{"湿疹"},
	}, auth), 201, nil)

	h.mustJSON(h.doReq("DELETE", "/api/v1/family/tags/"+createdTag.ID, nil, auth), 200, nil)

	var patched domain.CareRecord
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyID+"/care-records/"+recID, map[string]any{
		"note": "更新备注",
		"tags": []string{"湿疹"},
	}, auth), 200, &patched)
	if len(patched.Tags) != 1 || patched.Tags[0] != "湿疹" {
		t.Fatalf("expected retained deleted tag preserved on PATCH, got %v", patched.Tags)
	}

	if r := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", domain.CreateCareRecordRequest{
		ID:            uuid.NewString(),
		Category:      domain.CareCategoryStatusNote,
		SubType:       domain.SubTypeOther,
		StartTime:     time.Now().UTC(),
		DetailPayload: map[string]any{"text": "测试"},
		Tags:          []string{"湿疹"},
	}, auth); r.Code != 400 {
		t.Fatalf("expected 400 adding deleted tag to new record, got %d %s", r.Code, r.Body.String())
	}

	// 4. growth/sync include_diary=false omits diary entries while include_diary=true includes them
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id":         uuid.NewString(),
		"entry_type": "wish",
		"entry_date": "2026-08-01",
		"title":      "百天寄语",
	}, auth), 201, nil)

	var syncNoDiary domain.GrowthSyncResponse
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyID+"/growth/sync?include_diary=false", nil, auth), 200, &syncNoDiary)
	if len(syncNoDiary.UpsertedMeasurements) != 1 || len(syncNoDiary.UpsertedDiaryEntries) != 0 {
		t.Fatalf("expected 1 measurement and 0 diary entries with include_diary=false, got m=%d d=%d",
			len(syncNoDiary.UpsertedMeasurements), len(syncNoDiary.UpsertedDiaryEntries))
	}

	var syncAll domain.GrowthSyncResponse
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyID+"/growth/sync", nil, auth), 200, &syncAll)
	if len(syncAll.UpsertedMeasurements) != 1 || len(syncAll.UpsertedDiaryEntries) != 1 {
		t.Fatalf("expected 1 measurement and 1 diary entry by default, got m=%d d=%d",
			len(syncAll.UpsertedMeasurements), len(syncAll.UpsertedDiaryEntries))
	}
}

func stringsSuffix() string {
	return uuid.NewString()[:8]
}
