package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/jackc/pgx/v5"
)

type AdminInfraRepo struct {
	pg *Postgres
}

func NewAdminInfraRepo(pg *Postgres) *AdminInfraRepo {
	return &AdminInfraRepo{pg: pg}
}

func (r *AdminInfraRepo) BootstrapInfraConfigs(ctx context.Context, dbHost string, dbPort int, dbName, dbUser string, s3Bucket, s3Endpoint, s3Region string) error {
	var dbCnt int
	if err := r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM db_connection_configs WHERE is_active = TRUE`).Scan(&dbCnt); err == nil && dbCnt == 0 {
		_, _ = r.pg.Pool.Exec(ctx, `
			INSERT INTO db_connection_configs (
				engine, engine_version, host, port, db_name, db_user,
				pool_min, pool_max, secret_ref, pending_restart, is_active, last_test_status, last_tested_at
			) VALUES ('postgresql', '16.2', $1, $2, $3, $4, 4, 30, 'env:POSTGRES_PASSWORD', FALSE, TRUE, 'ok', clock_timestamp())
		`, dbHost, dbPort, dbName, dbUser)
	}

	var s3Cnt int
	if err := r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM storage_configs WHERE is_active = TRUE`).Scan(&s3Cnt); err == nil && s3Cnt == 0 {
		_, _ = r.pg.Pool.Exec(ctx, `
			INSERT INTO storage_configs (
				vendor, bucket, endpoint, region, signed_url_ttl_minutes, max_file_mb,
				allowed_types, secret_ref, is_active, last_test_status, last_tested_at
			) VALUES ('s3_minio', $1, $2, $3, 15, 5, 'JPG / PNG / WebP', 'env:S3_SECRET_KEY', TRUE, 'ok', clock_timestamp())
		`, s3Bucket, s3Endpoint, s3Region)
	}
	return nil
}

func (r *AdminInfraRepo) QueryDashboardData(ctx context.Context, days int, now time.Time) (domain.DashboardKPIs, []domain.RecordDistItem, []domain.DailyTrendItem, error) {
	if days != 14 && days != 30 {
		days = 7
	}
	loc := domain.LoadLocation(domain.DefaultTimeZone)
	todayLocal := now.In(loc)
	todayStart := time.Date(todayLocal.Year(), todayLocal.Month(), todayLocal.Day(), 0, 0, 0, 0, loc).UTC()
	todayEnd := todayStart.AddDate(0, 0, 1)

	var kpis domain.DashboardKPIs
	_ = r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM families`).Scan(&kpis.TotalFamilies)
	_ = r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM families WHERE last_active_at >= $1`, now.Add(-7*24*time.Hour)).Scan(&kpis.Active7DFamilies)
	_ = r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM care_records WHERE is_deleted = FALSE AND created_at >= $1 AND created_at < $2`, todayStart, todayEnd).Scan(&kpis.TodayRecords)
	_ = r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM feedback_tickets WHERE status IN ('pending', 'in_progress')`).Scan(&kpis.PendingFeedback)

	distMap := map[string]int{
		domain.CareCategoryFeeding:    0,
		domain.CareCategoryDiaper:     0,
		domain.CareCategorySleep:      0,
		domain.CareCategoryStatusNote: 0,
	}
	dRows, err := r.pg.Pool.Query(ctx, `
		SELECT category, count(*)::int
		FROM care_records
		WHERE is_deleted = FALSE
		GROUP BY category
	`)
	if err == nil {
		for dRows.Next() {
			var cat string
			var cnt int
			if err := dRows.Scan(&cat, &cnt); err == nil {
				distMap[cat] = cnt
			}
		}
		dRows.Close()
	}
	dist := []domain.RecordDistItem{
		{Category: domain.CareCategoryFeeding, Count: distMap[domain.CareCategoryFeeding]},
		{Category: domain.CareCategoryDiaper, Count: distMap[domain.CareCategoryDiaper]},
		{Category: domain.CareCategorySleep, Count: distMap[domain.CareCategorySleep]},
		{Category: domain.CareCategoryStatusNote, Count: distMap[domain.CareCategoryStatusNote]},
	}

	rangeStart := todayStart.AddDate(0, 0, -(days - 1))
	tRows, err := r.pg.Pool.Query(ctx, `
		SELECT
			to_char((created_at AT TIME ZONE 'Asia/Shanghai')::date, 'YYYY-MM-DD') AS d,
			count(*)::int AS rec_cnt,
			count(DISTINCT family_id)::int AS fam_cnt
		FROM care_records
		WHERE is_deleted = FALSE AND created_at >= $1 AND created_at < $2
		GROUP BY 1
	`, rangeStart, todayEnd)
	trendMap := map[string]domain.DailyTrendItem{}
	if err == nil {
		for tRows.Next() {
			var it domain.DailyTrendItem
			if err := tRows.Scan(&it.Date, &it.RecordsCount, &it.ActiveFamilies); err == nil {
				trendMap[it.Date] = it
			}
		}
		tRows.Close()
	}

	trends := make([]domain.DailyTrendItem, 0, days)
	for i := days - 1; i >= 0; i-- {
		dk := todayLocal.AddDate(0, 0, -i).Format("2006-01-02")
		if item, ok := trendMap[dk]; ok {
			trends = append(trends, item)
		} else {
			trends = append(trends, domain.DailyTrendItem{Date: dk})
		}
	}
	return kpis, dist, trends, nil
}

