package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/HW618/dear-baby/server/internal/api"
	"github.com/HW618/dear-baby/server/internal/config"
	"github.com/HW618/dear-baby/server/internal/discovery"
	"github.com/HW618/dear-baby/server/internal/migrate"
	"github.com/HW618/dear-baby/server/internal/repo"
	"github.com/HW618/dear-baby/server/internal/service"
	"github.com/HW618/dear-baby/server/internal/setup"
	"github.com/HW618/dear-baby/server/internal/web"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "restore":
			os.Exit(runRestoreCLI(os.Args[2:]))
		case "archive":
			os.Exit(migrate.RunArchiveCLI(os.Args[2:], os.Stdout, os.Stderr))
		case "migrate":
			os.Exit(migrate.RunMigrateCLI(os.Args[2:], os.Stdout, os.Stderr))
		}
	}
	configFlag := flag.String("config", "", "path to config.json (defaults to DATA_DIR/config.json)")
	flag.Parse()

	baseCfg := config.LoadFromEnv()
	level := slog.LevelInfo
	if strings.EqualFold(baseCfg.LogLevel, "debug") {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	runtimeCfg, err := config.LoadRuntime(config.ResolveRuntimeOptions(*configFlag))
	if err != nil {
		logger.Error("load runtime configuration failed", "err", err)
		os.Exit(1)
	}
	cfg := runtimeCfg.ApplyTo(baseCfg)

	// An existing V1.2 deployment configured entirely through environment
	// variables skips the wizard and is upgraded in place.
	if !runtimeCfg.Setup.Completed && runtimeCfg.HasExplicitEnvConfig() {
		completedAt := time.Now().UTC()
		runtimeCfg.Setup = config.SetupState{Completed: true, CompletedAt: &completedAt}
		cfg.SetupCompleted = true
		if _, err := runtimeCfg.EnsureIdentity(); err != nil {
			logger.Error("generate runtime identity failed", "err", err)
			os.Exit(1)
		}
		if err := runtimeCfg.Save(); err != nil {
			// Container filesystems may be read-only; identity still lives in
			// the database app_meta and environment overrides.
			logger.Warn("persist runtime config failed; continuing with environment configuration", "err", err)
		}
	}

	if runtimeCfg.SetupRequired() {
		runSetupMode(cfg, runtimeCfg, logger)
		return
	}

	if _, err := runtimeCfg.EnsureIdentity(); err != nil {
		logger.Error("generate runtime identity failed", "err", err)
		os.Exit(1)
	}
	if err := runtimeCfg.Save(); err != nil {
		logger.Warn("persist runtime identity failed; continuing with environment secrets", "err", err)
	}
	cfg = runtimeCfg.ApplyTo(baseCfg)
	// Configure after EnsureIdentity: a first boot generates the media signing
	// secret, and the signer must use the same secret the upload service
	// verifies with (otherwise every media URL 401s until the next restart).
	service.ConfigureMediaURLSigner(cfg)

	switch runtimeCfg.Database.Backend {
	case config.BackendPostgres, config.BackendSQLite:
	default:
		logger.Error("unknown database backend", "backend", runtimeCfg.Database.Backend)
		os.Exit(1)
	}
	switch runtimeCfg.Cache.Backend {
	case config.BackendRedis, config.BackendNone:
	default:
		logger.Error("unknown cache backend", "backend", runtimeCfg.Cache.Backend)
		os.Exit(1)
	}
	switch runtimeCfg.Storage.Backend {
	case config.BackendS3, config.BackendLocal:
	default:
		logger.Error("unknown storage backend", "backend", runtimeCfg.Storage.Backend)
		os.Exit(1)
	}

	runNormalMode(cfg, runtimeCfg, logger)
}

