package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type pgxRows = pgx.Rows

// --- V1.5 backup destination configuration ---------------------------------

// BackupDestinationConfig mirrors components.schemas.BackupDestinationConfig.
type BackupDestinationConfig struct {
	DestinationType          string     `json:"destination_type"`
	DBConfigPath             string     `json:"db_config_path"`
	MediaPath                string     `json:"media_path"`
	WebDAVURL                *string    `json:"webdav_url"`
	WebDAVUsername           *string    `json:"webdav_username"`
	WebDAVPasswordConfigured bool       `json:"webdav_password_configured"`
	WebDAVSkipTLS            bool       `json:"webdav_skip_tls"`
	DBConfigFinalURL         *string    `json:"db_config_final_url"`
	MediaFinalURL            *string    `json:"media_final_url"`
	SyncThumbnails           bool       `json:"sync_thumbnails"`
	ScheduleCron             *string    `json:"schedule_cron"`
	RetentionKeep            int        `json:"retention_keep"`
	Enabled                  bool       `json:"enabled"`
	DestinationReady         bool       `json:"destination_ready"`
	NotReadyReason           *string    `json:"not_ready_reason"`
	UpdatedAt                *time.Time `json:"updated_at"`
}

// UpdateBackupDestinationConfigRequest mirrors the update schema. Pointer
// fields distinguish "absent" from "explicitly cleared": clearing a required
// path is a validation error, never a silent fallback to the previous value.
type UpdateBackupDestinationConfigRequest struct {
	DestinationType *string `json:"destination_type"`
	DBConfigPath    *string `json:"db_config_path"`
	MediaPath       *string `json:"media_path"`
	WebDAVURL       *string `json:"webdav_url"`
	WebDAVUsername  *string `json:"webdav_username"`
	WebDAVPassword  *string `json:"webdav_password"`
	WebDAVSkipTLS   *bool   `json:"webdav_skip_tls"`
	SyncThumbnails  *bool   `json:"sync_thumbnails"`
	ScheduleCron    *string `json:"schedule_cron"`
	RetentionKeep   *int    `json:"retention_keep"`
	Enabled         *bool   `json:"enabled"`
	Reason          *string `json:"reason"`
	AdminPassword   *string `json:"admin_password"`
	Ack             *bool   `json:"ack"`
}

type backupConfigRow struct {
	DestinationType   string
	DBConfigPath      string
	MediaPath         string
	WebDAVURL         string
	WebDAVUsername    string
	WebDAVPasswordEnc string
	WebDAVSkipTLS     bool
	SyncThumbnails    bool
	ScheduleCron      string
	RetentionKeep     int
	Enabled           bool
	LastScheduleKey   string
	UpdatedAt         *time.Time
	hasRow            bool
}

func defaultBackupConfigRow() backupConfigRow {
	return backupConfigRow{
		DestinationType: domain.BackupDestinationLocalMount,
		RetentionKeep:   14,
	}
}

func (s *AdminService) loadBackupConfig(ctx context.Context) (backupConfigRow, error) {
	row := defaultBackupConfigRow()
	var destType, dbPath, mediaPath string
	var wdURL, wdUser, wdPassEnc, schedCron, lastSchedKey *string
	var skipTLS, syncThumbs, enabled bool
	var retention int
	var updatedAt *time.Time
	err := s.pg.Pool.QueryRow(ctx, `
		SELECT destination_type, db_config_path, media_path,
		       webdav_url, webdav_username, webdav_password_enc, webdav_skip_tls,
		       sync_thumbnails, schedule_cron, retention_keep, enabled,
		       last_schedule_key, updated_at
		FROM backup_configs WHERE id = 1
	`).Scan(&destType, &dbPath, &mediaPath, &wdURL, &wdUser, &wdPassEnc,
		&skipTLS, &syncThumbs, &schedCron, &retention, &enabled, &lastSchedKey, &updatedAt)
	if err != nil {
		return row, nil // no row yet: defaults stand (pgx.ErrNoRows / sqlite equivalent)
	}
	row.DestinationType = destType
	row.DBConfigPath = dbPath
	row.MediaPath = mediaPath
	if wdURL != nil {
		row.WebDAVURL = *wdURL
	}
	if wdUser != nil {
		row.WebDAVUsername = *wdUser
	}
	if wdPassEnc != nil {
		row.WebDAVPasswordEnc = *wdPassEnc
	}
	row.WebDAVSkipTLS = skipTLS
	row.SyncThumbnails = syncThumbs
	if schedCron != nil {
		row.ScheduleCron = *schedCron
	}
	row.RetentionKeep = retention
	row.Enabled = enabled
	if lastSchedKey != nil {
		row.LastScheduleKey = *lastSchedKey
	}
	row.UpdatedAt = updatedAt
	row.hasRow = true
	return row, nil
}

