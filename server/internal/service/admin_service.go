package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

var vaccineCodeRe = regexp.MustCompile(`^[a-z0-9_]{2,40}$`)

type AdminService struct {
	cfg            config.Config
	pg             *repo.Postgres
	redis          *repo.Redis
	storage        *repo.Storage
	adminAuthRepo  *repo.AdminAuthRepo
	adminInfraRepo *repo.AdminInfraRepo
	adminOpsRepo   *repo.AdminOpsRepo
	voiceRepo      *repo.VoiceRepo
	cron           *CronScheduler
	backupRunner   func(ctx context.Context, databaseURL string) ([]byte, error)
}

func (s *AdminService) SetVoiceRepo(v *repo.VoiceRepo) {
	s.voiceRepo = v
}

func NewAdminService(
	cfg config.Config,
	pg *repo.Postgres,
	redis *repo.Redis,
	storage *repo.Storage,
	adminAuthRepo *repo.AdminAuthRepo,
	adminInfraRepo *repo.AdminInfraRepo,
	adminOpsRepo *repo.AdminOpsRepo,
	cron *CronScheduler,
) *AdminService {
	return &AdminService{
		cfg:            cfg,
		pg:             pg,
		redis:          redis,
		storage:        storage,
		adminAuthRepo:  adminAuthRepo,
		adminInfraRepo: adminInfraRepo,
		adminOpsRepo:   adminOpsRepo,
		cron:           cron,
		backupRunner:   defaultPGDumpRunner,
	}
}

// SetBackupRunner overrides the database dump runner (used in tests).
func (s *AdminService) SetBackupRunner(fn func(ctx context.Context, databaseURL string) ([]byte, error)) {
	s.backupRunner = fn
}

func defaultPGDumpRunner(ctx context.Context, databaseURL string) ([]byte, error) {
	bin, err := exec.LookPath("pg_dump")
	if err != nil {
		return nil, fmt.Errorf("pg_dump 未安装: %w", err)
	}
	cmd := exec.CommandContext(ctx, bin, "--format=custom", "--no-owner", "--no-acl", databaseURL)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("pg_dump 执行失败: %s", msg)
	}
	if out.Len() == 0 {
		return nil, fmt.Errorf("pg_dump 输出为空")
	}
	return out.Bytes(), nil
}

func (s *AdminService) verifySensitiveGuard(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard) error {
	if !guard.Ack {
		return domain.ErrValidation("敏感操作必须勾选二次确认 (ack=true)")
	}
	reasonLen := utf8.RuneCountInString(strings.TrimSpace(guard.Reason))
	if reasonLen < 4 || reasonLen > 300 {
		return domain.ErrValidation("操作原因长度需在 4–300 字之间")
	}
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return err
	}
	if !domain.VerifyPassword(rec.PasswordHash, guard.AdminPassword) {
		return domain.ErrUnauthorized("管理员登录密码验证失败")
	}
	return nil
}

func (s *AdminService) collectServiceNodes(ctx context.Context) []domain.ServiceHealthNode {
	zero := 1
	nodes := []domain.ServiceHealthNode{
		{Key: "api", Name: "Go API 服务", State: "healthy", Meta: s.cfg.ServerVersion, LatencyMs: &zero},
	}

	pgLat, pgErr := s.pg.Ping(ctx)
	pgNode := domain.ServiceHealthNode{Key: "postgres", Name: "PostgreSQL 16.2", State: "healthy", Meta: "16.2 · 主库连接正常", LatencyMs: &pgLat}
	if pgErr != nil {
		pgNode.State = "down"
		pgNode.Meta = pgErr.Error()
	}
	nodes = append(nodes, pgNode)

	rdLat, rdErr := s.redis.Ping(ctx)
	rdNode := domain.ServiceHealthNode{Key: "redis", Name: "Redis 7.2", State: "healthy", Meta: "7.2 · 限流与会话正常", LatencyMs: &rdLat}
	if rdErr != nil {
		rdNode.State = "down"
		rdNode.Meta = rdErr.Error()
	}
	nodes = append(nodes, rdNode)

	s3Lat, s3Err := s.storage.Ping(ctx)
	s3Node := domain.ServiceHealthNode{Key: "storage", Name: "对象存储 S3 / MinIO", State: "healthy", Meta: "Bucket: " + s.storage.Bucket(), LatencyMs: &s3Lat}
	if s3Err != nil {
		s3Node.State = "down"
		s3Node.Meta = s3Err.Error()
	}
	nodes = append(nodes, s3Node)

	msgData, _ := s.adminInfraRepo.GetMessagingData(ctx, s.cfg.SMTPPassword != "", s.cfg.SMSAccessKey != "", 1, 1, time.Now().UTC())
	msgNode := domain.ServiceHealthNode{Key: "messaging", Name: "邮件与短信通道", State: "healthy", Meta: "通道已配置", LatencyMs: &zero}
	if !msgData.SMTP.Configured && !msgData.SMS.Configured {
		msgNode.State = "warning"
		msgNode.Meta = "未配置通道密钥（测试模式）"
	}
	nodes = append(nodes, msgNode)

	cronJobs := s.cron.Snapshot()
	cronState := "healthy"
	cronMeta := fmt.Sprintf("%d 项定时任务正常", len(cronJobs))
	for _, j := range cronJobs {
		if j.Status == "failed" {
			cronState = "down"
			cronMeta = j.Name + " 异常"
			break
		}
		if j.Status == "warning" {
			cronState = "warning"
			cronMeta = j.Name + " 警告"
		}
	}
	nodes = append(nodes, domain.ServiceHealthNode{Key: "cron", Name: "定时任务调度", State: cronState, Meta: cronMeta, LatencyMs: &zero})
	return nodes
}

func (s *AdminService) GetDashboard(ctx context.Context, days int) (domain.AdminDashboardResponse, error) {
	now := time.Now().UTC()
	kpis, dist, trends, err := s.adminInfraRepo.QueryDashboardData(ctx, days, now)
	if err != nil {
		return domain.AdminDashboardResponse{}, err
	}
	return domain.AdminDashboardResponse{
		KPIs:               kpis,
		Services:           s.collectServiceNodes(ctx),
		RecordDistribution: dist,
		DailyTrends:        trends,
	}, nil
}

func (s *AdminService) GetServices(ctx context.Context) domain.AdminServicesResponse {
	return domain.AdminServicesResponse{
		VersionInfo: domain.VersionInfoItem{
			Version:          s.cfg.ServerVersion,
			BuildTime:        s.cfg.BuildTime,
			MigrationVersion: s.pg.CurrentMigrationVersion(ctx),
			LastDeployer:     s.cfg.LastDeployer,
		},
		Nodes:    s.collectServiceNodes(ctx),
		CronJobs: s.cron.Snapshot(),
	}
}

func (s *AdminService) CreateRestartRequest(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, clientIP string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.OpsRequest{}, domain.ErrForbidden("仅平台超管或运维可申请重启服务")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return domain.OpsRequest{}, err
	}
	target := "dear-baby-server"
	req, err := s.adminInfraRepo.CreateOpsRequest(ctx, domain.OpsTypeServiceRestart, &target, strings.TrimSpace(guard.Reason), p.AdminID)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "ops_request",
		TargetID:    req.ID,
		TargetLabel: target,
		Action:      "提交服务重启申请",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return req, nil
}

