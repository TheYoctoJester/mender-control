package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// DeviceRepository implements device.Repository against PostgreSQL.
// Holds a gen.DBTX so a tx-bound clone is just
// NewDeviceRepositoryOn(tx). The claim-accept auto-place path
// needs this to run claim resolve + ownership write + device
// placement in one transaction.
type DeviceRepository struct {
	db gen.DBTX
}

// NewDeviceRepository constructs the long-lived pool-bound repo
// used at server startup.
func NewDeviceRepository(db gen.DBTX) *DeviceRepository {
	return &DeviceRepository{db: db}
}

// NewDeviceRepositoryOn is the tx-bound constructor used by
// service-layer multi-repo transactions.
func NewDeviceRepositoryOn(tx pgx.Tx) *DeviceRepository {
	return &DeviceRepository{db: tx}
}

func (r *DeviceRepository) q() *gen.Queries { return gen.New(r.db) }

func (r *DeviceRepository) Get(ctx context.Context, id uuid.UUID) (device.Device, error) {
	row, err := r.q().GetDevice(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return device.Device{}, device.ErrNotFound
		}
		return device.Device{}, fmt.Errorf("getting device: %w", err)
	}
	return rowToDevice(row)
}

func (r *DeviceRepository) GetByClaimKey(ctx context.Context, key string) (device.Device, error) {
	row, err := r.q().GetDeviceByClaimKey(ctx, key)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return device.Device{}, device.ErrNotFound
		}
		return device.Device{}, fmt.Errorf("getting device by claim key: %w", err)
	}
	return rowToDevice(gen.GetDeviceRow(row))
}

func (r *DeviceRepository) RegenerateClaimKey(ctx context.Context, deviceID uuid.UUID, newKey string) (string, error) {
	out, err := r.q().UpdateDeviceClaimKey(ctx, gen.UpdateDeviceClaimKeyParams{
		ID:       deviceID,
		ClaimKey: newKey,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", device.ErrNotFound
		}
		return "", fmt.Errorf("updating device claim key: %w", err)
	}
	return out, nil
}

func (r *DeviceRepository) Upsert(ctx context.Context, d device.Device) error {
	if !d.Status.Valid() {
		return fmt.Errorf("invalid device status: %q", d.Status)
	}
	attrs, err := json.Marshal(d.InventoryAttrs)
	if err != nil {
		return fmt.Errorf("marshalling inventory_attrs: %w", err)
	}
	tags, err := json.Marshal(d.Tags)
	if err != nil {
		return fmt.Errorf("marshalling tags: %w", err)
	}
	if d.InventoryAttrs == nil {
		attrs = []byte("{}")
	}
	if d.Tags == nil {
		tags = []byte("{}")
	}
	// Mender's inventory listing omits updated_ts for devices in
	// some lifecycle states (newly preauthorised, etc.); the
	// InventoryDevice→Device mapping leaves both timestamps zero in
	// that case. The devices table NOT NULLs created_at, so a zero
	// time here would crash the INSERT phase even though the
	// ON CONFLICT path doesn't update created_at on existing rows.
	// Default to now() so the upsert is robust regardless of upstream
	// shape.
	now := time.Now().UTC()
	created := d.CreatedAt
	if created.IsZero() {
		created = now
	}
	updated := d.UpdatedAt
	if updated.IsZero() {
		updated = now
	}
	// Default claim_key from the device UUID when the caller
	// hasn't set one. The ON CONFLICT path ignores claim_key, so
	// this is only consulted on a real INSERT — existing rows
	// keep whatever value (potentially a regenerated one) they
	// already have. Mirrors the migration's backfill expression.
	claimKey := d.ClaimKey
	if claimKey == "" {
		s := strings.ReplaceAll(d.ID.String(), "-", "")
		if len(s) >= 8 {
			claimKey = s[:8]
		} else {
			claimKey = s
		}
	}
	return r.q().UpsertDevice(ctx, gen.UpsertDeviceParams{
		ID:                d.ID,
		Name:              d.Name,
		Status:            string(d.Status),
		DeviceType:        d.DeviceType,
		InstalledArtifact: d.InstalledArtifact,
		LastSeenAt:        toTimestamptzPtr(d.LastSeenAt),
		LastInventorySync: toTimestamptz(d.LastInventorySync),
		InventoryAttrs:    attrs,
		Tags:              tags,
		ClaimKey:          claimKey,
		OrganizationID:    d.OrganizationID,
		CreatedAt:         toTimestamptz(created),
		UpdatedAt:         toTimestamptz(updated),
	})
}

