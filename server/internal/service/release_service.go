package service

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/google/uuid"
)

const MaxAppReleaseBytes int64 = 300 << 20

var appVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// SensitiveVerifier is implemented by AdminService.
type SensitiveVerifier interface {
	VerifySensitiveAction(context.Context, domain.AdminPrincipal, domain.SensitiveActionGuard) error
}

type ReleaseService struct {
	repo    *repo.AppReleaseRepo
	storage repo.ObjectStore
	guard   SensitiveVerifier
	dataDir string
}

func NewReleaseService(r *repo.AppReleaseRepo, storage repo.ObjectStore, dataDir string) *ReleaseService {
	return &ReleaseService{repo: r, storage: storage, dataDir: dataDir}
}

// SetSensitiveGuard wires the admin service after construction so the cron
// scheduler can start before the admin service exists.
func (s *ReleaseService) SetSensitiveGuard(g SensitiveVerifier) { s.guard = g }

func (s *ReleaseService) Storage() repo.ObjectStore { return s.storage }

type AndroidReleaseInput struct {
	Version      string
	BuildNumber  int64
	ReleaseNotes string
	FileName     string
	SizeBytes    int64
}

type IOSReleaseInput struct {
	Version      string
	BuildNumber  int64
	ReleaseNotes string
	ExternalURL  string
}

func (s *ReleaseService) Policy(ctx context.Context) (domain.AppUpdatePolicy, error) {
	if s.repo == nil {
		return domain.DefaultAppUpdatePolicy(), nil
	}
	return s.repo.GetPolicy(ctx)
}

func (s *ReleaseService) List(ctx context.Context, platform string) (domain.AppReleaseListResponse, error) {
	items, err := s.repo.List(ctx, platform)
	if err != nil {
		return domain.AppReleaseListResponse{}, err
	}
	pol, err := s.repo.GetPolicy(ctx)
	if err != nil {
		return domain.AppReleaseListResponse{}, err
	}
	return domain.AppReleaseListResponse{Items: items, Policy: pol}, nil
}

func (s *ReleaseService) Status(ctx context.Context, platform, currentVersion string, currentBuild int64) (domain.AppReleaseStatus, error) {
	if !isValidPlatform(platform) {
		return domain.AppReleaseStatus{}, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidPlatform, "platform 必须是 android 或 ios")
	}
	pol, err := s.repo.GetPolicy(ctx)
	if err != nil {
		return domain.AppReleaseStatus{}, err
	}
	status := domain.AppReleaseStatus{
		Platform:            platform,
		Channel:             domain.AppReleaseChannelStable,
		MinSupportedVersion: pol.MinSupportedVersion,
	}
	if currentVersion != "" && domain.CompareSemver(currentVersion, pol.MinSupportedVersion) < 0 {
		status.Mandatory = true
	}
	if platform == domain.AppReleasePlatformAndroid && !pol.DownloadEnabled {
		return status, nil
	}
	rel, ok, err := s.repo.Current(ctx, platform, domain.AppReleaseChannelStable)
	if err != nil {
		return domain.AppReleaseStatus{}, err
	}
	if !ok {
		return status, nil
	}
	info := &domain.AppReleaseInfo{
		ID:           rel.ID,
		Version:      rel.Version,
		BuildNumber:  rel.BuildNumber,
		SizeBytes:    rel.SizeBytes,
		SHA256:       rel.SHA256,
		ReleaseNotes: rel.ReleaseNotes,
	}
	if rel.PublishedAt != nil {
		info.PublishedAt = rel.PublishedAt.UTC().Format(time.RFC3339)
	}
	if rel.Platform == domain.AppReleasePlatformAndroid {
		info.DownloadURL = "/api/v1/public/app-releases/" + rel.ID + "/download"
	} else {
		info.ExternalURL = rel.ExternalURL
	}
	status.Latest = info
	if platform == domain.AppReleasePlatformAndroid {
		status.UpdateAvailable = domain.CompareReleaseUpdate(rel.Version, rel.BuildNumber, currentVersion, currentBuild) > 0
	} else {
		status.UpdateAvailable = domain.CompareSemver(rel.Version, currentVersion) > 0
	}
	return status, nil
}