func (s *AdminService) saveBackupConfig(ctx context.Context, p domain.AdminPrincipal, row backupConfigRow) error {
	ctx2 := ctx
	var by *string
	if strings.TrimSpace(p.AdminID) != "" {
		by = &p.AdminID
	}
	_, err := s.pg.Pool.Exec(ctx2, `
		INSERT INTO backup_configs
			(id, destination_type, db_config_path, media_path, webdav_url, webdav_username,
			 webdav_password_enc, webdav_skip_tls, sync_thumbnails, schedule_cron,
			 retention_keep, enabled, last_schedule_key, updated_by)
		VALUES (1,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (id) DO UPDATE SET
			destination_type = EXCLUDED.destination_type,
			db_config_path = EXCLUDED.db_config_path,
			media_path = EXCLUDED.media_path,
			webdav_url = EXCLUDED.webdav_url,
			webdav_username = EXCLUDED.webdav_username,
			webdav_password_enc = EXCLUDED.webdav_password_enc,
			webdav_skip_tls = EXCLUDED.webdav_skip_tls,
			sync_thumbnails = EXCLUDED.sync_thumbnails,
			schedule_cron = EXCLUDED.schedule_cron,
			retention_keep = EXCLUDED.retention_keep,
			enabled = EXCLUDED.enabled,
			updated_by = EXCLUDED.updated_by,
			updated_at = CURRENT_TIMESTAMP
	`, row.DestinationType, row.DBConfigPath, row.MediaPath,
		nullIfEmpty(row.WebDAVURL), nullIfEmpty(row.WebDAVUsername), nullIfEmpty(row.WebDAVPasswordEnc),
		row.WebDAVSkipTLS, row.SyncThumbnails, nullIfEmpty(row.ScheduleCron),
		row.RetentionKeep, row.Enabled, nullIfEmpty(row.LastScheduleKey), by)
	return err
}

// setBackupLastScheduleKey records the consumed scheduled slot in isolation so
// the scheduler never writes back a stale snapshot of the backup config, and
// admin saves never overwrite the scheduler's progress.
func (s *AdminService) setBackupLastScheduleKey(ctx context.Context, key string) error {
	_, err := s.pg.Pool.Exec(ctx, `
		UPDATE backup_configs SET last_schedule_key = $1 WHERE id = 1
	`, key)
	return err
}

func nullIfEmpty(v string) *string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return &v
}

// encryptSetting seals a short secret setting (WebDAV password) under the
// deployment KEK. Plaintext never reaches the database or logs.
func (s *AdminService) encryptSetting(plaintext, aad string) (string, error) {
	kek, err := s.wrapKeyKEK()
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, []byte(plaintext), []byte(aad))
	return base64.RawStdEncoding.EncodeToString(append(nonce, ct...)), nil
}

func (s *AdminService) decryptSetting(enc, aad string) (string, error) {
	if strings.TrimSpace(enc) == "" {
		return "", nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(enc))
	if err != nil {
		return "", err
	}
	kek, err := s.wrapKeyKEK()
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("stored setting is malformed")
	}
	pt, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(aad))
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

const webDAVPasswordAAD = "dearbaby-webdav-password-v15"

// webDAVFinalURL joins a WebDAV base URL with a validated sub-path for the
// §4.1.3 live preview. It performs no network access.
func webDAVFinalURL(baseURL, subPath string) string {
	c, err := newWebDAVClient(baseURL, "", "", false)
	if err != nil {
		return ""
	}
	return c.FinalURL(subPath)
}

func backupDestinationReady(row backupConfigRow) (bool, string) {
	if !row.hasRow {
		return false, "尚未保存备份目的地配置"
	}
	if strings.TrimSpace(row.DBConfigPath) == "" || strings.TrimSpace(row.MediaPath) == "" {
		return false, "数据库与配置保存路径、媒体保存路径均必填"
	}
	switch row.DestinationType {
	case domain.BackupDestinationLocalMount:
		return true, ""
	case domain.BackupDestinationWebDAV:
		if strings.TrimSpace(row.WebDAVURL) == "" {
			return false, "请填写 WebDAV 地址"
		}
		if strings.TrimSpace(row.WebDAVPasswordEnc) == "" {
			return false, "请填写 WebDAV 密码（已保存密码不会回显）"
		}
		return true, ""
	default:
		return false, "不支持的备份目的地类型"
	}
}

