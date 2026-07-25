package deployment

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

type ListFilter struct {
	Status      *Status
	InitiatedBy *uuid.UUID
	// OrganizationIDs scopes the list to deployments stamped with one
	// of these orgs. Nil/empty means unscoped (platform admin). Rows
	// with a NULL organization_id never match a non-empty filter.
	OrganizationIDs []uuid.UUID
	pagination.PageRequest
}

// Repository is a single interface that owns both the parent
// deployment row and the per-chunk MenderDeployment rows. Callers
// use Create to persist the parent + initial chunk rows in a
// single transaction.
type Repository interface {
	Get(ctx context.Context, id uuid.UUID) (Deployment, error)

	// Create persists the Deployment plus all of its MenderDeployment
	// chunks atomically. The implementation assigns IDs.
	Create(ctx context.Context, d Deployment, chunks []MenderDeployment) (Deployment, []MenderDeployment, error)

	UpdateStatus(ctx context.Context, d Deployment) error
	Abort(ctx context.Context, id uuid.UUID, by uuid.UUID) error

	List(ctx context.Context, filter ListFilter) (pagination.Page[Deployment], error)
	ListForUser(ctx context.Context, userID uuid.UUID, filter ListFilter) (pagination.Page[Deployment], error)

	// ListForDevice returns deployments whose target_device_ids
	// contains the supplied device. Used by the per-device detail
	// page; bounded by limit to keep the JSON @> scan cheap.
	ListForDevice(ctx context.Context, deviceID uuid.UUID, limit int) ([]Deployment, error)

	GetMenderDeployment(ctx context.Context, id uuid.UUID) (MenderDeployment, error)
	ListChunks(ctx context.Context, deploymentID uuid.UUID) ([]MenderDeployment, error)

	// ListPendingCreate returns chunks whose creation_status is
	// pending_create (i.e. the worker still needs to POST them to
	// Mender). Bounded so the worker doesn't blow the pool.
	ListPendingCreate(ctx context.Context, limit int) ([]MenderDeployment, error)

	// ListPollable returns chunks the polling worker should pick
	// up next: creation_status=created, status not terminal,
	// next_poll_at in the past or null.
	ListPollable(ctx context.Context, limit int) ([]MenderDeployment, error)

	MarkChunkCreated(ctx context.Context, chunkID uuid.UUID, menderID string, nextPollAt *time.Time) error
	MarkChunkCreateFailed(ctx context.Context, chunkID uuid.UUID, errMsg string) error
	UpdateChunkPollResult(ctx context.Context, md MenderDeployment) error
}
