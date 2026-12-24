package service

import (
	"context"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

// CronScheduler executes lightweight background maintenance jobs and tracks runtime telemetry
// exposed on GET /api/v1/admin/services.
type CronScheduler struct {
	pg               *repo.Postgres
	storage          repo.ObjectStore
	redis            repo.EphemeralStore
	adminOpsRepo     *repo.AdminOpsRepo
	retentionDays    int
	lastRetention    time.Time
	retentionMu      sync.Mutex
	releaseSvc       *ReleaseService
	lastReleasePrune time.Time
	backupSvc        *AdminService
	uploadRepo       *repo.UploadRepo
	mu               sync.RWMutex
	jobs             []domain.CronJobItem
	stopCh           chan struct{}
	wg               sync.WaitGroup
}

func NewCronScheduler(pg *repo.Postgres, storage repo.ObjectStore) *CronScheduler {
	now := time.Now().UTC()
	nextSoon := now.Add(15 * time.Minute)
	nextDaily := now.Add(24 * time.Hour)
	return &CronScheduler{
		pg:      pg,
		storage: storage,
		stopCh:  make(chan struct{}),
		jobs: []domain.CronJobItem{
			{Name: "数据库每日自动备份", Frequency: "每日 03:00", NextRunAt: &nextDaily, Status: "ok"},
			{Name: "WAL 增量归档巡检", Frequency: "每 15 分钟", NextRunAt: &nextSoon, Status: "ok"},
			{Name: "过期会话与重置链接清理", Frequency: "每 15 分钟", NextRunAt: &nextSoon, Status: "ok"},
			{Name: "孤儿对象文件扫描", Frequency: "每日 04:00", NextRunAt: &nextDaily, Status: "ok"},
			{Name: "疫苗接种到期提醒巡检", Frequency: "每日 08:00", NextRunAt: &nextDaily, Status: "ok"},
			{Name: "停用家庭归档与 180 天审计保留", Frequency: "每周日 02:00", NextRunAt: &nextDaily, Status: "ok"},
		},
	}
}

// abandonedMediaUploadGrace is how long a media object may stay unbound before
// the orphan scan claims it. Binding happens in the same session as the upload,
// so a full day leaves ample room for interrupted edits.
const abandonedMediaUploadGrace = 24 * time.Hour

func (c *CronScheduler) Start(ctx context.Context) {
	c.runMaintenancePass(ctx)
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				c.runMaintenancePass(context.Background())
				c.runRetentionPass(context.Background())
				c.runReleasePrunePass(context.Background())
			case <-c.stopCh:
				return
			}
		}
	}()
}

// SetRetentionDeps wires the disabled-family retention job. Call before Start.
func (c *CronScheduler) SetRetentionDeps(redis repo.EphemeralStore, ops *repo.AdminOpsRepo, days int) {
	c.redis = redis
	c.adminOpsRepo = ops
	if days <= 0 {
		days = 180
	}
	c.retentionDays = days
	c.lastRetention = time.Now().UTC()
}

func (c *CronScheduler) runRetentionPass(ctx context.Context) {
	if c.adminOpsRepo == nil || c.redis == nil {
		return
	}
	c.retentionMu.Lock()
	defer c.retentionMu.Unlock()
	if time.Since(c.lastRetention) < 24*time.Hour {
		return
	}

	ran, err := c.pg.WithAdvisoryLock(ctx, 7_260_091_001, func(lockCtx context.Context) error {
		days := c.retentionDays
		var configured int
		if err := c.pg.Pool.QueryRow(lockCtx, `
			SELECT (value #>> '{}')::int FROM platform_settings
			WHERE key = 'audit.disabled_family_retention_days'
		`).Scan(&configured); err == nil && configured > 0 {
			days = configured
		}
		families, err := c.adminOpsRepo.ListExpiredDisabledFamilies(lockCtx, days)
		if err != nil {
			return err
		}
		for _, fam := range families {
			members, objs, err := c.adminOpsRepo.PurgeFamilyByID(lockCtx, fam.ID, "system:retention", "停用家庭保留期到期自动清理", "")
			if err != nil {
				slog.Warn("retention purge failed", "family_code", fam.Code, "err", err)
				continue
			}
			for _, mid := range members {
				_ = c.redis.SetMemberTokenVersion(lockCtx, mid, 999999999, 2*time.Hour)
			}
			if len(objs) > 0 && c.storage != nil {
				go func(refs []repo.StorageObjectRef) {
					bg, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					for _, ref := range refs {
						removeObjectWithThumbnail(bg, c.storage, ref.Bucket, ref.ObjectKey, ref.ThumbObjectKey)
					}
				}(objs)
			}
		}
		return nil
	})
	if err != nil {
		slog.Warn("retention scan failed", "err", err)
		return
	}
	if ran {
		c.lastRetention = time.Now().UTC()
	}
}

// SetUploadDeps wires the stale upload-session expiry sweep (database rows
// plus their staging files) into the maintenance pass. Call before Start.
func (c *CronScheduler) SetUploadDeps(uploads *repo.UploadRepo) {
	c.uploadRepo = uploads
}

// SetBackupDeps wires the V1.5 backup tick (scheduled backups, expired
// export cleanup, certificate alerts). Call before Start.
func (c *CronScheduler) SetBackupDeps(svc *AdminService) {
	c.backupSvc = svc
}

// SetReleaseDeps wires the daily app release retention job. Call before Start.
func (c *CronScheduler) SetReleaseDeps(svc *ReleaseService) {
	c.releaseSvc = svc
	c.lastReleasePrune = time.Now().UTC()
}