func (s *AdminService) ClearCache(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, clientIP string) (int64, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return 0, domain.ErrForbidden("仅平台超管或运维可清理缓存")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return 0, err
	}
	deleted, err := s.redis.ClearSafeCache(ctx)
	if err != nil {
		return 0, err
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "redis",
		TargetLabel: "安全缓存清理",
		Action:      fmt.Sprintf("清理 Redis 限流与查询缓存 %d 个键（保留 Session 黑名单）", deleted),
		RiskLevel:   domain.RiskMedium,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return deleted, nil
}

func (s *AdminService) GetDatabase(ctx context.Context, p domain.AdminPrincipal) (domain.AdminDatabaseResponse, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.AdminDatabaseResponse{}, domain.ErrForbidden("仅平台超管或运维可查看数据库配置")
	}
	cfgView, backups, err := s.adminInfraRepo.GetDatabaseConfigAndBackups(ctx, s.cfg.PostgresPassword != "")
	if err != nil {
		return domain.AdminDatabaseResponse{}, err
	}
	metrics, err := s.pg.QueryDBMetrics(ctx)
	if err != nil {
		return domain.AdminDatabaseResponse{}, err
	}
	return domain.AdminDatabaseResponse{
		Config:  cfgView,
		Metrics: metrics,
		Backups: backups,
	}, nil
}

type UpdateDBConfigInput struct {
	domain.SensitiveActionGuard
	Host        string `json:"host"`
	Port        int    `json:"port"`
	DBName      string `json:"db_name"`
	DBUser      string `json:"db_user"`
	PoolMin     *int   `json:"pool_min"`
	PoolMax     *int   `json:"pool_max"`
	NewPassword string `json:"new_password"`
}

func (s *AdminService) UpdateDatabase(ctx context.Context, p domain.AdminPrincipal, in UpdateDBConfigInput, clientIP string) (domain.AdminDatabaseResponse, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.AdminDatabaseResponse{}, domain.ErrForbidden("仅平台超管或运维可修改数据库配置")
	}
	if err := s.verifySensitiveGuard(ctx, p, in.SensitiveActionGuard); err != nil {
		return domain.AdminDatabaseResponse{}, err
	}
	in.Host = strings.TrimSpace(in.Host)
	in.DBName = strings.TrimSpace(in.DBName)
	in.DBUser = strings.TrimSpace(in.DBUser)
	if in.Host == "" || in.Port < 1 || in.Port > 65535 || in.DBName == "" || in.DBUser == "" {
		return domain.AdminDatabaseResponse{}, domain.ErrValidation("数据库连接参数不合法")
	}
	if err := s.adminInfraRepo.UpdateDatabaseConfig(ctx, in.Host, in.Port, in.DBName, in.DBUser, in.PoolMin, in.PoolMax, p.AdminID); err != nil {
		return domain.AdminDatabaseResponse{}, err
	}
	reason := strings.TrimSpace(in.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "db_connection_config",
		TargetLabel: fmt.Sprintf("%s:%d/%s", in.Host, in.Port, in.DBName),
		Action:      "修改受控数据库连接配置（已标记待重启生效）",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return s.GetDatabase(ctx, p)
}

func (s *AdminService) TestDatabase(ctx context.Context, p domain.AdminPrincipal) (domain.InfraTestResult, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.InfraTestResult{}, domain.ErrForbidden("仅平台超管或运维可测试数据库连接")
	}
	lat, err := s.pg.Ping(ctx)
	s.adminInfraRepo.UpdateDBTestStatus(ctx, err == nil, lat)
	if err != nil {
		return domain.InfraTestResult{OK: false, LatencyMs: lat, Message: err.Error()}, nil
	}
	return domain.InfraTestResult{OK: true, LatencyMs: lat, Message: "PostgreSQL 16.2 连接测试通过"}, nil
}

func (s *AdminService) RequestManualBackup(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, clientIP string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.OpsRequest{}, domain.ErrForbidden("仅平台超管或运维可申请手动备份")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return domain.OpsRequest{}, err
	}
	target := s.cfg.PostgresDB
	req, err := s.adminInfraRepo.CreateOpsRequest(ctx, domain.OpsTypeManualBackup, &target, strings.TrimSpace(guard.Reason), p.AdminID)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "ops_request",
		TargetID:    req.ID,
		TargetLabel: target,
		Action:      "提交数据库手动备份申请",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return req, nil
}

func (s *AdminService) RequestBackupDownload(ctx context.Context, p domain.AdminPrincipal, backupID string, guard domain.SensitiveActionGuard, clientIP string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.OpsRequest{}, domain.ErrForbidden("仅平台超管或运维可申请下载备份")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return domain.OpsRequest{}, err
	}
	status, objectKey, sizeBytes, err := s.adminInfraRepo.GetBackupInfo(ctx, backupID)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	if status != "success" || sizeBytes <= 0 || strings.TrimSpace(objectKey) == "" {
		return domain.OpsRequest{}, domain.ErrConflict(domain.ErrCodeConflict, "该备份未成功生成，无法申请下载")
	}
	if s.storage != nil {
		if _, err := s.storage.StatObject(ctx, "", objectKey); err != nil {
			return domain.OpsRequest{}, domain.ErrNotFound("备份文件在对象存储中不存在，无法申请下载")
		}
	}
	req, err := s.adminInfraRepo.CreateOpsRequest(ctx, domain.OpsTypeBackupDownload, &backupID, strings.TrimSpace(guard.Reason), p.AdminID)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "db_backup",
		TargetID:    backupID,
		TargetLabel: backupID,
		Action:      "提交备份下载申请",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return req, nil
}

func (s *AdminService) GetStorage(ctx context.Context, p domain.AdminPrincipal) (domain.AdminStorageResponse, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.AdminStorageResponse{}, domain.ErrForbidden("仅平台超管或运维可查看对象存储")
	}
	cfgView, metrics, err := s.adminInfraRepo.GetStorageConfigAndMetrics(ctx, s.cfg.S3SecretKey != "", time.Now().UTC())
	if err != nil {
		return domain.AdminStorageResponse{}, err
	}
	return domain.AdminStorageResponse{Config: cfgView, Metrics: metrics}, nil
}

type UpdateStorageConfigInput struct {
	domain.SensitiveActionGuard
	Bucket              string  `json:"bucket"`
	Endpoint            string  `json:"endpoint"`
	Region              *string `json:"region"`
	CDNDomain           *string `json:"cdn_domain"`
	MaxFileMB           int     `json:"max_file_mb"`
	SignedURLTTLMinutes *int    `json:"signed_url_ttl_minutes"`
	AllowedTypes        *string `json:"allowed_types"`
	NewSecretKey        string  `json:"new_secret_key"`
}

