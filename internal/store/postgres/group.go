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

	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// GroupRepository implements group.Repository against PostgreSQL.
// Takes a gen.DBTX so a tx-bound clone is just
// NewGroupRepositoryOn(tx) — matches the OwnershipRepository and
// ClaimRepository pattern from slice 12.
type GroupRepository struct {
	db gen.DBTX
}

func NewGroupRepository(pool *pgxpool.Pool) *GroupRepository {
	return &GroupRepository{db: pool}
}

func NewGroupRepositoryOn(tx gen.DBTX) *GroupRepository {
	return &GroupRepository{db: tx}
}

func (r *GroupRepository) q() *gen.Queries { return gen.New(r.db) }

// --- Groups ----------------------------------------------------------------

func (r *GroupRepository) GetGroup(ctx context.Context, id uuid.UUID) (group.Group, error) {
	row, err := r.q().GetGroup(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return group.Group{}, group.ErrNotFound
		}
		return group.Group{}, fmt.Errorf("get group: %w", err)
	}
	return groupFromRow(row), nil
}

func (r *GroupRepository) CreateGroup(ctx context.Context, g group.Group) (group.Group, error) {
	if err := validateGroup(g); err != nil {
		return group.Group{}, err
	}
	params := gen.CreateGroupParams{
		OrganizationID: g.OrganizationID,
		Name:           strings.TrimSpace(g.Name),
		Description:    g.Description,
	}
	if g.ID != uuid.Nil {
		id := g.ID
		params.ID = &id
	}
	if g.CreatedBy != nil {
		by := *g.CreatedBy
		params.CreatedBy = &by
	}
	row, err := r.q().CreateGroup(ctx, params)
	if err != nil {
		return group.Group{}, mapGroupNameErr(err)
	}
	return groupFromRow(row), nil
}

func (r *GroupRepository) UpdateGroup(ctx context.Context, g group.Group) (group.Group, error) {
	if err := validateGroup(g); err != nil {
		return group.Group{}, err
	}
	row, err := r.q().UpdateGroup(ctx, gen.UpdateGroupParams{
		ID:          g.ID,
		Name:        strings.TrimSpace(g.Name),
		Description: g.Description,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return group.Group{}, group.ErrNotFound
		}
		return group.Group{}, mapGroupNameErr(err)
	}
	return groupFromRow(row), nil
}

func (r *GroupRepository) DeleteGroup(ctx context.Context, id uuid.UUID) error {
	rows, err := r.q().DeleteGroup(ctx, id)
	if err != nil {
		return fmt.Errorf("delete group: %w", err)
	}
	if rows == 0 {
		return group.ErrNotFound
	}
	return nil
}

