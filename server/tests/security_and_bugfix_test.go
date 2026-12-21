package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HW618/dear-baby/server/internal/api"
	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/web"
	"github.com/google/uuid"
)

func setupCustomHarness(t *testing.T, mutateCfg func(*config.Config)) (*testHarness, *service.AdminService) {
	t.Helper()
	cfg := config.LoadFromEnv()
	if mutateCfg != nil {
		mutateCfg(&cfg)
	}
	service.ConfigureMediaURLSigner(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pg, err := repo.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Skipf("skipping test (postgres unreachable): %v", err)
	}
	rdb, err := repo.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		pg.Close()
		t.Skipf("skipping test (redis unreachable): %v", err)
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
		t.Skipf("skipping test (minio unreachable): %v", err)
	}

	authRepo := repo.NewAuthRepo(pg)
	familyRepo := repo.NewFamilyRepo(pg)
	babyRepo := repo.NewBabyRepo(pg)
	careRepo := repo.NewCareRepo(pg)
	vaccineRepo := repo.NewVaccineRepo(pg)
	feedbackRepo := repo.NewFeedbackRepo(pg)
	adminAuthRepo := repo.NewAdminAuthRepo(pg)
	adminInfraRepo := repo.NewAdminInfraRepo(pg)
	adminOpsRepo := repo.NewAdminOpsRepo(pg)

	if err := service.Bootstrap(ctx, cfg, adminAuthRepo, adminInfraRepo); err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	normalizeBootstrapAdmin(ctx, t, pg, cfg)

	jwtSvc := service.NewJWTService(cfg)
	cronSched := service.NewCronScheduler(pg, storage)
	cronSched.SetRetentionDeps(rdb, adminOpsRepo, 180)
	authSvc := service.NewAuthService(cfg, authRepo, adminAuthRepo, adminInfraRepo, rdb, storage, jwtSvc)
	familySvc := service.NewFamilyService(cfg, familyRepo, authRepo, rdb, storage)
	babySvc := service.NewBabyService(cfg, babyRepo, storage)
	careSvc := service.NewCareService(careRepo, babyRepo, familyRepo, storage)
	vaccineSvc := service.NewVaccineService(vaccineRepo, careRepo)
	feedbackSvc := service.NewFeedbackService(feedbackRepo, storage)
	uploadRepo := repo.NewUploadRepo(pg)
	cronSched.SetUploadDeps(uploadRepo)
	thumbSvc := service.NewThumbnailService(uploadRepo, storage)
	uploadSvc := service.NewUploadService(cfg, uploadRepo, babyRepo, repo.NewAlbumRepo(pg), authRepo, storage, thumbSvc)
	adminAuthSvc := service.NewAdminAuthService(cfg, adminAuthRepo, pg, rdb, jwtSvc)
	adminSvc := service.NewAdminService(cfg, pg, rdb, storage, adminAuthRepo, adminInfraRepo, adminOpsRepo, cronSched)
	webHandler, err := web.NewHandler(cfg, authSvc)
	if err != nil {
		t.Fatalf("web handler failed: %v", err)
	}

	releaseSvc := service.NewReleaseService(repo.NewAppReleaseRepo(pg), storage, cfg.DataDir)
	releaseSvc.SetSensitiveGuard(adminSvc)

	handler := api.NewRouterWithDeps(api.AppDeps{
		Config:       cfg,
		PG:           pg,
		Redis:        rdb,
		Storage:      storage,
		JWT:          jwtSvc,
		AuthSvc:      authSvc,
		FamilySvc:    familySvc,
		BabySvc:      babySvc,
		CareSvc:      careSvc,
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
	}

	t.Cleanup(func() {
		cctx := context.Background()
		h.cleanupState(cctx)
		_, _ = h.pg.Pool.Exec(cctx, `
			UPDATE platform_settings
			SET value = '{"host":"smtp.dearbaby.app","port":465,"encryption":"ssl_tls","sender_email":"no-reply@dearbaby.app","sender_name":"亲亲宝贝","bounce_email":"bounce@dearbaby.app","username":"smtp-prod","secret_ref":"env:SMTP_PASSWORD","configured":false}'::jsonb
			WHERE key = 'messaging.smtp_config'
		`)
		thumbSvc.Stop()
		rdb.Close()
		pg.Close()
	})
	return h, adminSvc
}

func doRawReq(handler http.Handler, method, path string, body any, remoteAddr string, headers map[string]string) *httptest.ResponseRecorder {
	var reader bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = *bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, &reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestFinding1_AdminCannotIssueSuperAdminInvite(t *testing.T) {
	h, _ := setupCustomHarness(t, nil)

	reg := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "f1@it-test.local",
		Password:       "secret123",
		FamilyCode:     "sec_fam_f1",
		FamilyName:     "越权测试家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby:           domain.RegisterBabyInput{Nickname: "小宝", Birthday: "2026-06-01"},
	}, map[string]string{"X-Forwarded-For": "10.20.1.1"})
	var sess domain.AuthSessionResponse
	h.mustJSON(reg, 201, &sess)
	authMom := map[string]string{"Authorization": "Bearer " + sess.Tokens.AccessToken}

	addDad := h.doReq("POST", "/api/v1/family/members", map[string]any{
		"username": "爸爸",
		"role":     "admin",
	}, authMom)
	var dadResp struct {
		Member          domain.MemberSummary `json:"member"`
		InitialPassword string               `json:"initial_password"`
	}
	h.mustJSON(addDad, 201, &dadResp)

	var dadSess domain.AuthSessionResponse
	h.mustJSON(h.doReq("POST", "/api/v1/auth/login/family", map[string]any{
		"family_code": sess.Family.FamilyCode,
		"username":    "爸爸",
		"password":    dadResp.InitialPassword,
	}, map[string]string{"X-Forwarded-For": "10.20.1.2"}), 200, &dadSess)
	authDad := map[string]string{"Authorization": "Bearer " + dadSess.Tokens.AccessToken}

	// Admin attempting to issue invite token for super_admin must be rejected with 403
	escRec := h.doReq("POST", "/api/v1/family/members/"+sess.Member.ID+"/invite-token", nil, authDad)
	if escRec.Code != 403 {
		t.Fatalf("expected 403 when admin issues invite for super_admin, got %d body=%s", escRec.Code, escRec.Body.String())
	}
}