func (s *AdminService) UpdateStorage(ctx context.Context, p domain.AdminPrincipal, in UpdateStorageConfigInput, clientIP string) (domain.AdminStorageResponse, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.AdminStorageResponse{}, domain.ErrForbidden("仅平台超管或运维可修改对象存储配置")
	}
	if err := s.verifySensitiveGuard(ctx, p, in.SensitiveActionGuard); err != nil {
		return domain.AdminStorageResponse{}, err
	}
	in.Bucket = strings.TrimSpace(in.Bucket)
	in.Endpoint = strings.TrimSpace(in.Endpoint)
	if in.Bucket == "" || in.Endpoint == "" || in.MaxFileMB < 1 || in.MaxFileMB > 50 {
		return domain.AdminStorageResponse{}, domain.ErrValidation("对象存储配置参数无效")
	}
	if _, err := s.adminInfraRepo.UpdateStorageConfig(ctx, in.Bucket, in.Endpoint, in.Region, in.CDNDomain, in.MaxFileMB, in.SignedURLTTLMinutes, in.AllowedTypes, p.AdminID); err != nil {
		return domain.AdminStorageResponse{}, err
	}

	// Hot-update runtime storage signer/client settings
	reg := s.cfg.S3Region
	if in.Region != nil && *in.Region != "" {
		reg = *in.Region
	}
	secKey := s.cfg.S3SecretKey
	if strings.TrimSpace(in.NewSecretKey) != "" {
		secKey = strings.TrimSpace(in.NewSecretKey)
	}
	ttl := 15 * time.Minute
	if in.SignedURLTTLMinutes != nil && *in.SignedURLTTLMinutes > 0 {
		ttl = time.Duration(*in.SignedURLTTLMinutes) * time.Minute
	}
	_ = s.storage.UpdateConfig(repo.StorageConfigParams{
		Endpoint:       in.Endpoint,
		PublicEndpoint: s.cfg.S3PublicEndpoint,
		Region:         reg,
		Bucket:         in.Bucket,
		AccessKey:      s.cfg.S3AccessKey,
		SecretKey:      secKey,
		UsePathStyle:   s.cfg.S3UsePathStyle,
		SignedURLTTL:   ttl,
	})
	_ = s.storage.EnsureBucket(ctx)

	reason := strings.TrimSpace(in.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "storage_config",
		TargetLabel: fmt.Sprintf("%s (%s)", in.Bucket, in.Endpoint),
		Action:      "修改对象存储配置",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return s.GetStorage(ctx, p)
}

func (s *AdminService) TestStorage(ctx context.Context, p domain.AdminPrincipal) (domain.InfraTestResult, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.InfraTestResult{}, domain.ErrForbidden("仅平台超管或运维可测试对象存储")
	}
	lat, err := s.storage.TestReadWrite(ctx)
	s.adminInfraRepo.UpdateStorageTestStatus(ctx, err == nil)
	if err != nil {
		return domain.InfraTestResult{OK: false, LatencyMs: lat, Message: err.Error()}, nil
	}
	return domain.InfraTestResult{OK: true, LatencyMs: lat, Message: "对象存储读写测试通过"}, nil
}

func (s *AdminService) ListStorageOrphans(ctx context.Context, p domain.AdminPrincipal) (int, int64, []domain.StorageOrphanItem, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return 0, 0, nil, domain.ErrForbidden("仅平台超管或运维可查看孤儿文件")
	}
	return s.adminInfraRepo.ListOrphanObjects(ctx)
}

func (s *AdminService) CleanStorageOrphans(ctx context.Context, p domain.AdminPrincipal, guard domain.SensitiveActionGuard, objectIDs []string, clientIP string) (int, int64, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return 0, 0, domain.ErrForbidden("仅平台超管或运维可清理孤儿文件")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return 0, 0, err
	}
	cleaned, err := s.adminInfraRepo.MarkOrphansDeleted(ctx, objectIDs)
	if err != nil {
		return 0, 0, err
	}
	var freed int64
	for _, c := range cleaned {
		freed += c.SizeBytes
		_ = s.storage.RemoveObject(ctx, c.Bucket, c.ObjectKey)
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "storage_objects",
		TargetLabel: fmt.Sprintf("%d 个孤儿文件", len(cleaned)),
		Action:      fmt.Sprintf("清理孤儿存储对象 %d 个，释放 %d 字节", len(cleaned), freed),
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return len(cleaned), freed, nil
}

func (s *AdminService) GetMessaging(ctx context.Context, p domain.AdminPrincipal, page, pageSize int) (domain.AdminMessagingResponse, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.AdminMessagingResponse{}, domain.ErrForbidden("仅平台超管或运维可查看发信通道")
	}
	return s.adminInfraRepo.GetMessagingData(ctx, s.cfg.SMTPPassword != "", s.cfg.SMSAccessKey != "", page, pageSize, time.Now().UTC())
}

func (s *AdminService) TestMessaging(ctx context.Context, p domain.AdminPrincipal, channel, recipient, clientIP string) error {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.ErrForbidden("仅平台超管或运维可测试发信通道")
	}
	if channel != "email" && channel != "sms" {
		return domain.ErrValidation("通道仅支持 email 或 sms")
	}
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return domain.ErrValidation("请填写接收目标")
	}
	if channel == "email" {
		if _, err := mail.ParseAddress(recipient); err != nil {
			return domain.ErrValidation("测试邮箱格式不正确")
		}
	}
	masked := domain.MaskRecipient(channel, recipient)
	if channel == "sms" {
		errMsg := "短信发送通道未接入真实网关"
		_ = s.adminInfraRepo.InsertMessagingLog(ctx, channel, masked, "test_message", "failed", nil, &errMsg)
		return domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "短信发送通道尚未接入真实网关，无法发送测试短信")
	}
	if strings.TrimSpace(s.cfg.SMTPPassword) == "" {
		errMsg := "SMTP_PASSWORD 未配置"
		_ = s.adminInfraRepo.InsertMessagingLog(ctx, channel, masked, "test_message", "failed", nil, &errMsg)
		return domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "邮件通道未配置 SMTP_PASSWORD，无法发送测试邮件")
	}
	smtpCfg, err := s.adminInfraRepo.GetSMTPRuntimeConfig(ctx)
	if err != nil {
		return err
	}
	lat, sendErr := sendSMTPEmail(ctx, smtpCfg, s.cfg.SMTPPassword, recipient, "亲亲宝贝 · 发信通道测试", "这是一封来自亲亲宝贝管理后台的 SMTP 连通性测试邮件。")
	if sendErr != nil {
		_ = s.adminInfraRepo.InsertMessagingLog(ctx, channel, masked, "test_message", "failed", &lat, truncateErrSummary(sendErr))
		return domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "测试邮件发送失败: "+sendErr.Error())
	}
	if err := s.adminInfraRepo.InsertMessagingLog(ctx, channel, masked, "test_message", "delivered", &lat, nil); err != nil {
		return err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "messaging",
		TargetLabel: masked,
		Action:      "发送测试消息 (" + channel + ")",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminService) ListFamilies(ctx context.Context, q, status string, page, pageSize int) (int, []domain.AdminFamilyListItem, error) {
	return s.adminOpsRepo.ListFamilies(ctx, q, status, page, pageSize, time.Now().UTC())
}

func (s *AdminService) GetFamilyDetail(ctx context.Context, p domain.AdminPrincipal, familyCode, clientIP string) (domain.AdminFamilyDetail, error) {
	detail, famID, _, err := s.adminOpsRepo.GetFamilyDetail(ctx, familyCode, time.Now().UTC())
	if err != nil {
		return detail, err
	}
	resolveBabyAvatarURL(ctx, s.storage, detail.Baby)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleFamily,
		TargetType:  "family",
		TargetID:    famID,
		TargetLabel: fmt.Sprintf("%s (%s)", detail.Summary.Name, detail.Summary.FamilyCode),
		Action:      "查看家庭详情",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return detail, nil
}

