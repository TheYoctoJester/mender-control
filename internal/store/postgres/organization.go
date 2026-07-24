package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// projectedRoleID maps a legacy per-org membership role onto the
// default RBAC role it corresponds to, so membership writes keep the
// authz role_assignments projection in sync during the transition
// (admin -> Admin, member -> Operator, matching the org_dag_rbac
// migration backfill). Removed once membership fully moves to
// role_assignments.
func projectedRoleID(role organization.Role) uuid.UUID {
	if role == organization.RoleAdmin {
		return authz.RoleAdminID
	}
	return authz.RoleOperatorID
}

// OrganizationRepository implements organization.Repository against
// PostgreSQL. It honours the ≥1-admin invariant in the domain layer
// (read-then-act under a serializable-ish lock), not via a SQL
// trigger — this matches the in-memory Fake's behaviour and keeps
// the constraint testable from unit tests of dependent packages.
type OrganizationRepository struct {
	pool *pgxpool.Pool
}

func NewOrganizationRepository(pool *pgxpool.Pool) *OrganizationRepository {
	return &OrganizationRepository{pool: pool}
}

func (r *OrganizationRepository) q() *gen.Queries { return gen.New(r.pool) }

// withTx runs fn against a single transaction, rolling back on any
// error and committing on success. Used by the membership writes
// that need to count admins atomically.
func (r *OrganizationRepository) withTx(ctx context.Context, fn func(*gen.Queries) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(gen.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// --- Organizations ----------------------------------------------------------

func (r *OrganizationRepository) GetOrganization(ctx context.Context, id uuid.UUID) (organization.Organization, error) {
	row, err := r.q().GetOrganization(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return organization.Organization{}, organization.ErrNotFound
		}
		return organization.Organization{}, fmt.Errorf("get organization: %w", err)
	}
	return organizationFromRow(row), nil
}

func (r *OrganizationRepository) CreateOrganization(ctx context.Context, o organization.Organization) (organization.Organization, error) {
	if err := validateOrg(o); err != nil {
		return organization.Organization{}, err
	}
	params := gen.CreateOrganizationParams{
		Name:        o.Name,
		Description: o.Description,
	}
	if o.ID != uuid.Nil {
		id := o.ID
		params.ID = &id
	}
	var row gen.Organization
	err := r.withTx(ctx, func(q *gen.Queries) error {
		var cerr error
		row, cerr = q.CreateOrganization(ctx, params)
		if cerr != nil {
			return mapOrgNameErr(cerr)
		}
		// Seed the reflexive closure row so capability checks and the
		// visible-org query treat the new org as reachable from itself.
		return q.SeedOrgClosureSelf(ctx, row.ID)
	})
	if err != nil {
		return organization.Organization{}, err
	}
	return organizationFromRow(row), nil
}

func (r *OrganizationRepository) UpdateOrganization(ctx context.Context, o organization.Organization) (organization.Organization, error) {
	if err := validateOrg(o); err != nil {
		return organization.Organization{}, err
	}
	row, err := r.q().UpdateOrganization(ctx, gen.UpdateOrganizationParams{
		ID:          o.ID,
		Name:        o.Name,
		Description: o.Description,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return organization.Organization{}, organization.ErrNotFound
		}
		return organization.Organization{}, mapOrgNameErr(err)
	}
	return organizationFromRow(row), nil
}

func (r *OrganizationRepository) DeleteOrganization(ctx context.Context, id uuid.UUID) error {
	// Pre-check the device count so the surfaced error is a clean
	// domain sentinel rather than a generic FK violation. The FK
	// is `ON DELETE RESTRICT`, so a concurrent INSERT into devices
	// after this check still gets stopped by the constraint —
	// safe either way.
	// The generated arg is *uuid.UUID since devices.organization_id
	// is nullable; pass a pointer to the (non-nil) caller id.
	orgID := id
	n, err := r.q().CountDevicesInOrganization(ctx, &orgID)
	if err != nil {
		return fmt.Errorf("count devices in org: %w", err)
	}
	if n > 0 {
		return organization.ErrNotEmpty
	}
	rows, err := r.q().DeleteOrganization(ctx, id)
	if err != nil {
		// FK violation lands here if a device snuck in between
		// the count and the delete.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return organization.ErrNotEmpty
		}
		return fmt.Errorf("delete organization: %w", err)
	}
	if rows == 0 {
		return organization.ErrNotFound
	}
	return nil
}

