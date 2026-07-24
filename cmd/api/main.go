// Command api is the Mender Control API server. It loads configuration,
// applies pending database migrations, wires up the domain layer against
// PostgreSQL, and serves the HTTP API on the configured listen address.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/api"
	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/config"
	"github.com/TheYoctoJester/mender-control/internal/crypto"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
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
		fmt.Printf("mender-control api %s\n", version)
		return
	}

	if err := run(configFile); err != nil {
		fmt.Fprintf(os.Stderr, "mender-control api %s: %v\n", version, err)
		os.Exit(1)
	}
}

func run(configFile string) error {
	cfg, err := config.Load(config.LoadOptions{YAMLPath: configFile})
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	logger := observability.InitLogger(string(cfg.Env), cfg.SlogLevel())
	logger = logger.With("component", "api", "version", version)

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.InfoContext(rootCtx, "starting mender-control api")

	if migErr := postgres.MigrateUp(cfg.Database.URL); migErr != nil {
		return fmt.Errorf("applying migrations: %w", migErr)
	}
	logger.InfoContext(rootCtx, "migrations up to date")

	pool, err := postgres.NewPool(rootCtx, postgres.PoolConfig{
		URL:      cfg.Database.URL,
		MaxConns: cfg.Database.MaxConns,
		AppName:  cfg.Database.AppName,
	})
	if err != nil {
		return fmt.Errorf("opening pgx pool: %w", err)
	}
	defer pool.Close()

	if rmErr := postgres.MigrateRiver(rootCtx, pool); rmErr != nil {
		return fmt.Errorf("applying river migrations: %w", rmErr)
	}
	logger.InfoContext(rootCtx, "river migrations up to date")

	masterKey, err := crypto.LoadKey(cfg.Auth.MasterKeyB64)
	if err != nil {
		return fmt.Errorf("loading master key: %w", err)
	}

	users := postgres.NewUserRepository(pool)
	sessions := postgres.NewSessionRepository(pool)
	audits := postgres.NewAuditRepository(pool)
	sysconfigRepo := postgres.NewSystemConfigRepository(pool, masterKey)
	patStore := postgres.NewMenderPATSecretRepository(pool, masterKey)
	deviceRepo := postgres.NewDeviceRepository(pool)
	ownershipRepo := postgres.NewOwnershipRepository(pool)
	channelRepo := postgres.NewChannelRepository(pool)
	organizationRepo := postgres.NewOrganizationRepository(pool)
	authzRepo := postgres.NewAuthzRepository(pool)
	invitationRepo := postgres.NewInvitationRepository(pool)
	groupRepo := postgres.NewGroupRepository(pool)
	claimRepo := postgres.NewClaimRepository(pool)
	claimAcceptTx := postgres.NewClaimAcceptTxRunner(pool)
	deploymentRepo := postgres.NewDeploymentRepository(pool)
	releaseRepo := postgres.NewReleaseRepository(pool)
	overviewRepo := postgres.NewOverviewRepository(pool)
	imageRepo := postgres.NewImageRepository(pool)

	workerInserter, err := worker.NewInserter(pool)
	if err != nil {
		return fmt.Errorf("constructing worker inserter: %w", err)
	}

	hasher := auth.NewBcryptHasher(cfg.Auth.BcryptCost)
	// Resolve the TTL fresh from system_config on every login so an
	// admin's edit on /system takes effect on the next sign-in
	// without a binary restart. Defaults are the env-configured
	// fallback; sysconfig errors silently fall through to those.
	sessionStore := auth.NewSessionStore(sessions, users, auth.SessionStoreConfig{
		DefaultTTL:    cfg.Auth.SessionDuration,
		RememberMeTTL: cfg.Auth.RememberMeDuration,
		TTLOverride: func(ctx context.Context) time.Duration {
			sc, err := sysconfigRepo.Get(ctx)
			if err != nil {
				return 0
			}
			return time.Duration(sc.SessionDurationSeconds) * time.Second
		},
	})
	identity := auth.NewBcryptIdentitySource(users)
	userSvc := user.NewService(users)
	auditSvc := audit.NewService(audits).WithLogger(logger.With("component", "audit"))

	go sessionStore.RunCleanup(rootCtx, cfg.Auth.SessionCleanupPeriod)

	srv := api.NewServer(api.ServerDeps{
		Config:         cfg,
		Users:          users,
		Sessions:       sessionStore,
		Identity:       identity,
		Hasher:         hasher,
		UserSvc:        userSvc,
		AuditSvc:       auditSvc,
		MenderProber:   api.LiveProber{},
		SysConfig:      sysconfigRepo,
		MenderPATStore: patStore,
		Devices:        deviceRepo,
		Ownerships:     ownershipRepo,
		Channels:       channelRepo,
		Organizations:  organizationRepo,
		Authz:          authzRepo,
		Invitations:    invitationRepo,
		Groups:         groupRepo,
		Claims:         claimRepo,
		ClaimAcceptTx:  claimAcceptTx,
		Deployments:    deploymentRepo,
		Releases:       releaseRepo,
		Overview:       overviewRepo,
		Images:         imageRepo,
		WorkerInserter: workerInserter,
		Logger:         logger,
	})

	httpSrv := &http.Server{
		Addr:         cfg.Listen.Addr,
		Handler:      srv.Routes(),
		ReadTimeout:  cfg.Listen.ReadTimeout,
		WriteTimeout: cfg.Listen.WriteTimeout,
		IdleTimeout:  cfg.Listen.IdleTimeout,
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.InfoContext(rootCtx, "listening", "addr", httpSrv.Addr)
		if err := httpSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	select {
	case <-rootCtx.Done():
		logger.InfoContext(context.Background(), "received shutdown signal")
	case err := <-serveErr:
		if err != nil {
			return fmt.Errorf("http server: %w", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.ErrorContext(shutdownCtx, "graceful shutdown failed", "error", err)
		return err
	}
	slog.InfoContext(shutdownCtx, "shut down cleanly")
	return nil
}