func (s *ReleaseService) CreateAndroid(ctx context.Context, p domain.AdminPrincipal, in AndroidReleaseInput, src io.Reader, clientIP string) (domain.AppRelease, error) {
	if err := requireWriteRole(p); err != nil {
		return domain.AppRelease{}, err
	}
	if s.storage == nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "对象存储不可用")
	}
	if err := validateReleaseMeta(in.Version, in.BuildNumber, in.ReleaseNotes); err != nil {
		return domain.AppRelease{}, err
	}
	if in.SizeBytes <= 0 {
		return domain.AppRelease{}, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "安装包大小必须大于 0")
	}
	if in.SizeBytes > MaxAppReleaseBytes {
		return domain.AppRelease{}, domain.NewAppError(413, domain.ErrCodeAppReleasePayloadTooLarge, "安装包超过 300MB")
	}
	exists, err := s.repo.VersionExists(ctx, domain.AppReleasePlatformAndroid, domain.AppReleaseChannelStable, strings.TrimSpace(in.Version), in.BuildNumber)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if exists {
		return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
	}

	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "无法创建临时目录")
	}
	tmp, err := os.CreateTemp(tmpDir, "app-release-*.apk")
	if err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "无法创建临时文件")
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(src, MaxAppReleaseBytes+1))
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "保存安装包失败")
	}
	if written > MaxAppReleaseBytes {
		return domain.AppRelease{}, domain.NewAppError(413, domain.ErrCodeAppReleasePayloadTooLarge, "安装包超过 300MB")
	}
	if written != in.SizeBytes {
		return domain.AppRelease{}, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "安装包大小与声明不一致")
	}
	if err := validateAPK(tmpPath); err != nil {
		return domain.AppRelease{}, err
	}

	id := uuid.NewString()
	version := strings.TrimSpace(in.Version)
	objectKey := fmt.Sprintf("app-releases/android/%s+%d/%s.apk", version, in.BuildNumber, id)
	fh, err := os.Open(tmpPath)
	if err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "无法读取安装包")
	}
	defer fh.Close()
	if err := s.storage.PutObjectStream(ctx, objectKey, "application/vnd.android.package-archive", fh, written); err != nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "安装包写入存储失败")
	}

	adminID := p.AdminID
	rel := domain.AppRelease{
		ID: id, Platform: domain.AppReleasePlatformAndroid, Channel: domain.AppReleaseChannelStable,
		Version: version, BuildNumber: in.BuildNumber, ReleaseNotes: strings.TrimSpace(in.ReleaseNotes),
		FileName: sanitizeFileName(in.FileName), SizeBytes: written,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), StorageObjectID: objectKey, CreatedBy: &adminID,
	}
	if err := s.repo.Create(ctx, &rel); err != nil {
		_ = s.storage.RemoveObject(ctx, s.storage.Bucket(), objectKey)
		if isUniqueViolation(err) {
			return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
		}
		return domain.AppRelease{}, err
	}
	s.audit(ctx, p, "upload", rel.ID, nil, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber, "sha256": rel.SHA256,
	})
	return rel, nil
}

func (s *ReleaseService) CreateIOS(ctx context.Context, p domain.AdminPrincipal, in IOSReleaseInput, clientIP string) (domain.AppRelease, error) {
	if err := requireWriteRole(p); err != nil {
		return domain.AppRelease{}, err
	}
	if err := validateReleaseMeta(in.Version, in.BuildNumber, in.ReleaseNotes); err != nil {
		return domain.AppRelease{}, err
	}
	storeURL := strings.TrimSpace(in.ExternalURL)
	if len(storeURL) > 500 || !isHTTPSURL(storeURL) {
		return domain.AppRelease{}, domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "iOS 商店链接必须是 https 且不超过 500 字符")
	}
	version := strings.TrimSpace(in.Version)
	exists, err := s.repo.VersionExists(ctx, domain.AppReleasePlatformIOS, domain.AppReleaseChannelStable, version, in.BuildNumber)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if exists {
		return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
	}
	adminID := p.AdminID
	rel := domain.AppRelease{
		ID: uuid.NewString(), Platform: domain.AppReleasePlatformIOS, Channel: domain.AppReleaseChannelStable,
		Version: version, BuildNumber: in.BuildNumber, ReleaseNotes: strings.TrimSpace(in.ReleaseNotes),
		ExternalURL: storeURL, CreatedBy: &adminID,
	}
	if err := s.repo.Create(ctx, &rel); err != nil {
		if isUniqueViolation(err) {
			return domain.AppRelease{}, domain.ErrConflict(domain.ErrCodeAppReleaseVersionExists, "该版本已存在")
		}
		return domain.AppRelease{}, err
	}
	s.audit(ctx, p, "upload", rel.ID, nil, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber,
	})
	return rel, nil
}

