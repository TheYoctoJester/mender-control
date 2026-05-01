// Package worker hosts the background River workers that drive
// out-of-band Mender Server interactions. Per docs/planning/02-architecture.md
// §2.2, only this package (and its callers under cmd/worker) calls
// internal/mender for non-bootstrap operations — the API server enqueues
// work, the worker performs it.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

// DeviceSyncArgs carries no payload — every run reads the configured PAT
// and Mender Server URL from system_config. River identifies job kinds by
// the Kind() string, so distinct args types map to distinct workers.
type DeviceSyncArgs struct{}

// Kind satisfies river.JobArgs.
func (DeviceSyncArgs) Kind() string { return "device_sync" }

// MenderClientFactory builds a *mender.Client for a given URL+PAT. Tests
// override this to return a client backed by a recorded transport or a
// stub.
type MenderClientFactory func(serverURL, pat string, logger *slog.Logger) (*mender.Client, error)

// DeviceSyncWorker pulls every page of /inventory/devices from the
// configured Mender Server and upserts the cache. Auth-category errors
// flip system_config.mender_pat_state to "invalid" so the customer admin
// is notified; other errors are returned so River retries with backoff.
type DeviceSyncWorker struct {
	river.WorkerDefaults[DeviceSyncArgs]

	SysConfig sysconfig.Repository
	PATs      mender.PATSecretStore
	Devices   device.Repository

	UserAgent string
	PerPage   int
	NewClient MenderClientFactory
	Logger    *slog.Logger
}

// Work satisfies river.Worker.
func (w *DeviceSyncWorker) Work(ctx context.Context, job *river.Job[DeviceSyncArgs]) error {
	logger := w.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With("component", "worker", "job_kind", job.Kind, "job_id", job.ID)

	cfg, err := w.SysConfig.Get(ctx)
	if err != nil {
		return fmt.Errorf("loading system config: %w", err)
	}

	switch cfg.MenderPATState {
	case sysconfig.PATStateUnconfigured:
		logger.InfoContext(ctx, "skipping device sync: PAT not configured")
		return nil
	case sysconfig.PATStateInvalid:
		logger.InfoContext(ctx, "skipping device sync: PAT marked invalid; awaiting operator")
		return nil
	}

	if cfg.MenderServerURL == "" {
		logger.WarnContext(ctx, "skipping device sync: server URL is empty despite configured PAT state",
			"pat_state", cfg.MenderPATState)
		return nil
	}

	patSecret, err := w.PATs.Get(ctx)
	if err != nil {
		if errors.Is(err, mender.ErrPATSecretNotFound) {
			logger.WarnContext(ctx, "skipping device sync: PAT secret missing despite configured state",
				"pat_state", cfg.MenderPATState)
			return nil
		}
		return fmt.Errorf("loading PAT: %w", err)
	}

	factory := w.NewClient
	if factory == nil {
		factory = defaultClientFactory(w.UserAgent)
	}
	client, err := factory(cfg.MenderServerURL, patSecret.Token, logger)
	if err != nil {
		return fmt.Errorf("building mender client: %w", err)
	}

	res, syncErr := mender.SyncDevices(ctx, client, w.Devices, w.PerPage)
	if syncErr != nil {
		if mender.IsAuthCategory(syncErr) {
			cfg.MenderPATState = sysconfig.PATStateInvalid
			cfg.UpdatedAt = time.Now().UTC()
			if upErr := w.SysConfig.Update(ctx, cfg); upErr != nil {
				return fmt.Errorf("marking PAT invalid: %w", upErr)
			}
			logger.ErrorContext(ctx, "Mender PAT rejected; flipped state to invalid",
				"pat_id_suffix", lastFour(patSecret.PATID), "error", syncErr.Error())
			return nil
		}
		return fmt.Errorf("syncing devices: %w", syncErr)
	}

	now := time.Now().UTC()
	cfg.MenderPATLastVerifiedAt = &now
	cfg.UpdatedAt = now
	if upErr := w.SysConfig.Update(ctx, cfg); upErr != nil {
		// Non-fatal: the sync itself succeeded; only the bookkeeping field
		// failed to update. The next run will refresh it.
		logger.WarnContext(ctx, "updating mender_pat_last_verified_at failed", "error", upErr)
	}

	logger.InfoContext(ctx, "device sync complete",
		"devices_fetched", res.DevicesFetched,
		"devices_upserted", res.DevicesUpserted,
		"pages", res.Pages)
	return nil
}

func defaultClientFactory(userAgent string) MenderClientFactory {
	return func(serverURL, pat string, logger *slog.Logger) (*mender.Client, error) {
		return mender.NewClient(mender.Config{
			ServerURL: serverURL,
			PAT:       pat,
			UserAgent: userAgent,
			Logger:    logger,
		})
	}
}

func lastFour(s string) string {
	if len(s) <= 4 {
		return s
	}
	return s[len(s)-4:]
}
