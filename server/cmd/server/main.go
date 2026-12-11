package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/HW618/dear-baby/server/internal/api"
	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/web"
)

func main() {
	cfg := config.LoadFromEnv()
	level := slog.LevelInfo
	if strings.EqualFold(cfg.LogLevel, "debug") {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	bootCtx, cancelBoot := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelBoot()

	pg, err := repo.NewPostgres(bootCtx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("postgres initialization failed", "err", err)
		os.Exit(1)
	}
	defer pg.Close()

	rdb, err := repo.NewRedis(bootCtx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
	if err != nil {
		logger.Error("redis initialization failed", "err", err)
		os.Exit(1)
	}
	defer rdb.Close()

	storage, err := repo.NewStorage(bootCtx, repo.StorageConfigParams{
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
		logger.Error("s3 storage initialization failed", "err", err)
		os.Exit(1)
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
	adminOpsRepo.SetDefaultAdminPath(cfg.AdminPath)

	if err := service.Bootstrap(bootCtx, cfg, adminAuthRepo, adminInfraRepo); err != nil {
		logger.Error("bootstrap failed", "err", err)
		os.Exit(1)
	}

	jwtSvc := service.NewJWTService(cfg)
	cronSched := service.NewCronScheduler(pg, storage)
	cronSched.SetRetentionDeps(rdb, adminOpsRepo, 180)
	cronSched.Start(bootCtx)
	defer cronSched.Stop()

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
	adminAuthSvc := service.NewAdminAuthService(cfg, adminAuthRepo, pg, rdb, jwtSvc)
	adminSvc := service.NewAdminService(cfg, pg, rdb, storage, adminAuthRepo, adminInfraRepo, adminOpsRepo, cronSched)
	adminSvc.SetVoiceRepo(voiceRepo)
	if err := adminSvc.ApplyPersistedStorageConfig(bootCtx); err != nil {
		logger.Warn("apply persisted storage config failed", "err", err)
	}

	webHandler, err := web.NewHandler(cfg, authSvc)
	if err != nil {
		logger.Error("web template initialization failed", "err", err)
		os.Exit(1)
	}
	webHandler.SetAdminService(adminSvc)
	adminSvc.SetOnSiteSettingsChanged(webHandler.InvalidateSiteCache)
	adminAuthSvc.SetAdminPathResolver(webHandler.EffectiveAdminPath)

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
		VoiceSvc:     voiceSvc,
		GrowthSvc:    growthSvc,
		AlbumSvc:     albumSvc,
		HealthDocSvc: healthDocSvc,
		VaccineSvc:   vaccineSvc,
		FeedbackSvc:  feedbackSvc,
		AdminAuthSvc: adminAuthSvc,
		AdminSvc:     adminSvc,
		RegisterWeb:  webHandler.RegisterRoutes,
	})

	srv := &http.Server{
		Addr:              cfg.ServerAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("dear-baby server starting",
			"addr", cfg.ServerAddr,
			"env", cfg.AppEnv,
			"public_base_url", cfg.PublicBaseURL,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server listen failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down server")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
	}
}