func (r *AdminInfraRepo) GetDatabaseConfigAndBackups(ctx context.Context, hasPassword bool) (domain.DatabaseConfigView, []domain.DatabaseBackup, error) {
	var cfg domain.DatabaseConfigView
	var updBy *string
	var updAt time.Time
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			d.engine, d.engine_version, d.host, d.port, d.db_name, d.db_user,
			d.pool_min, d.pool_max, d.pending_restart, u.name, d.updated_at
		FROM db_connection_configs d
		LEFT JOIN admin_users u ON u.id = d.updated_by
		WHERE d.is_active = TRUE
		LIMIT 1
	`).Scan(
		&cfg.Engine, &cfg.EngineVersion, &cfg.Host, &cfg.Port, &cfg.DBName, &cfg.DBUser,
		&cfg.PoolMin, &cfg.PoolMax, &cfg.PendingRestart, &updBy, &updAt,
	)
	if IsNoRows(err) {
		cfg = domain.DatabaseConfigView{
			Engine: "postgresql", EngineVersion: "16.2", Host: "127.0.0.1", Port: 5433,
			DBName: "dear_baby", DBUser: "dearbaby", PoolMin: 4, PoolMax: 30,
		}
	} else if err != nil {
		return cfg, nil, err
	}
	cfg.PoolSummary = fmt.Sprintf("min %d / max %d", cfg.PoolMin, cfg.PoolMax)
	cfg.MigrationVersion = r.pg.CurrentMigrationVersion(ctx)
	cfg.PasswordConfigured = hasPassword
	if updBy != nil {
		cfg.UpdatedSummary = fmt.Sprintf("%s · %s", *updBy, updAt.Format("2006-01-02 15:04"))
	} else if !updAt.IsZero() {
		cfg.UpdatedSummary = fmt.Sprintf("系统默认 · %s", updAt.Format("2006-01-02 15:04"))
	}

	bRows, err := r.pg.Pool.Query(ctx, `
		SELECT id, backup_type, size_bytes, duration_ms, status, started_at
		FROM db_backups
		ORDER BY started_at DESC
		LIMIT 20
	`)
	if err != nil {
		return cfg, nil, err
	}
	defer bRows.Close()
	backups := make([]domain.DatabaseBackup, 0)
	for bRows.Next() {
		var b domain.DatabaseBackup
		if err := bRows.Scan(&b.ID, &b.BackupType, &b.SizeBytes, &b.DurationMs, &b.Status, &b.StartedAt); err != nil {
			return cfg, nil, err
		}
		backups = append(backups, b)
	}
	return cfg, backups, bRows.Err()
}

func (r *AdminInfraRepo) UpdateDatabaseConfig(ctx context.Context, host string, port int, dbName, dbUser string, poolMin, poolMax *int, adminID string) error {
	tag, err := r.pg.Pool.Exec(ctx, `
		UPDATE db_connection_configs
		SET host = $1,
		    port = $2,
		    db_name = $3,
		    db_user = $4,
		    pool_min = COALESCE($5, pool_min),
		    pool_max = COALESCE($6, pool_max),
		    pending_restart = TRUE,
		    updated_by = $7
		WHERE is_active = TRUE
	`, host, port, dbName, dbUser, poolMin, poolMax, adminID)
	if err != nil {
		if IsCheckViolation(err) {
			return domain.ErrValidation("连接池参数超出允许范围 (1 <= pool_min <= pool_max <= 1000)")
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound("未找到活跃数据库配置")
	}
	return nil
}

func (r *AdminInfraRepo) UpdateDBTestStatus(ctx context.Context, ok bool, latencyMs int) {
	st := "ok"
	if !ok {
		st = "failed"
	}
	_, _ = r.pg.Pool.Exec(ctx, `
		UPDATE db_connection_configs
		SET last_test_status = $1, last_test_latency_ms = $2, last_tested_at = clock_timestamp()
		WHERE is_active = TRUE
	`, st, latencyMs)
}

func (r *AdminInfraRepo) GetBackupInfo(ctx context.Context, backupID string) (status, objectKey string, sizeBytes int64, err error) {
	err = r.pg.Pool.QueryRow(ctx, `
		SELECT status, object_key, size_bytes
		FROM db_backups
		WHERE id = $1
	`, backupID).Scan(&status, &objectKey, &sizeBytes)
	if IsNoRows(err) {
		return "", "", 0, domain.ErrNotFound("备份记录不存在")
	}
	return status, objectKey, sizeBytes, err
}

func (r *AdminInfraRepo) RecordDBBackup(ctx context.Context, backupType, bucket, objectKey string, sizeBytes int64, durationMs int, status string, startedAt, completedAt time.Time) (string, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO db_backups (backup_type, object_key, size_bytes, duration_ms, status, started_at, completed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`, backupType, objectKey, sizeBytes, durationMs, status, startedAt, completedAt).Scan(&id)
	if err != nil {
		return "", err
	}

	if status == "success" && bucket != "" && objectKey != "" && sizeBytes > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO storage_objects (
				family_id, object_key, bucket, purpose, content_type, size_bytes,
				ref_entity_type, ref_entity_id, status
			) VALUES (NULL, $1, $2, 'db_backup', 'application/octet-stream', $3, 'db_backup', $4, 'active')
		`, objectKey, bucket, sizeBytes, id); err != nil {
			return "", err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

func (r *AdminInfraRepo) GetStorageConfigAndMetrics(ctx context.Context, secretConfigured bool, now time.Time) (domain.StorageConfigView, domain.StorageMetricsView, error) {
	var cfg domain.StorageConfigView
	var updBy *string
	var updAt time.Time
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			s.vendor, s.bucket, s.endpoint, s.region, s.cdn_domain,
			s.signed_url_ttl_minutes, s.max_file_mb, s.allowed_types,
			u.name, s.updated_at
		FROM storage_configs s
		LEFT JOIN admin_users u ON u.id = s.updated_by
		WHERE s.is_active = TRUE
		LIMIT 1
	`).Scan(
		&cfg.Vendor, &cfg.Bucket, &cfg.Endpoint, &cfg.Region, &cfg.CDNDomain,
		&cfg.SignedURLTTLMinutes, &cfg.MaxFileMB, &cfg.AllowedTypes,
		&updBy, &updAt,
	)
	if IsNoRows(err) {
		cfg = domain.StorageConfigView{
			Vendor: "s3_minio", Bucket: "dear-baby-dev", Endpoint: "http://127.0.0.1:9000",
			Region: "us-east-1", SignedURLTTLMinutes: 15, MaxFileMB: 5, AllowedTypes: "JPG / PNG / WebP",
		}
	} else if err != nil {
		return cfg, domain.StorageMetricsView{}, err
	}
	cfg.SecretConfigured = secretConfigured
	if updBy != nil {
		cfg.UpdatedSummary = fmt.Sprintf("%s · %s", *updBy, updAt.Format("2006-01-02 15:04"))
	} else if !updAt.IsZero() {
		cfg.UpdatedSummary = fmt.Sprintf("系统默认 · %s", updAt.Format("2006-01-02 15:04"))
	}

	m := domain.StorageMetricsView{QuotaBytes: 100 * 1024 * 1024 * 1024} // 100 GB default quota
	_ = r.pg.Pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(size_bytes) FILTER (WHERE status <> 'deleted'), 0)::bigint,
			COALESCE(COUNT(*) FILTER (WHERE status <> 'deleted'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status <> 'deleted' AND created_at >= $1), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'active' AND purpose = 'baby_avatar'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'active' AND purpose = 'medical_export'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'active' AND purpose = 'diaper_photo'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'active' AND purpose = 'diary_photo'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'active' AND purpose = 'baby_album'), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE status = 'orphan'), 0)::int,
			COALESCE(SUM(size_bytes) FILTER (WHERE status = 'orphan'), 0)::bigint
		FROM storage_objects
	`, now.Add(-24*time.Hour)).Scan(
		&m.UsedBytes, &m.TotalFiles, &m.Uploads24hOK,
		&m.AvatarFiles, &m.ExportFiles, &m.DiaperPhotoFiles, &m.DiaryPhotoFiles, &m.AlbumFiles,
		&m.OrphanCount, &m.OrphanBytes,
	)

	return cfg, m, nil
}

func (r *AdminInfraRepo) UpdateStorageConfig(
	ctx context.Context,
	bucket, endpoint string,
	region, cdnDomain *string,
	maxFileMB int,
	signedTTL *int,
	allowedTypes *string,
	adminID string,
) (domain.StorageConfigView, error) {
	_, err := r.pg.Pool.Exec(ctx, `
		UPDATE storage_configs
		SET bucket = $1,
		    endpoint = $2,
		    region = COALESCE($3, region),
		    cdn_domain = $4,
		    max_file_mb = $5,
		    signed_url_ttl_minutes = COALESCE($6, signed_url_ttl_minutes),
		    allowed_types = COALESCE($7, allowed_types),
		    updated_by = $8
		WHERE is_active = TRUE
	`, bucket, endpoint, region, cdnDomain, maxFileMB, signedTTL, allowedTypes, adminID)
	if err != nil {
		return domain.StorageConfigView{}, err
	}
	cfg, _, err := r.GetStorageConfigAndMetrics(ctx, true, time.Now().UTC())
	return cfg, err
}

func (r *AdminInfraRepo) UpdateStorageTestStatus(ctx context.Context, ok bool) {
	st := "ok"
	if !ok {
		st = "failed"
	}
	_, _ = r.pg.Pool.Exec(ctx, `
		UPDATE storage_configs SET last_test_status = $1, last_tested_at = clock_timestamp() WHERE is_active = TRUE
	`, st)
}

func (r *AdminInfraRepo) ListOrphanObjects(ctx context.Context) (int, int64, []domain.StorageOrphanItem, error) {
	rows, err := r.pg.Pool.Query(ctx, `
		SELECT so.id, f.name, so.object_key, so.size_bytes, so.created_at
		FROM storage_objects so
		LEFT JOIN families f ON f.id = so.family_id
		WHERE so.status = 'orphan'
		ORDER BY so.created_at ASC
	`)
	if err != nil {
		return 0, 0, nil, err
	}
	defer rows.Close()
	items := make([]domain.StorageOrphanItem, 0)
	var totalBytes int64
	for rows.Next() {
		var it domain.StorageOrphanItem
		if err := rows.Scan(&it.ID, &it.FamilyName, &it.ObjectKey, &it.SizeBytes, &it.CreatedAt); err != nil {
			return 0, 0, nil, err
		}
		totalBytes += it.SizeBytes
		items = append(items, it)
	}
	return len(items), totalBytes, items, rows.Err()
}

type CleanedOrphan struct {
	ID        string
	Bucket    string
	ObjectKey string
	SizeBytes int64
}

func (r *AdminInfraRepo) MarkOrphansDeleted(ctx context.Context, objectIDs []string) ([]CleanedOrphan, error) {
	var rows pgx.Rows
	var err error
	if len(objectIDs) > 0 {
		rows, err = r.pg.Pool.Query(ctx, `
			UPDATE storage_objects
			SET status = 'deleted',
			    deleted_at = clock_timestamp()
			WHERE status = 'orphan' AND id = ANY($1::uuid[])
			RETURNING id, bucket, object_key, size_bytes
		`, objectIDs)
	} else {
		rows, err = r.pg.Pool.Query(ctx, `
			UPDATE storage_objects
			SET status = 'deleted',
			    deleted_at = clock_timestamp()
			WHERE status = 'orphan'
			RETURNING id, bucket, object_key, size_bytes
		`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CleanedOrphan, 0)
	for rows.Next() {
		var c CleanedOrphan
		if err := rows.Scan(&c.ID, &c.Bucket, &c.ObjectKey, &c.SizeBytes); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *AdminInfraRepo) GetMessagingData(ctx context.Context, smtpSecretPresent, smsSecretPresent bool, page, pageSize int, now time.Time) (domain.AdminMessagingResponse, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	res := domain.AdminMessagingResponse{
		SMTP:       domain.SMTPConfigView{Host: "smtp.dearbaby.app", Port: 465, Encryption: "ssl_tls", SenderEmail: "no-reply@dearbaby.app", SenderName: "亲亲宝贝"},
		SMS:        domain.SMSConfigView{Provider: "aliyun_sms", SignName: "亲亲宝贝", TemplateCode: "SMS_2048"},
		RecentLogs: []domain.MessagingLog{},
	}

	rows, err := r.pg.Pool.Query(ctx, `
		SELECT key, value FROM platform_settings
		WHERE key IN ('messaging.smtp_config', 'messaging.sms_config')
	`)
	if err == nil {
		for rows.Next() {
			var k string
			var raw []byte
			if err := rows.Scan(&k, &raw); err == nil {
				switch k {
				case domain.SettingMessagingSMTP:
					_ = json.Unmarshal(raw, &res.SMTP)
				case domain.SettingMessagingSMS:
					_ = json.Unmarshal(raw, &res.SMS)
				}
			}
		}
		rows.Close()
	}
	if smtpSecretPresent && strings.TrimSpace(res.SMTP.Host) != "" {
		res.SMTP.Configured = true
	}
	res.SMS.Configured = false
	_ = smsSecretPresent

	_ = r.pg.Pool.QueryRow(ctx, `
		SELECT
			COALESCE(COUNT(*) FILTER (WHERE channel = 'email' AND status IN ('delivered', 'queued')), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE channel = 'email' AND status IN ('bounced_retried', 'failed')), 0)::int,
			COALESCE(COUNT(*) FILTER (WHERE channel = 'sms' AND status IN ('delivered', 'queued')), 0)::int,
			COALESCE(AVG(latency_ms) FILTER (WHERE latency_ms IS NOT NULL), 0)::int
		FROM messaging_logs
		WHERE created_at >= $1
	`, now.Add(-24*time.Hour)).Scan(
		&res.Stats24h.EmailSent, &res.Stats24h.EmailFailed, &res.Stats24h.SMSSent, &res.Stats24h.AvgLatencyMs,
	)

	_ = r.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM messaging_logs`).Scan(&res.RecentLogsTotal)
	lRows, err := r.pg.Pool.Query(ctx, `
		SELECT id, channel, recipient_masked, template_code, status, latency_ms, created_at
		FROM messaging_logs
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2
	`, pageSize, (page-1)*pageSize)
	if err != nil {
		return res, err
	}
	defer lRows.Close()
	for lRows.Next() {
		var l domain.MessagingLog
		if err := lRows.Scan(&l.ID, &l.Channel, &l.RecipientMasked, &l.TemplateCode, &l.Status, &l.LatencyMs, &l.CreatedAt); err != nil {
			return res, err
		}
		res.RecentLogs = append(res.RecentLogs, l)
	}
	return res, lRows.Err()
}

