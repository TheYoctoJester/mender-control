package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// ClaimRepository implements claim.Repository against PostgreSQL.
//
// The repo holds a gen.DBTX so a tx-bound clone is just
// NewClaimRepositoryOn(tx). The accept transition (claim resolve
// + ownership write + sibling auto-reject) lives in the API
// layer and uses tx-bound clones of this repo and the ownership
// repo so the whole step is one logical transaction.
type ClaimRepository struct {
	db gen.DBTX
}

func NewClaimRepository(db gen.DBTX) *ClaimRepository {
	return &ClaimRepository{db: db}
}

// NewClaimRepositoryOn is the tx-bound constructor used by
// service-layer multi-repo transactions.
func NewClaimRepositoryOn(tx pgx.Tx) *ClaimRepository {
	return &ClaimRepository{db: tx}
}

func (r *ClaimRepository) q() *gen.Queries { return gen.New(r.db) }

func (r *ClaimRepository) Create(ctx context.Context, c claim.Claim) (claim.Claim, error) {
	if c.Status != "" && !c.Status.Valid() {
		return claim.Claim{}, claim.ErrInvalidStatus
	}
	params := gen.CreateClaimParams{
		DeviceID:       c.DeviceID,
		OrganizationID: c.OrganizationID,
		ClaimantID:     c.ClaimantID,
		Note:           c.Note,
	}
	if c.ID != uuid.Nil {
		id := c.ID
		params.ID = &id
	}
	row, err := r.q().CreateClaim(ctx, params)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return claim.Claim{}, claim.ErrAlreadyPending
		}
		return claim.Claim{}, fmt.Errorf("create claim: %w", err)
	}
	return claimFromRow(row), nil
}

func (r *ClaimRepository) Get(ctx context.Context, id uuid.UUID) (claim.Claim, error) {
	row, err := r.q().GetClaim(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return claim.Claim{}, claim.ErrNotFound
		}
		return claim.Claim{}, fmt.Errorf("get claim: %w", err)
	}
	return claimFromRow(row), nil
}

func (r *ClaimRepository) Cancel(ctx context.Context, id, claimantID uuid.UUID) (claim.Claim, error) {
	row, err := r.q().CancelClaim(ctx, gen.CancelClaimParams{
		ID:         id,
		ClaimantID: claimantID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return claim.Claim{}, claim.ErrNotFound
		}
		return claim.Claim{}, fmt.Errorf("cancel claim: %w", err)
	}
	return claimFromRow(row), nil
}

func (r *ClaimRepository) Resolve(ctx context.Context, id uuid.UUID, status claim.Status, by *uuid.UUID, note string) (claim.Claim, error) {
	if !status.IsTerminal() {
		return claim.Claim{}, claim.ErrInvalidStatus
	}
	row, err := r.q().ResolveClaim(ctx, gen.ResolveClaimParams{
		ID:             id,
		Status:         string(status),
		ResolvedBy:     by,
		ResolutionNote: note,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Either the row doesn't exist or it was already
			// resolved. Caller pre-fetches if it needs to
			// distinguish; here we collapse to ErrNotPending
			// because that's the more useful invariant signal.
			return claim.Claim{}, claim.ErrNotPending
		}
		return claim.Claim{}, fmt.Errorf("resolve claim: %w", err)
	}
	return claimFromRow(row), nil
}

func (r *ClaimRepository) ListPendingForDevice(ctx context.Context, deviceID uuid.UUID) ([]claim.Detail, error) {
	rows, err := r.q().ListPendingClaimsForDevice(ctx, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list pending claims for device: %w", err)
	}
	out := make([]claim.Detail, 0, len(rows))
	for _, row := range rows {
		out = append(out, claim.Detail{
			Claim:               claimFromCommon(row.ID, row.DeviceID, row.OrganizationID, row.ClaimantID, row.Status, row.Note, row.ResolvedAt, row.ResolvedBy, row.ResolutionNote, row.CreatedAt, row.UpdatedAt),
			ClaimantEmail:       row.ClaimantEmail,
			ClaimantDisplayName: row.ClaimantDisplayName,
			DeviceName:          row.DeviceName,
			DeviceType:          row.DeviceType,
		})
	}
	return out, nil
}

func (r *ClaimRepository) ListPendingForOrgs(ctx context.Context, orgIDs []uuid.UUID) ([]claim.Detail, error) {
	if len(orgIDs) == 0 {
		return []claim.Detail{}, nil
	}
	rows, err := r.q().ListPendingClaimsForOrgs(ctx, orgIDs)
	if err != nil {
		return nil, fmt.Errorf("list pending claims for orgs: %w", err)
	}
	out := make([]claim.Detail, 0, len(rows))
	for _, row := range rows {
		out = append(out, claim.Detail{
			Claim:               claimFromCommon(row.ID, row.DeviceID, row.OrganizationID, row.ClaimantID, row.Status, row.Note, row.ResolvedAt, row.ResolvedBy, row.ResolutionNote, row.CreatedAt, row.UpdatedAt),
			ClaimantEmail:       row.ClaimantEmail,
			ClaimantDisplayName: row.ClaimantDisplayName,
			DeviceName:          row.DeviceName,
			DeviceType:          row.DeviceType,
		})
	}
	return out, nil
}

