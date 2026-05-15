package worker

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
)

// Inserter wraps a River client configured for inserts only. The API
// server uses this to enqueue work without becoming a worker process
// itself — `02-architecture.md` §2.2 keeps Mender Server interaction
// in the worker. Callers wire one Inserter into the API and never
// call Start on the embedded river client.
type Inserter struct {
	client *river.Client[pgx.Tx]
}

// insertOnlyWorker is a stub registered in the Inserter's Workers
// bundle so river.Client.Insert's job-kind validation accepts the
// kinds we Insert. The Inserter never calls Start, so Work is
// guaranteed not to fire — we return a sentinel error in case some
// future code path invokes it by mistake.
type insertOnlyWorker[T river.JobArgs] struct {
	river.WorkerDefaults[T]
}

func (w *insertOnlyWorker[T]) Work(_ context.Context, _ *river.Job[T]) error {
	return errors.New("worker.Inserter: Work called on insert-only stub; this client never processes jobs")
}

// NewInserter constructs an insert-only River client. The Workers
// bundle holds stubs for every job kind the API can enqueue so
// river.Client.Insert's job-kind validation accepts them. Calling
// Start on this client is not supported and would attempt to invoke
// the stubs.
func NewInserter(pool *pgxpool.Pool) (*Inserter, error) {
	workers := river.NewWorkers()
	for _, register := range []func(*river.Workers) error{
		func(w *river.Workers) error { return river.AddWorkerSafely(w, &insertOnlyWorker[DeviceEventArgs]{}) },
		func(w *river.Workers) error {
			return river.AddWorkerSafely(w, &insertOnlyWorker[MenderChunkCreateArgs]{})
		},
		func(w *river.Workers) error {
			return river.AddWorkerSafely(w, &insertOnlyWorker[DeploymentAbortArgs]{})
		},
		func(w *river.Workers) error { return river.AddWorkerSafely(w, &insertOnlyWorker[ReleaseSyncArgs]{}) },
		func(w *river.Workers) error { return river.AddWorkerSafely(w, &insertOnlyWorker[DeviceSyncArgs]{}) },
	} {
		if err := register(workers); err != nil {
			return nil, fmt.Errorf("registering insert-only worker stub: %w", err)
		}
	}
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Workers: workers,
	})
	if err != nil {
		return nil, fmt.Errorf("constructing river insert client: %w", err)
	}
	return &Inserter{client: c}, nil
}

// EnqueueDeviceEvent inserts a single device_event job. The webhook
// receiver calls this once per validated event.
func (i *Inserter) EnqueueDeviceEvent(ctx context.Context, args DeviceEventArgs) error {
	if _, err := i.client.Insert(ctx, args, nil); err != nil {
		return fmt.Errorf("enqueue device_event: %w", err)
	}
	return nil
}

// EnqueueChunkCreate inserts one mender_chunk_create job per chunk.
// The deployments handler calls this in a loop after persisting the
// parent + chunk rows.
func (i *Inserter) EnqueueChunkCreate(ctx context.Context, args MenderChunkCreateArgs) error {
	if _, err := i.client.Insert(ctx, args, nil); err != nil {
		return fmt.Errorf("enqueue mender_chunk_create: %w", err)
	}
	return nil
}

// EnqueueDeploymentAbort inserts a single deployment_abort job for
// the parent deployment id. The worker fans out per-chunk aborts.
func (i *Inserter) EnqueueDeploymentAbort(ctx context.Context, args DeploymentAbortArgs) error {
	if _, err := i.client.Insert(ctx, args, nil); err != nil {
		return fmt.Errorf("enqueue deployment_abort: %w", err)
	}
	return nil
}

// EnqueueReleaseSync inserts a one-off release_sync job. The admin
// "Sync now" button on the Mender releases page calls this. The
// recurring schedule is registered separately by worker.Setup.
func (i *Inserter) EnqueueReleaseSync(ctx context.Context, args ReleaseSyncArgs) error {
	if _, err := i.client.Insert(ctx, args, nil); err != nil {
		return fmt.Errorf("enqueue release_sync: %w", err)
	}
	return nil
}

// EnqueueDeviceSync inserts a one-off device_sync job. The Mender
// bootstrap path fires this after a successful PUT /system/mender/pat
// so the device cache populates without waiting up to one full
// sync interval; the System config card and the Devices page also
// expose a manual "Sync now" button on top of this.
func (i *Inserter) EnqueueDeviceSync(ctx context.Context, args DeviceSyncArgs) error {
	if _, err := i.client.Insert(ctx, args, nil); err != nil {
		return fmt.Errorf("enqueue device_sync: %w", err)
	}
	return nil
}
