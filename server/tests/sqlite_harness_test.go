package tests

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/api"
	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/setup"
	"github.com/HW618/dear-baby/server/internal/web"
	"github.com/google/uuid"
)

// setupSQLiteHarness builds the full HTTP stack on the default zero-dependency
// backend: SQLite + database ephemeral state + local object storage. It needs no
// external services, so it also runs in CI.
func setupSQLiteHarness(t *testing.T) *testHarness {
	t.Helper()
	cfg := config.LoadFromEnv()
	if strings.TrimSpace(cfg.BootstrapAdminPassword) == "" {
		cfg.BootstrapAdminPassword = "Smoke-Pass-123!"
	}
	service.ConfigureMediaURLSigner(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "dearbaby.db")
	cfg.DatabaseBackend = config.BackendSQLite
	cfg.CacheBackend = config.BackendNone
	cfg.StorageBackend = config.BackendLocal
	cfg.LocalStorageRoot = filepath.Join(dir, "media")
	cfg.DataDir = dir
	pg, err := repo.OpenSQLite(ctx, repo.SQLiteConfig{Path: dbPath})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	rdb := repo.NewEphemeralKV(pg)
	storage, err := repo.NewLocalStorage(ctx, filepath.Join(dir, "media"))
	if err != nil {
		pg.Close()
		t.Fatalf("open local storage: %v", err)
	}

	authRepo := repo.NewAuthRepo(pg)
	familyRepo := repo.NewFamilyRepo(pg)
	babyRepo := repo.NewBabyRepo(pg)
	careRepo := repo.NewCareRepo(pg)
	growthRepo := repo.NewGrowthRepo(pg)
	voiceRepo := repo.NewVoiceRepo(pg)
	albumRepo := repo.NewAlbumRepo(pg)
	healthDocRepo := repo.NewHealthDocumentRepo(pg)
	vaccineRepo := repo.NewVaccineRepo(pg)
	feedbackRepo := repo.NewFeedbackRepo(pg)
	adminAuthRepo := repo.NewAdminAuthRepo(pg)
	adminInfraRepo := repo.NewAdminInfraRepo(pg)
	adminOpsRepo := repo.NewAdminOpsRepo(pg)
	uploadRepo := repo.NewUploadRepo(pg)

	if err := service.Bootstrap(ctx, cfg, adminAuthRepo, adminInfraRepo); err != nil {
		pg.Close()
		t.Fatalf("bootstrap failed: %v", err)
	}
	if _, err := pg.Pool.Exec(ctx, `
		UPDATE admin_users SET must_change_password = FALSE, force_twofa_setup = FALSE, status = 'active'
		WHERE lower(email) = lower($1)`, cfg.BootstrapAdminEmail); err != nil {
		pg.Close()
		t.Fatalf("normalize bootstrap admin: %v", err)
	}

	jwtSvc := service.NewJWTService(cfg)
	cronSched := service.NewCronScheduler(pg, storage)
	cronSched.SetRetentionDeps(rdb, adminOpsRepo, 180)
	cronSched.SetUploadDeps(uploadRepo)
	cronSched.Start(ctx)

	authSvc := service.NewAuthService(cfg, authRepo, adminAuthRepo, adminInfraRepo, rdb, storage, jwtSvc)
	familySvc := service.NewFamilyService(cfg, familyRepo, authRepo, rdb, storage)
	babySvc := service.NewBabyService(cfg, babyRepo, storage)
	careSvc := service.NewCareService(careRepo, babyRepo, familyRepo, storage)
	careSvc.SetGrowthRepo(growthRepo)
	voiceSvc := service.NewVoiceService(cfg, voiceRepo, babyRepo, careRepo, careSvc, rdb)
	growthSvc := service.NewGrowthService(growthRepo, babyRepo, careRepo, familyRepo, albumRepo, storage)
	albumSvc := service.NewAlbumService(albumRepo, careRepo, familyRepo, storage)
	healthDocSvc := service.NewHealthDocumentService(healthDocRepo, careRepo, familyRepo, storage)
	vaccineSvc := service.NewVaccineService(vaccineRepo, careRepo)
	feedbackSvc := service.NewFeedbackService(feedbackRepo, storage)
	thumbSvc := service.NewThumbnailService(uploadRepo, storage)
	uploadSvc := service.NewUploadService(cfg, uploadRepo, babyRepo, albumRepo, authRepo, storage, thumbSvc)
	adminAuthSvc := service.NewAdminAuthService(cfg, adminAuthRepo, pg, rdb, jwtSvc)
	adminOpsRepo.SetDefaultAdminPath(cfg.AdminPath)
	adminSvc := service.NewAdminService(cfg, pg, rdb, storage, adminAuthRepo, adminInfraRepo, adminOpsRepo, cronSched)
	adminSvc.SetVoiceRepo(voiceRepo)
	webHandler, err := web.NewHandler(cfg, authSvc)
	if err != nil {
		t.Fatalf("web handler failed: %v", err)
	}
	webHandler.SetAdminService(adminSvc)
	adminSvc.SetOnSiteSettingsChanged(webHandler.InvalidateSiteCache)
	adminAuthSvc.SetAdminPathResolver(webHandler.EffectiveAdminPath)

	setupDir := t.TempDir()
	setupRuntime, err := config.LoadRuntime(config.RuntimeOptions{DataDir: setupDir, ConfigPath: setupDir + "/config.json"})
	if err != nil {
		t.Fatalf("load runtime: %v", err)
	}
	setupSvc := setup.NewService(setupRuntime, nil, cfg.ServerVersion)
	if err := setupSvc.Prepare(); err != nil {
		t.Fatalf("prepare setup service: %v", err)
	}

	releaseSvc := service.NewReleaseService(repo.NewAppReleaseRepo(pg), storage, cfg.DataDir)
	releaseSvc.SetSensitiveGuard(adminSvc)

	handler := api.NewRouterWithDeps(api.AppDeps{
		Config: cfg, Runtime: setupRuntime, SetupSvc: setupSvc, PG: pg, Redis: rdb, Storage: storage, JWT: jwtSvc,
		AuthSvc: authSvc, FamilySvc: familySvc, BabySvc: babySvc, CareSvc: careSvc, VoiceSvc: voiceSvc,
		GrowthSvc: growthSvc, AlbumSvc: albumSvc, HealthDocSvc: healthDocSvc, VaccineSvc: vaccineSvc,
		FeedbackSvc: feedbackSvc, UploadSvc: uploadSvc, AdminAuthSvc: adminAuthSvc, AdminSvc: adminSvc,
		ReleaseSvc:  releaseSvc,
		RegisterWeb: webHandler.RegisterRoutes,
	})
	h := &testHarness{
		t: t, cfg: cfg, pg: pg, kv: rdb, storage: storage, handler: handler,
		cron: cronSched, adminAuthSvc: adminAuthSvc, authSvc: authSvc, voiceSvc: voiceSvc,
	}
	h.sqlitePath = dbPath
	t.Cleanup(func() {
		cronSched.Stop()
		thumbSvc.Stop()
		pg.Close()
	})
	return h
}