func runSetupMode(cfg config.Config, runtimeCfg *config.Runtime, logger *slog.Logger) {
	setupSvc := setup.NewService(runtimeCfg, logger, cfg.ServerVersion)
	if err := setupSvc.Prepare(); err != nil {
		logger.Error("prepare first-run setup failed", "err", err,
			"hint", "ensure DATA_DIR is writable and restart, or provide a complete environment configuration")
		os.Exit(1)
	}
	// The documented zero-dependency default is usable before the wizard: create
	// the SQLite database and local media directory now, without business data.
	// The wizard then confirms these defaults or replaces them on restart.
	initCtx, cancelInit := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelInit()
	if runtimeCfg.Database.Backend == config.BackendSQLite {
		defaultDB, err := repo.OpenSQLite(initCtx, repo.SQLiteConfig{
			Path:          runtimeCfg.Database.SQLite.Path,
			BusyTimeoutMs: runtimeCfg.Database.SQLite.BusyTimeoutMs,
			Synchronous:   runtimeCfg.Database.SQLite.Synchronous,
		})
		if err != nil {
			logger.Error("initialize default sqlite database failed", "err", err, "path", runtimeCfg.Database.SQLite.Path)
			os.Exit(1)
		}
		defaultDB.Close()
		logger.Info("default zero-dependency database initialized", "backend", "sqlite", "path", runtimeCfg.Database.SQLite.Path)
	}
	if runtimeCfg.Storage.Backend == config.BackendLocal {
		if _, err := repo.NewLocalStorage(initCtx, runtimeCfg.Storage.Local.RootDir); err != nil {
			logger.Error("initialize local media directory failed", "err", err)
			os.Exit(1)
		}
	}

	mdnsAdv, mdnsActive := startLANDiscovery(cfg, runtimeCfg, logger)
	cfg.LANDiscoveryEnabled = mdnsActive

	webHandler, err := web.NewHandler(cfg, nil)
	if err != nil {
		mdnsAdv.Stop()
		logger.Error("web template initialization failed", "err", err)
		os.Exit(1)
	}
	handler := api.NewSetupRouter(cfg, runtimeCfg, setupSvc, webHandler.RegisterSetupRoutes)

	logger.Info("dear-baby first-run setup mode",
		"addr", cfg.ServerAddr,
		"server_id", runtimeCfg.ServerID,
		"setup_url", "/setup",
	)
	serve(cfg.ServerAddr, handler, mdnsAdv, logger, cfg.TLSCertFile, cfg.TLSKeyFile)
}

