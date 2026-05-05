// Command worker is the Mender Control background-job runner. It owns
// every non-bootstrap call into Mender Server (per
// docs/planning/02-architecture.md §2.2): the API server enqueues work
// onto the River queue, the worker performs it.
//
// Slice 4.3 starts with a single recurring job (device_sync); future
// slices add deployment polling, PAT health checks, audit retention, and
// channel reconciliation.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/config"
	"github.com/TheYoctoJester/mender-control/internal/crypto"
	"github.com/TheYoctoJester/mender-control/internal/observability"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres"
	"github.com/TheYoctoJester/mender-control/internal/worker"
)

var version = "dev"

func main() {
	var configFile string
	var showVersion bool
	flag.StringVar(&configFile, "config-file", os.Getenv("MENDER_CONTROL_CONFIG_FILE"), "optional YAML overlay")
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.BoolVar(&showVersion, "v", false, "print version and exit (shorthand)")
	flag.Parse()

	if showVersion {
		fmt.Printf("mender-control worker %s\n", version)
		return
	}

	if err := run(configFile); err != nil {
		fmt.Fprintf(os.Stderr, "mender-control worker %s: %v\n", version, err)
		os.Exit(1)
	}
}

func run(configFile string) error {
	cfg, err := config.Load(config.LoadOptions{YAMLPath: configFile})
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	logger := observability.InitLogger(string(cfg.Env), cfg.SlogLevel())
	logger = logger.With("component", "worker", "version", version)

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.InfoContext(rootCtx, "starting mender-control worker")

	pool, err := postgres.NewPool(rootCtx, postgres.PoolConfig{
		URL:      cfg.Database.URL,
		MaxConns: cfg.Database.MaxConns,
		AppName:  cfg.Database.AppName + "-worker",
	})
	if err != nil {
		return fmt.Errorf("opening pgx pool: %w", err)
	}
	defer pool.Close()

	masterKey, err := crypto.LoadKey(cfg.Auth.MasterKeyB64)
	if err != nil {
		return fmt.Errorf("loading master key: %w", err)
	}

	sysconfigRepo := postgres.NewSystemConfigRepository(pool, masterKey)
	patStore := postgres.NewMenderPATSecretRepository(pool, masterKey)
	deviceRepo := postgres.NewDeviceRepository(pool)
	channelRepo := postgres.NewChannelRepository(pool)
	deploymentRepo := postgres.NewDeploymentRepository(pool)
	releaseRepo := postgres.NewReleaseRepository(pool)
	auditRepo := postgres.NewAuditRepository(pool)

	sc, err := sysconfigRepo.Get(rootCtx)
	if err != nil {
		return fmt.Errorf("loading system_config: %w", err)
	}
	syncInterval := time.Duration(sc.DeviceSyncIntervalSeconds) * time.Second
	if syncInterval <= 0 {
		// Fall back to the documented default. The migration seeds this, so
		// reaching this branch implies a manual config-table edit.
		syncInterval = 15 * time.Minute
		logger.WarnContext(rootCtx,
			"system_config.device_sync_interval_seconds is non-positive; using fallback",
			"fallback", syncInterval)
	}

	client, err := worker.Setup(worker.Deps{
		Pool:         pool,
		SysConfig:    sysconfigRepo,
		PATs:         patStore,
		Devices:      deviceRepo,
		Channels:     channelRepo,
		Deployments:  deploymentRepo,
		Releases:     releaseRepo,
		Audits:       auditRepo,
		UserAgent:    fmt.Sprintf("mender-control/%s", version),
		PerPage:      100,
		SyncInterval: syncInterval,
		Logger:       logger,
	})
	if err != nil {
		return fmt.Errorf("setting up river client: %w", err)
	}

	logger.InfoContext(rootCtx, "worker ready",
		"device_sync_interval", syncInterval)

	if err := worker.Run(rootCtx, client, 30*time.Second); err != nil {
		return fmt.Errorf("worker run: %w", err)
	}
	logger.InfoContext(context.Background(), "shut down cleanly")
	return nil
}
