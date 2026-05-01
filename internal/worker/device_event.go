package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/riverqueue/river"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

// DeviceEventArgs is enqueued by the API's webhook receiver when a
// signed Mender event arrives. The worker fetches the affected
// device's inventory record and upserts the cache row, so the
// customer admin sees the change well inside the polling cadence.
type DeviceEventArgs struct {
	EventID   string `json:"event_id"`
	DeviceID  string `json:"device_id"`
	EventType string `json:"event_type"`
}

// Kind satisfies river.JobArgs.
func (DeviceEventArgs) Kind() string { return "device_event" }

// DeviceEventWorker handles one device per invocation. It shares the
// same dependency surface as DeviceSyncWorker — separate worker types
// are easier to register, monitor, and reason about than a single
// dispatch worker.
type DeviceEventWorker struct {
	river.WorkerDefaults[DeviceEventArgs]

	SysConfig sysconfig.Repository
	PATs      mender.PATSecretStore
	Devices   device.Repository

	UserAgent string
	NewClient MenderClientFactory
	Logger    *slog.Logger
}

func (w *DeviceEventWorker) Work(ctx context.Context, job *river.Job[DeviceEventArgs]) error {
	logger := w.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With(
		"component", "worker",
		"job_kind", job.Kind,
		"job_id", job.ID,
		"event_id", job.Args.EventID,
		"event_type", job.Args.EventType,
		"device_id", job.Args.DeviceID,
	)

	if job.Args.DeviceID == "" {
		// Bad enqueue. Don't retry; the API would have rejected it if
		// it could have been spotted earlier.
		logger.WarnContext(ctx, "device_event missing device_id; dropping")
		return nil
	}

	cfg, err := w.SysConfig.Get(ctx)
	if err != nil {
		return fmt.Errorf("loading system config: %w", err)
	}
	switch cfg.MenderPATState {
	case sysconfig.PATStateUnconfigured:
		logger.InfoContext(ctx, "skipping device_event: PAT not configured")
		return nil
	case sysconfig.PATStateInvalid:
		logger.InfoContext(ctx, "skipping device_event: PAT marked invalid")
		return nil
	}
	if cfg.MenderServerURL == "" {
		return nil
	}

	pat, err := w.PATs.Get(ctx)
	if err != nil {
		if errors.Is(err, mender.ErrPATSecretNotFound) {
			return nil
		}
		return fmt.Errorf("loading PAT: %w", err)
	}

	factory := w.NewClient
	if factory == nil {
		factory = defaultClientFactory(w.UserAgent)
	}
	client, err := factory(cfg.MenderServerURL, pat.Token, logger)
	if err != nil {
		return fmt.Errorf("building mender client: %w", err)
	}

	raw, fetchErr := client.GetInventoryDevice(ctx, job.Args.DeviceID)
	if fetchErr != nil {
		if mender.IsAuthCategory(fetchErr) {
			cfg.MenderPATState = sysconfig.PATStateInvalid
			if upErr := w.SysConfig.Update(ctx, cfg); upErr != nil {
				return fmt.Errorf("marking PAT invalid: %w", upErr)
			}
			logger.ErrorContext(ctx, "Mender PAT rejected by inventory/devices/{id}; flipped to invalid",
				"error", fetchErr.Error())
			return nil
		}
		var me *mender.Error
		if errors.As(fetchErr, &me) && me.Cat == mender.CategoryNotFound {
			// The device disappeared upstream. Drop the cache row.
			if delErr := w.Devices.Delete(ctx, raw.ID); delErr != nil && !errors.Is(delErr, device.ErrNotFound) {
				return fmt.Errorf("deleting cache row for vanished device: %w", delErr)
			}
			logger.InfoContext(ctx, "device gone from Mender; cache row removed")
			return nil
		}
		return fmt.Errorf("fetching device: %w", fetchErr)
	}

	d := raw.ToDomain()
	if upErr := w.Devices.Upsert(ctx, d); upErr != nil {
		return fmt.Errorf("upserting device row: %w", upErr)
	}
	logger.InfoContext(ctx, "device_event applied")
	return nil
}