func runNormalMode(cfg config.Config, runtimeCfg *config.Runtime, logger *slog.Logger) {
	bootCtx, cancelBoot := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelBoot()

	var pg *repo.Postgres
	var err error
	if runtimeCfg.Database.Backend == config.BackendSQLite {
		pg, err = repo.OpenSQLite(bootCtx, repo.SQLiteConfig{
			Path:          runtimeCfg.Database.SQLite.Path,
			BusyTimeoutMs: runtimeCfg.Database.SQLite.BusyTimeoutMs,
			Synchronous:   runtimeCfg.Database.SQLite.Synchronous,
		})
	} else {
		pg, err = repo.NewPostgres(bootCtx, cfg.DatabaseURL)
	}
	if err != nil {
		logger.Error("database initialization failed", "backend", runtimeCfg.Database.Backend, "err", err)
		os.Exit(1)
	}
	defer pg.Close()

	var ephemeral repo.EphemeralStore
	if runtimeCfg.Cache.Backend == config.BackendRedis {
		rdb, err := repo.NewRedis(bootCtx, cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB)
		if err != nil {
			logger.Error("redis initialization failed", "err", err)
			os.Exit(1)
		}
		ephemeral = rdb
	} else {
		ephemeral = repo.NewEphemeralKV(pg)
	}
	if _, err := ephemeral.Ping(bootCtx); err != nil {
		logger.Error("cache backend initialization failed", "backend", ephemeral.Backend(), "err", err)
		os.Exit(1)
	}
	defer ephemeral.Close()

	var storage repo.ObjectStore
	if runtimeCfg.Storage.Backend == config.BackendLocal {
		local, err := repo.NewLocalStorage(bootCtx, cfg.LocalStorageRoot)
		if err != nil {
			logger.Error("local storage initialization failed", "err", err)
			os.Exit(1)
		}
		storage = local
	} else {
		s3, err := repo.NewStorage(bootCtx, repo.StorageConfigParams{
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
		storage = s3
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
	uploadRepo := repo.NewUploadRepo(pg)
	adminAuthRepo := repo.NewAdminAuthRepo(pg)
	adminInfraRepo := repo.NewAdminInfraRepo(pg)
	adminOpsRepo := repo.NewAdminOpsRepo(pg)
	adminOpsRepo.SetDefaultAdminPath(cfg.AdminPath)

	if err := service.Bootstrap(bootCtx, cfg, adminAuthRepo, adminInfraRepo); err != nil {
		logger.Error("bootstrap failed", "err", err)
		os.Exit(1)
	}
	persistServerIdentity(bootCtx, pg, runtimeCfg, logger)

	jwtSvc := service.NewJWTService(cfg)
	releaseSvc := service.NewReleaseService(repo.NewAppReleaseRepo(pg), storage, cfg.DataDir)
	cronSched := service.NewCronScheduler(pg, storage)
	cronSched.SetRetentionDeps(ephemeral, adminOpsRepo, 180)
	cronSched.SetReleaseDeps(releaseSvc)
	cronSched.SetUploadDeps(uploadRepo)
	cronSched.Start(bootCtx)
	defer cronSched.Stop()

	authSvc := service.NewAuthService(cfg, authRepo, adminAuthRepo, adminInfraRepo, ephemeral, storage, jwtSvc)
	familySvc := service.NewFamilyService(cfg, familyRepo, authRepo, ephemeral, storage)
	babySvc := service.NewBabyService(cfg, babyRepo, storage)
	careSvc := service.NewCareService(careRepo, babyRepo, familyRepo, storage)
	careSvc.SetGrowthRepo(growthRepo)
	voiceSvc := service.NewVoiceService(cfg, voiceRepo, babyRepo, careRepo, careSvc, ephemeral)
	growthSvc := service.NewGrowthService(growthRepo, babyRepo, careRepo, familyRepo, albumRepo, storage)
	albumSvc := service.NewAlbumService(albumRepo, careRepo, familyRepo, storage)
	healthDocSvc := service.NewHealthDocumentService(healthDocRepo, careRepo, familyRepo, storage)
	vaccineSvc := service.NewVaccineService(vaccineRepo, careRepo)
	feedbackSvc := service.NewFeedbackService(feedbackRepo, storage)
	thumbSvc := service.NewThumbnailService(uploadRepo, storage)
	defer thumbSvc.Stop()
	uploadSvc := service.NewUploadService(cfg, uploadRepo, babyRepo, albumRepo, authRepo, storage, thumbSvc)
	adminAuthSvc := service.NewAdminAuthService(cfg, adminAuthRepo, pg, ephemeral, jwtSvc)
	adminSvc := service.NewAdminService(cfg, pg, ephemeral, storage, adminAuthRepo, adminInfraRepo, adminOpsRepo, cronSched)
	cronSched.SetBackupDeps(adminSvc)
	adminSvc.SetVoiceRepo(voiceRepo)
	adminSvc.SetRuntime(runtimeCfg)
	adminSvc.RecoverInterruptedBackupJobs(bootCtx)
	releaseSvc.SetSensitiveGuard(adminSvc)
	if err := adminSvc.ApplyPersistedStorageConfig(bootCtx); err != nil {
		logger.Warn("apply persisted storage config failed", "err", err)
	}

	setupSvc := setup.NewService(runtimeCfg, logger, cfg.ServerVersion)

	webHandler, err := web.NewHandler(cfg, authSvc)
	if err != nil {
		logger.Error("web template initialization failed", "err", err)
		os.Exit(1)
	}
	webHandler.SetAdminService(adminSvc)
	adminSvc.SetOnSiteSettingsChanged(webHandler.InvalidateSiteCache)
	adminAuthSvc.SetAdminPathResolver(webHandler.EffectiveAdminPath)

	mdnsAdv, mdnsActive := startLANDiscovery(cfg, runtimeCfg, logger)
	cfg.LANDiscoveryEnabled = mdnsActive

	handler := api.NewRouterWithDeps(api.AppDeps{
		Config:       cfg,
		Runtime:      runtimeCfg,
		SetupSvc:     setupSvc,
		PG:           pg,
		Redis:        ephemeral,
		Storage:      storage,
		ReleaseSvc:   releaseSvc,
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
		RegisterWeb:  webHandler.RegisterRoutes,
	})

	logger.Info("dear-baby server starting",
		"addr", cfg.ServerAddr,
		"env", cfg.AppEnv,
		"public_base_url", cfg.PublicBaseURL,
		"server_id", runtimeCfg.ServerID,
		"database", runtimeCfg.Database.Backend,
		"cache", runtimeCfg.Cache.Backend,
		"storage", runtimeCfg.Storage.Backend,
	)
	serve(cfg.ServerAddr, handler, mdnsAdv, logger, cfg.TLSCertFile, cfg.TLSKeyFile)
}

func startLANDiscovery(cfg config.Config, runtimeCfg *config.Runtime, logger *slog.Logger) (*discovery.Advertiser, bool) {
	if !cfg.LANDiscoveryEnabled {
		return nil, false
	}
	adv, err := discovery.Start(discovery.Options{
		Enabled:       true,
		ServerID:      runtimeCfg.ServerID,
		DisplayName:   runtimeCfg.DisplayName,
		ServerVersion: cfg.ServerVersion,
		ListenAddr:    cfg.ServerAddr,
		LANBaseURL:    cfg.LANBaseURL,
	}, logger)
	if err != nil {
		logger.Warn("lan mdns discovery unavailable; continuing without it", "err", err)
		return nil, false
	}
	return adv, adv != nil
}

func persistServerIdentity(ctx context.Context, pg *repo.Postgres, runtimeCfg *config.Runtime, logger *slog.Logger) {
	if runtimeCfg.ServerID == "" {
		return
	}
	if _, err := pg.Pool.Exec(ctx, `
		INSERT INTO app_meta (key, value, updated_at)
		VALUES ('server_id', $1, clock_timestamp())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = clock_timestamp()`,
		runtimeCfg.ServerID); err != nil {
		// app_meta is created by migration 000015; older deployments can still
		// run until the operator applies it.
		logger.Warn("persist server_id to app_meta failed", "err", err)
	}
}

func serve(addr string, handler http.Handler, mdnsAdv *discovery.Advertiser, logger *slog.Logger, certFile, keyFile string) {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		var err error
		if strings.TrimSpace(certFile) != "" && strings.TrimSpace(keyFile) != "" {
			// V1.5: optional built-in TLS terminated by this process. When no
			// cert/key is configured the server keeps serving plain HTTP for
			// LAN or reverse-proxy deployments and never silently downgrades
			// a TLS-configured listener.
			err = srv.ListenAndServeTLS(certFile, keyFile)
		} else {
			err = srv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server listen failed", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down server")
	mdnsAdv.Stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
	}
}

// runRestoreCLI implements the offline restore command:
//
//	dearbaby-server restore --backup <archive.tar.gz> [--config <config.json>]
//
// The host must stop the server first; no HTTP listener is started.
func runRestoreCLI(args []string) int {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	backupPath := fs.String("backup", "", "backup archive (.tar.gz or V1.5 .tar.gz.enc)")
	configPath := fs.String("config", "", "path to config.json (defaults to DATA_DIR/config.json)")
	backupKey := fs.String("backup-key", "", "backup passphrase for encrypted V1.5 archives")
	backupKeyFile := fs.String("backup-key-file", "", "file containing the backup passphrase (.key)")
	mediaPath := fs.String("media", "", "local media backup root to copy back (originals/ tree)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*backupPath) == "" {
		fmt.Fprintln(os.Stderr, "restore: --backup is required")
		return 2
	}
	rt, err := config.LoadRuntime(config.ResolveRuntimeOptions(*configPath))
	if err != nil {
		fmt.Fprintln(os.Stderr, "restore: load runtime configuration:", err)
		return 1
	}
	passphrase := strings.TrimSpace(*backupKey)
	if strings.TrimSpace(*backupKeyFile) != "" {
		raw, rerr := os.ReadFile(*backupKeyFile)
		if rerr != nil {
			fmt.Fprintln(os.Stderr, "restore: read backup key file:", rerr)
			return 1
		}
		passphrase = strings.TrimSpace(string(raw))
	}
	result, err := service.RestoreBackupWithPassphrase(context.Background(), *backupPath, rt, passphrase, *mediaPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "restore failed:", err)
		return 1
	}
	payload, _ := json.MarshalIndent(map[string]any{
		"server_id":        result.ServerID,
		"key_id":           result.KeyID,
		"database_backend": result.DatabaseBackend,
		"storage_backend":  result.StorageBackend,
		"admins_reset":     result.AdminsReset,
		"members_reset":    result.MembersReset,
		"media_files":      result.MediaFiles,
		"restart_required": true,
	}, "", "  ")
	fmt.Println(string(payload))
	return 0
}
