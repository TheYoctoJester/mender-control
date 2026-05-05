//go:build test || integration

package worker

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
)

func newAuditPruneJob() *river.Job[AuditPruneArgs] {
	return &river.Job[AuditPruneArgs]{
		JobRow: &rivertype.JobRow{ID: 1, Kind: AuditPruneArgs{}.Kind()},
	}
}

func TestAuditPruneWorker_HonoursRetentionDays(t *testing.T) {
	scFake := sysconfig.NewFake()
	cfg := scFake.Snapshot()
	cfg.AuditRetentionDays = 30
	if err := scFake.Update(t.Context(), cfg); err != nil {
		t.Fatalf("seed sysconfig: %v", err)
	}

	auditFake := audit.NewFake()
	now := time.Now().UTC()
	keep := audit.Event{
		ID: uuid.New(), OccurredAt: now.Add(-24 * time.Hour),
		Action: "user.login", Severity: audit.SeverityInfo,
		Subject: audit.Subject{Type: audit.SubjectUser, ID: uuid.NewString()},
	}
	prune := audit.Event{
		ID: uuid.New(), OccurredAt: now.Add(-31 * 24 * time.Hour),
		Action: "user.login", Severity: audit.SeverityInfo,
		Subject: audit.Subject{Type: audit.SubjectUser, ID: uuid.NewString()},
	}
	if err := auditFake.Append(t.Context(), keep); err != nil {
		t.Fatalf("append keep: %v", err)
	}
	if err := auditFake.Append(t.Context(), prune); err != nil {
		t.Fatalf("append prune: %v", err)
	}

	w := &AuditPruneWorker{SysConfig: scFake, Audits: auditFake}
	if err := w.Work(t.Context(), newAuditPruneJob()); err != nil {
		t.Fatalf("work: %v", err)
	}

	got := auditFake.Snapshot()
	if len(got) != 1 {
		t.Fatalf("rows after prune = %d, want 1 (the recent one)", len(got))
	}
	if got[0].ID != keep.ID {
		t.Errorf("kept the wrong row: %v", got[0].ID)
	}
}

func TestAuditPruneWorker_SkipsWhenRetentionNonPositive(t *testing.T) {
	scFake := sysconfig.NewFake()
	cfg := scFake.Snapshot()
	cfg.AuditRetentionDays = 0
	if err := scFake.Update(t.Context(), cfg); err != nil {
		t.Fatalf("seed sysconfig: %v", err)
	}

	auditFake := audit.NewFake()
	old := audit.Event{
		ID: uuid.New(), OccurredAt: time.Now().UTC().Add(-365 * 24 * time.Hour),
		Action: "user.login", Severity: audit.SeverityInfo,
		Subject: audit.Subject{Type: audit.SubjectUser, ID: uuid.NewString()},
	}
	if err := auditFake.Append(context.Background(), old); err != nil {
		t.Fatalf("append: %v", err)
	}

	w := &AuditPruneWorker{SysConfig: scFake, Audits: auditFake}
	if err := w.Work(t.Context(), newAuditPruneJob()); err != nil {
		t.Fatalf("work: %v", err)
	}
	if got := auditFake.Snapshot(); len(got) != 1 {
		t.Errorf("non-positive retention should be a no-op; got %d rows kept", len(got))
	}
}
