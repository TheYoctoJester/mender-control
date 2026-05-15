package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

// Deps is the set of collaborators cmd/worker assembles before constructing
// the River client. Each repository implementation is the same Postgres-
// backed type used by the API server; the worker imports interfaces from
// internal/domain to avoid a hard coupling.
type Deps struct {
	Pool        *pgxpool.Pool
	SysConfig   sysconfig.Repository
	PATs        mender.PATSecretStore
	Devices     device.Repository
	Channels    channel.Repository
	Deployments deployment.Repository
	Releases    release.Repository
	// Audits, when non-nil, enables the recurring audit_prune job
	// honoring system_config.audit_retention_days.
	Audits audit.Repository

	UserAgent    string
	PerPage      int
	SyncInterval time.Duration

	// MaxWorkers caps concurrent jobs in the default queue. v1 has a single
	// recurring job so 1 is enough; we pick a small headroom for ad-hoc
	// enqueues introduced in later slices.
	MaxWorkers int

	// NewMenderClient is an optional override for tests. Production passes
	// nil and the worker uses mender.NewClient with retryablehttp defaults.
	NewMenderClient MenderClientFactory

	// RunOnStart causes a device_sync to fire immediately on worker startup
	// in addition to the recurring schedule. Defaults to true so a fresh
	// deployment populates the cache without waiting one full interval.
	RunOnStart *bool

	Logger *slog.Logger
}

// Setup constructs (but does not start) a River client wired with the
// workers and periodic schedules slice 4.3 needs. The caller invokes
// Start/Stop and observes the lifecycle.
func Setup(d Deps) (*river.Client[pgx.Tx], error) {
	if d.Pool == nil {
		return nil, errors.New("worker.Setup: Pool is required")
	}
	if d.SysConfig == nil || d.PATs == nil || d.Devices == nil {
		return nil, errors.New("worker.Setup: SysConfig, PATs, Devices are required")
	}
	if d.SyncInterval <= 0 {
		return nil, errors.New("worker.Setup: SyncInterval must be positive")
	}
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxWorkers := d.MaxWorkers
	if maxWorkers <= 0 {
		maxWorkers = 5
	}
	runOnStart := true
	if d.RunOnStart != nil {
		runOnStart = *d.RunOnStart
	}

	workers := river.NewWorkers()
	if err := river.AddWorkerSafely(workers, &DeviceSyncWorker{
		SysConfig: d.SysConfig,
		PATs:      d.PATs,
		Devices:   d.Devices,
		UserAgent: d.UserAgent,
		PerPage:   d.PerPage,
		NewClient: d.NewMenderClient,
		Logger:    logger,
	}); err != nil {
		return nil, fmt.Errorf("registering DeviceSyncWorker: %w", err)
	}
	if err := river.AddWorkerSafely(workers, &DeviceEventWorker{
		SysConfig: d.SysConfig,
		PATs:      d.PATs,
		Devices:   d.Devices,
		UserAgent: d.UserAgent,
		NewClient: d.NewMenderClient,
		Logger:    logger,
	}); err != nil {
		return nil, fmt.Errorf("registering DeviceEventWorker: %w", err)
	}
	if d.Releases != nil {
		if err := river.AddWorkerSafely(workers, &ReleaseSyncWorker{
			SysConfig: d.SysConfig,
			PATs:      d.PATs,
			Releases:  d.Releases,
			UserAgent: d.UserAgent,
			PerPage:   d.PerPage,
			NewClient: d.NewMenderClient,
			Logger:    logger,
		}); err != nil {
			return nil, fmt.Errorf("registering ReleaseSyncWorker: %w", err)
		}
	}
	if d.Channels != nil && d.Deployments != nil {
		if err := river.AddWorkerSafely(workers, &MenderChunkCreateWorker{
			SysConfig:   d.SysConfig,
			PATs:        d.PATs,
			Channels:    d.Channels,
			Deployments: d.Deployments,
			UserAgent:   d.UserAgent,
			NewClient:   d.NewMenderClient,
			Logger:      logger,
		}); err != nil {
			return nil, fmt.Errorf("registering MenderChunkCreateWorker: %w", err)
		}
		if err := river.AddWorkerSafely(workers, &DeploymentPollWorker{
			SysConfig:   d.SysConfig,
			PATs:        d.PATs,
			Deployments: d.Deployments,
			UserAgent:   d.UserAgent,
			NewClient:   d.NewMenderClient,
			Logger:      logger,
		}); err != nil {
			return nil, fmt.Errorf("registering DeploymentPollWorker: %w", err)
		}
		if err := river.AddWorkerSafely(workers, &DeploymentAbortWorker{
			SysConfig:   d.SysConfig,
			PATs:        d.PATs,
			Deployments: d.Deployments,
			UserAgent:   d.UserAgent,
			NewClient:   d.NewMenderClient,
			Logger:      logger,
		}); err != nil {
			return nil, fmt.Errorf("registering DeploymentAbortWorker: %w", err)
		}
	}
	if d.Audits != nil {
		if err := river.AddWorkerSafely(workers, &AuditPruneWorker{
			SysConfig: d.SysConfig,
			Audits:    d.Audits,
			Logger:    logger,
		}); err != nil {
			return nil, fmt.Errorf("registering AuditPruneWorker: %w", err)
		}
	}

	cfg := &river.Config{
		Logger: logger,
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: maxWorkers},
		},
		Workers:      workers,
		PeriodicJobs: buildPeriodicJobs(d, runOnStart),
	}

	c, err := river.NewClient(riverpgxv5.New(d.Pool), cfg)
	if err != nil {
		return nil, fmt.Errorf("constructing river client: %w", err)
	}
	return c, nil
}