func (r *GroupRepository) ListGroups(ctx context.Context, filter group.ListFilter) ([]group.Summary, error) {
	params := gen.ListGroupsParams{
		PageSize: pageSizeOrDefault(filter.PageSize, 100),
	}
	if len(filter.OrganizationIDs) > 0 {
		ids := make([]uuid.UUID, len(filter.OrganizationIDs))
		copy(ids, filter.OrganizationIDs)
		params.FilterOrgIds = ids
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		params.Search = &s
	}
	rows, err := r.q().ListGroups(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	out := make([]group.Summary, 0, len(rows))
	for _, row := range rows {
		out = append(out, group.Summary{
			Group: group.Group{
				ID:             row.ID,
				OrganizationID: row.OrganizationID,
				Name:           row.Name,
				Description:    row.Description,
				ImageID:        cloneUUIDPtr(row.ImageID),
				CreatedBy:      cloneUUIDPtr(row.CreatedBy),
				CreatedAt:      row.CreatedAt.Time,
				UpdatedAt:      row.UpdatedAt.Time,
			},
			DeviceCount: int(row.DeviceCount),
		})
	}
	return out, nil
}

func (r *GroupRepository) SetImage(ctx context.Context, id, imageID uuid.UUID) error {
	rows, err := r.q().SetGroupImage(ctx, gen.SetGroupImageParams{
		ID:      id,
		ImageID: &imageID,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return group.ErrNotFound
		}
		return fmt.Errorf("set group image: %w", err)
	}
	if rows == 0 {
		return group.ErrNotFound
	}
	return nil
}

func (r *GroupRepository) ClearImage(ctx context.Context, id uuid.UUID) error {
	rows, err := r.q().ClearGroupImage(ctx, id)
	if err != nil {
		return fmt.Errorf("clear group image: %w", err)
	}
	if rows == 0 {
		return group.ErrNotFound
	}
	return nil
}

// --- Membership ------------------------------------------------------------

func (r *GroupRepository) AddMember(ctx context.Context, groupID, deviceID uuid.UUID, addedBy *uuid.UUID) (group.Membership, error) {
	// Org-mismatch is the meaningful caller-facing error, so we
	// pre-check it inside the same effective scope. The Postgres
	// FK only knows that the device exists, not that its org
	// matches the group's; the check below uses a single round-trip
	// before the INSERT.
	g, err := r.GetGroup(ctx, groupID)
	if err != nil {
		return group.Membership{}, err
	}
	var devOrgID *uuid.UUID
	err = r.lookupDeviceOrg(ctx, deviceID, &devOrgID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return group.Membership{}, group.ErrNotFound
	case err != nil:
		return group.Membership{}, fmt.Errorf("lookup device org: %w", err)
	}
	if devOrgID == nil || *devOrgID != g.OrganizationID {
		return group.Membership{}, group.ErrDeviceOrgMismatch
	}

	row, err := r.q().AddGroupMember(ctx, gen.AddGroupMemberParams{
		GroupID:  groupID,
		DeviceID: deviceID,
		AddedBy:  cloneUUIDPtr(addedBy),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if pgErr.Code == "23505" {
				return group.Membership{}, group.ErrAlreadyMember
			}
			if pgErr.Code == "23503" {
				return group.Membership{}, group.ErrNotFound
			}
		}
		return group.Membership{}, fmt.Errorf("add group member: %w", err)
	}
	return group.Membership{
		GroupID:  row.GroupID,
		DeviceID: row.DeviceID,
		AddedAt:  row.AddedAt.Time,
		AddedBy:  cloneUUIDPtr(row.AddedBy),
	}, nil
}

func (r *GroupRepository) RemoveMember(ctx context.Context, groupID, deviceID uuid.UUID) error {
	rows, err := r.q().RemoveGroupMember(ctx, gen.RemoveGroupMemberParams{
		GroupID:  groupID,
		DeviceID: deviceID,
	})
	if err != nil {
		return fmt.Errorf("remove group member: %w", err)
	}
	if rows == 0 {
		return group.ErrNotFound
	}
	return nil
}

func (r *GroupRepository) ListMembers(ctx context.Context, groupID uuid.UUID, page pagination.PageRequest) (group.MembersPage, error) {
	// Existence check so the caller can distinguish "empty group"
	// from "no such group". Without this the empty result would
	// be ambiguous.
	if _, err := r.GetGroup(ctx, groupID); err != nil {
		return group.MembersPage{}, err
	}
	p := page.Normalized()
	params := gen.ListGroupMembersParams{
		GroupID:  groupID,
		PageSize: pageSizeOrDefault(p.PageSize, 50),
	}
	if cur, err := DecodeCursor(p.Cursor); err == nil && cur.I != uuid.Nil {
		params.CursorAddedAt = toTimestamptz(cur.K)
		id := cur.I
		params.CursorDeviceID = &id
	}
	rows, err := r.q().ListGroupMembers(ctx, params)
	if err != nil {
		return group.MembersPage{}, fmt.Errorf("list group members: %w", err)
	}
	out := group.MembersPage{Items: make([]group.Membership, 0, len(rows))}
	for _, row := range rows {
		out.Items = append(out.Items, group.Membership{
			GroupID:  row.GroupID,
			DeviceID: row.DeviceID,
			AddedAt:  row.AddedAt.Time,
			AddedBy:  cloneUUIDPtr(row.AddedBy),
		})
	}
	if len(out.Items) == int(params.PageSize) {
		last := out.Items[len(out.Items)-1]
		out.NextCursor = EncodeCursor(Cursor{K: last.AddedAt, I: last.DeviceID})
	}
	return out, nil
}

func (r *GroupRepository) ListGroupsForDevice(ctx context.Context, deviceID uuid.UUID) ([]group.Group, error) {
	rows, err := r.q().ListGroupsForDevice(ctx, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list groups for device: %w", err)
	}
	out := make([]group.Group, 0, len(rows))
	for _, row := range rows {
		out = append(out, groupFromRow(row))
	}
	return out, nil
}

func (r *GroupRepository) ListGroupsForDevices(ctx context.Context, deviceIDs []uuid.UUID) (map[uuid.UUID][]group.Group, error) {
	if len(deviceIDs) == 0 {
		return map[uuid.UUID][]group.Group{}, nil
	}
	ids := make([]uuid.UUID, len(deviceIDs))
	copy(ids, deviceIDs)
	rows, err := r.q().ListGroupsForDevices(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list groups for devices: %w", err)
	}
	out := map[uuid.UUID][]group.Group{}
	for _, id := range deviceIDs {
		out[id] = nil
	}
	for _, row := range rows {
		out[row.DeviceID] = append(out[row.DeviceID], group.Group{
			ID:             row.ID,
			OrganizationID: row.OrganizationID,
			Name:           row.Name,
			Description:    row.Description,
			ImageID:        cloneUUIDPtr(row.ImageID),
			CreatedBy:      cloneUUIDPtr(row.CreatedBy),
			CreatedAt:      row.CreatedAt.Time,
			UpdatedAt:      row.UpdatedAt.Time,
		})
	}
	return out, nil
}

func (r *GroupRepository) RemoveDeviceFromGroupsNotInOrg(ctx context.Context, deviceID uuid.UUID, newOrgID *uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.q().RemoveDeviceFromGroupsNotInOrg(ctx, gen.RemoveDeviceFromGroupsNotInOrgParams{
		DeviceID: deviceID,
		NewOrgID: cloneUUIDPtr(newOrgID),
	})
	if err != nil {
		return nil, fmt.Errorf("remove device from groups not in org: %w", err)
	}
	return rows, nil
}

// --- helpers ---------------------------------------------------------------

func (r *GroupRepository) lookupDeviceOrg(ctx context.Context, deviceID uuid.UUID, out **uuid.UUID) error {
	// Stand-alone single-row read; no sqlc query because the
	// answer is one nullable column. Cheaper than a full
	// devices.SELECT round-trip.
	row := r.db.QueryRow(ctx, `SELECT organization_id FROM devices WHERE id = $1`, deviceID)
	var orgID *uuid.UUID
	if err := row.Scan(&orgID); err != nil {
		return err
	}
	*out = orgID
	return nil
}

func groupFromRow(row gen.DeviceGroup) group.Group {
	return group.Group{
		ID:             row.ID,
		OrganizationID: row.OrganizationID,
		Name:           row.Name,
		Description:    row.Description,
		ImageID:        cloneUUIDPtr(row.ImageID),
		CreatedBy:      cloneUUIDPtr(row.CreatedBy),
		CreatedAt:      row.CreatedAt.Time,
		UpdatedAt:      row.UpdatedAt.Time,
	}
}

func validateGroup(g group.Group) error {
	name := strings.TrimSpace(g.Name)
	if name == "" || len(name) > group.MaxNameLength {
		return fmt.Errorf("group name length must be 1..%d", group.MaxNameLength)
	}
	if len(g.Description) > group.MaxDescriptionLength {
		return fmt.Errorf("group description max length is %d", group.MaxDescriptionLength)
	}
	return nil
}

func mapGroupNameErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return group.ErrAlreadyExists
	}
	return fmt.Errorf("group name conflict: %w", err)
}

