//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

func mustEvent(t *testing.T, action string, when time.Time) audit.Event {
	t.Helper()
	return audit.Event{
		ID:         uuid.New(),
		OccurredAt: when.UTC().Truncate(time.Microsecond),
		ActorEmail: "test@example.com",
		Action:     action,
		Subject:    audit.Subject{Type: audit.SubjectUser, ID: uuid.NewString()},
		Severity:   audit.SeverityInfo,
		Metadata:   map[string]any{"k": "v", "n": float64(42)},
	}
}

func TestAuditRepository_AppendAndList(t *testing.T) {
	pool := startContainer(t)
	truncateAuditEvents(t, pool)
	repo := NewAuditRepository(pool)
	ctx := t.Context()

	when := time.Now().UTC().Truncate(time.Microsecond)
	e := mustEvent(t, audit.ActionUserLogin, when)
	if err := repo.Append(ctx, e); err != nil {
		t.Fatalf("append: %v", err)
	}

	page, err := repo.List(ctx, audit.ListFilter{
		PageRequest: pagination.PageRequest{PageSize: 10},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("got %d items, want 1", len(page.Items))
	}
	got := page.Items[0]
	if got.Action != e.Action {
		t.Errorf("action mismatch: %q vs %q", got.Action, e.Action)
	}
	if got.Subject.Type != audit.SubjectUser {
		t.Errorf("subject type mismatch: %q", got.Subject.Type)
	}
	if got.Metadata["k"] != "v" {
		t.Errorf("metadata not preserved: %+v", got.Metadata)
	}
}

func TestAuditRepository_FilterByAction(t *testing.T) {
	pool := startContainer(t)
	truncateAuditEvents(t, pool)
	repo := NewAuditRepository(pool)
	ctx := t.Context()

	now := time.Now().UTC()
	for _, action := range []string{
		audit.ActionUserLogin,
		audit.ActionUserLogin,
		audit.ActionUserLogout,
	} {
		e := mustEvent(t, action, now)
		if err := repo.Append(ctx, e); err != nil {
			t.Fatalf("append: %v", err)
		}
	}

	page, err := repo.List(ctx, audit.ListFilter{
		Action:      audit.ActionUserLogin,
		PageRequest: pagination.PageRequest{PageSize: 10},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if got := len(page.Items); got != 2 {
		t.Errorf("filter by action returned %d events, want 2", got)
	}
}

func TestAuditRepository_FilterByActorAndSeverity(t *testing.T) {
	pool := startContainer(t)
	truncateAuditEvents(t, pool)
	repo := NewAuditRepository(pool)
	ctx := t.Context()

	actor := uuid.New()
	now := time.Now().UTC()

	for i, sev := range []audit.Severity{audit.SeverityInfo, audit.SeverityWarning, audit.SeverityError} {
		e := mustEvent(t, audit.ActionUserLogin, now.Add(time.Duration(i)*time.Second))
		actorCopy := actor
		e.ActorID = &actorCopy
		e.Severity = sev
		if err := repo.Append(ctx, e); err != nil {
			t.Fatalf("append: %v", err)
		}
	}

	// Filter by actor — should see all 3.
	page, err := repo.List(ctx, audit.ListFilter{
		ActorID:     &actor,
		PageRequest: pagination.PageRequest{PageSize: 10},
	})
	if err != nil {
		t.Fatalf("list by actor: %v", err)
	}
	if got := len(page.Items); got != 3 {
		t.Errorf("filter by actor returned %d, want 3", got)
	}

	// Filter by warning only.
	warn := audit.SeverityWarning
	page, err = repo.List(ctx, audit.ListFilter{
		Severity:    &warn,
		PageRequest: pagination.PageRequest{PageSize: 10},
	})
	if err != nil {
		t.Fatalf("list by severity: %v", err)
	}
	if got := len(page.Items); got != 1 {
		t.Errorf("filter by severity warning returned %d, want 1", got)
	}
}

func TestAuditRepository_DateRange(t *testing.T) {
	pool := startContainer(t)
	truncateAuditEvents(t, pool)
	repo := NewAuditRepository(pool)
	ctx := t.Context()

	base := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 5; i++ {
		e := mustEvent(t, audit.ActionUserLogin, base.Add(time.Duration(i)*time.Hour))
		if err := repo.Append(ctx, e); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	from := base.Add(time.Hour)
	to := base.Add(3 * time.Hour)
	page, err := repo.List(ctx, audit.ListFilter{
		From:        &from,
		To:          &to,
		PageRequest: pagination.PageRequest{PageSize: 10},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if got := len(page.Items); got != 3 {
		t.Errorf("date range returned %d items, want 3 (hours 1, 2, 3)", got)
	}
}

func TestAuditRepository_Pagination(t *testing.T) {
	pool := startContainer(t)
	truncateAuditEvents(t, pool)
	repo := NewAuditRepository(pool)
	ctx := t.Context()

	base := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 7; i++ {
		e := mustEvent(t, audit.ActionUserLogin, base.Add(time.Duration(i)*time.Second))
		if err := repo.Append(ctx, e); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	page1, err := repo.List(ctx, audit.ListFilter{
		PageRequest: pagination.PageRequest{PageSize: 3},
	})
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if len(page1.Items) != 3 {
		t.Errorf("page1 = %d, want 3", len(page1.Items))
	}
	if page1.NextCursor == "" {
		t.Fatal("expected next_cursor")
	}

	page2, err := repo.List(ctx, audit.ListFilter{
		PageRequest: pagination.PageRequest{Cursor: page1.NextCursor, PageSize: 3},
	})
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(page2.Items) != 3 {
		t.Errorf("page2 = %d, want 3", len(page2.Items))
	}

	page3, err := repo.List(ctx, audit.ListFilter{
		PageRequest: pagination.PageRequest{Cursor: page2.NextCursor, PageSize: 3},
	})
	if err != nil {
		t.Fatalf("page3: %v", err)
	}
	if len(page3.Items) != 1 {
		t.Errorf("page3 = %d, want 1", len(page3.Items))
	}
	if page3.NextCursor != "" {
		t.Errorf("page3 should have empty next_cursor, got %q", page3.NextCursor)
	}
}