type SMTPRuntimeConfig struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Encryption  string `json:"encryption"`
	SenderEmail string `json:"sender_email"`
	SenderName  string `json:"sender_name"`
	Username    string `json:"username"`
}

func (r *AdminInfraRepo) GetSMTPRuntimeConfig(ctx context.Context) (SMTPRuntimeConfig, error) {
	cfg := SMTPRuntimeConfig{
		Host:        "smtp.dearbaby.app",
		Port:        465,
		Encryption:  "ssl_tls",
		SenderEmail: "no-reply@dearbaby.app",
		SenderName:  "亲亲宝贝",
		Username:    "smtp-prod",
	}
	var raw []byte
	err := r.pg.Pool.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1`, domain.SettingMessagingSMTP).Scan(&raw)
	if err == nil {
		_ = json.Unmarshal(raw, &cfg)
	} else if !IsNoRows(err) {
		return cfg, err
	}
	return cfg, nil
}

func (r *AdminInfraRepo) InsertMessagingLog(ctx context.Context, channel, recipientMasked, templateCode, status string, latencyMs *int, errSummary *string) error {
	_, err := r.pg.Pool.Exec(ctx, `
		INSERT INTO messaging_logs (channel, recipient_masked, template_code, status, latency_ms, error_summary)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, channel, recipientMasked, templateCode, status, latencyMs, errSummary)
	return err
}