// sqliteAdminLogin reads the captcha code from the SQLite ephemeral_kv table and
// signs in, mirroring the Redis-backed adminLogin helper.
func (h *testHarness) sqliteAdminLogin(email, password string) domain.AdminAuthResponse {
	h.t.Helper()
	capRec := h.doReq(http.MethodGet, "/api/v1/admin/auth/captcha", nil, nil)
	if capRec.Code != http.StatusOK {
		h.t.Fatalf("captcha failed: %d %s", capRec.Code, capRec.Body.String())
	}
	var cap struct {
		CaptchaID string `json:"captcha_id"`
	}
	_ = json.Unmarshal(capRec.Body.Bytes(), &cap)
	db, err := sql.Open("sqlite", "file:"+h.sqlitePath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		h.t.Fatal(err)
	}
	defer db.Close()
	var code string
	if err := db.QueryRow(`SELECT value FROM ephemeral_kv WHERE key = ?`, "captcha:"+cap.CaptchaID).Scan(&code); err != nil {
		h.t.Fatalf("read captcha from sqlite: %v", err)
	}
	rec := h.doReq(http.MethodPost, "/api/v1/admin/auth/login", map[string]any{
		"email": email, "password": password, "captcha_id": cap.CaptchaID, "captcha_code": code,
	}, nil)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("admin login failed: %d %s", rec.Code, rec.Body.String())
	}
	var out domain.AdminAuthResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func TestV13SQLiteEndToEnd(t *testing.T) {
	h := setupSQLiteHarness(t)
	suffix := fmt.Sprintf("sq_%d", time.Now().UnixNano()%1e9)
	reg := h.doReq(http.MethodPost, "/api/v1/auth/register-family", map[string]any{
		"email": suffix + "@example.com", "password": "Smoke-Pass-123!", "family_code": suffix,
		"family_name": "SQLite 端到端之家", "admin_username": "妈妈", "privacy_consent": true,
		"baby": map[string]any{"nickname": "小橙子", "gender": "boy", "birthday": "2026-06-01"},
	}, nil)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", reg.Code, reg.Body.String())
	}
	var regOut struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
		Babies []struct {
			ID string `json:"id"`
		} `json:"babies"`
	}
	_ = json.Unmarshal(reg.Body.Bytes(), &regOut)
	tok := regOut.Tokens.AccessToken
	babyID := regOut.Babies[0].ID
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// Care record + growth measurement.
	rec := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/care-records", map[string]any{
		"id": uuidNew(), "category": "feeding", "sub_type": "formula",
		"start_time": time.Now().UTC().Format(time.RFC3339), "detail_payload": map[string]any{"amount_ml": 120},
	}, auth)
	if rec.Code != http.StatusCreated {
		t.Fatalf("care record: %d %s", rec.Code, rec.Body.String())
	}
	ms := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/growth/measurements", map[string]any{
		"id": uuidNew(), "measured_at": "2026-09-01T10:00:00Z", "weight_kg": 6.4,
	}, auth)
	if ms.Code != http.StatusCreated {
		t.Fatalf("measurement: %d %s", ms.Code, ms.Body.String())
	}
	list := h.doReq(http.MethodGet, "/api/v1/babies/"+babyID+"/care-records", nil, auth)
	if list.Code != http.StatusOK {
		t.Fatalf("care list: %d %s", list.Code, list.Body.String())
	}

	// TUS upload -> album -> dedup -> media range.
	payload := []byte("\x89PNG\r\n\x1a\nsqlite-e2e-image")
	objID, hash := uploadViaTUS(t, h, tok, babyID, "baby_album", "a.png", "image/png", payload)
	album := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/album", map[string]any{
		"id": uuidNew(), "storage_object_id": objID, "media_type": "image",
		"taken_at": "2026-09-10T09:00:00Z", "taken_offset_minutes": 480,
		"taken_latitude": 31.23, "taken_longitude": 121.47,
		"location_city": "上海市", "location_district": "浦东新区",
		"location_source": "exif_gps", "metadata_source": "exif",
	}, auth)
	if album.Code != http.StatusCreated {
		t.Fatalf("album create: %d %s", album.Code, album.Body.String())
	}
	var albumOut struct {
		ID      string  `json:"id"`
		URL     *string `json:"url"`
		Storage string  `json:"storage_object_id"`
	}
	_ = json.Unmarshal(album.Body.Bytes(), &albumOut)
	if albumOut.URL == nil || *albumOut.URL == "" {
		t.Fatalf("album url missing: %s", album.Body.String())
	}
	media := h.doReq(http.MethodGet, *albumOut.URL, nil, map[string]string{"Range": "bytes=0-3"})
	if media.Code != http.StatusPartialContent || media.Body.String() != "\x89PNG" {
		t.Fatalf("media range: %d %q", media.Code, media.Body.String())
	}
	dedup := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/uploads", map[string]any{
		"purpose": "baby_album", "filename": "a2.png", "content_type": "image/png",
		"size_bytes": len(payload), "sha256": hash,
	}, auth)
	if dedup.Code != http.StatusOK {
		t.Fatalf("upload dedup: %d %s", dedup.Code, dedup.Body.String())
	}

	// Health document attachment rules + admin storage triggers.
	docObj, _ := uploadViaTUS(t, h, tok, babyID, "health_document", "report.png", "image/png", []byte("\x89PNG\r\n\x1a\nhealth"))
	doc := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/health-documents", map[string]any{
		"id": uuidNew(), "doc_type": "lab_report", "title": "血常规", "document_date": "2026-10-12",
		"file_object_ids": []string{docObj},
	}, auth)
	if doc.Code != http.StatusCreated {
		t.Fatalf("health document: %d %s", doc.Code, doc.Body.String())
	}

	// Diary album refs are cleared when the album item is deleted (array rewrite).
	diaryID := uuidNew()
	diary := h.doReq(http.MethodPost, "/api/v1/babies/"+babyID+"/diary", map[string]any{
		"id": diaryID, "entry_type": "wish", "entry_date": "2026-10-10",
		"title": "第一次去公园", "album_refs": []string{albumOut.ID},
	}, auth)
	if diary.Code != http.StatusCreated {
		t.Fatalf("diary create: %d %s", diary.Code, diary.Body.String())
	}
	del := h.doReq(http.MethodDelete, "/api/v1/babies/"+babyID+"/album/"+albumOut.ID, nil, auth)
	if del.Code != http.StatusOK && del.Code != http.StatusNoContent {
		t.Fatalf("album delete: %d %s", del.Code, del.Body.String())
	}
	diaryList := h.doReq(http.MethodGet, "/api/v1/babies/"+babyID+"/diary", nil, auth)
	if diaryList.Code != http.StatusOK {
		t.Fatalf("diary list: %d %s", diaryList.Code, diaryList.Body.String())
	}
	var diaryOut struct {
		Entries []struct {
			ID        string   `json:"id"`
			AlbumRefs []string `json:"album_refs"`
		} `json:"entries"`
	}
	_ = json.Unmarshal(diaryList.Body.Bytes(), &diaryOut)
	found := false
	for _, it := range diaryOut.Entries {
		if it.ID == diaryID {
			found = true
			if len(it.AlbumRefs) != 0 {
				t.Fatalf("album_refs not cleared: %+v", it.AlbumRefs)
			}
		}
	}
	if !found {
		t.Fatalf("diary entry missing from list")
	}

	// Admin surface.
	if _, err := h.pg.Pool.Exec(context.Background(), `UPDATE admin_users SET force_twofa_setup = 0`); err != nil {
		t.Fatalf("disable forced 2fa: %v", err)
	}
	login := h.sqliteAdminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword)
	ah := map[string]string{"Authorization": "Bearer " + login.Tokens.AccessToken}
	for _, path := range []string{
		"/api/v1/admin/services", "/api/v1/admin/system/database", "/api/v1/admin/system/cache",
		"/api/v1/admin/storage", "/api/v1/admin/system/backends", "/api/v1/admin/dashboard",
		"/api/v1/admin/families?page=1", "/api/v1/admin/feedback?page=1",
	} {
		if got := h.doReq(http.MethodGet, path, nil, ah); got.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, got.Code, got.Body.String())
		}
	}
	integrity := h.doReq(http.MethodPost, "/api/v1/admin/system/database/integrity-check", map[string]any{"mode": "full"}, ah)
	if integrity.Code != http.StatusOK || !strings.Contains(integrity.Body.String(), `"ok":true`) {
		t.Fatalf("integrity: %d %s", integrity.Code, integrity.Body.String())
	}
	// V1.5: configure destination + backup key before creating a backup.
	destRoot := t.TempDir()
	cfgResp := h.doReq(http.MethodPut, "/api/v1/admin/system/backup-config", map[string]any{
		"admin_password":   h.cfg.BootstrapAdminPassword,
		"ack":              true,
		"destination_type": "local_mount",
		"db_config_path":   destRoot + "/config-backups",
		"media_path":       destRoot + "/media-backup",
		"retention_keep":   14,
		"enabled":          true,
	}, ah)
	if cfgResp.Code != http.StatusOK {
		t.Fatalf("backup-config: %d %s", cfgResp.Code, cfgResp.Body.String())
	}
	keyResp := h.doReq(http.MethodPost, "/api/v1/admin/system/backup-key", map[string]any{
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"reason":         "SQLite 端到端备份密钥",
		"backup_key":     "sqlite-e2e-backup-key-material-1",
	}, ah)
	if keyResp.Code != http.StatusOK {
		t.Fatalf("backup-key: %d %s", keyResp.Code, keyResp.Body.String())
	}
	backup := h.doReq(http.MethodPost, "/api/v1/admin/system/backups", map[string]any{
		"include_media": true, "reason": "SQLite 端到端备份", "admin_password": h.cfg.BootstrapAdminPassword, "ack": true,
	}, ah)
	if backup.Code != http.StatusOK && backup.Code != http.StatusAccepted {
		t.Fatalf("backup: %d %s", backup.Code, backup.Body.String())
	}
	var job struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(backup.Body.Bytes(), &job)
	ticket := h.doReq(http.MethodPost, "/api/v1/admin/system/backups/"+job.ID+"/download-ticket", map[string]any{
		"reason": "SQLite 端到端下载", "admin_password": h.cfg.BootstrapAdminPassword, "ack": true,
	}, ah)
	if ticket.Code != http.StatusOK && ticket.Code != http.StatusCreated {
		t.Fatalf("ticket: %d %s", ticket.Code, ticket.Body.String())
	}
	var tk struct {
		URL string `json:"download_url"`
	}
	_ = json.Unmarshal(ticket.Body.Bytes(), &tk)
	dl := h.doReq(http.MethodGet, tk.URL, nil, nil)
	if dl.Code != http.StatusOK || dl.Body.Len() == 0 || !strings.HasPrefix(dl.Body.String(), "DEARB0001") {
		t.Fatalf("download: %d bytes=%d", dl.Code, dl.Body.Len())
	}
}