func (s *ReleaseService) Publish(ctx context.Context, p domain.AdminPrincipal, id string, guard domain.SensitiveActionGuard, clientIP string) (domain.AppRelease, error) {
	id, err := parseReleaseID(id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if err := requireWriteRole(p); err != nil {
		return domain.AppRelease{}, err
	}
	if err := s.verifyGuard(ctx, p, guard); err != nil {
		return domain.AppRelease{}, err
	}
	rel, err := s.repo.ByID(ctx, id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	action := "publish"
	if cur, ok, curErr := s.repo.Current(ctx, rel.Platform, rel.Channel); curErr == nil && ok && cur.ID != rel.ID &&
		domain.CompareReleaseUpdate(rel.Version, rel.BuildNumber, cur.Version, cur.BuildNumber) < 0 {
		action = "rollback"
	}
	if err := s.repo.Publish(ctx, id); err != nil {
		return domain.AppRelease{}, err
	}
	reason := guard.Reason
	s.audit(ctx, p, action, id, &reason, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber, "sha256": rel.SHA256,
	})
	updated, err := s.repo.ByID(ctx, id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	_ = s.prune(ctx, rel.Platform)
	return updated, nil
}

func (s *ReleaseService) SavePolicy(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, pol domain.AppUpdatePolicy, clientIP string) error {
	if err := requireWriteRole(p); err != nil {
		return err
	}
	if err := s.verifyGuard(ctx, p, guard); err != nil {
		return err
	}
	pol.MinSupportedVersion = strings.TrimSpace(pol.MinSupportedVersion)
	if !appVersionPattern.MatchString(pol.MinSupportedVersion) {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "最低兼容版本必须是 x.y.z")
	}
	pol.IOSStoreURL = strings.TrimSpace(pol.IOSStoreURL)
	if pol.IOSStoreURL != "" {
		if len(pol.IOSStoreURL) > 500 {
			return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "iOS 商店链接不能超过 500 字符")
		}
		if !isHTTPSURL(pol.IOSStoreURL) {
			return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "iOS 商店链接必须是 https")
		}
	}
	if pol.Retention < 1 || pol.Retention > 20 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "保留数量需在 1–20 之间")
	}
	if err := s.repo.SavePolicy(ctx, pol, p.AdminID); err != nil {
		return err
	}
	reason := guard.Reason
	s.audit(ctx, p, "policy_update", domain.SettingAppUpdatePolicy, &reason, clientIP, map[string]any{
		"min_supported_version": pol.MinSupportedVersion,
		"download_enabled":      pol.DownloadEnabled,
		"retention":             pol.Retention,
	})
	return nil
}

func (s *ReleaseService) Delete(ctx context.Context, p domain.AdminPrincipal, id string, guard domain.SensitiveActionGuard, clientIP string) error {
	id, err := parseReleaseID(id)
	if err != nil {
		return err
	}
	if err := requireWriteRole(p); err != nil {
		return err
	}
	if err := s.verifyGuard(ctx, p, guard); err != nil {
		return err
	}
	rel, err := s.repo.ByID(ctx, id)
	if err != nil {
		return err
	}
	if rel.IsCurrent {
		return domain.ErrConflict(domain.ErrCodeAppReleaseIsCurrent, "当前版本不可删除，请先发布其他版本")
	}
	if err := s.repo.SoftDelete(ctx, id); err != nil {
		return err
	}
	if rel.StorageObjectID != "" && s.storage != nil {
		_ = s.storage.RemoveObject(ctx, s.storage.Bucket(), rel.StorageObjectID)
	}
	reason := guard.Reason
	s.audit(ctx, p, "delete", id, &reason, clientIP, map[string]any{
		"platform": rel.Platform, "version": rel.Version, "build_number": rel.BuildNumber, "sha256": rel.SHA256,
	})
	return nil
}