func TestFinding2_TrustedProxyClientIP(t *testing.T) {
	// Case A: untrusted proxy (default empty TrustedProxyCIDRs) ignores X-Forwarded-For
	h, _ := setupCustomHarness(t, nil)
	reg := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "f2@it-test.local",
		Password:       "secret123",
		FamilyCode:     "sec_fam_f2",
		FamilyName:     "代理测试家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby:           domain.RegisterBabyInput{Nickname: "小宝", Birthday: "2026-06-01"},
	}, map[string]string{"X-Forwarded-For": "10.20.2.1"})
	var sess domain.AuthSessionResponse
	h.mustJSON(reg, 201, &sess)

	// Send 5 failed logins from same RemoteAddr 198.51.100.77 with 5 different spoofed XFF headers
	for i := 1; i <= 5; i++ {
		rec := doRawReq(h.handler, "POST", "/api/v1/auth/login/family", map[string]any{
			"family_code": sess.Family.FamilyCode,
			"username":    "妈妈",
			"password":    "wrong-pass",
		}, "198.51.100.77:5555", map[string]string{
			"X-Forwarded-For": fmt.Sprintf("1.2.3.%d", i),
		})
		if rec.Code != 401 {
			t.Fatalf("attempt %d: expected 401, got %d", i, rec.Code)
		}
	}
	// 6th attempt from same RemoteAddr (even with different XFF) must trigger CAPTCHA_REQUIRED
	rec6 := doRawReq(h.handler, "POST", "/api/v1/auth/login/family", map[string]any{
		"family_code": sess.Family.FamilyCode,
		"username":    "妈妈",
		"password":    "wrong-pass",
	}, "198.51.100.77:5555", map[string]string{
		"X-Forwarded-For": "9.9.9.9",
	})
	var errResp api.ErrorResponse
	_ = json.Unmarshal(rec6.Body.Bytes(), &errResp)
	if rec6.Code != 401 || errResp.Code != domain.ErrCodeCaptchaRequired {
		t.Fatalf("expected 401 CAPTCHA_REQUIRED ignoring spoofed XFF, got %d %+v", rec6.Code, errResp)
	}

	// Case B: trusted proxy CIDR honors rightmost untrusted IP in XFF (preventing left-side spoof)
	h2, _ := setupCustomHarness(t, func(cfg *config.Config) {
		cfg.TrustedProxyCIDRs = []string{"127.0.0.1/32"}
	})
	for i := 1; i <= 5; i++ {
		// Client tries spoofing leftmost IP, trusted proxy appends real IP 203.0.113.88
		rec := doRawReq(h2.handler, "POST", "/api/v1/auth/login/family", map[string]any{
			"family_code": sess.Family.FamilyCode,
			"username":    "妈妈",
			"password":    "wrong-pass",
		}, "127.0.0.1:4321", map[string]string{
			"X-Forwarded-For": fmt.Sprintf("8.8.8.%d, 203.0.113.88, 127.0.0.1", i),
		})
		if rec.Code != 401 {
			t.Fatalf("trusted proxy attempt %d: expected 401, got %d", i, rec.Code)
		}
	}
	rec6Trusted := doRawReq(h2.handler, "POST", "/api/v1/auth/login/family", map[string]any{
		"family_code": sess.Family.FamilyCode,
		"username":    "妈妈",
		"password":    "wrong-pass",
	}, "127.0.0.1:4321", map[string]string{
		"X-Forwarded-For": "7.7.7.7, 203.0.113.88",
	})
	_ = json.Unmarshal(rec6Trusted.Body.Bytes(), &errResp)
	if rec6Trusted.Code != 401 || errResp.Code != domain.ErrCodeCaptchaRequired {
		t.Fatalf("expected 401 CAPTCHA_REQUIRED on real client IP 203.0.113.88, got %d %+v", rec6Trusted.Code, errResp)
	}
}