func (s *AdminService) backupConfigView(row backupConfigRow) BackupDestinationConfig {
	ready, reason := backupDestinationReady(row)
	view := BackupDestinationConfig{
		DestinationType:          row.DestinationType,
		DBConfigPath:             row.DBConfigPath,
		MediaPath:                row.MediaPath,
		WebDAVPasswordConfigured: strings.TrimSpace(row.WebDAVPasswordEnc) != "",
		WebDAVSkipTLS:            row.WebDAVSkipTLS,
		SyncThumbnails:           row.SyncThumbnails,
		RetentionKeep:            row.RetentionKeep,
		Enabled:                  row.Enabled,
		DestinationReady:         ready,
		UpdatedAt:                row.UpdatedAt,
	}
	if strings.TrimSpace(row.WebDAVURL) != "" {
		view.WebDAVURL = &row.WebDAVURL
	}
	if strings.TrimSpace(row.WebDAVUsername) != "" {
		view.WebDAVUsername = &row.WebDAVUsername
	}
	if strings.TrimSpace(row.ScheduleCron) != "" {
		view.ScheduleCron = &row.ScheduleCron
	}
	if row.DestinationType == domain.BackupDestinationWebDAV && strings.TrimSpace(row.WebDAVURL) != "" {
		if u := webDAVFinalURL(row.WebDAVURL, row.DBConfigPath); u != "" {
			view.DBConfigFinalURL = &u
		}
		if u := webDAVFinalURL(row.WebDAVURL, row.MediaPath); u != "" {
			view.MediaFinalURL = &u
		}
	}
	if !ready && reason != "" {
		view.NotReadyReason = &reason
	}
	if view.RetentionKeep < 1 {
		view.RetentionKeep = 14
	}
	return view
}

// GetBackupConfig returns the editable destination configuration (password
// never echoed). Super admin and ops may read; support may not.
func (s *AdminService) GetBackupConfig(ctx context.Context, p domain.AdminPrincipal) (BackupDestinationConfig, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupConfigRead) {
		return BackupDestinationConfig{}, domain.ErrForbidden("仅平台超管或运维可查看备份配置")
	}
	row, err := s.loadBackupConfig(ctx)
	if err != nil {
		return BackupDestinationConfig{}, err
	}
	return s.backupConfigView(row), nil
}