func (r *AdminInfraRepo) CreateOpsRequest(ctx context.Context, reqType string, targetID *string, reason, requestedBy string) (domain.OpsRequest, error) {
	var id string
	err := r.pg.Pool.QueryRow(ctx, `
		INSERT INTO ops_requests (request_type, target_id, reason, status, requested_by)
		VALUES ($1, $2, $3, 'pending', $4)
		RETURNING id
	`, reqType, targetID, reason, requestedBy).Scan(&id)
	if err != nil {
		return domain.OpsRequest{}, err
	}
	return r.GetOpsRequest(ctx, id)
}

func (r *AdminInfraRepo) GetOpsRequest(ctx context.Context, requestID string) (domain.OpsRequest, error) {
	var o domain.OpsRequest
	err := r.pg.Pool.QueryRow(ctx, `
		SELECT
			r.id, r.request_type, r.target_id, r.reason, r.status,
			r.requested_by, req.name, r.approved_by, app.name,
			r.approved_at, r.completed_at, r.created_at, r.updated_at
		FROM ops_requests r
		JOIN admin_users req ON req.id = r.requested_by
		LEFT JOIN admin_users app ON app.id = r.approved_by
		WHERE r.id = $1
	`, requestID).Scan(
		&o.ID, &o.RequestType, &o.TargetID, &o.Reason, &o.Status,
		&o.RequestedBy, &o.RequestedByName, &o.ApprovedBy, &o.ApprovedByName,
		&o.ApprovedAt, &o.CompletedAt, &o.CreatedAt, &o.UpdatedAt,
	)
	if IsNoRows(err) {
		return o, domain.ErrNotFound("运维申请单不存在")
	}
	return o, err
}

