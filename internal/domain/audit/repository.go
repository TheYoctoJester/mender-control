package audit

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Repository persists audit events. There is no Update or Delete: the
// compaction maintenance job operates directly on the table.
type Repository interface {
	Append(ctx context.Context, e Event) error
	List(ctx context.Context, filter ListFilter) (pagination.Page[Event], error)
}

type ListFilter struct {
	From        *time.Time
	To          *time.Time
	ActorID     *uuid.UUID
	SubjectType SubjectType
	SubjectID   string
	Action      string
	Severity    *Severity
	pagination.PageRequest
}