func (s *ReleaseService) Content(ctx context.Context, id string) (domain.AppRelease, error) {
	id, err := parseReleaseID(id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if s.storage == nil {
		return domain.AppRelease{}, domain.NewAppError(503, domain.ErrCodeAppReleaseStorage, "对象存储不可用")
	}
	rel, err := s.repo.ByID(ctx, id)
	if err != nil {
		return domain.AppRelease{}, err
	}
	if rel.Platform != domain.AppReleasePlatformAndroid || rel.StorageObjectID == "" {
		return domain.AppRelease{}, domain.NewAppError(404, domain.ErrCodeAppReleaseFileNotFound, "该发布没有可下载的安装包")
	}
	return rel, nil
}

func (s *ReleaseService) PruneAll(ctx context.Context) {
	for _, platform := range []string{domain.AppReleasePlatformAndroid, domain.AppReleasePlatformIOS} {
		_ = s.prune(ctx, platform)
	}
}

func (s *ReleaseService) prune(ctx context.Context, platform string) error {
	pol, err := s.repo.GetPolicy(ctx)
	if err != nil {
		return err
	}
	items, err := s.repo.ListPrunable(ctx, platform, pol.Retention-1)
	if err != nil {
		return err
	}
	for _, rel := range items {
		if err := s.repo.SoftDelete(ctx, rel.ID); err != nil {
			continue
		}
		if rel.StorageObjectID != "" && s.storage != nil {
			_ = s.storage.RemoveObject(ctx, s.storage.Bucket(), rel.StorageObjectID)
		}
	}
	return nil
}

func (s *ReleaseService) verifyGuard(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard) error {
	if s.guard == nil {
		return domain.ErrInternal("敏感操作校验未初始化")
	}
	return s.guard.VerifySensitiveAction(ctx, p, guard)
}

func (s *ReleaseService) audit(ctx context.Context, p domain.AdminPrincipal, action, targetID string, reason *string, clientIP string, meta map[string]any) {
	_ = repo.InsertAuditLog(ctx, s.repo.PG().Pool, repo.AuditEntry{
		ActorType: "admin", ActorID: &p.AdminID, ActorLabel: p.Name,
		Module: domain.AuditModuleConfig, TargetType: "app_release", TargetID: targetID,
		TargetLabel: targetID, Action: "app_release." + action, RiskLevel: domain.RiskHigh,
		Reason: reason, Metadata: meta, IPAddress: clientIP,
	})
}

func validateReleaseMeta(version string, build int64, notes string) error {
	version = strings.TrimSpace(version)
	if len(version) > 32 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "版本号不能超过 32 字符")
	}
	if !appVersionPattern.MatchString(version) {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "版本号必须是 x.y.z")
	}
	if build < 1 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "build_number 必须大于 0")
	}
	if len([]rune(notes)) > 2000 {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidMeta, "更新说明不能超过 2000 字")
	}
	return nil
}

func validateAPK(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidAPK, "安装包不是有效的 APK")
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, "AndroidManifest.xml") {
			return nil
		}
	}
	return domain.NewAppError(400, domain.ErrCodeAppReleaseInvalidAPK, "APK 缺少 AndroidManifest.xml")
}

func sanitizeFileName(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "dear-baby.apk"
	}
	return base
}

func isValidPlatform(platform string) bool {
	return platform == domain.AppReleasePlatformAndroid || platform == domain.AppReleasePlatformIOS
}

// parseReleaseID rejects malformed release IDs with the same 404 the repo
// returns for an unknown ID, keeping PostgreSQL and SQLite behavior identical
// and preventing invalid UUID syntax (SQLSTATE 22P02) from surfacing as 500.
func parseReleaseID(id string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return "", domain.NewAppError(404, domain.ErrCodeAppReleaseNotFound, "发布记录不存在")
	}
	return parsed.String(), nil
}

// isHTTPSURL reports whether raw parses as an absolute https URL with a host.
func isHTTPSURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "https" && u.Host != ""
}

func requireWriteRole(p domain.AdminPrincipal) error {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.ErrForbidden("仅平台超管或运维可维护 App 发布")
	}
	return nil
}

// isUniqueViolation keeps duplicate handling working on both dialects: pgx
// exposes SQLSTATE 23505 through repo.IsUniqueViolation, while SQLite reports
// UNIQUE constraint failures only in the error text. Other constraint failures
// (NOT NULL, CHECK, FOREIGN KEY) must not be mistaken for duplicates.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if _, ok := repo.IsUniqueViolation(err); ok {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "unique constraint failed")
}
