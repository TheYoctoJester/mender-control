package audit

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Service is the recommended write surface for handlers and workers. It
// stamps the event with an ID and OccurredAt, validates obvious things, and
// logs (rather than returning) errors from the underlying repository so a
// failed audit append never breaks the user-visible operation.
//
// Audit is "log-and-continue" for now: a database hiccup must not abort a
// successful login or user-create. The fallback log line carries the same
// fields and is the operator's recovery path if the audit table is broken.
type Service struct {
	repo   Repository
	now    func() time.Time
	logger *slog.Logger
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now, logger: slog.Default()}
}

// WithLogger returns a copy of the service that uses the supplied logger
// for recovery messages.
func (s *Service) WithLogger(l *slog.Logger) *Service {
	c := *s
	c.logger = l
	return &c
}

// List proxies the repository's filtered list. Exposed on the service so
// callers (the API handler in particular) only need to depend on Service
// rather than both Service and Repository.
func (s *Service) List(ctx context.Context, filter ListFilter) (pagination.Page[Event], error) {
	return s.repo.List(ctx, filter)
}

// ListForEndUser proxies the repository's user-scoped list.
func (s *Service) ListForEndUser(ctx context.Context, userID uuid.UUID, filter ListFilter) (pagination.Page[Event], error) {
	return s.repo.ListForEndUser(ctx, userID, filter)
}

// Record builds an Event from the input and persists it. It never returns an
// error to the caller: persistence failures are logged at WARN with the full
// event payload so the operator can recover the missing entry from logs if
// needed.
func (s *Service) Record(ctx context.Context, in Input) {
	e := s.build(in)
	if err := s.validate(e); err != nil {
		s.logger.WarnContext(ctx, "rejecting invalid audit event",
			"error", err,
			"action", e.Action,
			"subject_type", e.Subject.Type,
			"subject_id", e.Subject.ID,
		)
		return
	}
	if err := s.repo.Append(ctx, e); err != nil {
		s.logger.WarnContext(ctx, "audit append failed; recoverable from this log line",
			"error", err,
			"action", e.Action,
			"actor_id", e.ActorID,
			"actor_email", e.ActorEmail,
			"subject_type", e.Subject.Type,
			"subject_id", e.Subject.ID,
			"severity", e.Severity,
			"metadata", e.Metadata,
		)
	}
}

// Input is the caller's view of an event being recorded. Any field left at
// its zero value gets a sensible default (Severity=info, OccurredAt=now,
// ID=new UUID, Metadata=empty).
type Input struct {
	ActorID    *uuid.UUID
	ActorEmail string
	Action     string
	Subject    Subject
	Severity   Severity
	Metadata   map[string]any
	OccurredAt time.Time
	// OrganizationID scopes the event to an org so org admins can read
	// their subgraph's activity (audit:read). Nil for platform-level
	// events (login, system config, channel/listing curation).
	OrganizationID *uuid.UUID
}

func (s *Service) build(in Input) Event {
	if in.OccurredAt.IsZero() {
		in.OccurredAt = s.now().UTC()
	}
	if in.Severity == "" {
		in.Severity = SeverityInfo
	}
	if in.Metadata == nil {
		in.Metadata = map[string]any{}
	}
	return Event{
		ID:             uuid.New(),
		OccurredAt:     in.OccurredAt,
		ActorID:        in.ActorID,
		ActorEmail:     in.ActorEmail,
		Action:         in.Action,
		Subject:        in.Subject,
		Severity:       in.Severity,
		Metadata:       in.Metadata,
		OrganizationID: in.OrganizationID,
	}
}

func (s *Service) validate(e Event) error {
	if e.Action == "" {
		return fmt.Errorf("action is empty")
	}
	if len(e.Action) > MaxActionLength {
		return fmt.Errorf("action exceeds %d characters", MaxActionLength)
	}
	if e.Subject.Type == "" {
		return fmt.Errorf("subject type is empty")
	}
	if e.Subject.ID == "" {
		return fmt.Errorf("subject id is empty")
	}
	if len(e.Subject.ID) > MaxSubjectIDLength {
		return fmt.Errorf("subject id exceeds %d characters", MaxSubjectIDLength)
	}
	if !e.Severity.Valid() {
		return fmt.Errorf("invalid severity %q", e.Severity)
	}
	if len(e.ActorEmail) > MaxActorEmailLength {
		return fmt.Errorf("actor email exceeds %d characters", MaxActorEmailLength)
	}
	return nil
}
