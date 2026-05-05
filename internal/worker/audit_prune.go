package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
)

// AuditPruneArgs is the recurring job that honours
// system_config.audit_retention_days. Reading sysconfig per
// invocation lets an admin's edit on /system take effect on the next
// daily tick without a worker restart.
type AuditPruneArgs struct{}

func (AuditPruneArgs) Kind() string { return "audit_prune" }

// AuditPruneWorker drops audit_events rows older than now() minus
// the configured retention window. Sysconfig is the source of
// truth; the env-only fallback keeps a misconfigured (or zero)
// value from accidentally truncating the entire log.
type AuditPruneWorker struct {
	river.WorkerDefaults[AuditPruneArgs]

	SysConfig sysconfig.Repository
	Audits    audit.Repository
	Logger    *slog.Logger
}

func (w *AuditPruneWorker) Work(ctx context.Context, job *river.Job[AuditPruneArgs]) error {
	logger := w.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = logger.With("component", "worker", "job_kind", job.Kind, "job_id", job.ID)

	cfg, err := w.SysConfig.Get(ctx)
	if err != nil {
		return fmt.Errorf("loading system_config: %w", err)
	}
	days := cfg.AuditRetentionDays
	if days <= 0 {
		// A non-positive value would mean "delete everything", which
		// is almost certainly an operator mistake. Skip the run and
		// log so the operator notices.
		logger.WarnContext(ctx,
			"audit prune skipped: audit_retention_days is non-positive",
			"audit_retention_days", days,
		)
		return nil
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)

	removed, err := w.Audits.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("pruning audit events: %w", err)
	}
	if removed > 0 {
		logger.InfoContext(ctx,
			"audit retention prune complete",
			"removed_rows", removed,
			"cutoff", cutoff.Format(time.RFC3339),
			"audit_retention_days", days,
		)
	} else {
		logger.DebugContext(ctx,
			"audit retention prune ran; nothing to remove",
			"cutoff", cutoff.Format(time.RFC3339),
			"audit_retention_days", days,
		)
	}
	return nil
}
