package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/mender"
)

// MenderChunkCreateArgs is enqueued by the API after the parent
// Deployment row + N pending mender_deployments rows are persisted.
// Each chunk gets its own job; failures of one chunk do not block
// the others.
type MenderChunkCreateArgs struct {
	ChunkID uuid.UUID `json:"chunk_id"`
}

func (MenderChunkCreateArgs) Kind() string { return "mender_chunk_create" }

// MenderChunkCreateWorker reads a pending chunk row, POSTs the
// matching deployment to Mender Server, and persists the
// returned mender_deployment_id (from the Location header). On
// auth-category errors it flips system_config.mender_pat_state to
// invalid; on transient errors it returns the error so River
// retries.
type MenderChunkCreateWorker struct {
	river.WorkerDefaults[MenderChunkCreateArgs]

	SysConfig   sysconfig.Repository
	PATs        mender.PATSecretStore
	Channels    channel.Repository
	Deployments deployment.Repository

	UserAgent string
	NewClient MenderClientFactory
	Logger    *slog.Logger
}

func (w *MenderChunkCreateWorker) Work(ctx context.Context, job *river.Job[MenderChunkCreateArgs]) error {
	logger := w.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With(
		"component", "worker",
		"job_kind", job.Kind,
		"job_id", job.ID,
		"chunk_id", job.Args.ChunkID,
	)

	chunk, err := w.Deployments.GetMenderDeployment(ctx, job.Args.ChunkID)
	if err != nil {
		if errors.Is(err, deployment.ErrNotFound) {
			// The chunk was deleted (parent abort cascades).
			// Drop the job silently.
			return nil
		}
		return fmt.Errorf("loading chunk: %w", err)
	}
	if chunk.CreationStatus != deployment.CreationPending {
		// Already processed.
		return nil
	}

	dep, err := w.Deployments.Get(ctx, chunk.DeploymentID)
	if err != nil {
		return fmt.Errorf("loading parent deployment: %w", err)
	}

	cat, err := w.Channels.GetListing(ctx, dep.ReleaseID)
	if err != nil {
		// Mark create_failed; the parent's status will roll up to
		// partial_failure on the next poll cycle.
		_ = w.Deployments.MarkChunkCreateFailed(ctx, chunk.ID, "listing not found: "+err.Error())
		return nil
	}

	cfg, err := w.SysConfig.Get(ctx)
	if err != nil {
		return fmt.Errorf("loading system_config: %w", err)
	}
	if cfg.MenderPATState == sysconfig.PATStateInvalid || cfg.MenderServerURL == "" {
		_ = w.Deployments.MarkChunkCreateFailed(ctx, chunk.ID, "Mender PAT not usable")
		return nil
	}
	pat, err := w.PATs.Get(ctx)
	if err != nil {
		if errors.Is(err, mender.ErrPATSecretNotFound) {
			_ = w.Deployments.MarkChunkCreateFailed(ctx, chunk.ID, "Mender PAT not configured")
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

	devices := make([]string, len(chunk.DeviceIDs))
	for i, id := range chunk.DeviceIDs {
		devices[i] = id.String()
	}

	menderID, err := client.CreateDeployment(ctx, mender.CreateDeploymentRequest{
		Name:         fmt.Sprintf("%s [%d/%d]", dep.Name, chunk.ChunkIndex+1, chunk.ChunkTotal),
		ArtifactName: cat.MenderReleaseName,
		Devices:      devices,
	})
	if err != nil {
		if mender.IsAuthCategory(err) {
			cfg.MenderPATState = sysconfig.PATStateInvalid
			cfg.UpdatedAt = time.Now().UTC()
			_ = w.SysConfig.Update(ctx, cfg)
			_ = w.Deployments.MarkChunkCreateFailed(ctx, chunk.ID, "Mender PAT rejected (auth)")
			logger.ErrorContext(ctx, "PAT rejected during deployment create; flipped to invalid")
			return nil
		}
		// Transient — let River retry. The chunk row stays in
		// pending_create.
		return fmt.Errorf("creating chunk on Mender: %w", err)
	}

	nextPoll := time.Now().UTC().Add(pollBaseFromConfig(cfg))
	if err := w.Deployments.MarkChunkCreated(ctx, chunk.ID, menderID, &nextPoll); err != nil {
		return fmt.Errorf("marking chunk created: %w", err)
	}

	logger.InfoContext(ctx, "chunk created on Mender",
		"mender_deployment_id", menderID,
		"chunk", fmt.Sprintf("%d/%d", chunk.ChunkIndex+1, chunk.ChunkTotal),
	)
	return nil
}

// DeploymentPollArgs is enqueued recurring at the configured base
// interval. Each invocation fans out to every chunk that's due.
type DeploymentPollArgs struct{}

func (DeploymentPollArgs) Kind() string { return "deployment_poll" }

// DeploymentPollWorker walks pollable chunks (created, non-terminal,
// next_poll_at <= now), fetches per-chunk statistics, persists the
// new statistics, and rolls up the parent deployment's status from
// the chunks. The adaptive interval algorithm matches
// 03-mender-server-integration.md §6.2: the interval doubles after
// a configurable number of unchanged polls, capped at MaxPollInterval.
type DeploymentPollWorker struct {
	river.WorkerDefaults[DeploymentPollArgs]

	SysConfig   sysconfig.Repository
	PATs        mender.PATSecretStore
	Deployments deployment.Repository

	UserAgent string
	NewClient MenderClientFactory
	Logger    *slog.Logger

	// Limit caps how many chunks one tick processes. Defaults to 50.
	Limit int
}

func (w *DeploymentPollWorker) Work(ctx context.Context, job *river.Job[DeploymentPollArgs]) error {
	logger := w.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With("component", "worker", "job_kind", job.Kind, "job_id", job.ID)

	cfg, err := w.SysConfig.Get(ctx)
	if err != nil {
		return fmt.Errorf("loading system_config: %w", err)
	}
	if cfg.MenderPATState == sysconfig.PATStateInvalid || cfg.MenderServerURL == "" {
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

	limit := w.Limit
	if limit <= 0 {
		limit = 50
	}
	chunks, err := w.Deployments.ListPollable(ctx, limit)
	if err != nil {
		return fmt.Errorf("list pollable chunks: %w", err)
	}

	// Track which parents need a status rollup after this tick.
	parentsTouched := map[uuid.UUID]struct{}{}

	for _, chunk := range chunks {
		stats, err := client.GetDeploymentStatistics(ctx, chunk.MenderDeploymentID)
		if err != nil {
			if mender.IsAuthCategory(err) {
				cfg.MenderPATState = sysconfig.PATStateInvalid
				cfg.UpdatedAt = time.Now().UTC()
				_ = w.SysConfig.Update(ctx, cfg)
				logger.ErrorContext(ctx, "PAT rejected during poll; flipped to invalid")
				return nil
			}
			logger.WarnContext(ctx, "polling chunk failed (will retry)",
				"chunk_id", chunk.ID, "error", err)
			continue
		}
		dep, err := client.GetDeployment(ctx, chunk.MenderDeploymentID)
		if err != nil {
			logger.WarnContext(ctx, "fetching deployment header failed (will retry)",
				"chunk_id", chunk.ID, "error", err)
			continue
		}

		newStats := mapStats(stats, len(chunk.DeviceIDs))
		statsChanged := newStats != chunk.Statistics
		statusChanged := dep.Status != chunk.Status

		now := time.Now().UTC()
		next := pickNextPoll(chunk, statsChanged || statusChanged, pollBaseFromConfig(cfg))

		chunk.Status = dep.Status
		chunk.Statistics = newStats
		chunk.LastPolledAt = &now
		chunk.NextPollAt = &next
		if statsChanged || statusChanged {
			chunk.ConsecutiveUnchangedPolls = 0
		} else {
			chunk.ConsecutiveUnchangedPolls++
		}

		if err := w.Deployments.UpdateChunkPollResult(ctx, chunk); err != nil {
			logger.WarnContext(ctx, "persisting chunk poll result failed", "chunk_id", chunk.ID, "error", err)
			continue
		}
		parentsTouched[chunk.DeploymentID] = struct{}{}
	}

	for parentID := range parentsTouched {
		if err := w.rollupParent(ctx, parentID); err != nil {
			logger.WarnContext(ctx, "rolling up parent deployment failed", "deployment_id", parentID, "error", err)
		}
	}
	return nil
}

func (w *DeploymentPollWorker) rollupParent(ctx context.Context, deploymentID uuid.UUID) error {
	dep, err := w.Deployments.Get(ctx, deploymentID)
	if err != nil {
		return err
	}
	chunks, err := w.Deployments.ListChunks(ctx, deploymentID)
	if err != nil {
		return err
	}

	dep.Statistics = deployment.AggregatedStatistics{}
	terminalChunks := 0
	createFailed := 0
	anyInProgress := false
	anyAttention := false

	for _, c := range chunks {
		dep.Statistics = dep.Statistics.Add(c.Statistics)
		switch c.CreationStatus {
		case deployment.CreationFailed:
			createFailed++
			terminalChunks++
		case deployment.CreationCreated:
			switch c.Status {
			case "finished":
				terminalChunks++
				if c.Statistics.Failed > 0 || c.Statistics.NoArtifact > 0 {
					anyAttention = true
				}
			case "aborted":
				terminalChunks++
			default:
				if c.Status == "inprogress" {
					anyInProgress = true
				}
			}
		}
	}

	switch {
	case dep.AbortedAt != nil:
		dep.Status = deployment.StatusAborted
	case terminalChunks == len(chunks) && createFailed > 0 && createFailed < len(chunks):
		dep.Status = deployment.StatusPartialFailure
	case terminalChunks == len(chunks) && createFailed == len(chunks):
		dep.Status = deployment.StatusFailed
	case terminalChunks == len(chunks) && anyAttention:
		// Some devices failed within Mender. Surface as failed so
		// the admin notices.
		dep.Status = deployment.StatusFailed
	case terminalChunks == len(chunks):
		dep.Status = deployment.StatusFinished
		if dep.FinishedAt == nil {
			now := time.Now().UTC()
			dep.FinishedAt = &now
		}
	case anyInProgress, dep.Statistics.Downloading+dep.Statistics.Installing+dep.Statistics.Rebooting > 0:
		dep.Status = deployment.StatusInProgress
		if dep.StartedAt == nil {
			now := time.Now().UTC()
			dep.StartedAt = &now
		}
	default:
		dep.Status = deployment.StatusPending
	}

	return w.Deployments.UpdateStatus(ctx, dep)
}

// mapStats converts Mender's stats payload into our domain shape.
// Total is set to the chunk's device count, since the Mender stats
// payload doesn't include a total field — the caller knows how
// many devices were targeted.
func mapStats(s mender.MenderDeploymentStatsResponse, total int) deployment.AggregatedStatistics {
	return deployment.AggregatedStatistics{
		Total:            total,
		Pending:          s.Pending,
		Downloading:      s.Downloading,
		Installing:       s.Installing,
		Rebooting:        s.Rebooting,
		Success:          s.Success,
		Failed:           s.Failed,
		NoArtifact:       s.NoArtifact,
		AlreadyInstalled: s.AlreadyInstalled,
		Aborted:          s.Aborted,
		Decommissioned:   s.Decommissioned,
	}
}

// pollBaseFromConfig converts sysconfig.PollBaseIntervalSeconds
// into a duration, falling back to deployment.DefaultPollBaseInterval
// when the value is non-positive (a manual sysconfig edit could in
// principle land such a value despite the API validator).
func pollBaseFromConfig(cfg sysconfig.SystemConfig) time.Duration {
	if cfg.PollBaseIntervalSeconds <= 0 {
		return deployment.DefaultPollBaseInterval
	}
	return time.Duration(cfg.PollBaseIntervalSeconds) * time.Second
}

// pickNextPoll implements the adaptive interval per
// 03-mender-server-integration.md §6.2: when nothing changed for
// UnchangedPollsBeforeBack consecutive polls, double the interval
// up to MaxPollInterval.
//
// The base interval is now caller-supplied (read from sysconfig at
// job-invocation time) so an admin's edit on /system takes effect on
// the next poll tick without a worker restart.
func pickNextPoll(c deployment.MenderDeployment, changed bool, base time.Duration) time.Time {
	if base <= 0 {
		base = deployment.DefaultPollBaseInterval
	}
	if changed || c.ConsecutiveUnchangedPolls < deployment.UnchangedPollsBeforeBack {
		return time.Now().UTC().Add(base)
	}
	// Double the interval per consecutive unchanged poll past the
	// threshold. Clamp the step count so the multiplier can't
	// overflow int64 before we compare against the cap.
	steps := c.ConsecutiveUnchangedPolls - deployment.UnchangedPollsBeforeBack + 1
	// 2^6 * base (30s) = 32m > MaxPollInterval (10m), so any
	// further shift just gets clamped — clamp the step count to
	// keep the int64 multiplier well clear of overflow.
	const maxSteps = 6
	if steps > maxSteps {
		steps = maxSteps
	}
	d := base * time.Duration(int64(1)<<uint(steps)) //nolint:gosec
	if d > deployment.MaxPollInterval {
		d = deployment.MaxPollInterval
	}
	return time.Now().UTC().Add(d)
}

// DeploymentAbortArgs aborts every chunk of a parent deployment.
// Enqueued by the API on POST /deployments/{id}/abort. Idempotent
// — chunks already aborted on the Mender side are no-ops.
type DeploymentAbortArgs struct {
	DeploymentID uuid.UUID `json:"deployment_id"`
}

func (DeploymentAbortArgs) Kind() string { return "deployment_abort" }

type DeploymentAbortWorker struct {
	river.WorkerDefaults[DeploymentAbortArgs]

	SysConfig   sysconfig.Repository
	PATs        mender.PATSecretStore
	Deployments deployment.Repository

	UserAgent string
	NewClient MenderClientFactory
	Logger    *slog.Logger
}

func (w *DeploymentAbortWorker) Work(ctx context.Context, job *river.Job[DeploymentAbortArgs]) error {
	logger := w.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With("component", "worker", "job_kind", job.Kind,
		"deployment_id", job.Args.DeploymentID)

	cfg, err := w.SysConfig.Get(ctx)
	if err != nil {
		return fmt.Errorf("loading system_config: %w", err)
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

	chunks, err := w.Deployments.ListChunks(ctx, job.Args.DeploymentID)
	if err != nil {
		return fmt.Errorf("list chunks: %w", err)
	}

	for _, c := range chunks {
		if c.MenderDeploymentID == "" {
			continue
		}
		if err := client.AbortDeployment(ctx, c.MenderDeploymentID); err != nil {
			// Already-aborted chunks return 4xx from Mender; we
			// log and move on. The next poll cycle catches up.
			logger.WarnContext(ctx, "aborting chunk failed", "chunk_id", c.ID, "error", err)
			continue
		}
	}
	logger.InfoContext(ctx, "abort fanned out", "chunk_count", len(chunks))
	return nil
}