func TestFinding3And6_AvatarDynamicSignAndStorageLimits(t *testing.T) {
	h, _ := setupCustomHarness(t, nil)
	ctx := context.Background()

	reg := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "f3@it-test.local",
		Password:       "secret123",
		FamilyCode:     "sec_fam_f3",
		FamilyName:     "头像测试家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby:           domain.RegisterBabyInput{Nickname: "小豆", Birthday: "2026-06-01"},
	}, map[string]string{"X-Forwarded-For": "10.20.3.1"})
	var sess domain.AuthSessionResponse
	h.mustJSON(reg, 201, &sess)
	babyID := sess.Babies[0].ID
	authMom := map[string]string{"Authorization": "Bearer " + sess.Tokens.AccessToken}

	admin1 := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	authAdmin := map[string]string{"Authorization": "Bearer " + admin1.Tokens.AccessToken}

	// Update max_file_mb to 1 MB via admin storage config and verify upload-url enforces it dynamically
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/storage", map[string]any{
		"reason":         "IT-测试动态单文件大小限制",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"bucket":         h.cfg.S3Bucket,
		"endpoint":       h.cfg.S3Endpoint,
		"max_file_mb":    1,
	}, authAdmin), 200, nil)

	overLimit := h.doReq("POST", "/api/v1/babies/"+babyID+"/avatar/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   2 * 1024 * 1024,
	}, authMom)
	if overLimit.Code != 400 {
		t.Fatalf("expected 400 when size exceeds configured max_file_mb=1, got %d", overLimit.Code)
	}

	var upResp struct {
		UploadURL string `json:"upload_url"`
		ObjectKey string `json:"object_key"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/avatar/upload-url", map[string]any{
		"content_type": "image/png",
		"size_bytes":   128,
	}, authMom), 200, &upResp)

	// Attempting to bind before uploading to MinIO must fail (422)
	bindBeforeUpload := h.doReq("PUT", "/api/v1/babies/"+babyID+"/avatar", map[string]any{"object_key": upResp.ObjectKey}, authMom)
	if bindBeforeUpload.Code != 422 {
		t.Fatalf("expected 422 when binding non-uploaded object, got %d", bindBeforeUpload.Code)
	}

	// Attempting to PUT wrong size (256 bytes instead of declared 128) must be rejected by MinIO presigned header
	badSizePut, _ := http.NewRequest(http.MethodPut, upResp.UploadURL, bytes.NewReader(bytes.Repeat([]byte("X"), 256)))
	badSizePut.Header.Set("Content-Type", "image/png")
	badSizeResp, err := http.DefaultClient.Do(badSizePut)
	if err != nil {
		t.Fatalf("bad size put error: %v", err)
	}
	_ = badSizeResp.Body.Close()
	if badSizeResp.StatusCode < 400 {
		t.Fatalf("expected MinIO to reject mismatched Content-Length, got %d", badSizeResp.StatusCode)
	}

	// Attempting to PUT wrong Content-Type must also be rejected by MinIO
	badTypePut, _ := http.NewRequest(http.MethodPut, upResp.UploadURL, bytes.NewReader(bytes.Repeat([]byte("X"), 128)))
	badTypePut.Header.Set("Content-Type", "text/html")
	badTypeResp, err := http.DefaultClient.Do(badTypePut)
	if err != nil {
		t.Fatalf("bad type put error: %v", err)
	}
	_ = badTypeResp.Body.Close()
	if badTypeResp.StatusCode < 400 {
		t.Fatalf("expected MinIO to reject mismatched Content-Type, got %d", badTypeResp.StatusCode)
	}

	// Valid PUT succeeds and BindAvatar succeeds
	goodPut, _ := http.NewRequest(http.MethodPut, upResp.UploadURL, bytes.NewReader(bytes.Repeat([]byte("P"), 128)))
	goodPut.Header.Set("Content-Type", "image/png")
	goodResp, err := http.DefaultClient.Do(goodPut)
	if err != nil || goodResp.StatusCode < 200 || goodResp.StatusCode >= 300 {
		t.Fatalf("valid PUT failed: err=%v resp=%v", err, goodResp)
	}
	_ = goodResp.Body.Close()

	var prof domain.BabyProfile
	h.mustJSON(h.doReq("PUT", "/api/v1/babies/"+babyID+"/avatar", map[string]any{"object_key": upResp.ObjectKey}, authMom), 200, &prof)
	if prof.AvatarURL == nil || *prof.AvatarURL == "" {
		t.Fatalf("expected dynamic avatar_url in bind response")
	}

	// DB babies.avatar_url must NOT persist expiring presigned URLs
	var dbAvatarURL *string
	if err := h.pg.Pool.QueryRow(ctx, `SELECT avatar_url FROM babies WHERE id = $1`, babyID).Scan(&dbAvatarURL); err != nil {
		t.Fatalf("query db avatar_url: %v", err)
	}
	if dbAvatarURL != nil {
		t.Fatalf("expected babies.avatar_url in DB to be NULL, got %q", *dbAvatarURL)
	}

	// GET /babies/{id} dynamically signs a working GET URL
	var fetched domain.BabyProfile
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyID, nil, authMom), 200, &fetched)
	if fetched.AvatarURL == nil || *fetched.AvatarURL == "" {
		t.Fatalf("expected fresh avatar_url on GET /babies/{id}")
	}
	dlRec := h.doReq("GET", *fetched.AvatarURL, nil, nil)
	if dlRec.Code != http.StatusOK {
		t.Fatalf("expected 200 fetching fresh avatar_url via media proxy, got %d %s", dlRec.Code, dlRec.Body.String())
	}

	// Clean up object from MinIO via reset + orphan clean
	h.mustJSON(h.doReq("PUT", "/api/v1/babies/"+babyID+"/avatar", map[string]any{"object_key": nil}, authMom), 200, nil)
	_ = h.storage.RemoveObject(ctx, h.cfg.S3Bucket, upResp.ObjectKey)
}

type mockSMTPServer struct {
	addr     string
	listener net.Listener
	mu       sync.Mutex
	messages []string
}

func startMockSMTPServer(t *testing.T) *mockSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mock smtp: %v", err)
	}
	s := &mockSMTPServer{addr: ln.Addr().String(), listener: ln}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handleConn(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *mockSMTPServer) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	_, _ = conn.Write([]byte("220 localhost ESMTP Mock\r\n"))
	inData := false
	var bodyBuf strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		if inData {
			if line == ".\r\n" || line == ".\n" {
				inData = false
				s.mu.Lock()
				s.messages = append(s.messages, bodyBuf.String())
				s.mu.Unlock()
				bodyBuf.Reset()
				_, _ = conn.Write([]byte("250 2.0.0 Ok\r\n"))
				continue
			}
			bodyBuf.WriteString(line)
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
			_, _ = conn.Write([]byte("250-localhost\r\n250 OK\r\n"))
		case strings.HasPrefix(upper, "MAIL FROM:") || strings.HasPrefix(upper, "RCPT TO:"):
			_, _ = conn.Write([]byte("250 OK\r\n"))
		case upper == "DATA":
			inData = true
			_, _ = conn.Write([]byte("354 End data with <CR><LF>.<CR><LF>\r\n"))
		case upper == "QUIT":
			_, _ = conn.Write([]byte("221 Bye\r\n"))
			return
		default:
			_, _ = conn.Write([]byte("250 OK\r\n"))
		}
	}
}

func TestFinding4_MessagingRealDeliveryAndGuards(t *testing.T) {
	// 1. Without SMTP configured: OTP, policy enable, and reset email must fail (never fake delivered)
	hNoSMTP, _ := setupCustomHarness(t, func(cfg *config.Config) {
		cfg.SMTPPassword = ""
	})
	adm1 := hNoSMTP.adminLogin(hNoSMTP.cfg.BootstrapAdminEmail, hNoSMTP.cfg.BootstrapAdminPassword, "")
	authAdm1 := map[string]string{"Authorization": "Bearer " + adm1.Tokens.AccessToken}

	polEnable := hNoSMTP.doReq("PATCH", "/api/v1/admin/registration/policy", map[string]any{
		"email_verify_enabled": true,
	}, authAdm1)
	if polEnable.Code != 400 {
		t.Fatalf("expected 400 enabling email_verify without SMTP_PASSWORD, got %d", polEnable.Code)
	}
	smsEnable := hNoSMTP.doReq("PATCH", "/api/v1/admin/registration/policy", map[string]any{
		"sms_verify_enabled": true,
	}, authAdm1)
	if smsEnable.Code != 400 {
		t.Fatalf("expected 400 enabling sms_verify without SMS gateway, got %d", smsEnable.Code)
	}
	otpFail := hNoSMTP.doReq("POST", "/api/v1/auth/verification-codes", map[string]any{
		"channel": "email",
		"target":  "parent@it-test.local",
		"purpose": "register_family",
	}, map[string]string{"X-Forwarded-For": "10.20.4.1"})
	if otpFail.Code == 200 {
		t.Fatalf("expected unconfigured email OTP to fail, got 200")
	}
	var deliveredCnt int
	_ = hNoSMTP.pg.Pool.QueryRow(context.Background(), `SELECT count(*)::int FROM messaging_logs WHERE status = 'delivered'`).Scan(&deliveredCnt)
	if deliveredCnt != 0 {
		t.Fatalf("expected 0 delivered logs when unconfigured, got %d", deliveredCnt)
	}

	// 2. With real SMTP server configured: TestMessaging + SendVerificationCode + Policy toggle succeed
	smtpSrv := startMockSMTPServer(t)
	host, portStr, _ := net.SplitHostPort(smtpSrv.addr)
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	hSMTP, _ := setupCustomHarness(t, func(cfg *config.Config) {
		cfg.SMTPPassword = "mock-smtp-password"
	})
	_, err := hSMTP.pg.Pool.Exec(context.Background(), `
		UPDATE platform_settings
		SET value = $1::jsonb
		WHERE key = 'messaging.smtp_config'
	`, fmt.Sprintf(`{"host":%q,"port":%d,"encryption":"none","sender_email":"no-reply@dearbaby.app","sender_name":"亲亲宝贝","username":""}`, host, port))
	if err != nil {
		t.Fatalf("update smtp config: %v", err)
	}
	adm2 := hSMTP.adminLogin(hSMTP.cfg.BootstrapAdminEmail, hSMTP.cfg.BootstrapAdminPassword, "")
	authAdm2 := map[string]string{"Authorization": "Bearer " + adm2.Tokens.AccessToken}

	hSMTP.mustJSON(hSMTP.doReq("PATCH", "/api/v1/admin/registration/policy", map[string]any{
		"email_verify_enabled": true,
	}, authAdm2), 200, nil)
	hSMTP.mustJSON(hSMTP.doReq("POST", "/api/v1/admin/messaging/test", map[string]any{
		"channel":   "email",
		"recipient": "ops@it-test.local",
	}, authAdm2), 200, nil)
	targetEmail := fmt.Sprintf("newparent-%d@it-test.local", time.Now().UnixNano())
	t.Cleanup(func() {
		hSMTP.rdb.DeleteOTP(context.Background(), "register_family", "email", domain.SHA256Hex(targetEmail))
	})
	hSMTP.mustJSON(hSMTP.doReq("POST", "/api/v1/auth/verification-codes", map[string]any{
		"channel": "email",
		"target":  targetEmail,
		"purpose": "register_family",
	}, map[string]string{"X-Forwarded-For": "10.20.4.2"}), 200, nil)

	smtpSrv.mu.Lock()
	msgCount := len(smtpSrv.messages)
	smtpSrv.mu.Unlock()
	if msgCount != 2 {
		t.Fatalf("expected 2 real emails received by mock SMTP, got %d", msgCount)
	}
}

func TestFinding5And8_SleepPatchValidation(t *testing.T) {
	h, _ := setupCustomHarness(t, nil)
	reg := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          "f5@it-test.local",
		Password:       "secret123",
		FamilyCode:     "sec_fam_f5",
		FamilyName:     "睡眠校验家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby:           domain.RegisterBabyInput{Nickname: "小宝", Birthday: "2026-06-01"},
	}, map[string]string{"X-Forwarded-For": "10.20.5.1"})
	var sess domain.AuthSessionResponse
	h.mustJSON(reg, 201, &sess)
	babyID := sess.Babies[0].ID
	authMom := map[string]string{"Authorization": "Bearer " + sess.Tokens.AccessToken}

	sleepID := uuid.NewString()
	now := time.Now().UTC().Truncate(time.Second)
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/sleep/start", map[string]any{
		"id":         sleepID,
		"start_time": now.Add(-30 * time.Minute),
	}, authMom), 201, nil)

	// PATCH in_progress sleep with end_time must return 409 (not 500)
	patchInProg := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/care-records/"+sleepID, map[string]any{
		"end_time": now,
	}, authMom)
	if patchInProg.Code != 409 {
		t.Fatalf("expected 409 when PATCHing end_time onto in_progress sleep, got %d body=%s", patchInProg.Code, patchInProg.Body.String())
	}

	// Stop sleep properly
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/sleep/stop", map[string]any{
		"record_id": sleepID,
		"end_time":  now,
	}, authMom), 200, nil)

	// PATCH completed sleep with future end_time (> now + 5m) must return 400
	patchFuture := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/care-records/"+sleepID, map[string]any{
		"end_time": now.Add(2 * time.Hour),
	}, authMom)
	if patchFuture.Code != 400 {
		t.Fatalf("expected 400 for future end_time on PATCH, got %d body=%s", patchFuture.Code, patchFuture.Body.String())
	}
}

func TestFinding9_ForceTwoFASetupEnforcement(t *testing.T) {
	h, _ := setupCustomHarness(t, nil)
	adm1 := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	authAdm1 := map[string]string{"Authorization": "Bearer " + adm1.Tokens.AccessToken}

	var adm3Create domain.AdminCreateResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/admins", map[string]any{
		"name":              "强制双因子管理员",
		"email":             "forced2fa@it-test.local",
		"role":              "ops",
		"force_twofa_setup": true,
	}, authAdm1), 201, &adm3Create)

	setupTok := strings.Split(adm3Create.SetupURL, "token=")[1]
	var adm3Setup domain.AdminAuthResponse
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/setup", map[string]any{
		"token":        setupTok,
		"new_password": "Forced2FAPass!2026",
	}, nil), 200, &adm3Setup)
	authAdm3 := map[string]string{"Authorization": "Bearer " + adm3Setup.Tokens.AccessToken}

	// Before binding 2FA, /dashboard must return 403 TWO_FA_SETUP_REQUIRED
	dashBlocked := h.doReq("GET", "/api/v1/admin/dashboard", nil, authAdm3)
	var errResp api.ErrorResponse
	_ = json.Unmarshal(dashBlocked.Body.Bytes(), &errResp)
	if dashBlocked.Code != 403 || errResp.Code != domain.ErrCodeTwoFASetupRequired {
		t.Fatalf("expected 403 TWO_FA_SETUP_REQUIRED before 2FA setup, got %d %+v", dashBlocked.Code, errResp)
	}

	// Re-login without 2FA bound still issues a restricted token
	adm3Login := h.adminLogin("forced2fa@it-test.local", "Forced2FAPass!2026", "")
	authAdm3 = map[string]string{"Authorization": "Bearer " + adm3Login.Tokens.AccessToken}
	if dashBlocked2 := h.doReq("GET", "/api/v1/admin/dashboard", nil, authAdm3); dashBlocked2.Code != 403 {
		t.Fatalf("expected 403 on login restricted token, got %d", dashBlocked2.Code)
	}

	// GET /2fa returns {enabled: false, forced: true}
	var st struct {
		Enabled bool `json:"enabled"`
		Forced  bool `json:"forced"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/admin/auth/2fa", nil, authAdm3), 200, &st)
	if st.Enabled || !st.Forced {
		t.Fatalf("expected enabled=false, forced=true, got %+v", st)
	}

	// Bind 2FA
	var init2fa struct {
		Secret string `json:"secret"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/2fa", nil, authAdm3), 201, &init2fa)
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/2fa/enable", map[string]any{
		"totp_code": computeTOTPNow(init2fa.Secret),
	}, authAdm3), 200, nil)

	// Now /dashboard succeeds!
	h.mustJSON(h.doReq("GET", "/api/v1/admin/dashboard", nil, authAdm3), 200, nil)

	// Forced 2FA cannot be disabled by self
	disableRec := h.doReq("POST", "/api/v1/admin/auth/2fa/disable", map[string]any{
		"admin_password": "Forced2FAPass!2026",
		"totp_code":      computeTOTPNow(init2fa.Secret),
	}, authAdm3)
	if disableRec.Code != 403 {
		t.Fatalf("expected 403 disabling forced 2FA, got %d", disableRec.Code)
	}
}

func TestFinding10_ManualBackupHonestRecording(t *testing.T) {
	h, adminSvc := setupCustomHarness(t, nil)
	ctx := context.Background()

	adm1 := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	authAdm1 := map[string]string{"Authorization": "Bearer " + adm1.Tokens.AccessToken}

	var adm2Create domain.AdminCreateResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/admins", map[string]any{
		"name":              "备份审批运维",
		"email":             "backup-approver@it-test.local",
		"role":              "ops",
		"force_twofa_setup": false,
	}, authAdm1), 201, &adm2Create)
	setupTok := strings.Split(adm2Create.SetupURL, "token=")[1]
	var adm2Auth domain.AdminAuthResponse
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/setup", map[string]any{
		"token":        setupTok,
		"new_password": "{{SECRET_3yupm2vt}}",
	}, nil), 200, &adm2Auth)
	authAdm2 := map[string]string{"Authorization": "Bearer " + adm2Auth.Tokens.AccessToken}

	// Request & approve manual backup
	var req1 domain.OpsRequest
	h.mustJSON(h.doReq("POST", "/api/v1/admin/database/backups", domain.SensitiveActionGuard{
		Reason:        "IT-测试真实失败备份不伪造成功",
		AdminPassword: h.cfg.BootstrapAdminPassword,
		Ack:           true,
	}, authAdm1), 202, &req1)
	h.mustJSON(h.doReq("POST", "/api/v1/admin/ops-requests/"+req1.ID+"/approve", domain.SensitiveActionGuard{
		Reason:        "IT-审批手动备份",
		AdminPassword: "{{SECRET_3yupm2vt}}",
		Ack:           true,
	}, authAdm2), 200, nil)

	// 1. Failure case: backup runner returns error -> complete fails, db_backups records 'failed', no fake 'success'
	adminSvc.SetBackupRunner(func(context.Context, string) ([]byte, error) {
		return nil, errors.New("simulated pg_dump failure")
	})
	failComp := h.doReq("POST", "/api/v1/admin/ops-requests/"+req1.ID+"/complete", map[string]any{"result_note": "try"}, authAdm1)
	if failComp.Code == 200 {
		t.Fatalf("expected complete to fail when backup runner fails, got 200")
	}

	var dbView domain.AdminDatabaseResponse
	h.mustJSON(h.doReq("GET", "/api/v1/admin/database", nil, authAdm1), 200, &dbView)
	if len(dbView.Backups) == 0 || dbView.Backups[0].Status != "failed" || dbView.Backups[0].SizeBytes != 0 {
		t.Fatalf("expected latest backup to be status=failed size=0, got %+v", dbView.Backups)
	}
	// Download request on failed backup must be rejected
	dlFail := h.doReq("POST", "/api/v1/admin/database/backups/"+dbView.Backups[0].ID+"/download-requests", domain.SensitiveActionGuard{
		Reason:        "IT-尝试下载失败备份",
		AdminPassword: h.cfg.BootstrapAdminPassword,
		Ack:           true,
	}, authAdm1)
	if dlFail.Code == 201 {
		t.Fatalf("expected download request on failed backup to be rejected, got 201")
	}

	// 2. Success case: backup runner returns real bytes -> uploaded to MinIO, real size recorded, download request allowed
	payload := []byte("PGDMP-REAL-BACKUP-PAYLOAD")
	adminSvc.SetBackupRunner(func(context.Context, string) ([]byte, error) {
		return payload, nil
	})
	h.mustJSON(h.doReq("POST", "/api/v1/admin/ops-requests/"+req1.ID+"/complete", map[string]any{"result_note": "ok"}, authAdm1), 200, nil)

	h.mustJSON(h.doReq("GET", "/api/v1/admin/database", nil, authAdm1), 200, &dbView)
	var okBackup *domain.DatabaseBackup
	for i := range dbView.Backups {
		if dbView.Backups[i].Status == "success" && dbView.Backups[i].SizeBytes == int64(len(payload)) {
			okBackup = &dbView.Backups[i]
			break
		}
	}
	if okBackup == nil {
		t.Fatalf("expected real success backup with size %d, got %+v", len(payload), dbView.Backups)
	}
	var objKey string
	_ = h.pg.Pool.QueryRow(ctx, `SELECT object_key FROM db_backups WHERE id = $1`, okBackup.ID).Scan(&objKey)
	if _, err := h.storage.StatObject(ctx, "", objKey); err != nil {
		t.Fatalf("expected backup object %q in MinIO: %v", objKey, err)
	}
	h.mustJSON(h.doReq("POST", "/api/v1/admin/database/backups/"+okBackup.ID+"/download-requests", domain.SensitiveActionGuard{
		Reason:        "IT-申请下载真实成功备份",
		AdminPassword: h.cfg.BootstrapAdminPassword,
		Ack:           true,
	}, authAdm1), 201, nil)
	_ = h.storage.RemoveObject(ctx, "", objKey)
}

func TestPhase1_ServerBugfixes_S1ToS10(t *testing.T) {
	h, _ := setupCustomHarness(t, nil)
	tok, _, _, babyID := h.registerTestFamily("phase1-s1-s10")
	auth := map[string]string{"Authorization": "Bearer " + tok}

	// S10: Security headers present on API and SSR responses
	apiRec := h.doReq("GET", "/api/v1/family", nil, auth)
	if apiRec.Code != 200 {
		t.Fatalf("GET /family failed: %d %s", apiRec.Code, apiRec.Body.String())
	}
	if apiRec.Header().Get("X-Content-Type-Options") != "nosniff" || apiRec.Header().Get("X-Frame-Options") != "DENY" || apiRec.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("missing security headers on API response: %+v", apiRec.Header())
	}

	// S3: limit > 200 or < 1 on care-records rejected with 422
	if rec := h.doReq("GET", "/api/v1/babies/"+babyID+"/care-records?limit=999", nil, auth); rec.Code != 422 {
		t.Fatalf("expected 422 for limit=999, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("GET", "/api/v1/babies/"+babyID+"/care-records?limit=0", nil, auth); rec.Code != 422 {
		t.Fatalf("expected 422 for limit=0, got %d %s", rec.Code, rec.Body.String())
	}

	// S4: Invalid tz rejected with 422
	if rec := h.doReq("GET", "/api/v1/babies/"+babyID+"/care-records?tz=Mars/Base", nil, auth); rec.Code != 422 {
		t.Fatalf("expected 422 for invalid tz, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-report?start_date=2026-12-01&end_date=2026-12-05&tz=Invalid/Zone", nil, auth); rec.Code != 422 {
		t.Fatalf("expected 422 for invalid tz on medical-report, got %d %s", rec.Code, rec.Body.String())
	}

	// S5: Unknown or duplicate tags rejected on care-records
	if rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", domain.CreateCareRecordRequest{
		ID:            uuid.NewString(),
		Category:      domain.CareCategoryStatusNote,
		SubType:       domain.SubTypeOther,
		StartTime:     time.Now().UTC(),
		DetailPayload: map[string]any{"summary": "测试"},
		Tags:          []string{"不存在标签"},
	}, auth); rec.Code != 400 {
		t.Fatalf("expected 400 for unregistered tag, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", domain.CreateCareRecordRequest{
		ID:            uuid.NewString(),
		Category:      domain.CareCategoryStatusNote,
		SubType:       domain.SubTypeOther,
		StartTime:     time.Now().UTC(),
		DetailPayload: map[string]any{"summary": "测试"},
		Tags:          []string{"体温", "体温"},
	}, auth); rec.Code != 400 {
		t.Fatalf("expected 400 for duplicate tags, got %d %s", rec.Code, rec.Body.String())
	}

	// S6: start_time before baby birth_date (2026-06-01 in registerTestFamily) rejected with 422
	beforeBirth := time.Date(2026, 5, 31, 10, 0, 0, 0, time.UTC)
	if rec := h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", domain.CreateCareRecordRequest{
		ID:            uuid.NewString(),
		Category:      domain.CareCategoryFeeding,
		SubType:       domain.SubTypeFormula,
		StartTime:     beforeBirth,
		DetailPayload: map[string]any{"amount_ml": 90},
	}, auth); rec.Code != 422 {
		t.Fatalf("expected 422 for start_time before birth_date, got %d %s", rec.Code, rec.Body.String())
	}

	// S2: vaccine actual_date in future or before birth_date rejected with 422
	var vacList struct {
		Items []domain.VaccineRecord `json:"items"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyID+"/vaccines", nil, auth), 200, &vacList)
	if len(vacList.Items) == 0 {
		t.Fatalf("expected vaccines")
	}
	if rec := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/vaccines/"+vacList.Items[0].ID, map[string]any{
		"action":      "register",
		"actual_date": "2099-01-01",
	}, auth); rec.Code != 422 {
		t.Fatalf("expected 422 for future vaccine actual_date, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("PATCH", "/api/v1/babies/"+babyID+"/vaccines/"+vacList.Items[0].ID, map[string]any{
		"action":      "register",
		"actual_date": "2026-05-01",
	}, auth); rec.Code != 422 {
		t.Fatalf("expected 422 for pre-birth vaccine actual_date, got %d %s", rec.Code, rec.Body.String())
	}

	// S8: duplicate preset tag returns 409 Conflict
	if rec := h.doReq("POST", "/api/v1/family/tags", map[string]any{"name": "体温"}, auth); rec.Code != 409 {
		t.Fatalf("expected 409 for preset tag collision, got %d %s", rec.Code, rec.Body.String())
	}

	// S9: medical-report allows 14 inclusive days, rejects 15 inclusive days
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	todayLocal := time.Now().UTC().In(loc)
	endStr := todayLocal.Format("2006-01-02")
	start14Str := todayLocal.AddDate(0, 0, -13).Format("2006-01-02")
	start15Str := todayLocal.AddDate(0, 0, -14).Format("2006-01-02")
	if rec := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-report?start_date="+start14Str+"&end_date="+endStr, nil, auth); rec.Code != 200 {
		t.Fatalf("expected 200 for 14 inclusive days medical-report, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("GET", "/api/v1/babies/"+babyID+"/health-report?start_date="+start15Str+"&end_date="+endStr, nil, auth); rec.Code != 400 {
		t.Fatalf("expected 400 for 15 inclusive days medical-report, got %d %s", rec.Code, rec.Body.String())
	}

	// S1: Logout invalidates access token immediately
	if rec := h.doReq("POST", "/api/v1/auth/logout", map[string]any{}, auth); rec.Code != 200 {
		t.Fatalf("logout failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec := h.doReq("GET", "/api/v1/family", nil, auth); rec.Code != 401 {
		t.Fatalf("expected 401 after logout with same access token, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestAdminConsoleEnhancements_All6Requirements(t *testing.T) {
	// Start with empty env SMTP/SMS secrets to prove console-configured encrypted credentials work end-to-end.
	h, adminSvc := setupCustomHarness(t, func(cfg *config.Config) {
		cfg.SMTPPassword = ""
		cfg.SMSAccessKey = ""
	})
	ctx := context.Background()

	admSuper := h.adminLogin(h.cfg.BootstrapAdminEmail, h.cfg.BootstrapAdminPassword, "")
	authSuper := map[string]string{"Authorization": "Bearer " + admSuper.Tokens.AccessToken}

	// Create an ops admin to verify super-admin-only RBAC on DB/Storage/Messaging edits
	var opsCreate domain.AdminCreateResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/admins", map[string]any{
		"name":              "测试运维",
		"email":             "ops-rbac@it-test.local",
		"role":              "ops",
		"force_twofa_setup": false,
	}, authSuper), 201, &opsCreate)
	opsTok := strings.Split(opsCreate.SetupURL, "token=")[1]
	var opsAuth domain.AdminAuthResponse
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/setup", map[string]any{
		"token":        opsTok,
		"new_password": "OpsPassword!2026",
	}, nil), 200, &opsAuth)
	authOps := map[string]string{"Authorization": "Bearer " + opsAuth.Tokens.AccessToken}

	// 1. Configurable registration rate limit policy
	var pol domain.AdminRegistrationPolicy
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/registration/policy", map[string]any{
		"rate_limit_enabled":       true,
		"rate_limit_window_hours":  12,
		"rate_limit_max_per_ip":    1,
		"rate_limit_max_per_email": 2,
	}, authSuper), 200, &pol)
	if !pol.RateLimitEnabled || pol.RateLimitWindowHours != 12 || pol.RateLimitMaxPerIP != 1 || pol.RateLimitMaxPerEmail != 2 {
		t.Fatalf("unexpected rate limit policy: %+v", pol)
	}
	regIP := map[string]string{"X-Forwarded-For": "10.99.1.1"}
	h.mustJSON(h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email: "rl1@it-test.local", Password: "secret123", FamilyCode: "sec_rl_fam1", FamilyName: "限流家1", AdminUsername: "妈妈",
		PrivacyConsent: true, Baby: domain.RegisterBabyInput{Nickname: "宝宝1", Birthday: "2026-06-01"},
	}, regIP), 201, nil)
	rlBlocked := h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email: "rl2@it-test.local", Password: "secret123", FamilyCode: "sec_rl_fam2", FamilyName: "限流家2", AdminUsername: "妈妈",
		PrivacyConsent: true, Baby: domain.RegisterBabyInput{Nickname: "宝宝2", Birthday: "2026-06-01"},
	}, regIP)
	if rlBlocked.Code != 429 {
		t.Fatalf("expected 429 when max_per_ip=1 exceeded, got %d %s", rlBlocked.Code, rlBlocked.Body.String())
	}
	// Disable rate limit -> 2nd registration from same IP succeeds
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/registration/policy", map[string]any{
		"rate_limit_enabled": false,
	}, authSuper), 200, nil)
	h.mustJSON(h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email: "rl2@it-test.local", Password: "secret123", FamilyCode: "sec_rl_fam2", FamilyName: "限流家2", AdminUsername: "妈妈",
		PrivacyConsent: true, Baby: domain.RegisterBabyInput{Nickname: "宝宝2", Birthday: "2026-06-01"},
	}, regIP), 201, nil)

	// 2. Custom expiry & max_uses & extend for registration invites
	var inv domain.RegistrationInviteItem
	h.mustJSON(h.doReq("POST", "/api/v1/admin/registration/invites", map[string]any{
		"expiry_hours": 48,
		"max_uses":     50,
		"note":         "IT-自定义次数和有效期",
	}, authSuper), 201, &inv)
	if inv.MaxUses != 50 || inv.RemainingUses != 50 {
		t.Fatalf("expected max_uses=50, got %+v", inv)
	}
	var invExt domain.RegistrationInviteItem
	h.mustJSON(h.doReq("POST", "/api/v1/admin/registration/invites/"+inv.ID+"/extend", map[string]any{
		"extend_hours": 36,
	}, authSuper), 200, &invExt)
	if !invExt.ExpiresAt.After(inv.ExpiresAt.Add(35 * time.Hour)) {
		t.Fatalf("expected custom extend_hours=36 to extend expires_at, before=%s after=%s", inv.ExpiresAt, invExt.ExpiresAt)
	}

	// 3. Console Email (SMTP) & SMS channel configuration + real delivery + no secret echo
	smtpSrv := startMockSMTPServer(t)
	smtpHost, smtpPortStr, _ := net.SplitHostPort(smtpSrv.addr)
	var smtpPort int
	_, _ = fmt.Sscanf(smtpPortStr, "%d", &smtpPort)

	var smsPayloads []string
	smsMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body bytes.Buffer
		_, _ = body.ReadFrom(r.Body)
		smsPayloads = append(smsPayloads, body.String())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer smsMock.Close()

	// Ops cannot modify messaging config
	if rec := h.doReq("PATCH", "/api/v1/admin/messaging", map[string]any{
		"reason": "IT-运维越权测试", "admin_password": "OpsPassword!2026", "ack": true,
		"smtp": map[string]any{"host": smtpHost, "port": smtpPort, "encryption": "none", "sender_email": "no-reply@dearbaby.app", "sender_name": "亲亲宝贝"},
	}, authOps); rec.Code != 403 {
		t.Fatalf("expected 403 when ops patches messaging config, got %d", rec.Code)
	}

	var msgResp domain.AdminMessagingResponse
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/messaging", map[string]any{
		"reason":         "IT-控制台配置邮件和短信通道",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"smtp": map[string]any{
			"host":         smtpHost,
			"port":         smtpPort,
			"encryption":   "none",
			"sender_email": "no-reply@dearbaby.app",
			"sender_name":  "亲亲宝贝测试",
			"username":     "mailer",
			"new_password": "console-smtp-secret",
		},
		"sms": map[string]any{
			"provider":              "custom_http",
			"sign_name":             "亲亲宝贝",
			"template_code":         "SMS_CONSOLE_01",
			"endpoint":              smsMock.URL,
			"access_key_id":         "AKID_CONSOLE_123456",
			"new_access_key_secret": "console-sms-secret",
		},
	}, authSuper), 200, &msgResp)
	if !msgResp.SMTP.Configured || msgResp.SMTP.SecretSource != "console" {
		t.Fatalf("expected SMTP configured via console, got %+v", msgResp.SMTP)
	}
	if !msgResp.SMS.Configured || msgResp.SMS.SecretSource != "console" || msgResp.SMS.AccessKeyMasked != "AKID****3456" {
		t.Fatalf("expected SMS configured via console with masked key, got %+v", msgResp.SMS)
	}
	msgRawBytes, _ := json.Marshal(msgResp)
	if strings.Contains(string(msgRawBytes), "console-smtp-secret") || strings.Contains(string(msgRawBytes), "console-sms-secret") {
		t.Fatalf("messaging response leaked plaintext secret!")
	}
	// Test both email and sms test delivery + enable sms_verify_enabled
	h.mustJSON(h.doReq("POST", "/api/v1/admin/messaging/test", map[string]any{"channel": "email", "recipient": "test@it-test.local"}, authOps), 200, nil)
	h.mustJSON(h.doReq("POST", "/api/v1/admin/messaging/test", map[string]any{"channel": "sms", "recipient": "13800138000"}, authOps), 200, nil)
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/registration/policy", map[string]any{"email_verify_enabled": true, "sms_verify_enabled": true}, authSuper), 200, nil)
	if len(smsPayloads) != 1 || len(smtpSrv.messages) != 1 {
		t.Fatalf("expected 1 SMS and 1 SMTP message delivered via console config, got sms=%d smtp=%d", len(smsPayloads), len(smtpSrv.messages))
	}

	// 4. Storage & Database config with credentials + Super-Admin-only RBAC
	if rec := h.doReq("PATCH", "/api/v1/admin/database", map[string]any{
		"reason": "IT-运维越权测试", "admin_password": "OpsPassword!2026", "ack": true,
		"host": h.cfg.PostgresHost, "port": h.cfg.PostgresPort, "db_name": h.cfg.PostgresDB, "db_user": h.cfg.PostgresUser,
	}, authOps); rec.Code != 403 {
		t.Fatalf("expected 403 when ops patches database config, got %d", rec.Code)
	}
	if rec := h.doReq("PATCH", "/api/v1/admin/storage", map[string]any{
		"reason": "IT-运维越权测试", "admin_password": "OpsPassword!2026", "ack": true,
		"bucket": h.cfg.S3Bucket, "endpoint": h.cfg.S3Endpoint, "max_file_mb": 5,
	}, authOps); rec.Code != 403 {
		t.Fatalf("expected 403 when ops patches storage config, got %d", rec.Code)
	}

	var dbUpdated domain.AdminDatabaseResponse
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/database", map[string]any{
		"reason":         "IT-超管配置数据库密码和SSL",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"host":           h.cfg.PostgresHost,
		"port":           h.cfg.PostgresPort,
		"db_name":        h.cfg.PostgresDB,
		"db_user":        h.cfg.PostgresUser,
		"ssl_mode":       "disable",
		"pool_min":       4,
		"pool_max":       40,
		"new_password":   h.cfg.PostgresPassword,
	}, authSuper), 200, &dbUpdated)
	if !dbUpdated.Config.PasswordConfigured || dbUpdated.Config.SecretSource != "console" || !dbUpdated.Config.PendingRestart {
		t.Fatalf("expected DB console password configured and pending_restart=true, got %+v", dbUpdated.Config)
	}
	var dbTest domain.InfraTestResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/database/test", nil, authOps), 200, &dbTest)
	if !dbTest.OK {
		t.Fatalf("expected pending_restart DB test to succeed with encrypted console password, got %+v", dbTest)
	}

	var stUpdated domain.AdminStorageResponse
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/storage", map[string]any{
		"reason":          "IT-超管配置对象存储凭证",
		"admin_password":  h.cfg.BootstrapAdminPassword,
		"ack":             true,
		"vendor":          "s3_minio",
		"bucket":          h.cfg.S3Bucket,
		"endpoint":        h.cfg.S3Endpoint,
		"public_endpoint": h.cfg.S3PublicEndpoint,
		"region":          h.cfg.S3Region,
		"use_path_style":  h.cfg.S3UsePathStyle,
		"max_file_mb":     8,
		"access_key":      h.cfg.S3AccessKey,
		"new_secret_key":  h.cfg.S3SecretKey,
	}, authSuper), 200, &stUpdated)
	if !stUpdated.Config.SecretConfigured || stUpdated.Config.SecretSource != "console" || !stUpdated.Config.AccessKeyConfigured {
		t.Fatalf("expected storage console credentials configured, got %+v", stUpdated.Config)
	}
	if err := adminSvc.ApplyPersistedStorageConfig(ctx); err != nil {
		t.Fatalf("ApplyPersistedStorageConfig failed: %v", err)
	}

	// 5. Redis monitoring & safe key management
	var rdStatus domain.AdminRedisResponse
	h.mustJSON(h.doReq("GET", "/api/v1/admin/redis", nil, authOps), 200, &rdStatus)
	if rdStatus.Status != "healthy" || rdStatus.Info.Version == "" || len(rdStatus.PrefixStats) == 0 {
		t.Fatalf("unexpected Redis status: %+v", rdStatus)
	}
	var rdTest domain.InfraTestResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/redis/test", nil, authOps), 200, &rdTest)
	if !rdTest.OK {
		t.Fatalf("Redis test failed: %+v", rdTest)
	}
	_ = h.rdb.Client.Set(ctx, "rl:it:probe", "secret-val-never-returned", time.Minute).Err()
	var rdKeys domain.AdminRedisKeysResponse
	h.mustJSON(h.doReq("GET", "/api/v1/admin/redis/keys?prefix=rl:&q=it:probe", nil, authOps), 200, &rdKeys)
	if len(rdKeys.Items) != 1 || rdKeys.Items[0].Key != "rl:it:probe" || !rdKeys.Items[0].Deletable {
		t.Fatalf("expected rl:it:probe in redis keys list, got %+v", rdKeys)
	}
	keysRaw, _ := json.Marshal(rdKeys)
	if strings.Contains(string(keysRaw), "secret-val-never-returned") {
		t.Fatalf("Redis key value leaked in /admin/redis/keys!")
	}
	// Protected auth key deletion must be rejected with 403
	protDel := h.doReq("POST", "/api/v1/admin/redis/keys/delete", map[string]any{
		"reason":         "IT-尝试删除受保护键",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"keys":           []string{"auth:admin_ver:" + admSuper.Admin.ID},
	}, authSuper)
	if protDel.Code != 403 {
		t.Fatalf("expected 403 deleting protected auth key, got %d %s", protDel.Code, protDel.Body.String())
	}
	// Safe key deletion succeeds
	h.mustJSON(h.doReq("POST", "/api/v1/admin/redis/keys/delete", map[string]any{
		"reason":         "IT-清理测试限流键",
		"admin_password": "OpsPassword!2026",
		"ack":            true,
		"keys":           []string{"rl:it:probe"},
	}, authOps), 200, nil)

	// Invalid redis prefix must fail 400; prefix=auth: must also return admin:setup:* (marked non-deletable)
	if badPrefix := h.doReq("GET", "/api/v1/admin/redis/keys?prefix=invalid:", nil, authOps); badPrefix.Code != 400 {
		t.Fatalf("expected 400 for invalid redis prefix, got %d %s", badPrefix.Code, badPrefix.Body.String())
	}
	_ = h.rdb.Client.Set(ctx, "admin:setup:itprobe", "setup-secret-val", time.Minute).Err()
	defer func() { _ = h.rdb.Client.Del(ctx, "admin:setup:itprobe").Err() }()
	var authPrefixKeys domain.AdminRedisKeysResponse
	h.mustJSON(h.doReq("GET", "/api/v1/admin/redis/keys?prefix=auth:&q=itprobe", nil, authOps), 200, &authPrefixKeys)
	if len(authPrefixKeys.Items) != 1 || authPrefixKeys.Items[0].Key != "admin:setup:itprobe" || authPrefixKeys.Items[0].Deletable {
		t.Fatalf("expected admin:setup:itprobe with deletable=false under prefix=auth:, got %+v", authPrefixKeys)
	}

	// Verify DB special-char password escaping in TestDatabase DSN and restore original password
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/database", map[string]any{
		"reason":         "IT-测试特殊字符数据库密码",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"host":           h.cfg.PostgresHost,
		"port":           h.cfg.PostgresPort,
		"db_name":        h.cfg.PostgresDB,
		"db_user":        h.cfg.PostgresUser,
		"ssl_mode":       "disable",
		"pool_min":       4,
		"pool_max":       40,
		"new_password":   "P@ss:w0rd/#?%!",
	}, authSuper), 200, nil)
	var specialPwdTest domain.InfraTestResult
	h.mustJSON(h.doReq("POST", "/api/v1/admin/database/test", nil, authOps), 200, &specialPwdTest)
	if specialPwdTest.OK {
		t.Fatalf("expected wrong special-char password to fail auth")
	}
	if strings.Contains(specialPwdTest.Message, "invalid port") || strings.Contains(specialPwdTest.Message, "parse ") {
		t.Fatalf("expected valid URL-encoded DSN (auth failure, not parse error), got %q", specialPwdTest.Message)
	}
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/database", map[string]any{
		"reason":         "IT-恢复正确数据库密码",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"host":           h.cfg.PostgresHost,
		"port":           h.cfg.PostgresPort,
		"db_name":        h.cfg.PostgresDB,
		"db_user":        h.cfg.PostgresUser,
		"ssl_mode":       "disable",
		"pool_min":       4,
		"pool_max":       40,
		"new_password":   h.cfg.PostgresPassword,
	}, authSuper), 200, nil)

	// Verify invalid storage endpoint fails 400 before mutating DB, and invalid SMS endpoint fails 400
	if badSt := h.doReq("PATCH", "/api/v1/admin/storage", map[string]any{
		"reason":         "IT-错误存储端点校验",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"bucket":         h.cfg.S3Bucket,
		"endpoint":       "ftp://bad-storage.invalid",
		"max_file_mb":    8,
	}, authSuper); badSt.Code != 400 {
		t.Fatalf("expected 400 for invalid storage endpoint, got %d %s", badSt.Code, badSt.Body.String())
	}
	var stAfterBad domain.AdminStorageResponse
	h.mustJSON(h.doReq("GET", "/api/v1/admin/storage", nil, authOps), 200, &stAfterBad)
	if stAfterBad.Config.Endpoint != h.cfg.S3Endpoint {
		t.Fatalf("expected failed UpdateStorage not to mutate stored endpoint %q, got %q", h.cfg.S3Endpoint, stAfterBad.Config.Endpoint)
	}
	if badSMS := h.doReq("PATCH", "/api/v1/admin/messaging", map[string]any{
		"reason":         "IT-错误短信端点校验",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"sms": map[string]any{
			"provider":      "custom_http",
			"sign_name":     "亲亲宝贝",
			"template_code": "SMS_CONSOLE_01",
			"endpoint":      "ftp://bad-sms.invalid",
		},
	}, authSuper); badSMS.Code != 400 {
		t.Fatalf("expected 400 for invalid SMS endpoint, got %d %s", badSMS.Code, badSMS.Body.String())
	}

	// Verify bounce_email can be set and then cleared with empty string
	var msgWithBounce domain.AdminMessagingResponse
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/messaging", map[string]any{
		"reason":         "IT-设置并清空退信邮箱",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"smtp": map[string]any{
			"host":         smtpHost,
			"port":         smtpPort,
			"encryption":   "none",
			"sender_email": "no-reply@dearbaby.app",
			"sender_name":  "亲亲宝贝测试",
			"bounce_email": "bounce@dearbaby.app",
		},
	}, authSuper), 200, &msgWithBounce)
	if msgWithBounce.SMTP.BounceEmail != "bounce@dearbaby.app" {
		t.Fatalf("expected bounce_email set, got %q", msgWithBounce.SMTP.BounceEmail)
	}
	var msgCleared domain.AdminMessagingResponse
	h.mustJSON(h.doReq("PATCH", "/api/v1/admin/messaging", map[string]any{
		"reason":         "IT-清空退信邮箱",
		"admin_password": h.cfg.BootstrapAdminPassword,
		"ack":            true,
		"smtp": map[string]any{
			"host":         smtpHost,
			"port":         smtpPort,
			"encryption":   "none",
			"sender_email": "no-reply@dearbaby.app",
			"sender_name":  "亲亲宝贝测试",
			"bounce_email": "",
		},
	}, authSuper), 200, &msgCleared)
	if msgCleared.SMTP.BounceEmail != "" {
		t.Fatalf("expected bounce_email cleared to empty string, got %q", msgCleared.SMTP.BounceEmail)
	}

	// 6. 2FA initialization returns QR Data URL + otpauth_url + secret
	var init2fa struct {
		Secret     string `json:"secret"`
		OtpauthURL string `json:"otpauth_url"`
		QRDataURL  string `json:"qr_data_url"`
	}
	h.mustJSON(h.doReq("POST", "/api/v1/admin/auth/2fa", nil, authSuper), 201, &init2fa)
	if init2fa.Secret == "" || !strings.HasPrefix(init2fa.OtpauthURL, "otpauth://totp/") || !strings.HasPrefix(init2fa.QRDataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected 2FA init payload: %+v", init2fa)
	}

	// Verify admin SSR UI contains new Redis view & 2FA QR toggle
	htmlBytes, _ := os.ReadFile("../internal/web/templates/admin.html")
	jsBytes, _ := os.ReadFile("../internal/web/static/admin.js")
	if !strings.Contains(string(htmlBytes), `data-view="redis"`) || !strings.Contains(string(jsBytes), "qr_data_url") || !strings.Contains(string(jsBytes), "toggle2FAModeLink") {
		t.Fatalf("admin SSR assets missing Redis view or 2FA QR/URL switch")
	}
}