// UpdateBackupConfig saves destination type, independent save paths,
// WebDAV connection, thumbnail-sync switch, schedule and retention with the
// §4.1.3 normalization/overlap validation. Enabling WebDAV skip-TLS from
// off requires SensitiveActionGuard re-authentication.
func (s *AdminService) UpdateBackupConfig(ctx context.Context, p domain.AdminPrincipal, req UpdateBackupDestinationConfigRequest, clientIP string) (BackupDestinationConfig, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupConfigWrite) {
		return BackupDestinationConfig{}, domain.ErrForbidden("仅平台超管或运维可修改备份配置")
	}
	row, err := s.loadBackupConfig(ctx)
	if err != nil {
		return BackupDestinationConfig{}, err
	}
	if req.DestinationType != nil {
		dt := strings.TrimSpace(*req.DestinationType)
		if dt != domain.BackupDestinationLocalMount && dt != domain.BackupDestinationWebDAV {
			return BackupDestinationConfig{}, domain.ErrValidation("备份目的地类型仅支持 local_mount / webdav")
		}
		row.DestinationType = dt
	}
	if req.DBConfigPath != nil {
		if strings.TrimSpace(*req.DBConfigPath) == "" {
			return BackupDestinationConfig{}, backupPathError("数据库与配置保存路径必填，不能清空")
		}
		row.DBConfigPath = *req.DBConfigPath
	}
	if req.MediaPath != nil {
		if strings.TrimSpace(*req.MediaPath) == "" {
			return BackupDestinationConfig{}, backupPathError("媒体保存路径必填，不能清空")
		}
		row.MediaPath = *req.MediaPath
	}
	if req.WebDAVURL != nil {
		row.WebDAVURL = strings.TrimSpace(*req.WebDAVURL)
	}
	if req.WebDAVUsername != nil {
		row.WebDAVUsername = strings.TrimSpace(*req.WebDAVUsername)
	}
	if req.WebDAVPassword != nil && strings.TrimSpace(*req.WebDAVPassword) != "" {
		enc, err := s.encryptSetting(*req.WebDAVPassword, webDAVPasswordAAD)
		if err != nil {
			return BackupDestinationConfig{}, err
		}
		row.WebDAVPasswordEnc = enc
	}
	if req.SyncThumbnails != nil {
		row.SyncThumbnails = *req.SyncThumbnails
	}
	if req.ScheduleCron != nil {
		cron := strings.TrimSpace(*req.ScheduleCron)
		if cron != "" {
			if err := domain.ValidateCronExpression(cron); err != nil {
				return BackupDestinationConfig{}, domain.ErrValidation("定时备份表达式无效：" + err.Error())
			}
		}
		row.ScheduleCron = cron
	}
	if req.RetentionKeep != nil {
		if *req.RetentionKeep < 1 || *req.RetentionKeep > 365 {
			return BackupDestinationConfig{}, domain.ErrValidation("归档保留份数需在 1–365 之间")
		}
		row.RetentionKeep = *req.RetentionKeep
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	// Enabling skip-TLS is a high-risk change: require re-authentication.
	if req.WebDAVSkipTLS != nil && *req.WebDAVSkipTLS && !row.WebDAVSkipTLS {
		guard := domain.SensitiveActionGuard{
			Reason:        stringVal(req.Reason),
			AdminPassword: stringVal(req.AdminPassword),
			Ack:           boolVal(req.Ack),
		}
		if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
			return BackupDestinationConfig{}, err
		}
	}
	if req.WebDAVSkipTLS != nil {
		row.WebDAVSkipTLS = *req.WebDAVSkipTLS
	}

	if strings.TrimSpace(row.DBConfigPath) == "" || strings.TrimSpace(row.MediaPath) == "" {
		return BackupDestinationConfig{}, backupPathError("数据库与配置保存路径、媒体保存路径均必填")
	}
	extra := []string{}
	if s.cfg.LocalStorageRoot != "" {
		extra = append(extra, s.cfg.LocalStorageRoot)
	}
	dbNorm, mediaNorm, verr := domain.ValidateBackupDestPaths(row.DestinationType, row.DBConfigPath, row.MediaPath, s.cfg.DataDir, extra)
	if verr != nil {
		return BackupDestinationConfig{}, backupPathValidationError(verr)
	}
	row.DBConfigPath = dbNorm
	row.MediaPath = mediaNorm
	if row.DestinationType == domain.BackupDestinationWebDAV {
		if _, err := newWebDAVClient(row.WebDAVURL, "", "", false); err != nil {
			return BackupDestinationConfig{}, domain.ErrValidation("WebDAV 地址无效")
		}
		if strings.TrimSpace(row.WebDAVPasswordEnc) == "" {
			return BackupDestinationConfig{}, domain.NewAppError(http.StatusBadRequest, domain.ErrCodeWebDAVPasswordRequired, "请填写 WebDAV 密码（已保存密码不会回显）")
		}
	}
	if err := s.saveBackupConfig(ctx, p, row); err != nil {
		return BackupDestinationConfig{}, err
	}
	reason := stringVal(req.Reason)
	if reason == "" {
		reason = "更新备份目的地配置"
	}
	s.RecordConfigAudit(ctx, p, "更新备份配置", &reason, clientIP, map[string]any{
		"destination_type": row.DestinationType,
		"db_config_path":   row.DBConfigPath,
		"media_path":       row.MediaPath,
		"sync_thumbnails":  row.SyncThumbnails,
		"webdav_skip_tls":  row.WebDAVSkipTLS,
		"retention_keep":   row.RetentionKeep,
	})
	saved, err := s.loadBackupConfig(ctx)
	if err != nil {
		return BackupDestinationConfig{}, err
	}
	return s.backupConfigView(saved), nil
}

func backupPathError(msg string) error {
	return domain.NewAppError(http.StatusBadRequest, domain.ErrCodeBackupPathInvalid, msg)
}

// backupPathValidationError maps a domain path-validation failure to the
// contract error code: overlap failures use BACKUP_PATH_OVERLAP, all other
// path failures use BACKUP_PATH_INVALID.
func backupPathValidationError(err error) error {
	code := domain.ErrCodeBackupPathInvalid
	if errors.Is(err, domain.ErrBackupPathOverlap) {
		code = domain.ErrCodeBackupPathOverlap
	}
	return domain.NewAppError(http.StatusBadRequest, code, err.Error())
}

func stringVal(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func boolVal(v *bool) bool {
	if v == nil {
		return false
	}
	return *v
}

// BackupDestinationCheck mirrors components.schemas.BackupDestinationCheck.
type BackupDestinationCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok | failed | skipped
	Detail string `json:"detail"`
}

// BackupDestinationTestResponse mirrors the test schema.
type BackupDestinationTestResponse struct {
	OK               bool                     `json:"ok"`
	DestinationType  string                   `json:"destination_type"`
	DBConfigFinalURL *string                  `json:"db_config_final_url"`
	MediaFinalURL    *string                  `json:"media_final_url"`
	Checks           []BackupDestinationCheck `json:"checks"`
}

