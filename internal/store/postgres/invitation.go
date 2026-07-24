package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/invitation"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// InvitationRepository implements invitation.Repository against
// PostgreSQL.
type InvitationRepository struct {
	pool *pgxpool.Pool
}

func NewInvitationRepository(pool *pgxpool.Pool) *InvitationRepository {
	return &InvitationRepository{pool: pool}
}

func (r *InvitationRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *InvitationRepository) Create(ctx context.Context, inv invitation.Invitation, tokenHash string) (invitation.Invitation, error) {
	row, err := r.q().CreateInvitation(ctx, gen.CreateInvitationParams{
		OrganizationID: inv.OrganizationID,
		Email:          inv.Email,
		RoleID:         inv.RoleID,
		InvitedBy:      inv.InvitedBy,
		TokenHash:      tokenHash,
		ExpiresAt:      pgTimestamptz(inv.ExpiresAt),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return invitation.Invitation{}, invitation.ErrNotFound
		}
		return invitation.Invitation{}, fmt.Errorf("create invitation: %w", err)
	}
	return invitationFrom(row.ID, row.OrganizationID, row.Email, row.RoleID, row.InvitedBy, row.Status, row.ExpiresAt, row.CreatedAt, row.AcceptedAt), nil
}

func (r *InvitationRepository) ListForOrg(ctx context.Context, orgID uuid.UUID) ([]invitation.Invitation, error) {
	rows, err := r.q().ListInvitationsForOrg(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list invitations: %w", err)
	}
	out := make([]invitation.Invitation, 0, len(rows))
	for _, row := range rows {
		out = append(out, invitationFrom(row.ID, row.OrganizationID, row.Email, row.RoleID, row.InvitedBy, row.Status, row.ExpiresAt, row.CreatedAt, row.AcceptedAt))
	}
	return out, nil
}

func (r *InvitationRepository) ListPendingForEmail(ctx context.Context, email string) ([]invitation.Invitation, error) {
	rows, err := r.q().ListPendingInvitationsForEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("list pending invitations: %w", err)
	}
	out := make([]invitation.Invitation, 0, len(rows))
	for _, row := range rows {
		out = append(out, invitationFrom(row.ID, row.OrganizationID, row.Email, row.RoleID, row.InvitedBy, row.Status, row.ExpiresAt, row.CreatedAt, row.AcceptedAt))
	}
	return out, nil
}

func (r *InvitationRepository) GetByTokenHash(ctx context.Context, tokenHash string) (invitation.Invitation, error) {
	row, err := r.q().GetInvitationByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return invitation.Invitation{}, invitation.ErrNotFound
		}
		return invitation.Invitation{}, fmt.Errorf("get invitation: %w", err)
	}
	return invitationFrom(row.ID, row.OrganizationID, row.Email, row.RoleID, row.InvitedBy, row.Status, row.ExpiresAt, row.CreatedAt, row.AcceptedAt), nil
}

func (r *InvitationRepository) Revoke(ctx context.Context, id, orgID uuid.UUID) error {
	n, err := r.q().RevokeInvitation(ctx, gen.RevokeInvitationParams{ID: id, OrganizationID: orgID})
	if err != nil {
		return fmt.Errorf("revoke invitation: %w", err)
	}
	if n == 0 {
		// No pending invitation with that (id, org): absent, wrong
		// org, or already resolved. Reported uniformly as not-found.
		return invitation.ErrNotFound
	}
	return nil
}

func (r *InvitationRepository) MarkAccepted(ctx context.Context, id uuid.UUID) error {
	n, err := r.q().MarkInvitationAccepted(ctx, id)
	if err != nil {
		return fmt.Errorf("mark invitation accepted: %w", err)
	}
	if n == 0 {
		return invitation.ErrNotPending
	}
	return nil
}

func invitationFrom(
	id, orgID uuid.UUID, email string, roleID uuid.UUID, invitedBy *uuid.UUID,
	status string, expiresAt, createdAt, acceptedAt pgtype.Timestamptz,
) invitation.Invitation {
	inv := invitation.Invitation{
		ID:             id,
		OrganizationID: orgID,
		Email:          email,
		RoleID:         roleID,
		InvitedBy:      invitedBy,
		Status:         invitation.Status(status),
		ExpiresAt:      expiresAt.Time,
		CreatedAt:      createdAt.Time,
	}
	if acceptedAt.Valid {
		t := acceptedAt.Time
		inv.AcceptedAt = &t
	}
	return inv
}

func pgTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}