func TestClientServerAlignmentFixes(t *testing.T) {
	h, _ := setupCustomHarness(t, nil)
	ctx := context.Background()

	// 1. Public PNG captcha endpoint returns PNG data URL & enforces Redis entry
	var capResp struct {
		CaptchaID    string `json:"captcha_id"`
		ImageDataURL string `json:"image_data_url"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/public/auth/captcha", nil, nil), 200, &capResp)
	if capResp.CaptchaID == "" || !strings.HasPrefix(capResp.ImageDataURL, "data:image/png;base64,") {
		t.Fatalf("unexpected public captcha response: %+v", capResp)
	}
	code, err := h.rdb.Client.Get(ctx, "captcha:"+capResp.CaptchaID).Result()
	if err != nil || len(code) != 4 {
		t.Fatalf("expected stored captcha code in redis, got %q err=%v", code, err)
	}

	// 2. Register family & verify 5 failed logins require captcha, then correct captcha succeeds
	var reg domain.AuthSessionResponse
	email := fmt.Sprintf("align_%d@example.com", time.Now().UnixNano())
	fc := fmt.Sprintf("align_%d", time.Now().UnixNano()%100000000)
	h.mustJSON(h.doReq("POST", "/api/v1/auth/register-family", domain.RegisterFamilyRequest{
		Email:          email,
		Password:       "Pass1234",
		FamilyCode:     fc,
		FamilyName:     "对齐测试家",
		AdminUsername:  "妈妈",
		PrivacyConsent: true,
		Baby: domain.RegisterBabyInput{
			Nickname: "小核桃",
			Gender:   "girl",
			Birthday: "2026-01-15",
		},
	}, nil), 201, &reg)
	authHdr := map[string]string{"Authorization": "Bearer " + reg.Tokens.AccessToken}
	babyID := reg.Babies[0].ID

	for i := 0; i < 5; i++ {
		bad := h.doReq("POST", "/api/v1/auth/login/family", map[string]any{
			"username": email,
			"password": "WrongPassword!",
		}, nil)
		if bad.Code != 401 && bad.Code != 400 {
			t.Fatalf("attempt %d unexpected status %d: %s", i+1, bad.Code, bad.Body.String())
		}
	}
	needCap := h.doReq("POST", "/api/v1/auth/login/family", map[string]any{
		"username": email,
		"password": "Pass1234",
	}, nil)
	if needCap.Code != 401 || !strings.Contains(needCap.Body.String(), "CAPTCHA_REQUIRED") {
		t.Fatalf("expected 401 CAPTCHA_REQUIRED after 5 failures, got %d %s", needCap.Code, needCap.Body.String())
	}
	var capAfter domain.AuthSessionResponse
	h.mustJSON(h.doReq("POST", "/api/v1/auth/login/family", map[string]any{
		"username":     email,
		"password":     "Pass1234",
		"captcha_id":   capResp.CaptchaID,
		"captcha_code": code,
	}, nil), 200, &capAfter)
	if capAfter.Tokens.AccessToken == "" {
		t.Fatalf("expected login success with valid captcha")
	}

	// 3. Baby birth_weight_kg / birth_length_cm can be set then cleared explicitly with JSON null
	var setBaby domain.BabyProfile
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyID, map[string]any{
		"birth_weight_kg": 3.4,
		"birth_length_cm": 50.5,
	}, authHdr), 200, &setBaby)
	var updatedBaby domain.BabyProfile
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyID, map[string]any{
		"birth_weight_kg": nil,
		"birth_length_cm": nil,
	}, authHdr), 200, &updatedBaby)
	if updatedBaby.BirthWeightKg != nil || updatedBaby.BirthLengthCm != nil {
		t.Fatalf("expected birth weight/length cleared to nil, got weight=%v length=%v", updatedBaby.BirthWeightKg, updatedBaby.BirthLengthCm)
	}

	// 4. Care record note can be cleared with empty string ""
	recID := uuid.NewString()
	var rec domain.CareRecord
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/care-records", map[string]any{
		"id":             recID,
		"category":       "feeding",
		"sub_type":       "formula",
		"start_time":     time.Now().UTC().Format(time.RFC3339),
		"detail_payload": map[string]any{"amount_ml": 120},
		"note":           "喝完拍嗝",
	}, authHdr), 201, &rec)
	var recCleared domain.CareRecord
	h.mustJSON(h.doReq("PATCH", "/api/v1/babies/"+babyID+"/care-records/"+recID, map[string]any{
		"note": "",
	}, authHdr), 200, &recCleared)
	if recCleared.Note != nil && *recCleared.Note != "" {
		t.Fatalf("expected care note cleared, got %q", *recCleared.Note)
	}

	// 5. Custom vaccine persists and returns special_reminder
	var vac domain.VaccineRecord
	h.mustJSON(h.doReq("POST", "/api/v1/babies/"+babyID+"/vaccines", map[string]any{
		"client_ref":       uuid.NewString(),
		"vaccine_name":     "自定义流感针",
		"dose_number":      1,
		"total_doses":      2,
		"scheduled_date":   "2026-07-15",
		"special_reminder": "接种后留观30分钟",
	}, authHdr), 201, &vac)
	if vac.SpecialReminder == nil || *vac.SpecialReminder != "接种后留观30分钟" {
		t.Fatalf("expected special_reminder preserved on POST, got %v", vac.SpecialReminder)
	}
	var vacList struct {
		Items []domain.VaccineRecord `json:"items"`
	}
	h.mustJSON(h.doReq("GET", "/api/v1/babies/"+babyID+"/vaccines", nil, authHdr), 200, &vacList)
	found := false
	for _, it := range vacList.Items {
		if it.ID == vac.ID {
			found = true
			if it.SpecialReminder == nil || *it.SpecialReminder != "接种后留观30分钟" {
				t.Fatalf("expected special_reminder on GET, got %v", it.SpecialReminder)
			}
		}
	}
	if !found {
		t.Fatalf("custom vaccine %s not found in list", vac.ID)
	}
}