// TestBackupDestination runs connectivity/write checks against a draft (or
// the stored config when req is nil) with exactly the save-time validation.
func (s *AdminService) TestBackupDestination(ctx context.Context, p domain.AdminPrincipal, req *UpdateBackupDestinationConfigRequest) (BackupDestinationTestResponse, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupConfigRead) {
		return BackupDestinationTestResponse{}, domain.ErrForbidden("仅平台超管或运维可测试备份目的地")
	}
	row, err := s.loadBackupConfig(ctx)
	if err != nil {
		return BackupDestinationTestResponse{}, err
	}
	// Resolve an inline draft password without persisting it.
	draftPassword := ""
	if req != nil {
		if req.DestinationType != nil {
			row.DestinationType = strings.TrimSpace(*req.DestinationType)
		}
		if req.DBConfigPath != nil {
			row.DBConfigPath = *req.DBConfigPath
		}
		if req.MediaPath != nil {
			row.MediaPath = *req.MediaPath
		}
		if req.WebDAVURL != nil {
			row.WebDAVURL = strings.TrimSpace(*req.WebDAVURL)
		}
		if req.WebDAVUsername != nil {
			row.WebDAVUsername = strings.TrimSpace(*req.WebDAVUsername)
		}
		if req.WebDAVPassword != nil {
			draftPassword = *req.WebDAVPassword
		}
		if req.WebDAVSkipTLS != nil {
			row.WebDAVSkipTLS = *req.WebDAVSkipTLS
		}
	}
	extra := []string{}
	if s.cfg.LocalStorageRoot != "" {
		extra = append(extra, s.cfg.LocalStorageRoot)
	}
	dbNorm, mediaNorm, verr := domain.ValidateBackupDestPaths(row.DestinationType, row.DBConfigPath, row.MediaPath, s.cfg.DataDir, extra)
	if verr != nil {
		return BackupDestinationTestResponse{}, backupPathValidationError(verr)
	}
	row.DBConfigPath = dbNorm
	row.MediaPath = mediaNorm

	resp := BackupDestinationTestResponse{
		DestinationType: row.DestinationType,
		Checks:          []BackupDestinationCheck{},
	}
	add := func(name, status, detail string) {
		resp.Checks = append(resp.Checks, BackupDestinationCheck{Name: name, Status: status, Detail: detail})
	}
	if row.DestinationType == domain.BackupDestinationLocalMount {
		for _, item := range []struct{ name, path string }{
			{"数据库与配置保存路径可写", row.DBConfigPath},
			{"媒体保存路径可写", row.MediaPath},
		} {
			if err := probeLocalWritable(item.path); err != nil {
				add(item.name, "failed", "路径不可写")
			} else {
				add(item.name, "ok", "目录可写")
			}
		}
	} else {
		if u := webDAVFinalURL(row.WebDAVURL, row.DBConfigPath); u != "" {
			resp.DBConfigFinalURL = &u
		}
		if u := webDAVFinalURL(row.WebDAVURL, row.MediaPath); u != "" {
			resp.MediaFinalURL = &u
		}
		password := draftPassword
		if password == "" {
			password, _ = s.decryptSetting(row.WebDAVPasswordEnc, webDAVPasswordAAD)
		}
		if strings.TrimSpace(password) == "" {
			add("WebDAV 密码", "failed", "请填写 WebDAV 密码（已保存密码不会回显）")
			resp.OK = false
			return resp, nil
		}
		client, err := newWebDAVClient(row.WebDAVURL, row.WebDAVUsername, password, row.WebDAVSkipTLS)
		if err != nil {
			add("WebDAV 连接", "failed", "WebDAV 地址无效")
			resp.OK = false
			return resp, nil
		}
		if err := client.Ping(ctx); err != nil {
			add("WebDAV 连接", "failed", "连接失败："+sanitizeBackupError(err))
		} else {
			add("WebDAV 连接", "ok", "PROPFIND 成功")
		}
		for _, item := range []struct{ name, path string }{
			{"数据库与配置保存路径可写", row.DBConfigPath},
			{"媒体保存路径可写", row.MediaPath},
		} {
			if err := client.MkdirAll(ctx, item.path); err != nil {
				add(item.name, "failed", "目录创建失败："+sanitizeBackupError(err))
			} else {
				add(item.name, "ok", "目录可达")
			}
		}
	}
	resp.OK = true
	for _, c := range resp.Checks {
		if c.Status == "failed" {
			resp.OK = false
			break
		}
	}
	return resp, nil
}

func probeLocalWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".backup-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