func (r *OrganizationRepository) ListOrganizations(ctx context.Context, filter organization.ListFilter) ([]organization.Organization, error) {
	params := gen.ListOrganizationsParams{
		PageSize: pageSizeOrDefault(filter.PageSize, 50),
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		params.Search = &s
	}
	rows, err := r.q().ListOrganizations(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list organizations: %w", err)
	}
	out := make([]organization.Organization, 0, len(rows))
	for _, row := range rows {
		out = append(out, organizationFromRow(row))
	}
	return out, nil
}

// --- Membership -------------------------------------------------------------

func (r *OrganizationRepository) AddMember(ctx context.Context, userID, orgID uuid.UUID, role organization.Role) error {
	if !role.Valid() {
		return fmt.Errorf("organization: invalid role %q", role)
	}
	return r.withTx(ctx, func(q *gen.Queries) error {
		if err := q.AddOrganizationMember(ctx, gen.AddOrganizationMemberParams{
			UserID:         userID,
			OrganizationID: orgID,
			Role:           string(role),
		}); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) {
				if pgErr.Code == "23505" {
					return organization.ErrAlreadyMember
				}
				if pgErr.Code == "23503" {
					return organization.ErrNotFound
				}
			}
			return fmt.Errorf("add organization member: %w", err)
		}
		// Keep the authz projection in sync.
		return q.InsertAssignment(ctx, gen.InsertAssignmentParams{
			UserID: userID,
			OrgID:  orgID,
			RoleID: projectedRoleID(role),
		})
	})
}

func (r *OrganizationRepository) RemoveMember(ctx context.Context, userID, orgID uuid.UUID) error {
	return r.withTx(ctx, func(q *gen.Queries) error {
		m, err := q.GetOrganizationMember(ctx, gen.GetOrganizationMemberParams{
			UserID:         userID,
			OrganizationID: orgID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return organization.ErrNotFound
			}
			return fmt.Errorf("get member: %w", err)
		}
		if organization.Role(m.Role) == organization.RoleAdmin {
			n, err := q.CountOrganizationAdmins(ctx, orgID)
			if err != nil {
				return fmt.Errorf("count admins: %w", err)
			}
			if n <= 1 {
				return organization.ErrLastAdmin
			}
		}
		if _, err := q.RemoveOrganizationMember(ctx, gen.RemoveOrganizationMemberParams{
			UserID:         userID,
			OrganizationID: orgID,
		}); err != nil {
			return fmt.Errorf("remove member: %w", err)
		}
		// Drop the authz projection for this member.
		if _, err := q.DeleteAssignment(ctx, gen.DeleteAssignmentParams{
			UserID: userID,
			OrgID:  orgID,
			RoleID: projectedRoleID(organization.Role(m.Role)),
		}); err != nil {
			return fmt.Errorf("remove member projection: %w", err)
		}
		return nil
	})
}

func (r *OrganizationRepository) UpdateMemberRole(ctx context.Context, userID, orgID uuid.UUID, role organization.Role) error {
	if !role.Valid() {
		return fmt.Errorf("organization: invalid role %q", role)
	}
	return r.withTx(ctx, func(q *gen.Queries) error {
		m, err := q.GetOrganizationMember(ctx, gen.GetOrganizationMemberParams{
			UserID:         userID,
			OrganizationID: orgID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return organization.ErrNotFound
			}
			return fmt.Errorf("get member: %w", err)
		}
		if organization.Role(m.Role) == role {
			return nil
		}
		if organization.Role(m.Role) == organization.RoleAdmin && role == organization.RoleMember {
			n, err := q.CountOrganizationAdmins(ctx, orgID)
			if err != nil {
				return fmt.Errorf("count admins: %w", err)
			}
			if n <= 1 {
				return organization.ErrLastAdmin
			}
		}
		if _, err := q.UpdateOrganizationMemberRole(ctx, gen.UpdateOrganizationMemberRoleParams{
			UserID:         userID,
			OrganizationID: orgID,
			Role:           string(role),
		}); err != nil {
			return fmt.Errorf("update member role: %w", err)
		}
		// Re-point the authz projection: drop the old default-role
		// assignment, add the new one.
		if _, err := q.DeleteAssignment(ctx, gen.DeleteAssignmentParams{
			UserID: userID,
			OrgID:  orgID,
			RoleID: projectedRoleID(organization.Role(m.Role)),
		}); err != nil {
			return fmt.Errorf("update member role projection: %w", err)
		}
		return q.InsertAssignment(ctx, gen.InsertAssignmentParams{
			UserID: userID,
			OrgID:  orgID,
			RoleID: projectedRoleID(role),
		})
	})
}

