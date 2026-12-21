package tests

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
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

type testHarness struct {
	t            *testing.T
	cfg          config.Config
	pg           *repo.Postgres
	rdb          *repo.Redis
	kv           repo.EphemeralStore
	storage      repo.ObjectStore
	sqlitePath   string
	handler      http.Handler
	cron         *service.CronScheduler
	adminAuthSvc *service.AdminAuthService
	authSvc      *service.AuthService
	voiceSvc     *service.VoiceService
}

// normalizeBootstrapAdmin keeps the shared dev database deterministic across runs:
// earlier super-admin transfer tests may leave another account promoted or the
// bootstrap account demoted. All integration tests log in as the bootstrap super.
func normalizeBootstrapAdmin(ctx context.Context, t *testing.T, pg *repo.Postgres, cfg config.Config) {
	t.Helper()
	if _, err := pg.Pool.Exec(ctx, `
		UPDATE admin_users
		SET role = 'ops'
		WHERE role = 'platform_super' AND lower(email) <> lower($1)
	`, cfg.BootstrapAdminEmail); err != nil {
		t.Fatalf("demote stray super admins: %v", err)
	}
	if _, err := pg.Pool.Exec(ctx, `
		UPDATE admin_users
		SET role = 'platform_super', status = 'active',
		    must_change_password = FALSE, force_twofa_setup = FALSE
		WHERE lower(email) = lower($1)
	`, cfg.BootstrapAdminEmail); err != nil {
		t.Fatalf("normalize bootstrap admin: %v", err)
	}
}

func setupHarness(t *testing.T) *testHarness {
	t.Helper()
	cfg := config.LoadFromEnv()
	if strings.TrimSpace(cfg.DataDir) == "" {
		cfg.DataDir = t.TempDir()
	}
	service.ConfigureMediaURLSigner(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pg, err := repo.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Skipf("skipping integration test (postgres unreachable): %v", err)
	}
	rdb, err := repo.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		pg.Close()
		t.Skipf("skipping integration test (redis unreachable): %v", err)
	}
	storage, err := repo.NewStorage(ctx, repo.StorageConfigParams{
		Endpoint:       cfg.S3Endpoint,
		PublicEndpoint: cfg.S3PublicEndpoint,
		Region:         cfg.S3Region,
		Bucket:         cfg.S3Bucket,
		AccessKey:      cfg.S3AccessKey,
		SecretKey:      cfg.S3SecretKey,
		UsePathStyle:   cfg.S3UsePathStyle,
		SignedURLTTL:   15 * time.Minute,
	})
	if err != nil {
		pg.Close()
		rdb.Close()
		t.Skipf("skipping integration test (minio unreachable): %v", err)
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
		t.Fatalf("bootstrap failed: %v", err)
	}
	// Existing tests drive the normal console; the forced-password flow has its
	// own test. Normalize the bootstrap admin so shared helpers can log in.
	normalizeBootstrapAdmin(ctx, t, pg, cfg)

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
	setupRuntime, err := config.LoadRuntime(config.RuntimeOptions{
		DataDir:    setupDir,
		ConfigPath: setupDir + "/config.json",
	})
	if err != nil {
		t.Fatalf("load runtime for setup routes: %v", err)
	}
	setupSvc := setup.NewService(setupRuntime, nil, cfg.ServerVersion)
	if err := setupSvc.Prepare(); err != nil {
		t.Fatalf("prepare setup service: %v", err)
	}

	releaseSvc := service.NewReleaseService(repo.NewAppReleaseRepo(pg), storage, cfg.DataDir)
	releaseSvc.SetSensitiveGuard(adminSvc)

	handler := api.NewRouterWithDeps(api.AppDeps{
		Config:       cfg,
		Runtime:      setupRuntime,
		SetupSvc:     setupSvc,
		PG:           pg,
		Redis:        rdb,
		Storage:      storage,
		JWT:          jwtSvc,
		AuthSvc:      authSvc,
		FamilySvc:    familySvc,
		BabySvc:      babySvc,
		CareSvc:      careSvc,
		VoiceSvc:     voiceSvc,
		GrowthSvc:    growthSvc,
		AlbumSvc:     albumSvc,
		HealthDocSvc: healthDocSvc,
		VaccineSvc:   vaccineSvc,
		FeedbackSvc:  feedbackSvc,
		UploadSvc:    uploadSvc,
		AdminAuthSvc: adminAuthSvc,
		AdminSvc:     adminSvc,
		ReleaseSvc:   releaseSvc,
		RegisterWeb:  webHandler.RegisterRoutes,
	})

	h := &testHarness{
		t:            t,
		cfg:          cfg,
		pg:           pg,
		rdb:          rdb,
		storage:      storage,
		handler:      handler,
		cron:         cronSched,
		adminAuthSvc: adminAuthSvc,
		authSvc:      authSvc,
		voiceSvc:     voiceSvc,
	}

	t.Cleanup(func() {
		cctx := context.Background()
		h.cleanupState(cctx)
		cronSched.Stop()
		thumbSvc.Stop()
		rdb.Close()
		pg.Close()
	})

	return h
}