// sanitizeBackupError strips credential-bearing fragments from errors that
// are returned to administrators or stored in failure lists.
func sanitizeBackupError(err error) string {
	msg := err.Error()
	if idx := strings.Index(msg, "://"); idx >= 0 {
		rest := msg[idx+3:]
		if at := strings.Index(rest, "@"); at >= 0 {
			msg = msg[:idx+3] + "***@" + rest[at+1:]
		}
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return msg
}

// --- V1.5 backup key management ---------------------------------------------

// BackupKeyStatus mirrors components.schemas.BackupKeyStatus.
type BackupKeyStatus struct {
	Configured bool       `json:"configured"`
	KeyID      *string    `json:"key_id"`
	UpdatedAt  *time.Time `json:"updated_at"`
}

// GenerateBackupKeyResponse mirrors the generate schema. BackupKey is
// returned exactly once; it is never persisted in plaintext or logged.
type GenerateBackupKeyResponse struct {
	BackupKey  string `json:"backup_key"`
	KeyID      string `json:"key_id"`
	Configured bool   `json:"configured"`
}

func (s *AdminService) loadBackupKey(ctx context.Context) (derived []byte, keyID string, updatedAt *time.Time, configured bool, err error) {
	var wrapped string
	qerr := s.pg.Pool.QueryRow(ctx, `SELECT key_id, wrapped_key, updated_at FROM backup_key_state WHERE id = 1`).Scan(&keyID, &wrapped, &updatedAt)
	if qerr != nil {
		return nil, "", nil, false, nil
	}
	key, derr := s.unwrapBackupKey(wrapped)
	if derr != nil {
		return nil, "", nil, false, fmt.Errorf("stored backup key cannot be unwrapped: %w", derr)
	}
	return key, keyID, updatedAt, true, nil
}

func (s *AdminService) storeBackupKey(ctx context.Context, p domain.AdminPrincipal, passphrase string) (string, error) {
	if err := domain.ValidateBackupKeyMaterial(passphrase); err != nil {
		return "", domain.ErrValidation(err.Error())
	}
	serverID := s.serverID()
	derived, err := deriveBackupEncryptionKey(passphrase, serverID)
	if err != nil {
		return "", err
	}
	keyID, err := deriveBackupKeyID(passphrase, serverID)
	if err != nil {
		return "", err
	}
	wrapped, err := s.wrapBackupKey(derived)
	if err != nil {
		return "", err
	}
	var by *string
	if strings.TrimSpace(p.AdminID) != "" {
		by = &p.AdminID
	}
	if _, err := s.pg.Pool.Exec(ctx, `
		INSERT INTO backup_key_state (id, key_id, wrapped_key, updated_by)
		VALUES (1,$1,$2,$3)
		ON CONFLICT (id) DO UPDATE SET key_id = EXCLUDED.key_id,
			wrapped_key = EXCLUDED.wrapped_key, updated_by = EXCLUDED.updated_by,
			updated_at = CURRENT_TIMESTAMP
	`, keyID, wrapped, by); err != nil {
		return "", err
	}
	return keyID, nil
}

// GetBackupKeyStatus reports key presence and KeyID without any key material.
func (s *AdminService) GetBackupKeyStatus(ctx context.Context, p domain.AdminPrincipal) (BackupKeyStatus, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupConfigRead) {
		return BackupKeyStatus{}, domain.ErrForbidden("仅平台超管或运维可查看备份密钥状态")
	}
	_, keyID, updatedAt, configured, err := s.loadBackupKey(ctx)
	if err != nil {
		return BackupKeyStatus{}, err
	}
	out := BackupKeyStatus{Configured: configured, UpdatedAt: updatedAt}
	if configured {
		out.KeyID = &keyID
	}
	return out, nil
}

// SetBackupKey installs a manually entered/imported passphrase. Platform
// super admin only, with SensitiveActionGuard re-authentication.
func (s *AdminService) SetBackupKey(ctx context.Context, p domain.AdminPrincipal, passphrase string, guard domain.SensitiveActionGuard, clientIP string) (BackupKeyStatus, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupKeyManage) {
		return BackupKeyStatus{}, domain.ErrForbidden("仅平台超级管理员可管理备份加密密钥")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return BackupKeyStatus{}, err
	}
	keyID, err := s.storeBackupKey(ctx, p, passphrase)
	if err != nil {
		return BackupKeyStatus{}, err
	}
	reason := guard.Reason
	s.RecordConfigAudit(ctx, p, "设置备份加密密钥", &reason, clientIP, map[string]any{"key_id": keyID})
	return BackupKeyStatus{Configured: true, KeyID: &keyID}, nil
}

// GenerateBackupKey creates a high-strength random passphrase, stores its
// wrapped derived key and returns the plaintext exactly once so the admin
// can copy it or download a .key file client-side.
func (s *AdminService) GenerateBackupKey(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, clientIP string) (GenerateBackupKeyResponse, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupKeyManage) {
		return GenerateBackupKeyResponse{}, domain.ErrForbidden("仅平台超级管理员可管理备份加密密钥")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return GenerateBackupKeyResponse{}, err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return GenerateBackupKeyResponse{}, err
	}
	passphrase := hex.EncodeToString(buf)
	keyID, err := s.storeBackupKey(ctx, p, passphrase)
	if err != nil {
		return GenerateBackupKeyResponse{}, err
	}
	reason := guard.Reason
	s.RecordConfigAudit(ctx, p, "生成备份加密密钥", &reason, clientIP, map[string]any{"key_id": keyID})
	return GenerateBackupKeyResponse{BackupKey: passphrase, KeyID: keyID, Configured: true}, nil
}

