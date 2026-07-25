package audit

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Repository persists audit events. The append-only invariant is the
// shape of the API surface (no per-row Update); the explicit
// DeleteOlderThan is the retention compaction reserved for the
// maintenance job (02-architecture.md §8).
type Repository interface {
	Append(ctx context.Context, e Event) error
	List(ctx context.Context, filter ListFilter) (pagination.Page[Event], error)
	// ListForEndUser returns events the user is allowed to see —
	// where they're the actor, or the subject is a device they
	// actively own. Time/page filters from ListFilter still apply;
	// the user filters (ActorID, SubjectType, SubjectID, Action,
	// Severity) are ignored to keep the predicate simple.
	ListForEndUser(ctx context.Context, userID uuid.UUID, filter ListFilter) (pagination.Page[Event], error)
	// DeleteOlderThan drops every audit row whose occurred_at is
	// strictly older than the supplied cutoff. Returns the row
	// count for logging / observability. Called by the worker's
	// recurring audit_prune job; cutoff is now() minus
	// system_config.audit_retention_days.
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

type ListFilter struct {
	From        *time.Time
	To          *time.Time
	ActorID     *uuid.UUID
	SubjectType SubjectType
	SubjectID   string
	Action      string
	Severity    *Severity
	// OrganizationIDs scopes the feed to events stamped with one of
	// these orgs (audit:read roll-up). Nil/empty means unscoped
	// (platform admin). NULL-org events never match a non-empty filter.
	OrganizationIDs []uuid.UUID
	pagination.PageRequest
}
