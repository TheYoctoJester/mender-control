package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/riverqueue/river"

	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

// ReleaseSyncArgs carries no payload — the worker reads server URL and
// PAT from system_config the same way DeviceSyncArgs does. The job is
// scheduled by the same SyncInterval as device_sync (slice 7.5
// piggybacks on the existing knob); the API also enqueues a one-off
// instance for the manual "Sync now" button.
type ReleaseSyncArgs struct{}

// Kind satisfies river.JobArgs.
func (ReleaseSyncArgs) Kind() string { return "release_sync" }

// ReleaseSyncWorker pulls every page of /deployments/releases from the
// configured Mender Server, upserts into mender_releases, and prunes
// rows that didn't appear in the latest pass.
type ReleaseSyncWorker struct {
	river.WorkerDefaults[ReleaseSyncArgs]

	SysConfig sysconfig.Repository
	PATs      mender.PATSecretStore
	Releases  release.Repository

	UserAgent string
	PerPage   int
	NewClient MenderClientFactory
	Logger    *slog.Logger
}

// Work satisfies river.Worker.
func (w *ReleaseSyncWorker) Work(ctx context.Context, job *river.Job[ReleaseSyncArgs]) error {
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
		logger.InfoContext(ctx, "skipping release sync: PAT not configured")
		return nil
	case sysconfig.PATStateInvalid:
		logger.InfoContext(ctx, "skipping release sync: PAT marked invalid; awaiting operator")
		return nil
	}

	if cfg.MenderServerURL == "" {
		logger.WarnContext(ctx, "skipping release sync: server URL is empty despite configured PAT state",
			"pat_state", cfg.MenderPATState)
		return nil
	}

	patSecret, err := w.PATs.Get(ctx)
	if err != nil {
		if errors.Is(err, mender.ErrPATSecretNotFound) {
			logger.WarnContext(ctx, "skipping release sync: PAT secret missing despite configured state",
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

	res, syncErr := mender.SyncReleases(ctx, client, w.Releases, w.PerPage)
	if syncErr != nil {
		// Auth-category errors flip the PAT state — same policy as
		// device_sync. Pruning didn't run; that's fine, we'll catch
		// up on the next pass once the operator re-bootstraps.
		if mender.IsAuthCategory(syncErr) {
			logger.ErrorContext(ctx, "Mender PAT rejected during release sync",
				"pat_id_suffix", lastFour(patSecret.PATID), "error", syncErr.Error())
			return nil
		}
		return fmt.Errorf("syncing releases: %w", syncErr)
	}

	logger.InfoContext(ctx, "release sync complete",
		"pages", res.Pages,
		"fetched", res.Fetched,
		"upserted", res.Upserted,
		"pruned", res.Pruned)
	return nil
}