// --- V1.5 TLS certificate metadata ------------------------------------------

const tlsAlertThresholdDays = 30

// AdminTLSCertificate mirrors components.schemas.AdminTLSCertificate.
type AdminTLSCertificate struct {
	TLSMode           string     `json:"tls_mode"`
	Subject           *string    `json:"subject"`
	Issuer            *string    `json:"issuer"`
	SANDNS            []string   `json:"san_dns"`
	SANIP             []string   `json:"san_ip"`
	NotBefore         *time.Time `json:"not_before"`
	NotAfter          *time.Time `json:"not_after"`
	DaysRemaining     *int       `json:"days_remaining"`
	SHA256Fingerprint *string    `json:"sha256_fingerprint"`
	IsSelfSigned      bool       `json:"is_self_signed"`
	AlertLevel        string     `json:"alert_level"` // none | expiring | expired
	ReverseProxyNote  *string    `json:"reverse_proxy_note"`
}

func (s *AdminService) tlsCertificateInfo() AdminTLSCertificate {
	info := AdminTLSCertificate{
		TLSMode:    "disabled",
		SANDNS:     []string{},
		SANIP:      []string{},
		AlertLevel: "none",
	}
	certFile := strings.TrimSpace(s.cfg.TLSCertFile)
	keyFile := strings.TrimSpace(s.cfg.TLSKeyFile)
	if certFile != "" && keyFile != "" {
		raw, err := os.ReadFile(certFile)
		if err == nil {
			if parsed, perr := parsePEMCertificate(raw); perr == nil {
				subject := parsed.Subject.String()
				issuer := parsed.Issuer.String()
				info.Subject = &subject
				info.Issuer = &issuer
				info.SANDNS = append(info.SANDNS, parsed.DNSNames...)
				for _, ip := range parsed.IPAddresses {
					info.SANIP = append(info.SANIP, ip.String())
				}
				nb := parsed.NotBefore.UTC()
				na := parsed.NotAfter.UTC()
				info.NotBefore = &nb
				info.NotAfter = &na
				days := int(time.Until(na).Hours() / 24)
				info.DaysRemaining = &days
				fp := sha256Fingerprint(parsed.Raw)
				info.SHA256Fingerprint = &fp
				info.IsSelfSigned = string(parsed.RawSubject) == string(parsed.RawIssuer)
				if info.IsSelfSigned {
					info.TLSMode = "builtin_self_signed"
				} else {
					info.TLSMode = "builtin_custom"
				}
				now := time.Now()
				switch {
				case now.After(na):
					info.AlertLevel = "expired"
				case days <= tlsAlertThresholdDays:
					info.AlertLevel = "expiring"
				}
				return info
			}
		}
		// Misconfigured built-in TLS: surface the failure as a custom-mode
		// record with an expired-style alert so ops notice instead of a
		// silent HTTP fallback.
		info.TLSMode = "builtin_custom"
		info.AlertLevel = "expired"
		return info
	}
	httpsConfigured := strings.EqualFold(strings.TrimSpace(s.cfg.WANBaseURL), "") == false && strings.HasPrefix(strings.ToLower(s.cfg.WANBaseURL), "https://") ||
		strings.HasPrefix(strings.ToLower(s.cfg.PublicBaseURL), "https://") ||
		strings.HasPrefix(strings.ToLower(s.cfg.LANBaseURL), "https://")
	if httpsConfigured {
		info.TLSMode = "reverse_proxy"
		note := "当前由反向代理终止 TLS，请在反代侧核对证书指纹"
		info.ReverseProxyNote = &note
	}
	return info
}

func parsePEMCertificate(raw []byte) (*x509.Certificate, error) {
	for {
		var block *pem.Block
		block, raw = pem.Decode(raw)
		if block == nil {
			return nil, fmt.Errorf("no PEM certificate found")
		}
		if block.Type == "CERTIFICATE" {
			return x509.ParseCertificate(block.Bytes)
		}
	}
}

func sha256Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = strings.ToUpper(hex.EncodeToString([]byte{b}))
	}
	return strings.Join(parts, ":")
}

// TLSCertificateEnabled reports whether any HTTPS termination is configured
// (built-in or via configured https base URLs). Used by server-info.
func (s *AdminService) TLSCertificateEnabled() bool {
	if strings.TrimSpace(s.cfg.TLSCertFile) != "" && strings.TrimSpace(s.cfg.TLSKeyFile) != "" {
		return true
	}
	for _, u := range []string{s.cfg.WANBaseURL, s.cfg.PublicBaseURL, s.cfg.LANBaseURL} {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(u)), "https://") {
			return true
		}
	}
	return false
}