// buildPeriodicJobs assembles the list of recurring jobs based on
// which collaborators were wired in. Release sync only runs when
// d.Releases is set; deployment polling only runs when both Channels
// and Deployments are.
func buildPeriodicJobs(d Deps, runOnStart bool) []*river.PeriodicJob {
	jobs := []*river.PeriodicJob{
		river.NewPeriodicJob(
			river.PeriodicInterval(d.SyncInterval),
			func() (river.JobArgs, *river.InsertOpts) {
				return DeviceSyncArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: runOnStart},
		),
	}
	if d.Releases != nil {
		// Piggybacks on SyncInterval — releases change at most a few
		// times a day so the device cadence is more than enough. The
		// API also enqueues a one-off ReleaseSyncArgs for the manual
		// "Sync now" button.
		jobs = append(jobs, river.NewPeriodicJob(
			river.PeriodicInterval(d.SyncInterval),
			func() (river.JobArgs, *river.InsertOpts) {
				return ReleaseSyncArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: runOnStart},
		))
	}
	if d.Channels != nil && d.Deployments != nil {
		jobs = append(jobs, river.NewPeriodicJob(
			// Deployment polling tick. The handler internally
			// uses the per-chunk next_poll_at + adaptive
			// interval for actual cadence; the periodic job
			// is just the heartbeat that drives the dispatch.
			river.PeriodicInterval(deployment.DefaultPollBaseInterval),
			func() (river.JobArgs, *river.InsertOpts) {
				return DeploymentPollArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		))
	}
	if d.Audits != nil {
		// Daily audit retention prune. The handler reads
		// system_config.audit_retention_days at each invocation,
		// so an admin's edit on /system takes effect on the next
		// day's tick. RunOnStart=false to avoid a startup-time
		// surprise on a freshly-deployed instance with no audit
		// rows yet.
		jobs = append(jobs, river.NewPeriodicJob(
			river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return AuditPruneArgs{}, nil
			},
			&river.PeriodicJobOpts{RunOnStart: false},
		))
	}
	return jobs
}

// Run blocks until ctx is cancelled, then triggers a graceful River stop
// with the supplied shutdown timeout. Returns the error from Start, Stop,
// or context cancellation as appropriate.
func Run(ctx context.Context, c *river.Client[pgx.Tx], shutdownTimeout time.Duration) error {
	if err := c.Start(ctx); err != nil {
		return fmt.Errorf("river start: %w", err)
	}
	<-ctx.Done()
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := c.Stop(stopCtx); err != nil {
		return fmt.Errorf("river stop: %w", err)
	}
	return nil
}