func (h *testHarness) cleanupState(ctx context.Context) {
	// Clean test data and restore seed defaults so dev database remains spotless
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM families WHERE super_admin_email LIKE '%@it-test.local'`)
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM registration_invites WHERE note LIKE 'IT-%'`)
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM ops_requests WHERE reason LIKE 'IT-%'`)
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM admin_users WHERE email LIKE '%@it-test.local'`)
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM vaccine_catalog WHERE code LIKE 'it_%'`)
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM milestone_catalog WHERE code LIKE 'it_%'`)
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM db_backups WHERE object_key LIKE 'backups/%' OR object_key = ''`)
	_, _ = h.pg.Pool.Exec(ctx, `DELETE FROM storage_objects WHERE purpose = 'db_backup' AND object_key LIKE 'backups/%'`)
	_, _ = h.pg.Pool.Exec(ctx, `UPDATE db_connection_configs SET host = $1, port = $2, db_name = $3, db_user = $4, ssl_mode = 'disable', password_enc = NULL, secret_ref = 'env:POSTGRES_PASSWORD', pending_restart = FALSE WHERE is_active = TRUE`,
		h.cfg.PostgresHost, h.cfg.PostgresPort, h.cfg.PostgresDB, h.cfg.PostgresUser)
	_, _ = h.pg.Pool.Exec(ctx, `UPDATE storage_configs SET vendor = 's3_minio', bucket = $1, endpoint = $2, public_endpoint = NULL, use_path_style = TRUE, max_file_mb = 5, allowed_types = 'JPG / PNG / WebP', access_key = NULL, secret_key_enc = NULL, secret_ref = 'env:S3_SECRET_KEY' WHERE is_active = TRUE`,
		h.cfg.S3Bucket, h.cfg.S3Endpoint)
	_, _ = h.pg.Pool.Exec(ctx, `
		UPDATE platform_settings SET value = 'true'::jsonb WHERE key IN ('registration.open', 'registration.keep_issued_invites', 'registration.keep_join_entry', 'voice.enabled');
		UPDATE platform_settings SET value = '100'::jsonb WHERE key = 'voice.daily_quota_per_family';
		UPDATE platform_settings SET value = 'false'::jsonb WHERE key IN ('registration.email_verify_enabled', 'registration.sms_verify_enabled');
		UPDATE platform_settings SET value = '"当前仅限邀请注册，请联系客服获取邀请链接"'::jsonb WHERE key = 'registration.closed_tip';
		UPDATE platform_settings SET value = '{"enabled":true,"window_hours":24,"max_per_ip":3,"max_per_email":3}'::jsonb WHERE key = 'registration.rate_limit';
		UPDATE platform_settings SET value = '{"host":"smtp.dearbaby.app","port":465,"encryption":"ssl_tls","sender_email":"no-reply@dearbaby.app","sender_name":"亲亲宝贝","bounce_email":"bounce@dearbaby.app","username":"smtp-prod","secret_ref":"env:SMTP_PASSWORD","configured":false}'::jsonb WHERE key = 'messaging.smtp_config';
		UPDATE platform_settings SET value = '{"provider":"aliyun_sms","sign_name":"亲亲宝贝","template_code":"SMS_2048","secret_ref":"env:SMS_ACCESS_KEY","configured":false}'::jsonb WHERE key = 'messaging.sms_config';
		UPDATE platform_settings SET value = '180'::jsonb WHERE key = 'audit.disabled_family_retention_days';
	`)
	_, _ = h.pg.Pool.Exec(ctx, `TRUNCATE TABLE audit_logs, messaging_logs`)
	_, _ = h.rdb.ClearSafeCache(ctx)
}

func (h *testHarness) doReq(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal req: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
		if strings.EqualFold(k, "X-Forwarded-For") && v != "" {
			req.RemoteAddr = strings.TrimSpace(strings.Split(v, ",")[0]) + ":12345"
		}
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func (h *testHarness) mustJSON(rec *httptest.ResponseRecorder, expectedStatus int, dst any) {
	h.t.Helper()
	if rec.Code != expectedStatus {
		h.t.Fatalf("expected HTTP %d, got %d; body=%s", expectedStatus, rec.Code, rec.Body.String())
	}
	if dst != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
			h.t.Fatalf("unmarshal response failed: %v; body=%s", err, rec.Body.String())
		}
	}
}

func (h *testHarness) adminLogin(email, password, totp string) domain.AdminAuthResponse {
	h.t.Helper()
	capRec := h.doReq(http.MethodGet, "/api/v1/admin/auth/captcha", nil, nil)
	var capResp struct {
		CaptchaID string `json:"captcha_id"`
	}
	h.mustJSON(capRec, http.StatusOK, &capResp)
	code, err := h.rdb.Client.Get(context.Background(), "captcha:"+capResp.CaptchaID).Result()
	if err != nil {
		h.t.Fatalf("read captcha from redis: %v", err)
	}
	rec := h.doReq(http.MethodPost, "/api/v1/admin/auth/login", map[string]any{
		"email":        email,
		"password":     password,
		"captcha_id":   capResp.CaptchaID,
		"captcha_code": code,
		"totp_code":    totp,
	}, map[string]string{"X-Forwarded-For": "10.0.0.1"})
	var resp domain.AdminAuthResponse
	h.mustJSON(rec, http.StatusOK, &resp)
	return resp
}

func computeTOTPNow(secret string) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(time.Now().Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[off]&0x7f) << 24) | (uint32(sum[off+1]) << 16) | (uint32(sum[off+2]) << 8) | uint32(sum[off+3])
	return fmt.Sprintf("%06d", bin%1000000)
}

func TestEndToEndBackend(t *testing.T) {
	h := setupHarness(t)
	ctx := context.Background()

	// 1. Health, Readiness, Well-Known, Public Policy
	h.mustJSON(h.doReq("GET", "/healthz", nil, nil), 200, nil)
	h.mustJSON(h.doReq("GET", "/readyz", nil, nil), 200, nil)
	h.mustJSON(h.doReq("GET", "/.well-known/apple-app-site-association", nil, nil), 200, nil)
	h.mustJSON(h.doReq("GET", "/.well-known/assetlinks.json", nil, nil), 200, nil)

	var pubPolicy domain.PublicRegistrationPolicy
	h.mustJSON(h.doReq("GET", "/api/v1/public/registration-policy", nil, nil), 200, &pubPolicy)
	if !pubPolicy.OpenRegistration {
		t.Fatalf("expected open registration true by default")
	}

	// 2. Register Family A (open registration + custom family_code)
	regA := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "fama@it-test.local",
		Password:       "secret123",
		FamilyCode:     "Orange_Home_A",
		FamilyName:     "小橙子的家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby: domain.RegisterBabyInput{
			Nickname: "小橙子",
			Gender:   "girl",
			Birthday: "2026-08-26",
		},
	}, map[string]string{"X-Forwarded-For": "10.10.1.1"})
	var sessA domain.AuthSessionResponse
	h.mustJSON(regA, 201, &sessA)
	if sessA.Family.FamilyCode != "orange_home_a" || len(sessA.Babies) != 1 {
		t.Fatalf("unexpected family registration: %+v", sessA)
	}
	babyA := sessA.Babies[0].ID
	authA := map[string]string{"Authorization": "Bearer " + sessA.Tokens.AccessToken}

	// Verify case-insensitive family_code check + 3 suggestions + conflict on register
	var fcCheck domain.FamilyCodeCheckResponse
	h.mustJSON(h.doReq("GET", "/api/v1/public/auth/family-code-check?family_code=ORANGE_HOME_A", nil, nil), 200, &fcCheck)
	if fcCheck.Available || len(fcCheck.Suggestions) != 3 {
		t.Fatalf("expected conflict with 3 suggestions, got %+v", fcCheck)
	}
	conflictReg := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "conflict@it-test.local",
		Password:       "secret123",
		FamilyCode:     "ORANGE_HOME_A",
		FamilyName:     "冲突家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby:           domain.RegisterBabyInput{Nickname: "冲突宝", Birthday: "2026-08-26"},
	}, map[string]string{"X-Forwarded-For": "10.10.1.9"})
	if conflictReg.Code != 409 {
		t.Fatalf("expected 409 FAMILY_CODE_CONFLICT, got %d %s", conflictReg.Code, conflictReg.Body.String())
	}
	var fcConflictErr struct {
		Code    string `json:"code"`
		Details struct {
			Suggestions []string `json:"suggestions"`
		} `json:"details"`
	}
	_ = json.Unmarshal(conflictReg.Body.Bytes(), &fcConflictErr)
	if fcConflictErr.Code != domain.ErrCodeFamilyCodeConflict || len(fcConflictErr.Details.Suggestions) != 3 {
		t.Fatalf("expected FAMILY_CODE_CONFLICT with 3 suggestions, got %+v", fcConflictErr)
	}
	// Case-insensitive family login check
	h.mustJSON(h.doReq("POST", "/api/v1/auth/login/family", map[string]any{
		"family_code": "ORANGE_HOME_A",
		"username":    "妈妈",
		"password":    "secret123",
	}, map[string]string{"X-Forwarded-For": "10.10.1.10"}), 200, nil)

	// Register Family B for cross-tenant isolation tests
	regB := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "famb@it-test.local",
		Password:       "secret123",
		FamilyCode:     "pomelo_home_b",
		FamilyName:     "小柚子的家",
		AdminUsername:  "爸爸",
		PrivacyConsent: true,
		Baby: domain.RegisterBabyInput{
			Nickname: "小柚子",
			Gender:   "boy",
			Birthday: "2026-09-01",
		},
	}, map[string]string{"X-Forwarded-For": "10.10.1.2"})
	var sessB domain.AuthSessionResponse
	h.mustJSON(regB, 201, &sessB)
	authB := map[string]string{"Authorization": "Bearer " + sessB.Tokens.AccessToken}

	// 3. Verify Family A cannot access Family B baby (tenant isolation)
	crossRec := h.doReq("GET", "/api/v1/babies/"+sessB.Babies[0].ID, nil, authA)
	if crossRec.Code != 404 {
		t.Fatalf("expected 404 cross-family baby lookup, got %d", crossRec.Code)
	}

	// 4. Member creation + one-time invite preview & atomic login + replay 410
	addNannyRec := h.doReq("POST", "/api/v1/family/members", map[string]any{
		"username": "奶奶",
		"role":     "editor",
	}, authA)
	var addNannyResp struct {
		Member          domain.MemberSummary      `json:"member"`
		Invite          domain.MemberInviteResult `json:"invite"`
		InitialPassword string                    `json:"initial_password"`
	}
	h.mustJSON(addNannyRec, 201, &addNannyResp)

	var invPrev domain.PublicInvitePreview
	h.mustJSON(h.doReq("GET", "/api/v1/public/invite/"+addNannyResp.Invite.InviteCode, nil, nil), 200, &invPrev)
	if invPrev.BabyNickname != "小橙子" || invPrev.MemberRole == nil || *invPrev.MemberRole != "editor" {
		t.Fatalf("unexpected invite preview: %+v", invPrev)
	}
	invSSR := h.doReq("GET", "/invite/"+addNannyResp.Invite.InviteCode, nil, nil)
	if invSSR.Code != 200 || !strings.Contains(invSSR.Body.String(), "小橙子") || !strings.Contains(invSSR.Body.String(), addNannyResp.Invite.InviteCode) {
		t.Fatalf("unexpected SSR /invite page: code=%d", invSSR.Code)
	}

	// Invite login consumes token once
	invLogin := h.doReq("POST", "/api/v1/auth/login/invite", map[string]any{
		"token_or_link": addNannyResp.Invite.InviteURL,
		"device_name":   "iPad",
		"platform":      "ios",
	}, nil)
	var nannySess domain.AuthSessionResponse
	h.mustJSON(invLogin, 200, &nannySess)
	authNanny := map[string]string{"Authorization": "Bearer " + nannySess.Tokens.AccessToken}

	// Replay invite login must fail with 410 Gone
	replayInv := h.doReq("POST", "/api/v1/auth/login/invite", map[string]any{
		"token_or_link": addNannyResp.Invite.InviteCode,
	}, nil)
	if replayInv.Code != 410 {
		t.Fatalf("expected 410 on consumed invite replay, got %d", replayInv.Code)
	}
	invConsumedSSR := h.doReq("GET", "/invite/"+addNannyResp.Invite.InviteCode, nil, nil)
	if invConsumedSSR.Code != 410 || !strings.Contains(invConsumedSSR.Body.String(), "邀请链接已失效") {
		t.Fatalf("expected 410 SSR /invite after consumption, got %d", invConsumedSSR.Code)
	}

	// Add viewer member and verify viewer cannot write
	addViewer := h.doReq("POST", "/api/v1/family/members", map[string]any{
		"username": "爷爷",
		"role":     "viewer",
	}, authA)
	var viewerResp struct {
		Member          domain.MemberSummary `json:"member"`
		InitialPassword string               `json:"initial_password"`
	}
	h.mustJSON(addViewer, 201, &viewerResp)
	var viewerSess domain.AuthSessionResponse
	h.mustJSON(h.doReq("POST", "/api/v1/auth/login/family", map[string]any{
		"family_code": sessA.Family.FamilyCode,
		"username":    "爷爷",
		"password":    viewerResp.InitialPassword,
	}, map[string]string{"X-Forwarded-For": "10.10.2.1"}), 200, &viewerSess)
	authViewer := map[string]string{"Authorization": "Bearer " + viewerSess.Tokens.AccessToken}

	viewerWrite := h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", domain.CreateCareRecordRequest{
		ID:            uuid.NewString(),
		Category:      domain.CareCategoryFeeding,
		SubType:       domain.SubTypeFormula,
		StartTime:     time.Now().UTC(),
		DetailPayload: map[string]any{"amount_ml": 100},
	}, authViewer)
	if viewerWrite.Code != 403 {
		t.Fatalf("expected 403 for viewer write, got %d", viewerWrite.Code)
	}

	// 5. OCC If-Match -> 412 on baby update
	badPatchBaby := h.doReq("PATCH", "/api/v1/babies/"+babyA, map[string]any{"note": "stale"}, map[string]string{
		"Authorization": "Bearer " + sessA.Tokens.AccessToken,
		"If-Match":      `"999"`,
	})
	if badPatchBaby.Code != 412 {
		t.Fatalf("expected 412 If-Match mismatch on baby, got %d", badPatchBaby.Code)
	}

	// 6. Care records: UUID idempotency (201 -> 200), cross-family RECORD_ID_CONFLICT, 5-min family-wide dedup
	recID1 := uuid.NewString()
	now := time.Now().UTC().Truncate(time.Second)
	createFeed := domain.CreateCareRecordRequest{
		ID:            recID1,
		Category:      domain.CareCategoryFeeding,
		SubType:       domain.SubTypeFormula,
		StartTime:     now.Add(-2 * time.Minute),
		DetailPayload: map[string]any{"amount_ml": 120, "brand": "爱他美"},
	}
	var cr1 domain.CareRecord
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", createFeed, authA), 201, &cr1)
	// Same family replay -> 200
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", createFeed, authA), 200, nil)
	// Different family using same UUID -> 409 RECORD_ID_CONFLICT
	conflictB := h.doReq("POST", "/api/v1/babies/"+sessB.Babies[0].ID+"/care-records", createFeed, authB)
	if conflictB.Code != 409 {
		t.Fatalf("expected 409 RECORD_ID_CONFLICT, got %d", conflictB.Code)
	}
	var conflictErr api.ErrorResponse
	_ = json.Unmarshal(conflictB.Body.Bytes(), &conflictErr)
	if conflictErr.Code != domain.ErrCodeRecordIDConflict {
		t.Fatalf("expected RECORD_ID_CONFLICT, got %q", conflictErr.Code)
	}

	// Nanny creates another feeding within 5 mins -> 409 DUPLICATE_WITHIN_5_MINUTES, then force=true -> 201
	recID2 := uuid.NewString()
	createFeed2 := domain.CreateCareRecordRequest{
		ID:            recID2,
		Category:      domain.CareCategoryFeeding,
		SubType:       domain.SubTypeBottle,
		StartTime:     now.Add(-1 * time.Minute),
		DetailPayload: map[string]any{"amount_ml": 90},
	}
	dupRec := h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", createFeed2, authNanny)
	if dupRec.Code != 409 {
		t.Fatalf("expected 409 DUPLICATE_WITHIN_5_MINUTES, got %d", dupRec.Code)
	}
	_ = json.Unmarshal(dupRec.Body.Bytes(), &conflictErr)
	if conflictErr.Code != domain.ErrCodeDuplicateWithin5Min {
		t.Fatalf("expected DUPLICATE_WITHIN_5_MINUTES, got %q", conflictErr.Code)
	}
	createFeed2.Force = true
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", createFeed2, authNanny), 201, nil)

	// Editor cannot edit Mom's record when allow_mutual_edit=false
	editDenied := h.doReq("PATCH", "/api/v1/babies/"+babyA+"/care-records/"+recID1, map[string]any{"note": "nope"}, authNanny)
	if editDenied.Code != 403 {
		t.Fatalf("expected 403 editing other member record, got %d", editDenied.Code)
	}
	// Enable allow_mutual_edit and check OCC + edit succeeds
	h.mustJSON(h.doReq("PATCH", "/api/v1/family", map[string]any{"allow_mutual_edit": true}, authA), 200, nil)
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyA+"/care-records/"+recID1, map[string]any{"note": "奶奶补充"}, map[string]string{
		"Authorization": "Bearer " + nannySess.Tokens.AccessToken,
		"If-Match":      `"1"`,
	}), 200, nil)

	// 7. Synced sleep: start, concurrent conflict, cross-member stop, discard <5m, overnight attribution
	sleepID1 := uuid.NewString()
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/sleep/start", map[string]any{
		"id":         sleepID1,
		"start_time": now.Add(-10 * time.Minute),
	}, authA), 201, nil)
	// Concurrent second sleep -> 409 ACTIVE_SLEEP_EXISTS
	sleepDup := h.doReq("POST", "/api/v1/babies/"+babyA+"/sleep/start", map[string]any{
		"id": uuid.NewString(),
	}, authNanny)
	if sleepDup.Code != 409 {
		t.Fatalf("expected 409 ACTIVE_SLEEP_EXISTS, got %d", sleepDup.Code)
	}
	// Nanny stops sleep with discard=true
	var stopResp struct {
		Discarded bool `json:"discarded"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/sleep/stop", map[string]any{
		"record_id": sleepID1,
		"discard":   true,
	}, authNanny), 200, &stopResp)
	if !stopResp.Discarded {
		t.Fatalf("expected discarded=true")
	}

	// Overnight sleep: 22:00 yesterday -> 06:30 today (Asia/Shanghai), attributed 100% to today!
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	todayLocal := now.In(loc)
	todayStr := todayLocal.Format("2006-01-02")
	yesterdaySleepStart := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day()-1, 22, 0, 0, 0, loc).UTC()
	todayWakeEnd := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 6, 30, 0, 0, loc).UTC()
	if todayWakeEnd.Before(now) {
		h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", domain.CreateCareRecordRequest{
			ID:            uuid.NewString(),
			Category:      domain.CareCategorySleep,
			SubType:       domain.SubTypeNightSleep,
			StartTime:     yesterdaySleepStart,
			EndTime:       &todayWakeEnd,
			DetailPayload: map[string]any{},
		}, authA), 201, nil)
	}

	// Check home summary & sync
	var home domain.HomeSummaryResponse
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyA+"/home-summary?date="+todayStr+"&tz=Asia/Shanghai", nil, authA), 200, &home)
	if home.Stats.TotalMilkMl != 210 {
		t.Fatalf("expected 210ml milk, got %d", home.Stats.TotalMilkMl)
	}
	if todayWakeEnd.Before(now) && home.Stats.TotalSleepMinutes != 510 {
		t.Fatalf("expected overnight sleep 510m on wake-up day, got %d", home.Stats.TotalSleepMinutes)
	}

	var syncRes domain.SyncResponse
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyA+"/sync", nil, authNanny), 200, &syncRes)
	if len(syncRes.DeletedRecordIDs) < 1 || len(syncRes.UpsertedRecords) < 2 {
		t.Fatalf("expected tombstones and records in sync, got %+v", syncRes)
	}

	// 8. Real MinIO presigned PUT avatar upload + bind + cross-family IDOR rejection + reset to orphan
	var upURLResp struct {
		UploadURL string `json:"upload_url"`
		ObjectKey string `json:"object_key"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/avatar/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   128,
	}, authA), 200, &upURLResp)

	putReq, _ := http.NewRequest(http.MethodPut, upURLResp.UploadURL, bytes.NewReader(bytes.Repeat([]byte("A"), 128)))
	putReq.Header.Set("Content-Type", "image/png")
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
		t.Fatalf("minio presigned PUT failed: err=%v resp=%v", err, putResp)
	}
	_ = putResp.Body.Close()

	var prof domain.BabyProfile
	h.mustJSON(h.doReq("PUT", "/api/v1/babies/"+babyA+"/avatar", map[string]any{"object_key": upURLResp.ObjectKey}, authA), 200, &prof)
	if prof.AvatarURL == nil || *prof.AvatarURL == "" {
		t.Fatalf("expected bound avatar_url")
	}
	// Cross-family IDOR attempt binding Family A's avatar object to Family B's baby -> 403
	idorResp := h.doReq("PUT", "/api/v1/babies/"+sessB.Babies[0].ID+"/avatar", map[string]any{"object_key": upURLResp.ObjectKey}, authB)
	if idorResp.Code != 403 {
		t.Fatalf("expected 403 on cross-family avatar IDOR, got %d", idorResp.Code)
	}
	// Reset avatar -> marks previous object orphan
	h.mustJSON(h.doReq("PUT", "/api/v1/babies/"+babyA+"/avatar", map[string]any{"object_key": nil}, authA), 200, nil)

	// 9. Vaccines & Medical report & Feedback
	var vacList struct {
		Counts domain.VaccineCounts   `json:"counts"`
		Items  []domain.VaccineRecord `json:"items"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyA+"/vaccines", nil, authA), 200, &vacList)
	if len(vacList.Items) < 10 {
		t.Fatalf("expected seeded vaccine plan items, got %d", len(vacList.Items))
	}
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyA+"/vaccines/"+vacList.Items[0].ID, map[string]any{
		"action":      "register",
		"actual_date": todayStr,
		"clinic_name": "社区卫生服务中心",
	}, authA), 200, nil)

	var custVac domain.VaccineRecord
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/vaccines", map[string]any{
		"client_ref":     "ref-custom-1",
		"vaccine_name":   "手足口 EV71",
		"is_free":        false,
		"dose_number":    1,
		"total_doses":    2,
		"scheduled_date": todayStr,
	}, authA), 201, &custVac)

	// Poop + Temp + Skin for medical report. Anchor inside today (local) —
	// relative-to-now times cross local midnight in the first minutes of the
	// day and fall outside the report range queried below.
	probeBase := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 0, 2, 0, 0, loc).UTC()
	if probeBase.After(now) {
		probeBase = now
	}
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", domain.CreateCareRecordRequest{
		ID:        uuid.NewString(),
		Category:  domain.CareCategoryDiaper,
		SubType:   domain.SubTypePoop,
		StartTime: probeBase,
		DetailPayload: map[string]any{
			"poop_amount": "medium",
			"stool_color": "gray_white",
			"consistency": []string{"soft"},
		},
	}, authA), 201, nil)
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", domain.CreateCareRecordRequest{
		ID:            uuid.NewString(),
		Category:      domain.CareCategoryStatusNote,
		SubType:       domain.SubTypeTemp,
		StartTime:     probeBase.Add(time.Minute),
		DetailPayload: map[string]any{"temp_c": 37.6},
	}, authA), 201, nil)
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyA+"/care-records", domain.CreateCareRecordRequest{
		ID:            uuid.NewString(),
		Category:      domain.CareCategoryStatusNote,
		SubType:       domain.SubTypeSkin,
		StartTime:     probeBase.Add(2 * time.Minute),
		DetailPayload: map[string]any{"skin_status": "脸颊轻微起皮"},
	}, authA), 201, nil)

	var medRep domain.MedicalReportResponse
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyA+"/health-report?start_date="+todayStr+"&end_date="+todayStr, nil, authA), 200, &medRep)
	if len(medRep.StoolColorSummary) == 0 || !medRep.StoolColorSummary[0].IsAbnormal || len(medRep.TemperatureRecords) == 0 || len(medRep.SkinRecords) == 0 {
		t.Fatalf("medical report missing expected entries: %+v", medRep)
	}

	// Feedback ticket with screenshot (upload to MinIO first)
	var shotResp struct {
		UploadURL       string `json:"upload_url"`
		StorageObjectID string `json:"storage_object_id"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/feedback/screenshot-upload-url", map[string]any{
		"content_type": "image/jpeg",
		"size_bytes":   256,
	}, authA), 200, &shotResp)
	shotPutReq, _ := http.NewRequest(http.MethodPut, shotResp.UploadURL, bytes.NewReader(bytes.Repeat([]byte("J"), 256)))
	shotPutReq.Header.Set("Content-Type", "image/jpeg")
	shotPutResp, err := http.DefaultClient.Do(shotPutReq)
	if err != nil || shotPutResp.StatusCode < 200 || shotPutResp.StatusCode >= 300 {
		t.Fatalf("minio screenshot presigned PUT failed: err=%v resp=%v", err, shotPutResp)
	}
	_ = shotPutResp.Body.Close()

	var fbTicket domain.FeedbackTicket
	h.mustJSON(h.doReq("POST", "/api/v1/feedback", map[string]any{
		"category":              "feature_request",
		"content":               "希望支持辅食食谱参考",
		"contact_name":          "小橙子妈妈",
		"screenshot_object_ids": []string{shotResp.StorageObjectID},
	}, authA), 201, &fbTicket)

	// 10. Admin Full Flow
	admin1 := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	authAdmin1 := map[string]string{"Authorization": "Bearer " + admin1.Tokens.AccessToken}

	var dash domain.AdminDashboardResponse
	h.mustJSON(h.doReq("GET", "/api/v1/admin/dashboard?days=7", nil, authAdmin1), 200, &dash)
	if dash.KPIs.TotalFamilies < 2 {
		t.Fatalf("expected >= 2 families in dashboard, got %+v", dash.KPIs)
	}

	// Verify safe cache-clear preserves auth:member_ver:* and auth:admin_ver:*!
	_ = h.rdb.Client.Set(ctx, "rl:test:1", "1", time.Minute).Err()
	h.mustJSON(h.doReq("POST", "/api/v1/admin/services/cache-clear", domain.SensitiveActionGuard{
		Reason:        "IT-验证安全清理缓存",
		AdminPassword: h.cfg.BootstrapAdminPassword,
		Ack:           true,
	}, authAdmin1), 200, nil)
	if exists, _ := h.rdb.Client.Exists(ctx, "auth:admin_ver:"+admin1.Admin.ID).Result(); exists != 1 {
		t.Fatalf("cache-clear deleted auth:admin_ver key!")
	}
	if exists, _ := h.rdb.Client.Exists(ctx, "auth:member_ver:"+sessA.Member.ID).Result(); exists != 1 {
		t.Fatalf("cache-clear deleted auth:member_ver key!")
	}

	// Storage orphans clean
	var orphResp struct {
		TotalCount int                        `json:"total_count"`
		Items      []domain.StorageOrphanItem `json:"items"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/admin/storage/orphans", nil, authAdmin1), 200, &orphResp)
	if orphResp.TotalCount < 1 {
		t.Fatalf("expected >= 1 orphan object from avatar reset")
	}
	h.mustJSON(h.doReq("POST", "/api/v1/admin/storage/orphans/clean", map[string]any{
		"reason":         "IT-清理测试孤儿对象",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"object_ids":     []string{orphResp.Items[0].ID},
	}, authAdmin1), 200, nil)

	// Test DB & Storage & Messaging
	var dbTest domain.InfraTestResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/database/test", nil, authAdmin1), 200, &dbTest)
	if !dbTest.OK {
		t.Fatalf("database test failed: %+v", dbTest)
	}
	var s3Test domain.InfraTestResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/storage/test", nil, authAdmin1), 200, &s3Test)
	if !s3Test.OK {
		t.Fatalf("storage test failed: %+v", s3Test)
	}
	// Unconfigured messaging test must fail (never fake 'delivered')
	msgFail := h.doReq("POST", "/api/v1/admin/messaging/test", map[string]any{
		"channel":   "email",
		"recipient": "ops-test@it-test.local",
	}, authAdmin1)
	if msgFail.Code == 200 {
		t.Fatalf("expected messaging test without SMTP_PASSWORD to fail, got 200")
	}

	// Registration policy close -> verify self-reg blocked -> issue invite -> redeem -> exhausted 410
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/registration/policy", map[string]any{
		"open_registration": false,
		"closed_tip":        "仅限邀请注册",
	}, authAdmin1), 200, nil)
	closedReg := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "closed@it-test.local",
		Password:       "secret123",
		FamilyCode:     "closed_fam_01",
		FamilyName:     "拦截家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby:           domain.RegisterBabyInput{Nickname: "宝宝", Birthday: "2026-10-01"},
	}, map[string]string{"X-Forwarded-For": "10.10.3.1"})
	if closedReg.Code != 403 {
		t.Fatalf("expected 403 REGISTRATION_CLOSED, got %d", closedReg.Code)
	}

	var regInv domain.RegistrationInviteItem
	h.mustJSON(h.doReq("POST", "/api/v1/admin/registration/invites", map[string]any{
		"expiry_hours": 24,
		"max_uses":     1,
		"note":         "IT-测试邀请码",
	}, authAdmin1), 201, &regInv)
	invCode := regInv.Code
	joinSSR := h.doReq("GET", "/join/"+invCode, nil, nil)
	if joinSSR.Code != 200 || !strings.Contains(joinSSR.Body.String(), invCode) {
		t.Fatalf("expected 200 SSR /join while active, got %d", joinSSR.Code)
	}
	h.mustJSON(h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:                  "invited@it-test.local",
		Password:               "secret123",
		RegistrationInviteCode: &invCode,
		FamilyCode:             "invited_fam_01",
		FamilyName:             "受邀家庭",
		AdminUsername:          "妈妈",
		PrivacyConsent:         true,
		Baby:                   domain.RegisterBabyInput{Nickname: "小豆", Birthday: "2026-10-01"},
	}, map[string]string{"X-Forwarded-For": "10.10.3.2"}), 201, nil)
	// Second redemption on max_uses=1 -> 410 Gone
	exhaustedReg := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:                  "exhausted@it-test.local",
		Password:               "secret123",
		RegistrationInviteCode: &invCode,
		FamilyCode:             "exhaust_fam_01",
		FamilyName:             "超限家庭",
		AdminUsername:          "妈妈",
		PrivacyConsent:         true,
		Baby:                   domain.RegisterBabyInput{Nickname: "小豆", Birthday: "2026-10-01"},
	}, map[string]string{"X-Forwarded-For": "10.10.3.3"})
	if exhaustedReg.Code != 410 {
		t.Fatalf("expected 410 on exhausted invite, got %d", exhaustedReg.Code)
	}
	joinExhaustedSSR := h.doReq("GET", "/join/"+invCode, nil, nil)
	if joinExhaustedSSR.Code != 410 || !strings.Contains(joinExhaustedSSR.Body.String(), "该注册邀请名额已用尽") {
		t.Fatalf("expected 410 SSR /join after exhaustion, got %d", joinExhaustedSSR.Code)
	}

	// Super admin password reset + zero-side-effect public preview + views + confirm
	var rstRes domain.PasswordResetResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/families/"+sessA.Family.FamilyCode+"/reset-super-admin-password", map[string]any{
		"confirm_family_code": sessA.Family.FamilyCode,
		"admin_password":      h.cfg.BootstrapAdminPassword,
		"reason":              "forgot_password",
		"ack":                 true,
	}, authAdmin1), 201, &rstRes)
	// Existing member JWT for Mom must now be revoked!
	revokedMomCheck := h.doReq("GET", "/api/v1/family", nil, authA)
	if revokedMomCheck.Code != 401 {
		t.Fatalf("expected 401 after super-admin password reset, got %d", revokedMomCheck.Code)
	}
	parts := strings.Split(rstRes.ResetURL, "/reset/")
	resetToken := parts[len(parts)-1]

	// Read-only SSR & API preview -> remaining_views stays 3, Cache-Control: no-store
	rstSSR := h.doReq("GET", "/reset/"+resetToken, nil, nil)
	if rstSSR.Code != 200 || rstSSR.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rstSSR.Body.String(), "妈妈") {
		t.Fatalf("unexpected SSR /reset response: code=%d cc=%q", rstSSR.Code, rstSSR.Header().Get("Cache-Control"))
	}
	for i := 0; i < 2; i++ {
		prRec := h.doReq("GET", "/api/v1/public/password-reset/"+resetToken, nil, nil)
		if prRec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("expected Cache-Control: no-store")
		}
		var prInfo domain.PublicPasswordResetInfo
		h.mustJSON(prRec, 200, &prInfo)
		if prInfo.RemainingViews != 3 {
			t.Fatalf("read-only preview mutated remaining_views: %d", prInfo.RemainingViews)
		}
	}
	var viewRes struct {
		RemainingViews int `json:"remaining_views"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/public/password-reset/"+resetToken+"/views", nil, nil), 200, &viewRes)
	if viewRes.RemainingViews != 2 {
		t.Fatalf("expected remaining_views=2, got %d", viewRes.RemainingViews)
	}
	h.mustJSON(h.doReq("POST", "/api/v1/public/password-reset/"+resetToken+"/confirm", map[string]any{
		"new_password": "newpassword123",
	}, nil), 200, nil)

	// Re-login Mom with new password
	h.mustJSON(h.doReq("POST", "/api/v1/auth/login/family", map[string]any{
		"family_code": sessA.Family.FamilyCode,
		"username":    "妈妈",
		"password":    "newpassword123",
	}, map[string]string{"X-Forwarded-For": "10.10.4.1"}), 200, &sessA)
	authA = map[string]string{"Authorization": "Bearer " + sessA.Tokens.AccessToken}

	// Ops request: create by admin1 -> self-approve must fail 403 -> create second platform_super admin -> setup -> approve & complete
	var opsReq domain.OpsRequest
	h.mustJSON(h.doReq("POST", "/api/v1/admin/services/restart-requests", domain.SensitiveActionGuard{
		Reason:        "IT-申请服务重启",
		AdminPassword: h.cfg.BootstrapAdminPassword,
		Ack:           true,
	}, authAdmin1), 201, &opsReq)

	selfApp := h.doReq("POST", "/api/v1/admin/ops-requests/"+opsReq.ID+"/approve", domain.SensitiveActionGuard{
		Reason:        "IT-自批测试",
		AdminPassword: h.cfg.BootstrapAdminPassword,
		Ack:           true,
	}, authAdmin1)
	if selfApp.Code != 403 {
		t.Fatalf("expected 403 on self-approval, got %d", selfApp.Code)
	}

	var adm2Create domain.AdminCreateResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/admins", map[string]any{
		"name":              "陈运维",
		"email":             "super2@it-test.local",
		"role":              "ops",
		"force_twofa_setup": false,
	}, authAdmin1), 201, &adm2Create)
	setupTok := strings.Split(adm2Create.SetupURL, "token=")[1]
	var adm2Auth domain.AdminAuthResponse
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/setup", map[string]any{
		"token":        setupTok,
		"new_password": "OpsStrongPass!2026",
	}, nil), 200, &adm2Auth)
	authAdmin2 := map[string]string{"Authorization": "Bearer " + adm2Auth.Tokens.AccessToken}

	// Admin2 approves and completes ops request
	h.mustJSON(h.doReq("POST", "/api/v1/admin/ops-requests/"+opsReq.ID+"/approve", domain.SensitiveActionGuard{
		Reason:        "IT-双人审批通过",
		AdminPassword: "OpsStrongPass!2026",
		Ack:           true,
	}, authAdmin2), 200, nil)
	h.mustJSON(h.doReq("POST", "/api/v1/admin/ops-requests/"+opsReq.ID+"/complete", map[string]any{
		"result_note": "已重启完成",
	}, authAdmin1), 200, nil)

	// Admin2 2FA enable -> login with TOTP -> disable
	var twofaInit struct {
		Secret string `json:"secret"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/2fa", nil, authAdmin2), 201, &twofaInit)
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/2fa/enable", map[string]any{
		"totp_code": computeTOTPNow(twofaInit.Secret),
	}, authAdmin2), 200, nil)
	// Review fix: re-binding an enabled 2FA secret requires current credentials.
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/2fa", nil, authAdmin2), 403, nil)
	_ = h.adminLogin("super2@it-test.local", "OpsStrongPass!2026", computeTOTPNow(twofaInit.Secret))
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/2fa/disable", map[string]any{
		"admin_password": "OpsStrongPass!2026",
		"totp_code":      computeTOTPNow(twofaInit.Secret),
	}, authAdmin2), 200, nil)

	// Vaccine CSV import
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "vaccines.csv")
	_, _ = fw.Write([]byte("code,name,is_free,total_doses,recommended_age_desc,dose_schedule_months\nit_hib,Hib疫苗,false,4,2/3/4/18月龄,2|3|4|18\n"))
	_ = mw.Close()
	impReq := httptest.NewRequest("POST", "/api/v1/admin/vaccines/import", &mpBuf)
	impReq.Header.Set("Authorization", "Bearer "+admin1.Tokens.AccessToken)
	impReq.Header.Set("Content-Type", mw.FormDataContentType())
	impRec := httptest.NewRecorder()
	h.handler.ServeHTTP(impRec, impReq)
	var impRes struct {
		ImportedCount int `json:"imported_count"`
	}
	h.mustJSON(impRec, 200, &impRes)
	if impRes.ImportedCount != 1 {
		t.Fatalf("expected 1 imported vaccine, got %d", impRes.ImportedCount)
	}

	// Admin feedback reply & formula-injection guarded CSV audit export
	h.mustJSON(h.doReq("POST", "/api/v1/admin/feedback/"+fbTicket.ID+"/replies", map[string]any{
		"content": "感谢建议，已列入规划",
	}, authAdmin1), 201, nil)

	// Insert an audit row with '=' prefix and verify CSV export escapes it
	_ = repo.InsertAuditLog(ctx, h.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorLabel:  "=HYPERLINK(\"http://evil\")",
		Module:      domain.AuditModuleConfig,
		TargetLabel: "+SUM(1,1)",
		Action:      "IT-公式注入测试",
		RiskLevel:   domain.RiskLow,
	})
	expRec := h.doReq("GET", "/api/v1/admin/audit-logs/export?limit=50", nil, authAdmin1)
	if expRec.Code != 200 || !strings.Contains(expRec.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("audit export failed: %d", expRec.Code)
	}
	if !strings.Contains(expRec.Body.String(), "'=HYPERLINK") || !strings.Contains(expRec.Body.String(), "'+SUM") {
		t.Fatalf("expected formula-injection escaping in CSV export: %s", expRec.Body.String())
	}

	// Public homepage, Admin SSR & dynamic admin_path checks
	for _, tc := range []struct {
		path   string
		marker string
	}{
		{path: "/", marker: "客户端下载"},
		{path: "/admin/", marker: "亲亲宝贝 · 管理后台"},
		{path: "/admin/setup", marker: "管理员账号初始化"},
		{path: "/static/admin.css", marker: "--coral"},
		{path: "/static/home.css", marker: ".site-hero"},
		{path: "/static/admin.js", marker: "/api/v1/admin/auth/login"},
	} {
		rec := h.doReq("GET", tc.path, nil, nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), tc.marker) {
			t.Fatalf("expected 200 and marker %q for %s, got %d", tc.marker, tc.path, rec.Code)
		}
	}

	// Dynamic admin_path switch + site settings update -> old /admin becomes 404 immediately
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/settings", map[string]any{
		"admin_path":            "/secret-ops",
		"site_brand_title":      "亲亲宝贝 Pro",
		"site_ios_download_url": "https://apps.apple.com/app/id123456",
	}, authAdmin1), 200, nil)
	if oldAdmin := h.doReq("GET", "/admin/", nil, nil); oldAdmin.Code != 404 {
		t.Fatalf("expected old /admin/ to return 404 after custom path change, got %d", oldAdmin.Code)
	}
	if newAdmin := h.doReq("GET", "/secret-ops/", nil, nil); newAdmin.Code != 200 || !strings.Contains(newAdmin.Body.String(), `content="/secret-ops"`) {
		t.Fatalf("expected new /secret-ops/ 200, got %d", newAdmin.Code)
	}
	homeRec := h.doReq("GET", "/", nil, nil)
	if homeRec.Code != 200 || !strings.Contains(homeRec.Body.String(), "亲亲宝贝 Pro") || !strings.Contains(homeRec.Body.String(), "https://apps.apple.com/app/id123456") || strings.Contains(homeRec.Body.String(), "/secret-ops") {
		t.Fatalf("homepage update or admin-path hiding check failed")
	}
	// Restore /admin
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/settings", map[string]any{
		"admin_path": "/admin",
	}, authAdmin1), 200, nil)

	// 11. Family hard-delete purge
	h.mustJSON(h.doReq("POST", "/api/v1/family/purge", map[string]any{
		"password":            "newpassword123",
		"confirm_family_code": sessA.Family.FamilyCode,
		"ack":                 true,
	}, authA), 200, nil)
	var famCount int
	_ = h.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM families WHERE id = $1`, sessA.Family.ID).Scan(&famCount)
	if famCount != 0 {
		t.Fatalf("expected family A hard-deleted")
	}
}