func (r *DeviceRepository) SetOrganization(ctx context.Context, id uuid.UUID, orgID *uuid.UUID) error {
	return r.q().UpdateDeviceOrganization(ctx, gen.UpdateDeviceOrganizationParams{
		ID:             id,
		OrganizationID: orgID,
	})
}

func (r *DeviceRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.q().DeleteDevice(ctx, id)
}

func (r *DeviceRepository) ListDeviceTypes(ctx context.Context, orgIDs []uuid.UUID) ([]string, error) {
	// sqlc generates a `[]uuid.UUID` argument; the SQL treats null
	// as "no scope". Pass nil to leave the predicate open.
	var arg []uuid.UUID
	if len(orgIDs) > 0 {
		arg = orgIDs
	}
	rows, err := r.q().ListDeviceTypes(ctx, arg)
	if err != nil {
		return nil, fmt.Errorf("list device types: %w", err)
	}
	if rows == nil {
		return []string{}, nil
	}
	return rows, nil
}

func (r *DeviceRepository) List(ctx context.Context, filter device.ListFilter) (pagination.Page[device.Device], error) {
	pr := filter.PageRequest.Normalized()

	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[device.Device]{}, err
	}

	params := gen.ListDevicesParams{
		// pr.PageSize is bounded by Normalized(); int->int32 is safe.
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if filter.Status != nil {
		s := string(*filter.Status)
		params.Status = &s
	}
	if filter.DeviceType != "" {
		dt := filter.DeviceType
		params.DeviceType = &dt
	}
	if filter.Search != "" {
		s := filter.Search
		params.Search = &s
	}
	if filter.HasOwner != nil {
		v := *filter.HasOwner
		params.HasOwner = &v
	}
	if filter.OwnerID != nil {
		id := *filter.OwnerID
		params.OwnerID = &id
	}
	if len(filter.OrganizationIDs) > 0 {
		params.OrganizationIds = append(params.OrganizationIds, filter.OrganizationIDs...)
	}
	if len(filter.GroupIDs) > 0 {
		params.GroupIds = append(params.GroupIds, filter.GroupIDs...)
	}
	if !cursor.K.IsZero() {
		params.CursorCreatedAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}

	rows, err := r.q().ListDevices(ctx, params)
	if err != nil {
		return pagination.Page[device.Device]{}, fmt.Errorf("listing devices: %w", err)
	}

	more := len(rows) > pr.PageSize
	if more {
		rows = rows[:pr.PageSize]
	}

	items := make([]device.Device, 0, len(rows))
	for _, row := range rows {
		d, convErr := listRowToDevice(row)
		if convErr != nil {
			return pagination.Page[device.Device]{}, fmt.Errorf("converting device row %s: %w", row.ID, convErr)
		}
		items = append(items, d)
	}

	page := pagination.Page[device.Device]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.CreatedAt, I: last.ID})
	}
	return page, nil
}