func (s *AdminService) UpdateFamilyStatus(ctx context.Context, p domain.AdminPrincipal, familyCode, status string, guard domain.SensitiveActionGuard, clientIP string) error {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleSupport {
		return domain.ErrForbidden("仅平台超管或客服可停用/恢复家庭")
	}
	if status != domain.FamilyStatusActive && status != domain.FamilyStatusAttention && status != domain.FamilyStatusDisabled {
		return domain.ErrValidation("家庭状态枚举无效")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return err
	}
	famID, famName, memberIDs, err := s.adminOpsRepo.UpdateFamilyStatus(ctx, familyCode, status)
	if err != nil {
		return err
	}
	for _, mid := range memberIDs {
		_ = s.redis.SetMemberTokenVersion(ctx, mid, 999999999, s.cfg.JWTAccessTTL)
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleFamily,
		TargetType:  "family",
		TargetID:    famID,
		TargetLabel: fmt.Sprintf("%s (%s)", famName, familyCode),
		Action:      "变更家庭状态为 " + status,
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminService) RequestFamilyExport(ctx context.Context, p domain.AdminPrincipal, familyCode string, guard domain.SensitiveActionGuard, clientIP string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleSupport {
		return domain.OpsRequest{}, domain.ErrForbidden("仅平台超管或客服可申请导出家庭数据")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return domain.OpsRequest{}, err
	}
	if _, _, _, err := s.adminOpsRepo.GetFamilyDetail(ctx, familyCode, time.Now().UTC()); err != nil {
		return domain.OpsRequest{}, err
	}
	req, err := s.adminInfraRepo.CreateOpsRequest(ctx, domain.OpsTypeFamilyExport, &familyCode, strings.TrimSpace(guard.Reason), p.AdminID)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleFamily,
		TargetType:  "ops_request",
		TargetID:    req.ID,
		TargetLabel: familyCode,
		Action:      "提交家庭数据导出申请",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return req, nil
}

func (s *AdminService) ResetSuperAdminPassword(
	ctx context.Context,
	p domain.AdminPrincipal,
	familyCode, confirmFamilyCode, adminPassword, reason string,
	reasonDetail *string,
	ack bool,
	clientIP string,
) (domain.PasswordResetResult, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleSupport {
		return domain.PasswordResetResult{}, domain.ErrForbidden("仅平台超管或客服可重置家庭超管密码")
	}
	if !ack || strings.TrimSpace(confirmFamilyCode) != familyCode {
		return domain.PasswordResetResult{}, domain.ErrValidation("请核对 6 位家庭 ID 并勾选确认")
	}
	switch reason {
	case "forgot_password", "phone_or_email_changed", "suspected_compromise", "other":
	default:
		return domain.PasswordResetResult{}, domain.ErrValidation("重置原因枚举无效")
	}
	rec, err := s.adminAuthRepo.FindAdminByID(ctx, p.AdminID)
	if err != nil {
		return domain.PasswordResetResult{}, err
	}
	if !domain.VerifyPassword(rec.PasswordHash, adminPassword) {
		return domain.PasswordResetResult{}, domain.ErrUnauthorized("管理员密码验证失败")
	}

	tempPwd, err := domain.RandomStrongPassword(16)
	if err != nil {
		return domain.PasswordResetResult{}, err
	}
	tempHash, err := domain.HashPassword(tempPwd)
	if err != nil {
		return domain.PasswordResetResult{}, err
	}
	rawToken, err := domain.RandomURLToken(24)
	if err != nil {
		return domain.PasswordResetResult{}, err
	}
	now := time.Now().UTC()
	expiresAt := now.Add(24 * time.Hour)

	summary, famID, superAdminID, newVer, err := s.adminOpsRepo.CreateSuperAdminPasswordReset(
		ctx, familyCode, p.AdminID, p.Name, tempHash, domain.SHA256Hex(rawToken), reason, reasonDetail, expiresAt, now,
	)
	if err != nil {
		return domain.PasswordResetResult{}, err
	}
	_ = s.redis.SetMemberTokenVersion(ctx, superAdminID, newVer, s.cfg.JWTAccessTTL)

	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "family",
		TargetID:    famID,
		TargetLabel: fmt.Sprintf("%s (%s)", familyCode, summary.ResetNo),
		Action:      "生成家庭超级管理员密码重置链接并踢下线",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})

	return domain.PasswordResetResult{
		Summary:      summary,
		TempPassword: tempPwd,
		ResetURL:     fmt.Sprintf("%s/reset/%s", s.cfg.PublicBaseURL, rawToken),
	}, nil
}

func (s *AdminService) SendResetEmail(ctx context.Context, p domain.AdminPrincipal, resetID, clientIP string) error {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleSupport {
		return domain.ErrForbidden("仅平台超管或客服可发送重置邮件")
	}
	resetNo, famName, famCode, email, err := s.adminOpsRepo.GetResetEmailTarget(ctx, resetID)
	if err != nil {
		return err
	}
	masked := domain.MaskRecipient("email", email)
	if strings.TrimSpace(s.cfg.SMTPPassword) == "" {
		errMsg := "SMTP_PASSWORD 未配置"
		_ = s.adminInfraRepo.InsertMessagingLog(ctx, "email", masked, "password_reset", "failed", nil, &errMsg)
		return domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "邮件通道未配置 SMTP_PASSWORD，无法发送重置邮件")
	}
	smtpCfg, err := s.adminInfraRepo.GetSMTPRuntimeConfig(ctx)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("您的家庭「%s」（家庭 ID：%s）超级管理员密码重置工单 %s 已触发。请通过客服提供的安全重置链接完成新密码设置；若非本人申请，请立即联系平台客服。", famName, famCode, resetNo)
	lat, sendErr := sendSMTPEmail(ctx, smtpCfg, s.cfg.SMTPPassword, email, "亲亲宝贝 · 家庭超级管理员密码重置通知", body)
	if sendErr != nil {
		_ = s.adminInfraRepo.InsertMessagingLog(ctx, "email", masked, "password_reset", "failed", &lat, truncateErrSummary(sendErr))
		return domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "重置邮件发送失败: "+sendErr.Error())
	}
	if err := s.adminInfraRepo.InsertMessagingLog(ctx, "email", masked, "password_reset", "delivered", &lat, nil); err != nil {
		return err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "password_reset_link",
		TargetID:    resetID,
		TargetLabel: fmt.Sprintf("%s (%s / %s)", famName, famCode, resetNo),
		Action:      "发送超管重置邮件至绑定邮箱 " + masked,
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return nil
}

func (s *AdminService) ListMemberInvites(ctx context.Context, q, status string, page, pageSize int) (int, []domain.AdminMemberInviteItem, error) {
	return s.adminOpsRepo.ListMemberInvites(ctx, q, status, page, pageSize, time.Now().UTC())
}

func (s *AdminService) GetAdminRegistrationPolicy(ctx context.Context) (domain.AdminRegistrationPolicy, error) {
	return s.adminOpsRepo.GetAdminRegistrationPolicy(ctx)
}

