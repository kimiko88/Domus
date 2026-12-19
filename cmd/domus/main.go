// Package main is the primary entrypoint for the Domus local-first smart home hub.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/domus-hub/domus/internal/application/auth"
	appauto "github.com/domus-hub/domus/internal/application/automation"
	appbackup "github.com/domus-hub/domus/internal/application/backup"
	appchore "github.com/domus-hub/domus/internal/application/chore"
	appclimatehistory "github.com/domus-hub/domus/internal/application/climate_history"
	appenergy "github.com/domus-hub/domus/internal/application/energy"
	apphistory "github.com/domus-hub/domus/internal/application/history"
	appnotification "github.com/domus-hub/domus/internal/application/notification"
	apppresence "github.com/domus-hub/domus/internal/application/presence"
	appscene "github.com/domus-hub/domus/internal/application/scene"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	wsinfra "github.com/domus-hub/domus/internal/infrastructure/websocket"
	serverpkg "github.com/domus-hub/domus/internal/interfaces/http"
	"github.com/domus-hub/domus/internal/plugins"
	appocpp "github.com/domus-hub/domus/internal/plugins/ocpp"
	"github.com/google/uuid"
)

var (
	// Version is populated at build time via -ldflags.
	Version = "1.0.0-dev"
	// BuildTime is populated at build time via -ldflags.
	BuildTime = "unknown"
)

func main() {
	os.Exit(run())
}