func (r *AdminInfraRepo) ListOpsRequests(ctx context.Context, reqType, status string, page, pageSize int) (int, []domain.OpsRequest, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var conds []string
	var args []any
	if reqType != "" && reqType != "all" {
		args = append(args, reqType)
		conds = append(conds, fmt.Sprintf("r.request_type = $%d", len(args)))
	}
	if status != "" && status != "all" {
		args = append(args, status)
		conds = append(conds, fmt.Sprintf("r.status = $%d", len(args)))
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := r.pg.Pool.QueryRow(ctx, "SELECT count(*)::int FROM ops_requests r "+where, args...).Scan(&total); err != nil {
		return 0, nil, err
	}

	args = append(args, pageSize, (page-1)*pageSize)
	q := fmt.Sprintf(`
		SELECT
			r.id, r.request_type, r.target_id, r.reason, r.status,
			r.requested_by, req.name, r.approved_by, app.name,
			r.approved_at, r.completed_at, r.created_at, r.updated_at
		FROM ops_requests r
		JOIN admin_users req ON req.id = r.requested_by
		LEFT JOIN admin_users app ON app.id = r.approved_by
		%s
		ORDER BY r.created_at DESC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args))
	rows, err := r.pg.Pool.Query(ctx, q, args...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	items := make([]domain.OpsRequest, 0)
	for rows.Next() {
		var o domain.OpsRequest
		if err := rows.Scan(
			&o.ID, &o.RequestType, &o.TargetID, &o.Reason, &o.Status,
			&o.RequestedBy, &o.RequestedByName, &o.ApprovedBy, &o.ApprovedByName,
			&o.ApprovedAt, &o.CompletedAt, &o.CreatedAt, &o.UpdatedAt,
		); err != nil {
			return 0, nil, err
		}
		items = append(items, o)
	}
	return total, items, rows.Err()
}

func (r *AdminInfraRepo) ApproveOrRejectOpsRequest(ctx context.Context, requestID, approverID string, approve bool, reason string) (domain.OpsRequest, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.OpsRequest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curStatus, reqBy, curReason string
	err = tx.QueryRow(ctx, `SELECT status, requested_by, reason FROM ops_requests WHERE id = $1 FOR UPDATE`, requestID).Scan(&curStatus, &reqBy, &curReason)
	if IsNoRows(err) {
		return domain.OpsRequest{}, domain.ErrNotFound("运维申请单不存在")
	}
	if err != nil {
		return domain.OpsRequest{}, err
	}
	if reqBy == approverID {
		return domain.OpsRequest{}, domain.ErrForbidden("禁止审批自己发起的运维申请")
	}
	if curStatus != domain.OpsStatusPending {
		return domain.OpsRequest{}, domain.ErrConflict(domain.ErrCodeConflict, "仅待审批状态可进行审批")
	}

	nextStatus := domain.OpsStatusRejected
	nextReason := curReason
	if approve {
		nextStatus = domain.OpsStatusApproved
	} else if reason != "" {
		nextReason = curReason + " [驳回原因: " + reason + "]"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE ops_requests
		SET status = $2,
		    approved_by = $3,
		    approved_at = clock_timestamp(),
		    reason = $4
		WHERE id = $1
	`, requestID, nextStatus, approverID, nextReason); err != nil {
		return domain.OpsRequest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.OpsRequest{}, err
	}
	return r.GetOpsRequest(ctx, requestID)
}

func (r *AdminInfraRepo) CompleteOpsRequest(ctx context.Context, requestID, resultNote string) (domain.OpsRequest, error) {
	tx, err := r.pg.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.OpsRequest{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var curStatus, reqType, curReason string
	err = tx.QueryRow(ctx, `SELECT status, request_type, reason FROM ops_requests WHERE id = $1 FOR UPDATE`, requestID).Scan(&curStatus, &reqType, &curReason)
	if IsNoRows(err) {
		return domain.OpsRequest{}, domain.ErrNotFound("运维申请单不存在")
	}
	if err != nil {
		return domain.OpsRequest{}, err
	}
	if curStatus != domain.OpsStatusApproved {
		return domain.OpsRequest{}, domain.ErrConflict(domain.ErrCodeConflict, "仅已审批通过的申请单可标记完成")
	}

	nextReason := curReason
	if resultNote != "" {
		nextReason = curReason + " [执行结果: " + resultNote + "]"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE ops_requests
		SET status = 'completed',
		    completed_at = clock_timestamp(),
		    reason = $2
		WHERE id = $1
	`, requestID, nextReason); err != nil {
		return domain.OpsRequest{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.OpsRequest{}, err
	}
	return r.GetOpsRequest(ctx, requestID)
}