func (r *DeviceRepository) ListMine(ctx context.Context, userID uuid.UUID, filter device.ListFilter) (pagination.Page[device.Device], error) {
	pr := filter.PageRequest.Normalized()

	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[device.Device]{}, err
	}

	params := gen.ListMyDevicesParams{
		UserID:   userID,
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec
	}
	if filter.Status != nil {
		s := string(*filter.Status)
		params.Status = &s
	}
	if filter.DeviceType != "" {
		dt := filter.DeviceType
		params.DeviceType = &dt
	}
	if filter.Search != "" {
		s := filter.Search
		params.Search = &s
	}
	if len(filter.GroupIDs) > 0 {
		params.GroupIds = append(params.GroupIds, filter.GroupIDs...)
	}
	if !cursor.K.IsZero() {
		params.CursorCreatedAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}

	rows, err := r.q().ListMyDevices(ctx, params)
	if err != nil {
		return pagination.Page[device.Device]{}, fmt.Errorf("listing my devices: %w", err)
	}

	more := len(rows) > pr.PageSize
	if more {
		rows = rows[:pr.PageSize]
	}

	items := make([]device.Device, 0, len(rows))
	for _, row := range rows {
		// ListMyDevices is now INNER JOIN on ownerships, so
		// ActiveOwnerID is non-nullable in the generated row.
		// Wrap it in a pointer to fit the shared ListDevicesRow
		// adapter, which still serves the LEFT-JOIN admin query.
		ownerID := row.ActiveOwnerID
		converted, convErr := listRowToDevice(gen.ListDevicesRow{
			ID:                row.ID,
			Name:              row.Name,
			Status:            row.Status,
			DeviceType:        row.DeviceType,
			InstalledArtifact: row.InstalledArtifact,
			LastSeenAt:        row.LastSeenAt,
			LastInventorySync: row.LastInventorySync,
			InventoryAttrs:    row.InventoryAttrs,
			Tags:              row.Tags,
			SearchText:        row.SearchText,
			OrganizationID:    row.OrganizationID,
			ClaimKey:          row.ClaimKey,
			CreatedAt:         row.CreatedAt,
			UpdatedAt:         row.UpdatedAt,
			ImageID:           row.ImageID,
			ActiveOwnerID:     &ownerID,
		})
		if convErr != nil {
			return pagination.Page[device.Device]{}, fmt.Errorf("converting my-device row %s: %w", row.ID, convErr)
		}
		items = append(items, converted)
	}

	page := pagination.Page[device.Device]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.CreatedAt, I: last.ID})
	}
	return page, nil
}

func rowToDevice(g gen.GetDeviceRow) (device.Device, error) {
	return populateDevice(device.Device{
		ID:                g.ID,
		Name:              g.Name,
		Status:            device.Status(g.Status),
		DeviceType:        g.DeviceType,
		InstalledArtifact: g.InstalledArtifact,
		LastSeenAt:        fromTimestamptzPtr(g.LastSeenAt),
		LastInventorySync: g.LastInventorySync.Time,
		OrganizationID:    cloneUUIDPtr(g.OrganizationID),
		ClaimKey:          g.ClaimKey,
		CreatedAt:         g.CreatedAt.Time,
		UpdatedAt:         g.UpdatedAt.Time,
		ImageID:           cloneUUIDPtr(g.ImageID),
	}, g.InventoryAttrs, g.Tags)
}

// cloneUUIDPtr defensively copies the pointed-to UUID so the
// sqlc-generated row struct doesn't end up sharing memory with
// the domain Device. Tiny cost, big readability win when chasing
// "where did this id come from" bugs.
func cloneUUIDPtr(p *uuid.UUID) *uuid.UUID {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func listRowToDevice(g gen.ListDevicesRow) (device.Device, error) {
	d, err := populateDevice(device.Device{
		ID:                g.ID,
		Name:              g.Name,
		Status:            device.Status(g.Status),
		DeviceType:        g.DeviceType,
		InstalledArtifact: g.InstalledArtifact,
		LastSeenAt:        fromTimestamptzPtr(g.LastSeenAt),
		LastInventorySync: g.LastInventorySync.Time,
		OrganizationID:    cloneUUIDPtr(g.OrganizationID),
		ClaimKey:          g.ClaimKey,
		CreatedAt:         g.CreatedAt.Time,
		UpdatedAt:         g.UpdatedAt.Time,
		ImageID:           cloneUUIDPtr(g.ImageID),
	}, g.InventoryAttrs, g.Tags)
	if err != nil {
		return device.Device{}, err
	}
	if g.ActiveOwnerID != nil {
		owner := *g.ActiveOwnerID
		d.ActiveOwnerID = &owner
	}
	return d, nil
}

func populateDevice(d device.Device, attrs []byte, tags []byte) (device.Device, error) {
	d.InventoryAttrs = map[string]any{}
	d.Tags = map[string]string{}
	if len(attrs) > 0 {
		if err := json.Unmarshal(attrs, &d.InventoryAttrs); err != nil {
			return device.Device{}, fmt.Errorf("unmarshalling inventory_attrs: %w", err)
		}
	}
	if len(tags) > 0 {
		if err := json.Unmarshal(tags, &d.Tags); err != nil {
			return device.Device{}, fmt.Errorf("unmarshalling tags: %w", err)
		}
	}
	return d, nil
}