// GetTLSCertificate returns the admin TLS card payload.
func (s *AdminService) GetTLSCertificate(_ context.Context, p domain.AdminPrincipal) (AdminTLSCertificate, error) {
	if !domain.HasPermission(p.Role, domain.PermBackupConfigRead) {
		return AdminTLSCertificate{}, domain.ErrForbidden("仅平台超管或运维可查看 TLS 证书")
	}
	return s.tlsCertificateInfo(), nil
}

// --- V1.5 admin notifications -------------------------------------------------

// AdminNotification mirrors components.schemas.AdminNotification.
type AdminNotification struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	IsRead    bool      `json:"is_read"`
	CreatedAt time.Time `json:"created_at"`
}

// AdminNotificationListResponse mirrors the list schema.
type AdminNotificationListResponse struct {
	Items       []AdminNotification `json:"items"`
	UnreadCount int                 `json:"unread_count"`
}

func (s *AdminService) ListNotifications(ctx context.Context, p domain.AdminPrincipal, unreadOnly bool) (AdminNotificationListResponse, error) {
	_ = p
	query := `SELECT id, kind, title, body, is_read, created_at FROM admin_notifications`
	var rows pgxRows
	var err error
	if unreadOnly {
		query += ` WHERE is_read = $1 ORDER BY created_at DESC LIMIT 50`
		rows, err = s.pg.Pool.Query(ctx, query, false)
	} else {
		query += ` ORDER BY created_at DESC LIMIT 50`
		rows, err = s.pg.Pool.Query(ctx, query)
	}
	if err != nil {
		return AdminNotificationListResponse{Items: []AdminNotification{}}, nil
	}
	defer rows.Close()
	items := []AdminNotification{}
	unread := 0
	for rows.Next() {
		var n AdminNotification
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.IsRead, &n.CreatedAt); err != nil {
			return AdminNotificationListResponse{}, err
		}
		if !n.IsRead {
			unread++
		}
		items = append(items, n)
	}
	return AdminNotificationListResponse{Items: items, UnreadCount: unread}, rows.Err()
}

func (s *AdminService) MarkNotificationRead(ctx context.Context, p domain.AdminPrincipal, notificationID string) error {
	_ = p
	tag, err := s.pg.Pool.Exec(ctx, `UPDATE admin_notifications SET is_read = $1 WHERE id = $2`, true, notificationID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound("通知不存在")
	}
	return nil
}

// insertNotification persists a bell notification once per dedup_key. The
// caller decides based on the notification settings toggles.
func (s *AdminService) insertNotification(ctx context.Context, kind, title, body, dedupKey string) {
	_, _ = s.pg.Pool.Exec(ctx, `
		INSERT INTO admin_notifications (id, kind, title, body, dedup_key)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (dedup_key) DO NOTHING
	`, uuid.NewString(), kind, title, body, dedupKey)
}

func (s *AdminService) notifyBackupFailure(ctx context.Context, dedupKey, title, body string) {
	settings, err := s.adminOpsRepo.GetSystemSettings(ctx)
	if err == nil && !settings.NotifyBackupFailure {
		return
	}
	s.insertNotification(ctx, "backup_failure", title, body, dedupKey)
}

func (s *AdminService) notifyCertAlert(ctx context.Context, info AdminTLSCertificate) {
	if info.AlertLevel == "none" {
		return
	}
	settings, err := s.adminOpsRepo.GetSystemSettings(ctx)
	if err == nil && !settings.NotifyCertExpiring {
		return
	}
	fp := ""
	if info.SHA256Fingerprint != nil {
		fp = *info.SHA256Fingerprint
	}
	na := ""
	if info.NotAfter != nil {
		na = info.NotAfter.Format("2006-01-02")
	}
	kind := "cert_expiring"
	title := "HTTPS 证书即将过期"
	body := "服务器 HTTPS 证书将在 30 天内到期，请尽快在反向代理或服务器配置中更换证书。"
	if info.AlertLevel == "expired" {
		kind = "cert_expired"
		title = "HTTPS 证书已过期"
		body = "服务器 HTTPS 证书已过期，客户端连接将被证书校验阻止，请立即更换证书。未配置内置证书时请检查反向代理。"
	}
	s.insertNotification(ctx, kind, title, body, "cert:"+fp+":"+na)
}

// exportsDir is the host staging/export directory under DATA_DIR.
func (s *AdminService) exportsDir() string {
	base := s.cfg.DataDir
	if strings.TrimSpace(base) == "" {
		base = "."
	}
	return filepath.Join(base, "exports")
}
