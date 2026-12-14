package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
)

type passGuard struct{}

func (passGuard) VerifySensitiveAction(context.Context, domain.AdminPrincipal, domain.SensitiveActionGuard) error {
	return nil
}

func testAPK(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("<manifest/>"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newReleaseTestHandler(t *testing.T) (*appReleaseHandler, *service.ReleaseService, *repo.Postgres) {
	t.Helper()
	dir := t.TempDir()
	db, err := repo.OpenSQLite(context.Background(), repo.SQLiteConfig{Path: filepath.Join(dir, "t.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	storage, err := repo.NewLocalStorage(context.Background(), filepath.Join(dir, "media"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.NewReleaseService(repo.NewAppReleaseRepo(db), storage, dir)
	svc.SetSensitiveGuard(passGuard{})
	return newAppReleaseHandler(svc, nil), svc, db
}

func adminForTest(t *testing.T, db *repo.Postgres) domain.AdminPrincipal {
	t.Helper()
	p := domain.AdminPrincipal{AdminID: "aaaaaaaa-1111-1111-1111-111111111111", Name: "测试管理员", Role: domain.AdminRolePlatformSuper}
	if _, err := db.Pool.Exec(context.Background(),
		`INSERT INTO admin_users (id, name, email, role, password_hash) VALUES ($1,$2,$3,$4,$5)`,
		p.AdminID, p.Name, "ota-handler@example.com", p.Role, "x"); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPublicAppReleaseStatusEmpty(t *testing.T) {
	h, _, _ := newReleaseTestHandler(t)
	req := httptest.NewRequest("GET", "/api/v1/public/app-releases/latest?platform=android&current_version=1.3.0&current_build=3", nil)
	rec := httptest.NewRecorder()
	h.getLatest(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var status domain.AppReleaseStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Latest != nil || status.UpdateAvailable {
		t.Fatalf("expected no release: %+v", status)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("manifest must not be cached: %q", rec.Header().Get("Cache-Control"))
	}
}

func TestPublicAppReleaseStatusAndRangeDownload(t *testing.T) {
	h, svc, db := newReleaseTestHandler(t)
	apk := testAPK(t)
	p := adminForTest(t, db)
	rel, err := svc.CreateAndroid(context.Background(), p, service.AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, FileName: "app.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(context.Background(), p, rel.ID,
		domain.SensitiveActionGuard{Reason: "发布", AdminPassword: "x", Ack: true}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("GET", "/api/v1/public/app-releases/latest?platform=android&current_version=1.3.0&current_build=3", nil)
	rec := httptest.NewRecorder()
	h.getLatest(rec, req)
	var status domain.AppReleaseStatus
	_ = json.Unmarshal(rec.Body.Bytes(), &status)
	if !status.UpdateAvailable || status.Latest == nil || status.Latest.SHA256 == "" {
		t.Fatalf("unexpected status: %s", rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/api/v1/public/app-releases/"+rel.ID+"/download", nil)
	req.SetPathValue("releaseId", rel.ID)
	req.Header.Set("Range", "bytes=0-3")
	rec = httptest.NewRecorder()
	h.download(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("range status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.Bytes(); !bytes.Equal(got, apk[:4]) {
		t.Fatalf("range body mismatch: %x", got)
	}
	if etag := rec.Header().Get("ETag"); etag != fmt.Sprintf("%q", "sha256:"+rel.SHA256) {
		t.Fatalf("etag = %q", etag)
	}
	if cr := rec.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes 0-3/%d", len(apk)) {
		t.Fatalf("content-range = %q", cr)
	}

	// Unsatisfiable range: 416 with the total size and the documented code.
	req = httptest.NewRequest("GET", "/api/v1/public/app-releases/"+rel.ID+"/download", nil)
	req.SetPathValue("releaseId", rel.ID)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-", len(apk)))
	rec = httptest.NewRecorder()
	h.download(rec, req)
	if rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("416 status = %d body=%s", rec.Code, rec.Body.String())
	}
	if cr := rec.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes */%d", len(apk)) {
		t.Fatalf("416 content-range = %q", cr)
	}
	var rangeErr domain.AppError
	if err := json.Unmarshal(rec.Body.Bytes(), &rangeErr); err != nil {
		t.Fatal(err)
	}
	if rangeErr.Code != domain.ErrCodeAppReleaseRange {
		t.Fatalf("416 code = %q", rangeErr.Code)
	}

	// Suffix range returns the trailing bytes.
	req = httptest.NewRequest("GET", "/api/v1/public/app-releases/"+rel.ID+"/download", nil)
	req.SetPathValue("releaseId", rel.ID)
	req.Header.Set("Range", "bytes=-4")
	rec = httptest.NewRecorder()
	h.download(rec, req)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("suffix status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.Bytes(); !bytes.Equal(got, apk[len(apk)-4:]) {
		t.Fatalf("suffix body mismatch: %x", got)
	}
	if cr := rec.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes %d-%d/%d", len(apk)-4, len(apk)-1, len(apk)) {
		t.Fatalf("suffix content-range = %q", cr)
	}

	// If-Range mismatch must fall back to the full 200 response.
	req = httptest.NewRequest("GET", "/api/v1/public/app-releases/"+rel.ID+"/download", nil)
	req.SetPathValue("releaseId", rel.ID)
	req.Header.Set("Range", "bytes=0-3")
	req.Header.Set("If-Range", `"sha256:deadbeef"`)
	rec = httptest.NewRecorder()
	h.download(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("if-range mismatch status = %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.Bytes(); !bytes.Equal(got, apk) {
		t.Fatalf("if-range mismatch must return full body: %x", got)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "" {
		t.Fatalf("if-range mismatch content-range = %q", cr)
	}
}

func TestParseSingleRange(t *testing.T) {
	const size = 100
	cases := []struct {
		name      string
		raw       string
		wantStart int64
		wantEnd   int64
		wantOK    bool
	}{
		{"closed", "bytes=0-3", 0, 3, true},
		{"suffix", "bytes=-4", 96, 99, true},
		{"open", "bytes=10-", 10, 99, true},
		{"clamped", "bytes=10-999999", 10, 99, true},
		{"reversed", "bytes=5-2", 0, 0, false},
		{"multi", "bytes=0-1,4-5", 0, 0, false},
		{"start_equals_size", "bytes=100-", 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, end, ok := parseSingleRange(tc.raw, size)
			if ok != tc.wantOK || start != tc.wantStart || end != tc.wantEnd {
				t.Fatalf("parseSingleRange(%q, %d) = (%d, %d, %v), want (%d, %d, %v)",
					tc.raw, size, start, end, ok, tc.wantStart, tc.wantEnd, tc.wantOK)
			}
		})
	}
}

func TestPublicAppReleaseDownloadMissingDoesNotLeakStorageKey(t *testing.T) {
	h, svc, db := newReleaseTestHandler(t)
	apk := testAPK(t)
	p := adminForTest(t, db)
	rel, err := svc.CreateAndroid(context.Background(), p, service.AndroidReleaseInput{
		Version: "1.3.1", BuildNumber: 4, FileName: "app.apk", SizeBytes: int64(len(apk)),
	}, bytes.NewReader(apk), "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if rel.StorageObjectID == "" {
		t.Fatal("expected a stored object key on the created release")
	}
	// Leave the release unpublished so it is deletable, then remove it so the
	// download route answers 404 for both the deleted and a malformed ID.
	if err := svc.Delete(context.Background(), p, rel.ID,
		domain.SensitiveActionGuard{Reason: "清理", AdminPassword: "x", Ack: true}, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{rel.ID, "not-a-uuid"} {
		req := httptest.NewRequest("GET", "/api/v1/public/app-releases/"+id+"/download", nil)
		req.SetPathValue("releaseId", id)
		rec := httptest.NewRecorder()
		h.download(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("id %q status = %d body=%s", id, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), rel.StorageObjectID) {
			t.Fatalf("id %q 404 body leaked storage object key: %s", id, rec.Body.String())
		}
		var body domain.AppError
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body.Code != domain.ErrCodeAppReleaseNotFound {
			t.Fatalf("id %q code = %q", id, body.Code)
		}
	}
}

func TestPublicAppReleaseInvalidRangeAndMissing(t *testing.T) {
	h, _, _ := newReleaseTestHandler(t)
	req := httptest.NewRequest("GET", "/api/v1/public/app-releases/latest?platform=windows&current_version=1.0.0", nil)
	rec := httptest.NewRecorder()
	h.getLatest(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid platform status = %d", rec.Code)
	}
	var body domain.AppError
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Code != domain.ErrCodeAppReleaseInvalidPlatform {
		t.Fatalf("code = %q", body.Code)
	}

	req = httptest.NewRequest("GET", "/api/v1/public/app-releases/00000000-0000-0000-0000-000000000000/download", nil)
	req.SetPathValue("releaseId", "00000000-0000-0000-0000-000000000000")
	rec = httptest.NewRecorder()
	h.download(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing release status = %d body=%s", rec.Code, rec.Body.String())
	}
}