func (r *OrganizationRepository) ListMembers(ctx context.Context, orgID uuid.UUID) ([]organization.MemberDetail, error) {
	rows, err := r.q().ListOrganizationMembers(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list organization members: %w", err)
	}
	out := make([]organization.MemberDetail, 0, len(rows))
	for _, row := range rows {
		out = append(out, organization.MemberDetail{
			Member: organization.Member{
				UserID:         row.UserID,
				OrganizationID: row.OrganizationID,
				Role:           organization.Role(row.Role),
				JoinedAt:       row.JoinedAt.Time,
			},
			Email:       row.Email,
			DisplayName: row.DisplayName,
			GlobalRole:  row.GlobalRole,
		})
	}
	return out, nil
}

func (r *OrganizationRepository) ListMembershipsForUser(ctx context.Context, userID uuid.UUID) ([]organization.Member, error) {
	rows, err := r.q().ListMembershipsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list memberships for user: %w", err)
	}
	out := make([]organization.Member, 0, len(rows))
	for _, row := range rows {
		out = append(out, organization.Member{
			UserID:         row.UserID,
			OrganizationID: row.OrganizationID,
			Role:           organization.Role(row.Role),
			JoinedAt:       row.JoinedAt.Time,
		})
	}
	return out, nil
}

func (r *OrganizationRepository) MembershipFor(ctx context.Context, userID, orgID uuid.UUID) (organization.Member, error) {
	row, err := r.q().GetOrganizationMember(ctx, gen.GetOrganizationMemberParams{
		UserID:         userID,
		OrganizationID: orgID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return organization.Member{}, organization.ErrNotFound
		}
		return organization.Member{}, fmt.Errorf("membership for: %w", err)
	}
	return organization.Member{
		UserID:         row.UserID,
		OrganizationID: row.OrganizationID,
		Role:           organization.Role(row.Role),
		JoinedAt:       row.JoinedAt.Time,
	}, nil
}

func (r *OrganizationRepository) CountAdmins(ctx context.Context, orgID uuid.UUID) (int, error) {
	if _, err := r.GetOrganization(ctx, orgID); err != nil {
		return 0, err
	}
	n, err := r.q().CountOrganizationAdmins(ctx, orgID)
	if err != nil {
		return 0, fmt.Errorf("count admins: %w", err)
	}
	return int(n), nil
}

// --- helpers ---------------------------------------------------------------

func organizationFromRow(row gen.Organization) organization.Organization {
	return organization.Organization{
		ID:          row.ID,
		Name:        row.Name,
		Description: row.Description,
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
		ImageID:     cloneUUIDPtr(row.ImageID),
	}
}

func validateOrg(o organization.Organization) error {
	name := strings.TrimSpace(o.Name)
	if name == "" || len(name) > organization.MaxNameLength {
		return fmt.Errorf("organization name length must be 1..%d", organization.MaxNameLength)
	}
	if len(o.Description) > organization.MaxDescriptionLength {
		return fmt.Errorf("organization description max length is %d", organization.MaxDescriptionLength)
	}
	return nil
}

func mapOrgNameErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return organization.ErrAlreadyExists
	}
	return fmt.Errorf("organization name conflict: %w", err)
}

func pageSizeOrDefault(n, def int) int32 {
	if n <= 0 {
		return int32(def) //nolint:gosec
	}
	return int32(n) //nolint:gosec
}