func (s *AdminService) PatchRegistrationPolicy(
	ctx context.Context, p domain.AdminPrincipal,
	openReg *bool, closedTip *string, keepInvites, keepJoin, emailVerify, smsVerify *bool,
	clientIP string,
) (domain.AdminRegistrationPolicy, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.AdminRegistrationPolicy{}, domain.ErrForbidden("仅平台超管或运维可修改注册与准入策略")
	}
	if emailVerify != nil && *emailVerify && strings.TrimSpace(s.cfg.SMTPPassword) == "" {
		return domain.AdminRegistrationPolicy{}, domain.ErrValidation("未配置 SMTP_PASSWORD 邮件通道密钥，无法开启邮箱验证")
	}
	if smsVerify != nil && *smsVerify {
		return domain.AdminRegistrationPolicy{}, domain.ErrValidation("尚未接入真实短信网关，无法开启短信验证")
	}
	if closedTip != nil {
		trimmed := strings.TrimSpace(*closedTip)
		if utf8.RuneCountInString(trimmed) > 40 {
			return domain.AdminRegistrationPolicy{}, domain.ErrValidation("关闭注册提示文案最多 40 字")
		}
		closedTip = &trimmed
	}
	if err := s.adminOpsRepo.PatchRegistrationPolicy(ctx, openReg, closedTip, keepInvites, keepJoin, emailVerify, smsVerify, p.AdminID); err != nil {
		return domain.AdminRegistrationPolicy{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleInvite,
		TargetType:  "platform_settings",
		TargetLabel: "注册与准入策略",
		Action:      "更新开放注册与验证开关",
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return s.adminOpsRepo.GetAdminRegistrationPolicy(ctx)
}

func (s *AdminService) ListRegistrationInvites(ctx context.Context, q, status string, page, pageSize int) (domain.RegInviteStats, int, []domain.RegistrationInviteItem, error) {
	return s.adminOpsRepo.ListRegistrationInvites(ctx, q, status, s.cfg.PublicBaseURL, page, pageSize, time.Now().UTC())
}

func (s *AdminService) CreateRegistrationInvite(ctx context.Context, p domain.AdminPrincipal, expiryHours, maxUses int, note, clientIP string) (domain.RegistrationInviteItem, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.RegistrationInviteItem{}, domain.ErrForbidden("仅平台超管或运维可创建注册邀请")
	}
	if expiryHours < 1 || expiryHours > 720 {
		return domain.RegistrationInviteItem{}, domain.ErrValidation("有效期需在 1–720 小时之间")
	}
	if maxUses < 1 || maxUses > 20 {
		return domain.RegistrationInviteItem{}, domain.ErrValidation("生效次数需在 1–20 次之间")
	}
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n < 1 || n > 60 {
		return domain.RegistrationInviteItem{}, domain.ErrValidation("用途备注需在 1–60 字之间")
	}
	code, err := domain.RandomAlphaNumCode(8)
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	now := time.Now().UTC()
	item, err := s.adminOpsRepo.CreateRegistrationInvite(ctx, code, note, maxUses, now.Add(time.Duration(expiryHours)*time.Hour), p.AdminID, s.cfg.PublicBaseURL, now)
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleInvite,
		TargetType:  "registration_invite",
		TargetID:    item.ID,
		TargetLabel: fmt.Sprintf("%s (%s)", item.InviteNo, item.Code),
		Action:      fmt.Sprintf("创建注册邀请（%d次 / %d小时）", maxUses, expiryHours),
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return item, nil
}

func (s *AdminService) ExtendRegistrationInvite(ctx context.Context, p domain.AdminPrincipal, inviteID string, extendHours int, clientIP string) (domain.RegistrationInviteItem, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.RegistrationInviteItem{}, domain.ErrForbidden("仅平台超管或运维可延期注册邀请")
	}
	if extendHours != 24 && extendHours != 72 && extendHours != 168 {
		return domain.RegistrationInviteItem{}, domain.ErrValidation("延期小时数仅支持 24 / 72 / 168")
	}
	item, err := s.adminOpsRepo.ExtendRegistrationInvite(ctx, inviteID, extendHours, s.cfg.PublicBaseURL, time.Now().UTC())
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleInvite,
		TargetType:  "registration_invite",
		TargetID:    item.ID,
		TargetLabel: item.InviteNo,
		Action:      fmt.Sprintf("延期注册邀请 %d 小时", extendHours),
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return item, nil
}

func (s *AdminService) RevokeRegistrationInvite(ctx context.Context, p domain.AdminPrincipal, inviteID, clientIP string) (domain.RegistrationInviteItem, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.RegistrationInviteItem{}, domain.ErrForbidden("仅平台超管或运维可撤销注册邀请")
	}
	item, err := s.adminOpsRepo.RevokeRegistrationInvite(ctx, inviteID, p.AdminID, s.cfg.PublicBaseURL, time.Now().UTC())
	if err != nil {
		return domain.RegistrationInviteItem{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleInvite,
		TargetType:  "registration_invite",
		TargetID:    item.ID,
		TargetLabel: item.InviteNo,
		Action:      "撤销注册邀请",
		RiskLevel:   domain.RiskHigh,
		IPAddress:   clientIP,
	})
	return item, nil
}

func (s *AdminService) ListOpsRequests(ctx context.Context, p domain.AdminPrincipal, reqType, status string, page, pageSize int) (int, []domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return 0, nil, domain.ErrForbidden("无权查看运维申请单")
	}
	return s.adminInfraRepo.ListOpsRequests(ctx, reqType, status, page, pageSize)
}

func (s *AdminService) GetOpsRequest(ctx context.Context, p domain.AdminPrincipal, requestID string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.OpsRequest{}, domain.ErrForbidden("无权查看运维申请单")
	}
	return s.adminInfraRepo.GetOpsRequest(ctx, requestID)
}

func (s *AdminService) ApproveOpsRequest(ctx context.Context, p domain.AdminPrincipal, requestID string, guard domain.SensitiveActionGuard, clientIP string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.OpsRequest{}, domain.ErrForbidden("仅平台超级管理员可审批运维申请")
	}
	if err := s.verifySensitiveGuard(ctx, p, guard); err != nil {
		return domain.OpsRequest{}, err
	}
	req, err := s.adminInfraRepo.ApproveOrRejectOpsRequest(ctx, requestID, p.AdminID, true, strings.TrimSpace(guard.Reason))
	if err != nil {
		return domain.OpsRequest{}, err
	}
	reason := strings.TrimSpace(guard.Reason)
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "ops_request",
		TargetID:    req.ID,
		TargetLabel: req.RequestType,
		Action:      "审批通过运维申请",
		RiskLevel:   domain.RiskHigh,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return req, nil
}

func (s *AdminService) RejectOpsRequest(ctx context.Context, p domain.AdminPrincipal, requestID, reason, clientIP string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper {
		return domain.OpsRequest{}, domain.ErrForbidden("仅平台超级管理员可驳回运维申请")
	}
	reason = strings.TrimSpace(reason)
	if n := utf8.RuneCountInString(reason); n < 4 || n > 300 {
		return domain.OpsRequest{}, domain.ErrValidation("驳回原因需在 4–300 字之间")
	}
	req, err := s.adminInfraRepo.ApproveOrRejectOpsRequest(ctx, requestID, p.AdminID, false, reason)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "ops_request",
		TargetID:    req.ID,
		TargetLabel: req.RequestType,
		Action:      "驳回运维申请",
		RiskLevel:   domain.RiskMedium,
		Reason:      &reason,
		IPAddress:   clientIP,
	})
	return req, nil
}

