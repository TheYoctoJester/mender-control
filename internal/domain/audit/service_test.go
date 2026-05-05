//go:build test || integration

package audit

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

func TestService_Record_FillsDefaults(t *testing.T) {
	repo := NewFake()
	svc := NewService(repo)
	ctx := context.Background()

	svc.Record(ctx, Input{
		Action:  ActionUserLogin,
		Subject: Subject{Type: SubjectUser, ID: uuid.NewString()},
	})

	got := repo.Snapshot()
	if len(got) != 1 {
		t.Fatalf("expected 1 event, got %d", len(got))
	}
	e := got[0]
	if e.Severity != SeverityInfo {
		t.Errorf("default severity not info: %q", e.Severity)
	}
	if e.OccurredAt.IsZero() {
		t.Error("OccurredAt zero")
	}
	if e.ID == uuid.Nil {
		t.Error("ID zero")
	}
	if e.Metadata == nil {
		t.Error("Metadata nil; expected {}")
	}
}

func TestService_Record_RejectsInvalid(t *testing.T) {
	repo := NewFake()
	var buf bytes.Buffer
	svc := NewService(repo).WithLogger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	ctx := context.Background()

	cases := map[string]Input{
		"empty action":      {Subject: Subject{Type: SubjectUser, ID: "x"}},
		"empty subject id":  {Action: ActionUserLogin, Subject: Subject{Type: SubjectUser, ID: ""}},
		"empty subject":     {Action: ActionUserLogin, Subject: Subject{Type: "", ID: "x"}},
		"long action":       {Action: strings.Repeat("a", MaxActionLength+1), Subject: Subject{Type: SubjectUser, ID: "x"}},
		"long subject id":   {Action: ActionUserLogin, Subject: Subject{Type: SubjectUser, ID: strings.Repeat("a", MaxSubjectIDLength+1)}},
		"invalid severity":  {Action: ActionUserLogin, Subject: Subject{Type: SubjectUser, ID: "x"}, Severity: "boom"},
		"long actor email":  {Action: ActionUserLogin, Subject: Subject{Type: SubjectUser, ID: "x"}, ActorEmail: strings.Repeat("a", MaxActorEmailLength+1)},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			svc.Record(ctx, in)
		})
	}

	if len(repo.Snapshot()) != 0 {
		t.Errorf("expected zero events recorded, got %d", len(repo.Snapshot()))
	}
	if !strings.Contains(buf.String(), "rejecting invalid audit event") {
		t.Errorf("expected reject log line, got: %s", buf.String())
	}
}

func TestService_Record_LogsOnRepoFailure(t *testing.T) {
	failing := failingRepo{err: errors.New("db boom")}
	var buf bytes.Buffer
	svc := NewService(failing).WithLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	ctx := context.Background()

	svc.Record(ctx, Input{
		Action:  ActionUserLogin,
		Subject: Subject{Type: SubjectUser, ID: "abc"},
	})

	if !strings.Contains(buf.String(), "audit append failed") {
		t.Errorf("expected fallback log line, got: %s", buf.String())
	}
}

type failingRepo struct{ err error }

func (f failingRepo) Append(_ context.Context, _ Event) error { return f.err }
func (f failingRepo) List(_ context.Context, _ ListFilter) (pagination.Page[Event], error) {
	return pagination.Page[Event]{}, f.err
}
func (f failingRepo) ListForEndUser(_ context.Context, _ uuid.UUID, _ ListFilter) (pagination.Page[Event], error) {
	return pagination.Page[Event]{}, f.err
}
func (f failingRepo) DeleteOlderThan(_ context.Context, _ time.Time) (int64, error) {
	return 0, f.err
}

func TestService_Record_StampsActor(t *testing.T) {
	repo := NewFake()
	svc := NewService(repo)
	ctx := context.Background()
	actor := uuid.New()

	svc.Record(ctx, Input{
		ActorID:    &actor,
		ActorEmail: "admin@example.com",
		Action:     ActionUserCreate,
		Subject:    Subject{Type: SubjectUser, ID: uuid.NewString()},
		Severity:   SeverityInfo,
		Metadata:   map[string]any{"role": "regular"},
	})

	got := repo.Snapshot()
	if len(got) != 1 {
		t.Fatalf("expected 1 event")
	}
	e := got[0]
	if e.ActorID == nil || *e.ActorID != actor {
		t.Errorf("actor mismatch: %v", e.ActorID)
	}
	if e.ActorEmail != "admin@example.com" {
		t.Errorf("actor email = %q", e.ActorEmail)
	}
	if e.Metadata["role"] != "regular" {
		t.Errorf("metadata not preserved: %+v", e.Metadata)
	}
}

func TestService_Record_OverridesOccurredAt(t *testing.T) {
	repo := NewFake()
	svc := NewService(repo)
	ctx := context.Background()
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	svc.Record(ctx, Input{
		Action:     ActionUserLogout,
		Subject:    Subject{Type: SubjectUser, ID: "x"},
		OccurredAt: want,
	})

	got := repo.Snapshot()[0]
	if !got.OccurredAt.Equal(want) {
		t.Errorf("OccurredAt = %v, want %v", got.OccurredAt, want)
	}
}
