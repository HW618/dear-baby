package service

import (
	"context"
	"log/slog"

	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/domain"
	"github.com/HW618/dear-baby/server/internal/repo"
)

// Bootstrap ensures the initial platform_super admin and initial db/storage config rows exist idempotently.
func Bootstrap(ctx context.Context, cfg config.Config, adminAuthRepo *repo.AdminAuthRepo, adminInfraRepo *repo.AdminInfraRepo) error {
	cnt, err := adminAuthRepo.CountAdmins(ctx)
	if err != nil {
		return err
	}
	if cnt == 0 {
		hash, err := domain.HashPassword(cfg.BootstrapAdminPassword)
		if err != nil {
			return err
		}
		mustChange := !cfg.BootstrapPasswordProvided
		if err := adminAuthRepo.CreateBootstrapAdmin(ctx, cfg.BootstrapAdminName, cfg.BootstrapAdminEmail, hash, mustChange, true); err != nil {
			return err
		}
		if mustChange {
			slog.Warn("bootstrap admin uses the default password; first login must change it", "email", cfg.BootstrapAdminEmail)
		}
		if cfg.AppEnv == "production" && mustChange {
			slog.Error("BOOTSTRAP_ADMIN_PASSWORD is not set in production; default password is active until first login")
		}
		slog.Info("bootstrapped initial platform_super admin", "email", cfg.BootstrapAdminEmail, "must_change_password", mustChange)
	}
	return adminInfraRepo.BootstrapInfraConfigs(
		ctx,
		cfg.PostgresHost,
		cfg.PostgresPort,
		cfg.PostgresDB,
		cfg.PostgresUser,
		cfg.S3Bucket,
		cfg.S3Endpoint,
		cfg.S3Region,
	)
}