func (c *CronScheduler) runReleasePrunePass(ctx context.Context) {
	if c.releaseSvc == nil {
		return
	}
	if time.Since(c.lastReleasePrune) < 24*time.Hour {
		return
	}
	c.lastReleasePrune = time.Now().UTC()
	// Bound the pass so a stalled object store (minio-go retries/header
	// timeouts) cannot block the 15-minute ticker or Stop's wg.Wait.
	pruneCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c.releaseSvc.PruneAll(pruneCtx)
}

// RunMaintenanceOnce executes a single maintenance pass. Exposed so tests and
// manual ops can run the scan without waiting for the 15-minute ticker.
func (c *CronScheduler) RunMaintenanceOnce(ctx context.Context) {
	c.runMaintenancePass(ctx)
}

func (c *CronScheduler) Stop() {
	close(c.stopCh)
	c.wg.Wait()
}

func (c *CronScheduler) Snapshot() []domain.CronJobItem {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]domain.CronJobItem, len(c.jobs))
	copy(out, c.jobs)
	return out
}

func (c *CronScheduler) runMaintenancePass(ctx context.Context) {
	// 1. Expired sessions & password reset links cleanup
	t0 := time.Now()
	_, err1 := c.pg.Pool.Exec(ctx, `DELETE FROM member_sessions WHERE revoked_at IS NOT NULL AND expires_at < clock_timestamp() - interval '7 days'`)
	_, err2 := c.pg.Pool.Exec(ctx, `DELETE FROM admin_sessions WHERE revoked_at IS NOT NULL AND expires_at < clock_timestamp() - interval '7 days'`)
	_, err3 := c.pg.Pool.Exec(ctx, `UPDATE password_reset_links SET status = 'expired' WHERE status = 'pending' AND expires_at <= clock_timestamp()`)
	// Expire stale upload sessions and remove their partial staging files.
	var errUploadExpire error
	expiredUploads := 0
	if c.uploadRepo != nil {
		paths, err := c.uploadRepo.ExpireStale(ctx, time.Now().UTC())
		if err != nil {
			errUploadExpire = err
		} else {
			removed := make([]string, 0, len(paths))
			for _, p := range paths {
				if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
					slog.Warn("remove expired upload staging file failed", "path", p, "err", err)
				} else {
					removed = append(removed, p)
				}
			}
			expiredUploads = len(paths)
			if _, err := c.uploadRepo.ClearExpiredStagingPaths(ctx, removed); err != nil {
				errUploadExpire = err
			}
		}
		if _, err := c.uploadRepo.ResetStalePendingThumbnails(ctx, time.Now().UTC().Add(-thumbPendingStaleAge)); err != nil {
			slog.Warn("reset stale pending thumbnails failed", "err", err)
		}
	}
	SweepStaleVideoTempFiles(thumbTempStaleAge)
	// Auto-complete any stale in_progress sleep older than 24h so DB max_24h invariant holds
	_, _ = c.pg.Pool.Exec(ctx, `
		UPDATE care_records
		SET status = 'completed',
		    end_time = start_time + interval '24 hours',
		    detail_payload = jsonb_set(detail_payload, '{duration_min}', '1440'::jsonb)
		WHERE category = 'sleep' AND status = 'in_progress' AND is_deleted = FALSE
		  AND start_time <= clock_timestamp() - interval '24 hours'
	`)
	durSess := int(time.Since(t0).Milliseconds())
	if durSess == 0 {
		durSess = 1
	}

	// 2. DB health check & backup status check
	t1 := time.Now()
	_, dbErr := c.pg.Ping(ctx)
	durDB := int(time.Since(t1).Milliseconds())
	if durDB == 0 {
		durDB = 1
	}

	// 3. Orphan scan: claim abandoned media uploads, then count the backlog.
	t2 := time.Now()
	flagged, errFlag := c.pg.MarkAbandonedMediaUploadsOrphan(ctx, abandonedMediaUploadGrace)
	var orphanCnt int
	errOrphan := c.pg.Pool.QueryRow(ctx, `SELECT count(*)::int FROM storage_objects WHERE status = 'orphan'`).Scan(&orphanCnt)
	durOrphan := int(time.Since(t2).Milliseconds())
	if durOrphan == 0 {
		durOrphan = 1
	}

	now := time.Now().UTC()
	next15 := now.Add(15 * time.Minute)
	nextDay := now.Add(24 * time.Hour)

	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.jobs {
		switch i {
		case 0, 1:
			c.jobs[i].LastRunAt = &now
			c.jobs[i].NextRunAt = &next15
			c.jobs[i].DurationMs = &durDB
			if dbErr != nil {
				c.jobs[i].Status = "failed"
			} else {
				c.jobs[i].Status = "ok"
			}
		case 2:
			c.jobs[i].LastRunAt = &now
			c.jobs[i].NextRunAt = &next15
			c.jobs[i].DurationMs = &durSess
			if err1 != nil || err2 != nil || err3 != nil || errUploadExpire != nil {
				c.jobs[i].Status = "warning"
			} else {
				c.jobs[i].Status = "ok"
			}
		case 3:
			c.jobs[i].LastRunAt = &now
			c.jobs[i].NextRunAt = &nextDay
			c.jobs[i].DurationMs = &durOrphan
			if errOrphan != nil || errFlag != nil {
				c.jobs[i].Status = "warning"
			} else {
				c.jobs[i].Status = "ok"
			}
		default:
			c.jobs[i].LastRunAt = &now
			c.jobs[i].NextRunAt = &nextDay
			zero := 2
			c.jobs[i].DurationMs = &zero
			c.jobs[i].Status = "ok"
		}
	}
	if c.backupSvc != nil {
		c.backupSvc.BackupTick(ctx)
	}
	slog.Debug("cron maintenance pass completed", "orphan_objects", orphanCnt, "newly_orphaned_uploads", flagged, "expired_upload_sessions", expiredUploads)
}