// run owns the full service lifecycle so deferred cleanup completes before the
// process returns a non-zero status to systemd.
func run() int {
	configPath := flag.String("config", "domus.toml", "Path to TOML configuration file")
	flag.Parse()
	configExplicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			configExplicit = true
		}
	})

	// 1. Load configuration. An explicitly named file must exist: a typo'd
	// --config path must not silently boot with defaults (C16).
	loadConfig := config.Load
	if configExplicit {
		loadConfig = config.LoadExplicit
	}
	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "domus: failed to load configuration: %v\n", err)
		return 1
	}

	// 2. Setup structured logging
	initLogger(cfg.Logging)

	slog.Info("starting domus hub",
		"version", Version,
		"build_time", BuildTime,
		"config_path", *configPath,
		"config_toml_loaded", cfg.TOMLLoaded(),
		"config_source_precedence", "environment > TOML file > built-in defaults",
		"config_env_overrides", cfg.EnvOverrides(),
		"server_addr", cfg.Server.Addr(),
		"lan_enabled", cfg.Server.LAN.Enabled,
		"lan_addr", cfg.Server.LAN.Addr(),
		"db_path", cfg.Database.Path,
	)

	startedAt := time.Now()

	// 2b. Roll back any restore that died mid-commit before opening the DB.
	if cfg.Database.Path != ":memory:" {
		if err := appbackup.RecoverInterruptedRestore(filepath.Dir(cfg.Database.Path)); err != nil {
			slog.Error("interrupted restore recovery failed; refusing to start", "error", err)
			return 1
		}
	}

	// 3. Initialize SQLite dual database pool (writer & concurrent readers) & apply migrations
	pool, err := sqlite.OpenDualPool(cfg.Database)
	if err != nil {
		slog.Error("failed to open sqlite database pool", "error", err)
		return 1
	}
	defer pool.Close()
	db := pool.Write

	ctxMigrate, cancelMigrate := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelMigrate()

	if err := sqlite.Migrate(ctxMigrate, db); err != nil {
		slog.Error("failed to apply database migrations", "error", err)
		return 1
	}
	slog.Info("database initialized and migrations up-to-date")
	if verified, legacy, err := sqlite.NewAuditRepository(db).VerifyChain(context.Background()); err != nil {
		slog.Error("AUDIT CHAIN VERIFICATION FAILED: audit history may have been tampered with", "error", err)
	} else {
		slog.Info("audit hash chain verified", "entries", verified, "legacy_unhashed", legacy)
	}

	// 4. Initialize Repositories and Application Services with Dual Pool
	repos := sqlite.NewRepositoriesWithPool(pool)

	// Warm up in-memory entity cache for sub-50-microsecond reads
	ctxWarmUp, cancelWarmUp := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelWarmUp()
	if err := repos.WarmUp(ctxWarmUp); err != nil {
		slog.Warn("failed to warm up entity cache", "error", err)
	} else {
		slog.Info("entity cache warmed up successfully")
	}

	// Initialize envelope encryption at rest for sensitive credentials
	masterKeyPath := filepath.Join(filepath.Dir(cfg.Database.Path), "master.key")
	if cfg.Database.Path == ":memory:" {
		masterKeyPath = filepath.Join(os.TempDir(), "domus_master.key")
	}
	masterKey, err := crypto.LoadOrCreateMasterKey(masterKeyPath)
	if err != nil {
		// Never continue with an ephemeral key: encrypted values would become
		// unreadable after restart and new writes would be encrypted irreversibly.
		slog.Error("failed to load or persist master key; refusing to start", "path", masterKeyPath, "error", err)
		return 1
	}
	envelopeCipher, err := crypto.NewEnvelopeCipher(masterKey)
	if err != nil {
		slog.Error("failed to initialize envelope encryption; refusing to start", "error", err)
		return 1
	}
	repos.WithCipher(envelopeCipher)
	if err := repos.TwoFactor.MigrateLegacySecrets(context.Background()); err != nil {
		slog.Error("failed to migrate legacy TOTP secrets; refusing to start", "error", err)
		return 1
	}
	slog.Info("envelope encryption at rest initialized", "key_path", masterKeyPath)

	hasher := crypto.NewArgon2Hasher(crypto.Argon2Params{
		Memory:      cfg.Auth.Argon2Memory,
		Iterations:  cfg.Auth.Argon2Time,
		Parallelism: cfg.Auth.Argon2Threads,
		SaltLength:  16,
		KeyLength:   32,
	})
	authService := auth.NewService(
		repos.Users,
		repos.Sessions,
		repos.Audit,
		hasher,
		cfg.Auth.SessionTTL.Duration,
	).WithInvites(repos.Invites)
	loginLimiter := auth.NewRateLimiter(cfg.Auth.RateLimitLoginPerMin, time.Minute)

	// 5. Initialize Event Bus
	bus := eventbus.NewMemoryBus(eventbus.Config{
		BufferSize: 1024,
		Workers:    4,
		// Bounded backpressure: a burst waits briefly for queue space
		// instead of dropping automation/alarm events instantly. Drops
		// past the timeout are counted, dead-lettered and exposed on
		// /api/v1/system/metrics (audit C06).
		PublishTimeout: 250 * time.Millisecond,
	})
	defer bus.Close()

	// Initialize the remote backup scheduler with the real database/config paths.
	var backupScheduler *appbackup.Scheduler
	if repos.Backup != nil {
		backupConfig, backupConfigErr := repos.Backup.GetConfig(context.Background())
		if backupConfigErr != nil {
			slog.Error("remote backup scheduler disabled: cannot read persisted configuration", "error", backupConfigErr)
		} else {
			backupPassphrase := backupConfig.Passphrase
			if backupPassphrase == "" {
				backupPassphrase = os.Getenv("DOMUS_BACKUP_PASSPHRASE")
			}
			backupOutputDir := filepath.Join(filepath.Dir(cfg.Database.Path), "backups")
			backupScheduler = appbackup.NewScheduler(appbackup.NewService(), appbackup.SchedulerConfig{
				Enabled:       backupConfig.Enabled,
				Interval:      time.Duration(backupConfig.IntervalMinutes) * time.Minute,
				DBPath:        cfg.Database.Path,
				ConfigPath:    *configPath,
				OutputDir:     backupOutputDir,
				Passphrase:    backupPassphrase,
				MasterKeyPath: masterKeyPath,
				RetentionDays: backupConfig.RetentionDays,
				Offsite:       &backupConfig.Destination,
			}, bus, slog.Default())
		}
	}

	// OCPP is constructed only when a dedicated charge-point secret is present.
	// Server startup still requires TLS unless isolated-LAN development mode is explicit.
	var ocppController *appocpp.Controller
	if strings.TrimSpace(os.Getenv("DOMUS_OCPP_PASSWORD")) != "" {
		ocppController = appocpp.NewController(bus, appocpp.ControllerConfig{
			GridVoltage:      230,
			MaxContractWatts: 6000,
			MaxCurrentAmps:   32,
			MinCurrentAmps:   6,
			DefaultMode:      appocpp.ModeSolarOptimized,
		})
	}

	// 5.1 Initialize Plugin Supervision Tree & Circuit Breaker
	pluginSupervisor := plugins.NewSupervisor(bus)
	ctxSupervisor, cancelSupervisor := context.WithCancel(context.Background())
	defer cancelSupervisor()
	if err := pluginSupervisor.Start(ctxSupervisor); err != nil {
		slog.Warn("failed to start plugin supervisor", "error", err)
	}

	// SafeStop is constructed once, with its repository, by the HTTP server
	// wiring. There is no second, disconnected instance here.

	// 5.3 Initialize SQLite Storage Maintenance & Flash Wear Protection
	maintService := sqlite.NewMaintenanceService(pool, sqlite.MaintenanceConfig{
		CheckpointInterval: 4 * time.Hour,
		DBPath:             cfg.Database.Path,
	})
	ctxMaint, cancelMaint := context.WithCancel(context.Background())
	defer cancelMaint()
	maintService.Start(ctxMaint)
	defer maintService.Stop()

	// 6. Initialize WebSocket Hub
	wsHub := wsinfra.NewHub(bus)
	ctxHub, cancelHub := context.WithCancel(context.Background())
	defer cancelHub()
	go wsHub.Run(ctxHub)

	// 7. Initialize Batched State History Recorder & Retention Service
	historyRecorder := apphistory.NewRecorder(repos.History, bus, apphistory.RecorderConfig{
		BatchSize:     50,
		FlushInterval: 2 * time.Second,
	})
	if err := historyRecorder.Start(context.Background()); err != nil {
		slog.Error("failed to start history recorder", "error", err)
	}
	defer historyRecorder.Stop()

	retentionService := apphistory.NewRetentionService(
		repos.History,
		repos.Audit,
		repos.Automations,
		apphistory.RetentionConfig{
			StateHistoryDays:  cfg.Retention.StateHistoryDays,
			AuditLogDays:      cfg.Retention.AuditLogDays,
			AutomationRunDays: cfg.Retention.AutomationRunDays,
		},
	)
	retentionService.Start(context.Background(), 24*time.Hour)
	defer retentionService.Stop()

	// Collect climate telemetry independently of connected clients and compact it in tiers.
	climateHistoryService := appclimatehistory.NewService(repos.ClimateHistory, repos.Entities, slog.Default())
	climateHistoryCtx, cancelClimateHistory := context.WithCancel(context.Background())
	defer cancelClimateHistory()
	climateHistoryService.Start(climateHistoryCtx)

	// 8. Initialize VAPID Web Push delivery and household expiry reminders.
	webPushService := appnotification.NewWebPushService(repos.WebPush, appnotification.WebPushConfigFromEnv(), slog.Default())
	unsubscribeWebPushEvents := webPushService.RegisterEventHandlers(bus)
	defer unsubscribeWebPushEvents()
	if webPushService.Enabled() {
		slog.Info("browser Web Push is enabled", "vapid_public_key_configured", true)
	} else {
		slog.Info("browser Web Push is disabled; configure DOMUS_VAPID_PUBLIC_KEY, DOMUS_VAPID_PRIVATE_KEY and DOMUS_VAPID_SUBJECT to enable it")
	}
	pushReminderCtx, cancelPushReminders := context.WithCancel(context.Background())
	defer cancelPushReminders()
	pushReminderScheduler := appnotification.NewReminderScheduler(webPushService, repos.Chores, repos.Medicines, repos.Pantry, time.Minute, slog.Default()).WithMedicineTherapies(repos.MedicineTherapies).WithHomeCare(repos.HomeCare).WithEventBus(bus)
	if err := pushReminderScheduler.Start(pushReminderCtx); err != nil {
		slog.Warn("failed to start household Web Push reminder scheduler", "error", err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		pushReminderScheduler.Stop(stopCtx)
	}()

	// 9. Initialize Domestic Chores Reminder Scheduler
	choreScheduler := appchore.NewScheduler(repos.Chores, bus, 1*time.Minute)
	if err := choreScheduler.Start(context.Background()); err != nil {
		slog.Warn("failed to start chore scheduler", "error", err)
	}
	defer choreScheduler.Stop()

	// 9. Initialize Rule Automation Engine & Scenes
	autoEngine := appauto.NewEngine(repos.Automations, repos.Entities, bus)
	sceneService := appscene.NewService(repos.Scenes, bus)

	// 10. Initialize Energy Load Shedding & Multi-tier Presence
	// Load shedding is opt-in via [energy] config: no meter entity and no
	// priority loads are invented here (audit C08). Shed state persists
	// next to the database so a restart can still restore shed loads.
	energyCtrl := appenergy.NewController(appenergy.LoadSheddingConfig{
		MeterEntityKey:   cfg.Energy.LoadSheddingMeterEntityKey,
		MaxPowerWatts:    cfg.Energy.LoadSheddingMaxPowerWatts,
		OverloadDuration: cfg.Energy.LoadSheddingOverloadSeconds,
		RecoveryWatts:    cfg.Energy.LoadSheddingRecoveryWatts,
		RecoveryDelaySec: cfg.Energy.LoadSheddingRecoveryDelaySec,
		PriorityLoads:    cfg.Energy.LoadSheddingPriorityLoads,
		Enabled:          cfg.Energy.LoadSheddingEnabled,
	}, bus).WithStateStore(appenergy.FileStateStore{
		Path: filepath.Join(filepath.Dir(cfg.Database.Path), "load_shedding_state.json"),
	})
	if cfg.Energy.LoadSheddingEnabled {
		slog.Info("load shedding enabled", "meter", cfg.Energy.LoadSheddingMeterEntityKey, "loads", cfg.Energy.LoadSheddingPriorityLoads)
	}

	homeGeofence := apppresence.HomeGeofence{
		Latitude:  cfg.Presence.HomeLatitude,
		Longitude: cfg.Presence.HomeLongitude,
		RadiusM:   cfg.Presence.GeofenceRadiusM,
		Enabled:   cfg.Presence.GeofenceEnabled || cfg.Presence.HomeLatitude != 0 || cfg.Presence.HomeLongitude != 0,
	}
	presenceSvc := apppresence.NewService(homeGeofence, bus)
	presenceCtx, cancelPresence := context.WithCancel(context.Background())
	defer cancelPresence()
	presenceSvc.Start(presenceCtx)

	var sunEngine *appauto.SunEngine
	var commuteTracker *apppresence.CommuteTracker
	if homeGeofence.Enabled {
		sunEngine = appauto.NewSunEngine(homeGeofence.Latitude, homeGeofence.Longitude)
		commuteTracker = apppresence.NewCommuteTracker(bus, apppresence.CommuteConfig{
			HomeLatitude:  homeGeofence.Latitude,
			HomeLongitude: homeGeofence.Longitude,
		})
	} else {
		slog.Warn("home coordinates are not configured; GPS geofencing, commute tracking and solar position are disabled")
	}
	autoEngine.SetSunEngine(sunEngine)

	// Start the automation engine: this subscribes it to the event bus and
	// starts the time/sun scheduler. Without this call no event, time, sun or
	// geofence automation would ever run. Fail startup rather than silently
	// serving a hub whose headline feature is switched off.
	automationCtx, cancelAutomation := context.WithCancel(context.Background())
	defer cancelAutomation()
	if err := autoEngine.Start(automationCtx); err != nil {
		slog.Error("failed to start automation engine; refusing to start", "error", err)
		return 1
	}

	// 11. Telemetry Downsampler (Nightly compaction of telemetry > 30 days old into hourly buckets)
	downsampler := apphistory.NewDownsampler(db)
	ctxDownsample, cancelDownsample := context.WithCancel(context.Background())
	defer cancelDownsample()
	go func() {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		time.Sleep(10 * time.Second)
		cutoff := time.Now().AddDate(0, 0, -30)
		if res, err := downsampler.DownsampleOlderThan(ctxDownsample, cutoff); err == nil && res.BucketsCreated > 0 {
			slog.Info("telemetry downsampling complete", "buckets", res.BucketsCreated, "purged", res.RawPointsPurged)
		}
		for {
			select {
			case <-ctxDownsample.Done():
				return
			case t := <-ticker.C:
				cutoff := t.AddDate(0, 0, -30)
				if res, err := downsampler.DownsampleOlderThan(ctxDownsample, cutoff); err == nil && res.BucketsCreated > 0 {
					slog.Info("nightly telemetry downsampling complete", "buckets", res.BucketsCreated, "purged", res.RawPointsPurged)
				}
			}
		}
	}()

	// 12. Initialize HTTP Server
	srv := serverpkg.NewServer(
		cfg.Server,
		Version,
		startedAt,
		db,
		serverpkg.WithAuth(authService, loginLimiter),
		serverpkg.WithRepositories(repos, bus),
		serverpkg.WithClimateHistory(climateHistoryService),
		serverpkg.WithAutomation(autoEngine, sceneService),
		serverpkg.WithAdvancedFeatures(energyCtrl, presenceSvc, sunEngine, commuteTracker),
		serverpkg.WithSolarSystemConfig(cfg.Presence.HomeLatitude, cfg.Presence.HomeLongitude),
		serverpkg.WithBackupScheduler(backupScheduler),
		serverpkg.WithShareSecretKey(deriveShareKey(masterKey)),
		serverpkg.WithOCPPController(ocppController, os.Getenv("DOMUS_OCPP_LISTEN_ADDR")),
		serverpkg.WithWebSocket(wsHub),
		serverpkg.WithWebPushService(webPushService),
	)

	serverErrCh := make(chan error, 1)
	go func() {
		slog.Info("http server listening", "addr", cfg.Server.Addr())
		if err := srv.Start(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
	}()

	// 7. Emit SystemStarted domain event
	ctxEvt, cancelEvt := context.WithTimeout(context.Background(), 2*time.Second)
	_ = bus.Publish(ctxEvt, events.Event{
		ID:         uuid.NewString(),
		Type:       events.SystemStarted,
		OccurredAt: time.Now(),
		Source:     "domus.system",
	})
	cancelEvt()

	// 8. Wait for termination signals or fatal server error
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	exitCode := 0
	select {
	case sig := <-sigCh:
		slog.Info("received shutdown signal", "signal", sig.String())
	case err := <-serverErrCh:
		slog.Error("fatal http server error", "error", err)
		exitCode = 1
		// A port collision is a configuration/ownership problem, not a
		// transient crash. systemd is configured not to restart this exit code.
		if errors.Is(err, syscall.EADDRINUSE) {
			exitCode = 78 // EX_CONFIG
		}
	}

	// 9. Graceful shutdown
	slog.Info("initiating graceful shutdown...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("error during http server shutdown", "error", err)
	}

	// Stop automations while the event bus is still open so in-flight runs can
	// publish their terminal state and climate overrides can be restored.
	if err := autoEngine.Stop(shutdownCtx); err != nil {
		slog.Error("error during automation engine shutdown", "error", err)
	}

	if err := pluginSupervisor.Stop(shutdownCtx); err != nil {
		slog.Error("error during plugin supervisor shutdown", "error", err)
	}

	slog.Info("domus hub stopped cleanly")
	return exitCode
}

func initLogger(cfg config.LoggingConfig) {
	var level slog.Level
	switch cfg.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: level,
	}

	var handler slog.Handler
	if cfg.Format == "text" {
		handler = slog.NewTextHandler(os.Stdout, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}

	slog.SetDefault(slog.New(handler))
}

// deriveShareKey derives the dashboard share-token signing key from the
// envelope master key with domain separation.
func deriveShareKey(masterKey []byte) []byte {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte("domus-share-token-v1"))
	return mac.Sum(nil)
}