func (r *ClaimRepository) CountPendingForOrgs(ctx context.Context, orgIDs []uuid.UUID) (int, error) {
	if len(orgIDs) == 0 {
		return 0, nil
	}
	n, err := r.q().CountPendingClaimsForOrgs(ctx, orgIDs)
	if err != nil {
		return 0, fmt.Errorf("count pending claims: %w", err)
	}
	return int(n), nil
}

func (r *ClaimRepository) ListForUser(ctx context.Context, userID uuid.UUID, includeResolved bool) ([]claim.Detail, error) {
	rows, err := r.q().ListClaimsForUser(ctx, gen.ListClaimsForUserParams{
		ClaimantID:      userID,
		IncludeResolved: includeResolved,
	})
	if err != nil {
		return nil, fmt.Errorf("list claims for user: %w", err)
	}
	out := make([]claim.Detail, 0, len(rows))
	for _, row := range rows {
		out = append(out, claim.Detail{
			Claim:               claimFromCommon(row.ID, row.DeviceID, row.OrganizationID, row.ClaimantID, row.Status, row.Note, row.ResolvedAt, row.ResolvedBy, row.ResolutionNote, row.CreatedAt, row.UpdatedAt),
			ClaimantEmail:       row.ClaimantEmail,
			ClaimantDisplayName: row.ClaimantDisplayName,
			DeviceName:          row.DeviceName,
			DeviceType:          row.DeviceType,
		})
	}
	return out, nil
}

func (r *ClaimRepository) PendingForUserAndDevice(ctx context.Context, userID, deviceID uuid.UUID) (claim.Claim, error) {
	row, err := r.q().PendingClaimForUserAndDevice(ctx, gen.PendingClaimForUserAndDeviceParams{
		ClaimantID: userID,
		DeviceID:   deviceID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return claim.Claim{}, claim.ErrNotFound
		}
		return claim.Claim{}, fmt.Errorf("pending claim for user/device: %w", err)
	}
	return claimFromRow(row), nil
}

func (r *ClaimRepository) AutoRejectAllForDevice(ctx context.Context, deviceID uuid.UUID, by *uuid.UUID, reason claim.AutoRejectReason) ([]claim.Claim, error) {
	rows, err := r.q().AutoRejectClaimsForDevice(ctx, gen.AutoRejectClaimsForDeviceParams{
		DeviceID:       deviceID,
		ResolutionNote: string(reason),
		ResolvedBy:     by,
	})
	if err != nil {
		return nil, fmt.Errorf("auto-reject claims for device: %w", err)
	}
	out := make([]claim.Claim, 0, len(rows))
	for _, row := range rows {
		out = append(out, claimFromRow(row))
	}
	return out, nil
}

func (r *ClaimRepository) AutoRejectForUserInOrg(ctx context.Context, userID, orgID uuid.UUID, by *uuid.UUID, reason claim.AutoRejectReason) ([]claim.Claim, error) {
	rows, err := r.q().AutoRejectClaimsForUserInOrg(ctx, gen.AutoRejectClaimsForUserInOrgParams{
		ClaimantID:     userID,
		OrganizationID: orgID,
		ResolutionNote: string(reason),
		ResolvedBy:     by,
	})
	if err != nil {
		return nil, fmt.Errorf("auto-reject claims for user in org: %w", err)
	}
	out := make([]claim.Claim, 0, len(rows))
	for _, row := range rows {
		out = append(out, claimFromRow(row))
	}
	return out, nil
}

func (r *ClaimRepository) AutoRejectAllForUser(ctx context.Context, userID uuid.UUID, by *uuid.UUID, reason claim.AutoRejectReason) ([]claim.Claim, error) {
	rows, err := r.q().AutoRejectClaimsForUser(ctx, gen.AutoRejectClaimsForUserParams{
		ClaimantID:     userID,
		ResolutionNote: string(reason),
		ResolvedBy:     by,
	})
	if err != nil {
		return nil, fmt.Errorf("auto-reject claims for user: %w", err)
	}
	out := make([]claim.Claim, 0, len(rows))
	for _, row := range rows {
		out = append(out, claimFromRow(row))
	}
	return out, nil
}

// --- helpers ---------------------------------------------------------------

func claimFromRow(row gen.DeviceClaim) claim.Claim {
	return claimFromCommon(row.ID, row.DeviceID, row.OrganizationID, row.ClaimantID, row.Status, row.Note, row.ResolvedAt, row.ResolvedBy, row.ResolutionNote, row.CreatedAt, row.UpdatedAt)
}

// claimFromCommon constructs the domain Claim from the field set
// shared between gen.DeviceClaim and the joined ListPending*Row /
// ListClaimsForUserRow shapes.
func claimFromCommon(
	id, deviceID, orgID, claimantID uuid.UUID,
	status, note string,
	resolvedAt pgtype.Timestamptz,
	resolvedBy *uuid.UUID,
	resolutionNote string,
	createdAt, updatedAt pgtype.Timestamptz,
) claim.Claim {
	c := claim.Claim{
		ID:             id,
		DeviceID:       deviceID,
		OrganizationID: orgID,
		ClaimantID:     claimantID,
		Status:         claim.Status(status),
		Note:           note,
		ResolutionNote: resolutionNote,
		CreatedAt:      createdAt.Time,
		UpdatedAt:      updatedAt.Time,
	}
	if resolvedAt.Valid {
		t := resolvedAt.Time
		c.ResolvedAt = &t
	}
	if resolvedBy != nil {
		v := *resolvedBy
		c.ResolvedBy = &v
	}
	return c
}