func (s *AdminService) CompleteOpsRequest(ctx context.Context, p domain.AdminPrincipal, requestID, resultNote, clientIP string) (domain.OpsRequest, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.OpsRequest{}, domain.ErrForbidden("仅平台超管或运维可标记完成")
	}
	cur, err := s.adminInfraRepo.GetOpsRequest(ctx, requestID)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	if cur.Status != domain.OpsStatusApproved {
		return domain.OpsRequest{}, domain.ErrConflict(domain.ErrCodeConflict, "仅已审批通过的申请单可标记完成")
	}

	if cur.RequestType == domain.OpsTypeManualBackup {
		startedAt := time.Now().UTC()
		runner := s.backupRunner
		if runner == nil {
			runner = defaultPGDumpRunner
		}
		dumpBytes, dumpErr := runner(ctx, s.cfg.DatabaseURL)
		if dumpErr != nil || len(dumpBytes) == 0 {
			durMs := elapsedMs(startedAt)
			_, _ = s.adminInfraRepo.RecordDBBackup(ctx, "manual", "", "", 0, durMs, "failed", startedAt, time.Now().UTC())
			errDesc := "输出为空"
			if dumpErr != nil {
				errDesc = dumpErr.Error()
			}
			_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
				ActorType:   "admin",
				ActorID:     &p.AdminID,
				ActorLabel:  p.Name,
				Module:      domain.AuditModuleConfig,
				TargetType:  "ops_request",
				TargetID:    cur.ID,
				TargetLabel: cur.RequestType,
				Action:      "执行手动备份失败",
				RiskLevel:   domain.RiskHigh,
				Reason:      &errDesc,
				IPAddress:   clientIP,
			})
			return domain.OpsRequest{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "数据库手动备份执行失败: "+errDesc)
		}

		objectKey := fmt.Sprintf("backups/manual-%s-%s.dump", cur.ID[:8], startedAt.Format("20060102T150405Z"))
		if s.storage == nil {
			durMs := elapsedMs(startedAt)
			_, _ = s.adminInfraRepo.RecordDBBackup(ctx, "manual", "", "", 0, durMs, "failed", startedAt, time.Now().UTC())
			return domain.OpsRequest{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "对象存储未就绪，无法归档备份文件")
		}
		bucket, upErr := s.storage.PutObjectBytes(ctx, objectKey, "application/octet-stream", dumpBytes)
		durMs := elapsedMs(startedAt)
		if upErr != nil {
			_, _ = s.adminInfraRepo.RecordDBBackup(ctx, "manual", "", "", 0, durMs, "failed", startedAt, time.Now().UTC())
			return domain.OpsRequest{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "备份文件上传对象存储失败: "+upErr.Error())
		}
		if _, err := s.adminInfraRepo.RecordDBBackup(ctx, "manual", bucket, objectKey, int64(len(dumpBytes)), durMs, "success", startedAt, time.Now().UTC()); err != nil {
			return domain.OpsRequest{}, err
		}
	}

	req, err := s.adminInfraRepo.CompleteOpsRequest(ctx, requestID, strings.TrimSpace(resultNote))
	if err != nil {
		return domain.OpsRequest{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "ops_request",
		TargetID:    req.ID,
		TargetLabel: req.RequestType,
		Action:      "标记运维申请已完成",
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return req, nil
}

func (s *AdminService) ListVaccines(ctx context.Context, q, category, enabled string, page, pageSize int) (int, []domain.VaccineCatalogItem, error) {
	return s.adminOpsRepo.ListVaccineCatalog(ctx, q, category, enabled, page, pageSize)
}

func (s *AdminService) CreateVaccine(ctx context.Context, p domain.AdminPrincipal, req domain.CreateVaccineCatalogRequest, clientIP string) (domain.VaccineCatalogItem, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.VaccineCatalogItem{}, domain.ErrForbidden("仅平台超管或运维可维护疫苗目录")
	}
	req.Code = strings.TrimSpace(req.Code)
	req.Name = strings.TrimSpace(req.Name)
	req.RecommendedAgeDesc = strings.TrimSpace(req.RecommendedAgeDesc)
	if !vaccineCodeRe.MatchString(req.Code) {
		return domain.VaccineCatalogItem{}, domain.ErrValidation("疫苗编码须为 2–40 位小写字母/数字/下划线")
	}
	if utf8.RuneCountInString(req.Name) < 1 || utf8.RuneCountInString(req.Name) > 40 {
		return domain.VaccineCatalogItem{}, domain.ErrValidation("疫苗名称长度需在 1–40 字之间")
	}
	if req.TotalDoses < 1 || req.TotalDoses > 12 {
		return domain.VaccineCatalogItem{}, domain.ErrValidation("总针数需在 1–12 之间")
	}
	item, err := s.adminOpsRepo.CreateVaccineCatalog(ctx, req)
	if err != nil {
		return domain.VaccineCatalogItem{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleContent,
		TargetType:  "vaccine_catalog",
		TargetID:    item.ID,
		TargetLabel: item.Name,
		Action:      "新增标准疫苗目录条目",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return item, nil
}

func (s *AdminService) UpdateVaccine(ctx context.Context, p domain.AdminPrincipal, vaccineID string, req domain.UpdateVaccineCatalogRequest, clientIP string) (domain.VaccineCatalogItem, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return domain.VaccineCatalogItem{}, domain.ErrForbidden("仅平台超管或运维可维护疫苗目录")
	}
	item, err := s.adminOpsRepo.UpdateVaccineCatalog(ctx, vaccineID, req)
	if err != nil {
		return domain.VaccineCatalogItem{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleContent,
		TargetType:  "vaccine_catalog",
		TargetID:    item.ID,
		TargetLabel: item.Name,
		Action:      "更新标准疫苗目录条目",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return item, nil
}

func (s *AdminService) ImportVaccinesCSV(ctx context.Context, p domain.AdminPrincipal, csvData []byte, clientIP string) (int, int, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return 0, 0, domain.ErrForbidden("仅平台超管或运维可导入疫苗目录")
	}
	if len(csvData) == 0 || len(csvData) > domain.MaxImportCSVBytes {
		return 0, 0, domain.ErrValidation("CSV 文件大小须在 1B–2MB 之间")
	}
	// Strip UTF-8 BOM if present
	csvData = bytes.TrimPrefix(csvData, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bytes.NewReader(csvData))
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil && err != io.EOF {
		return 0, 0, domain.ErrValidation("CSV 解析失败: " + err.Error())
	}
	if len(records) == 0 {
		return 0, 0, domain.ErrValidation("CSV 内容为空")
	}

	var parsed []domain.CreateVaccineCatalogRequest
	startIdx := 0
	// Skip header row if first cell looks like header
	first := strings.ToLower(strings.TrimSpace(records[0][0]))
	if first == "code" || first == "编码" || first == "name" || first == "名称" || first == "疫苗名称" {
		startIdx = 1
	}

	dataRows := records[startIdx:]
	if len(dataRows) > domain.MaxImportCSVRows {
		return 0, 0, domain.ErrValidation("单次导入最多 200 行")
	}

	for _, row := range dataRows {
		if len(row) < 5 {
			continue
		}
		code := strings.TrimSpace(row[0])
		name := strings.TrimSpace(row[1])
		isFree := strings.EqualFold(strings.TrimSpace(row[2]), "true") || strings.TrimSpace(row[2]) == "1" || strings.Contains(row[2], "免费") || strings.Contains(row[2], "一类")
		doses, err := strconv.Atoi(strings.TrimSpace(row[3]))
		if err != nil || doses < 1 || doses > 12 || !vaccineCodeRe.MatchString(code) || name == "" {
			continue
		}
		ageDesc := strings.TrimSpace(row[4])
		if ageDesc == "" {
			ageDesc = "按接种门诊指引"
		}
		var months []int
		if len(row) > 5 && strings.TrimSpace(row[5]) != "" {
			for _, part := range strings.Split(strings.Trim(row[5], "[] "), "|") {
				for _, sub := range strings.Split(part, ",") {
					if m, err := strconv.Atoi(strings.TrimSpace(sub)); err == nil && m >= 0 {
						months = append(months, m)
					}
				}
			}
		}
		pop := "全部儿童"
		if len(row) > 6 && strings.TrimSpace(row[6]) != "" {
			pop = strings.TrimSpace(row[6])
		}
		enabled := true
		if len(row) > 7 && strings.EqualFold(strings.TrimSpace(row[7]), "false") {
			enabled = false
		}
		var note, reminder *string
		if len(row) > 8 && strings.TrimSpace(row[8]) != "" {
			v := strings.TrimSpace(row[8])
			note = &v
		}
		if len(row) > 9 && strings.TrimSpace(row[9]) != "" {
			v := strings.TrimSpace(row[9])
			reminder = &v
		}
		parsed = append(parsed, domain.CreateVaccineCatalogRequest{
			Code:                 code,
			Name:                 name,
			IsFree:               isFree,
			TotalDoses:           doses,
			RecommendedAgeDesc:   ageDesc,
			DoseScheduleMonths:   months,
			ApplicablePopulation: pop,
			IsEnabled:            &enabled,
			Note:                 note,
			SpecialReminder:      reminder,
		})
	}

	imported, skipped, err := s.adminOpsRepo.ImportVaccineCatalogRows(ctx, parsed)
	if err != nil {
		return 0, 0, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleContent,
		TargetType:  "vaccine_catalog",
		TargetLabel: "CSV 批量导入",
		Action:      fmt.Sprintf("批量导入疫苗目录（导入 %d 条，跳过 %d 条）", imported, skipped),
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return imported, skipped, nil
}

func (s *AdminService) ListFeedback(ctx context.Context, q, status string, page, pageSize int) (domain.FeedbackStatusCounts, int, []domain.AdminFeedbackTicket, error) {
	return s.adminOpsRepo.ListAdminFeedback(ctx, q, status, page, pageSize)
}

func (s *AdminService) PatchFeedback(ctx context.Context, p domain.AdminPrincipal, ticketID string, status, internalNote *string, clientIP string) (domain.AdminFeedbackTicket, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleSupport {
		return domain.AdminFeedbackTicket{}, domain.ErrForbidden("仅平台超管或客服可处理反馈")
	}
	if status != nil && *status != "pending" && *status != "in_progress" && *status != "resolved" {
		return domain.AdminFeedbackTicket{}, domain.ErrValidation("反馈状态枚举无效")
	}
	if internalNote != nil && utf8.RuneCountInString(*internalNote) > 1000 {
		return domain.AdminFeedbackTicket{}, domain.ErrValidation("内部备注最多 1000 字")
	}
	ticket, err := s.adminOpsRepo.PatchFeedbackTicket(ctx, ticketID, status, internalNote)
	if err != nil {
		return domain.AdminFeedbackTicket{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleContent,
		TargetType:  "feedback_ticket",
		TargetID:    ticket.ID,
		TargetLabel: ticket.TicketNo,
		Action:      "更新反馈工单状态/内部备注",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return ticket, nil
}

func (s *AdminService) ReplyFeedback(ctx context.Context, p domain.AdminPrincipal, ticketID, content, clientIP string) (domain.AdminFeedbackTicket, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleSupport {
		return domain.AdminFeedbackTicket{}, domain.ErrForbidden("仅平台超管或客服可回复反馈")
	}
	content = strings.TrimSpace(content)
	if n := utf8.RuneCountInString(content); n < 1 || n > 1000 {
		return domain.AdminFeedbackTicket{}, domain.ErrValidation("回复内容需在 1–1000 字之间")
	}
	ticket, err := s.adminOpsRepo.AddFeedbackReply(ctx, ticketID, p.AdminID, p.Name+" · 官方客服", content)
	if err != nil {
		return domain.AdminFeedbackTicket{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleContent,
		TargetType:  "feedback_ticket",
		TargetID:    ticket.ID,
		TargetLabel: ticket.TicketNo,
		Action:      "回复用户反馈",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return ticket, nil
}

func (s *AdminService) ListAuditLogs(ctx context.Context, q, module, riskLevel string, page, pageSize int) (int, []domain.AuditLogItem, error) {
	return s.adminOpsRepo.ListAuditLogs(ctx, q, module, riskLevel, page, pageSize)
}

func (s *AdminService) ExportAuditLogsCSV(ctx context.Context, p domain.AdminPrincipal, q, module, riskLevel, startDateStr, endDateStr string, limit int, clientIP string) ([]byte, error) {
	if p.Role != domain.AdminRolePlatformSuper && p.Role != domain.AdminRoleOps {
		return nil, domain.ErrForbidden("仅平台超管或运维可导出审计日志")
	}
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	var startT, endT *time.Time
	if strings.TrimSpace(startDateStr) != "" {
		t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(startDateStr), loc)
		if err != nil {
			return nil, domain.ErrValidation("start_date 须为 YYYY-MM-DD")
		}
		u := t.UTC()
		startT = &u
	}
	if strings.TrimSpace(endDateStr) != "" {
		t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(endDateStr), loc)
		if err != nil {
			return nil, domain.ErrValidation("end_date 须为 YYYY-MM-DD")
		}
		u := t.AddDate(0, 0, 1).UTC()
		endT = &u
	}

	items, err := s.adminOpsRepo.ExportAuditLogs(ctx, q, module, riskLevel, startT, endT, limit)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // UTF-8 BOM for Excel
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"时间", "操作人", "模块", "对象", "动作", "风险等级", "原因", "IP"})
	for _, it := range items {
		reason := ""
		if it.Reason != nil {
			reason = *it.Reason
		}
		ip := ""
		if it.IPAddress != nil {
			ip = *it.IPAddress
		}
		_ = w.Write([]string{
			domain.SanitizeCSVCell(it.CreatedAt.In(loc).Format("2006-01-02 15:04:05")),
			domain.SanitizeCSVCell(it.ActorLabel),
			domain.SanitizeCSVCell(it.Module),
			domain.SanitizeCSVCell(it.TargetLabel),
			domain.SanitizeCSVCell(it.Action),
			domain.SanitizeCSVCell(it.RiskLevel),
			domain.SanitizeCSVCell(reason),
			domain.SanitizeCSVCell(ip),
		})
	}
	w.Flush()

	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleAccount,
		TargetType:  "audit_logs",
		TargetLabel: fmt.Sprintf("导出 %d 条操作日志", len(items)),
		Action:      "导出操作日志 CSV",
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return buf.Bytes(), w.Error()
}

func (s *AdminService) GetSettings(ctx context.Context) (domain.AdminSystemSettings, error) {
	return s.adminOpsRepo.GetSystemSettings(ctx)
}

func (s *AdminService) UpdateSettings(ctx context.Context, p domain.AdminPrincipal, req domain.UpdateAdminSystemSettingsRequest, clientIP string) (domain.AdminSystemSettings, error) {
	if req.DisabledFamilyRetentionDays != nil {
		d := *req.DisabledFamilyRetentionDays
		if d != 90 && d != 180 && d != 365 {
			return domain.AdminSystemSettings{}, domain.ErrValidation("停用家庭保留天数仅支持 90 / 180 / 365")
		}
	}
	settings, err := s.adminOpsRepo.UpdateSystemSettings(ctx, req, p.AdminID)
	if err != nil {
		return domain.AdminSystemSettings{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "platform_settings",
		TargetLabel: "管理后台系统设置",
		Action:      "更新通知偏好与数据保留策略",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return settings, nil
}

func isOpsOrSuper(role string) bool {
	return role == domain.AdminRolePlatformSuper || role == domain.AdminRoleOps
}

func (s *AdminService) ListMilestoneCatalog(ctx context.Context) ([]domain.MilestoneCatalogItem, error) {
	return s.adminOpsRepo.ListMilestoneCatalog(ctx)
}

func (s *AdminService) CreateMilestoneCatalog(
	ctx context.Context, p domain.AdminPrincipal,
	code, title, stageLabel string, minMonth, maxMonth int, desc *string, sortOrder int, isEnabled bool, clientIP string,
) (domain.MilestoneCatalogItem, error) {
	if !isOpsOrSuper(p.Role) {
		return domain.MilestoneCatalogItem{}, domain.ErrForbidden("仅平台超管或运维可维护里程碑目录")
	}
	code = strings.TrimSpace(code)
	title = strings.TrimSpace(title)
	stageLabel = strings.TrimSpace(stageLabel)
	if !vaccineCodeRe.MatchString(code) {
		return domain.MilestoneCatalogItem{}, domain.ErrValidation("里程碑编码须为 2–40 位小写字母/数字/下划线")
	}
	if n := utf8.RuneCountInString(title); n < 1 || n > 40 {
		return domain.MilestoneCatalogItem{}, domain.ErrValidation("里程碑标题需在 1–40 字之间")
	}
	if n := utf8.RuneCountInString(stageLabel); n < 1 || n > 32 {
		return domain.MilestoneCatalogItem{}, domain.ErrValidation("阶段标签需在 1–32 字之间")
	}
	if minMonth < 0 || maxMonth < minMonth || maxMonth > 72 {
		return domain.MilestoneCatalogItem{}, domain.ErrValidation("月龄范围须满足 0 <= min_month <= max_month <= 72")
	}
	it, err := s.adminOpsRepo.CreateMilestoneCatalog(ctx, code, title, stageLabel, minMonth, maxMonth, desc, sortOrder, isEnabled)
	if err != nil {
		return it, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleContent,
		TargetType:  "milestone_catalog",
		TargetID:    it.ID,
		TargetLabel: fmt.Sprintf("%s (%s)", it.Title, it.Code),
		Action:      "新增成长里程碑参考项",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return it, nil
}

func (s *AdminService) UpdateMilestoneCatalog(
	ctx context.Context, p domain.AdminPrincipal, id string,
	title, stageLabel *string, minMonth, maxMonth *int, desc *string, sortOrder *int, isEnabled *bool, clientIP string,
) (domain.MilestoneCatalogItem, error) {
	if !isOpsOrSuper(p.Role) {
		return domain.MilestoneCatalogItem{}, domain.ErrForbidden("仅平台超管或运维可维护里程碑目录")
	}
	if title != nil {
		t := strings.TrimSpace(*title)
		if n := utf8.RuneCountInString(t); n < 1 || n > 40 {
			return domain.MilestoneCatalogItem{}, domain.ErrValidation("里程碑标题需在 1–40 字之间")
		}
		title = &t
	}
	if stageLabel != nil {
		sl := strings.TrimSpace(*stageLabel)
		if n := utf8.RuneCountInString(sl); n < 1 || n > 32 {
			return domain.MilestoneCatalogItem{}, domain.ErrValidation("阶段标签需在 1–32 字之间")
		}
		stageLabel = &sl
	}
	if minMonth != nil && (*minMonth < 0 || *minMonth > 72) {
		return domain.MilestoneCatalogItem{}, domain.ErrValidation("min_month 须在 0–72 之间")
	}
	if maxMonth != nil && (*maxMonth < 0 || *maxMonth > 72) {
		return domain.MilestoneCatalogItem{}, domain.ErrValidation("max_month 须在 0–72 之间")
	}
	if minMonth != nil && maxMonth != nil && *maxMonth < *minMonth {
		return domain.MilestoneCatalogItem{}, domain.ErrValidation("月龄范围须满足 min_month <= max_month")
	}
	it, err := s.adminOpsRepo.UpdateMilestoneCatalog(ctx, id, title, stageLabel, minMonth, maxMonth, desc, sortOrder, isEnabled)
	if err != nil {
		return it, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleContent,
		TargetType:  "milestone_catalog",
		TargetID:    it.ID,
		TargetLabel: fmt.Sprintf("%s (%s)", it.Title, it.Code),
		Action:      "更新成长里程碑参考项",
		RiskLevel:   domain.RiskLow,
		IPAddress:   clientIP,
	})
	return it, nil
}

func (s *AdminService) GetVoiceStats(ctx context.Context) (domain.AdminVoiceStatsResponse, error) {
	if s.voiceRepo == nil {
		return domain.AdminVoiceStatsResponse{Enabled: true, DailyQuotaPerFamily: 100}, nil
	}
	return s.voiceRepo.GetVoiceStats24h(ctx, time.Now().UTC())
}

func (s *AdminService) UpdateVoiceSettings(ctx context.Context, p domain.AdminPrincipal, enabled *bool, dailyQuota *int, clientIP string) (domain.AdminVoiceStatsResponse, error) {
	if !isOpsOrSuper(p.Role) {
		return domain.AdminVoiceStatsResponse{}, domain.ErrForbidden("仅平台超管或运维可修改 AI 语音配置")
	}
	if dailyQuota != nil && (*dailyQuota < 1 || *dailyQuota > 5000) {
		return domain.AdminVoiceStatsResponse{}, domain.ErrValidation("每日配额须在 1–5000 之间")
	}
	if s.voiceRepo == nil {
		return domain.AdminVoiceStatsResponse{}, domain.NewAppError(http.StatusServiceUnavailable, domain.ErrCodeInternal, "VoiceRepo 未初始化")
	}
	if err := s.voiceRepo.UpdateVoiceSettings(ctx, enabled, dailyQuota, p.AdminID); err != nil {
		return domain.AdminVoiceStatsResponse{}, err
	}
	_ = repo.InsertAuditLog(ctx, s.pg.Pool, repo.AuditEntry{
		ActorType:   "admin",
		ActorID:     &p.AdminID,
		ActorLabel:  p.Name,
		Module:      domain.AuditModuleConfig,
		TargetType:  "platform_settings",
		TargetLabel: "AI 语音快记开关与配额",
		Action:      "更新 AI 语音快记配置",
		RiskLevel:   domain.RiskMedium,
		IPAddress:   clientIP,
	})
	return s.voiceRepo.GetVoiceStats24h(ctx, time.Now().UTC())
}