func TestCronExpiresStaleUploadSessionAndRemovesStaging(t *testing.T) {
	h := setupSQLiteHarness(t)
	ctx := context.Background()
	suffix := fmt.Sprintf("cron_%d", time.Now().UnixNano()%1e9)
	reg := h.doReq(http.MethodPost, "/api/v1/auth/register-family", map[string]any{
		"email": suffix + "@example.com", "password": "Smoke-Pass-123!", "family_code": suffix,
		"family_name": "过期上传清理之家", "admin_username": "妈妈", "privacy_consent": true,
		"baby": map[string]any{"nickname": "小橙子", "gender": "boy", "birthday": "2026-06-01"},
	}, nil)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", reg.Code, reg.Body.String())
	}
	var regOut struct {
		Babies []struct {
			ID string `json:"id"`
		} `json:"babies"`
	}
	_ = json.Unmarshal(reg.Body.Bytes(), &regOut)
	babyID := regOut.Babies[0].ID

	var familyID, memberID string
	if err := h.pg.Pool.QueryRow(ctx, `SELECT id::text FROM families LIMIT 1`).Scan(&familyID); err != nil {
		t.Fatalf("family: %v", err)
	}
	if err := h.pg.Pool.QueryRow(ctx, `SELECT id::text FROM members WHERE family_id = $1 LIMIT 1`, familyID).Scan(&memberID); err != nil {
		t.Fatalf("member: %v", err)
	}

	dir := t.TempDir()
	stalePath := filepath.Join(dir, "stale.part")
	freshPath := filepath.Join(dir, "fresh.part")
	for _, p := range []string{stalePath, freshPath} {
		if err := os.WriteFile(p, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	uploads := repo.NewUploadRepo(h.pg)
	base := repo.UploadSession{
		FamilyID: familyID, BabyID: &babyID, MemberID: memberID,
		Purpose: "baby_album", Filename: "a.png", ContentType: "image/png", SizeBytes: 10,
	}
	stale := base
	stale.ID = uuidNew()
	stale.UploadTokenHash = "cron-stale-token-hash"
	stale.Status = "uploading"
	stale.StagingPath = stalePath
	stale.ExpiresAt = time.Now().UTC().Add(-time.Hour)
	if err := uploads.CreateSession(ctx, stale); err != nil {
		t.Fatalf("create stale session: %v", err)
	}
	fresh := base
	fresh.ID = uuidNew()
	fresh.UploadTokenHash = "cron-fresh-token-hash"
	fresh.Status = "created"
	fresh.StagingPath = freshPath
	fresh.ExpiresAt = time.Now().UTC().Add(24 * time.Hour)
	if err := uploads.CreateSession(ctx, fresh); err != nil {
		t.Fatalf("create fresh session: %v", err)
	}

	h.cron.RunMaintenanceOnce(ctx)

	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatalf("stale staging file still present (stat err=%v)", err)
	}
	gotStale, err := uploads.GetSessionByTokenHash(ctx, "cron-stale-token-hash")
	if err != nil {
		t.Fatalf("get stale session: %v", err)
	}
	if gotStale.Status != "expired" || gotStale.StagingPath != "" {
		t.Fatalf("stale session after sweep: status=%q staging_path=%q, want expired/empty", gotStale.Status, gotStale.StagingPath)
	}
	if _, err := os.Stat(freshPath); err != nil {
		t.Fatalf("fresh staging file was removed: %v", err)
	}
	gotFresh, err := uploads.GetSessionByTokenHash(ctx, "cron-fresh-token-hash")
	if err != nil {
		t.Fatalf("get fresh session: %v", err)
	}
	if gotFresh.Status != "created" || gotFresh.StagingPath != freshPath {
		t.Fatalf("fresh session after sweep: status=%q staging_path=%q, want created/%s", gotFresh.Status, gotFresh.StagingPath, freshPath)
	}

	// A second sweep is a no-op for the already-cleaned stale session.
	h.cron.RunMaintenanceOnce(ctx)
	gotStale, err = uploads.GetSessionByTokenHash(ctx, "cron-stale-token-hash")
	if err != nil || gotStale.Status != "expired" {
		t.Fatalf("stale session after second sweep: %+v err=%v", gotStale, err)
	}
}

func uuidNew() string { return uuid.NewString() }
