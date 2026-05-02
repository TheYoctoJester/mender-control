package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// OwnershipRepository implements ownership.Repository.
//
// db holds the connection used by sqlc queries (a pool or a tx).
// pool is non-nil only on the pool-bound constructor; the
// tx-bound clone (NewOwnershipRepositoryOn) leaves it nil because
// it can't begin a new tx from inside one. Reassign uses pool;
// Assign/Unassign/Get use db, so the tx-bound clone works for the
// slice-12 accept flow which only calls Assign on its tx-bound
// repo.
type OwnershipRepository struct {
	db   gen.DBTX
	pool *pgxpool.Pool
}

func NewOwnershipRepository(pool *pgxpool.Pool) *OwnershipRepository {
	return &OwnershipRepository{db: pool, pool: pool}
}

// NewOwnershipRepositoryOn is the tx-bound constructor used by
// service-layer multi-repo transactions (slice 12 acceptClaim).
// Methods that begin their own transaction (Reassign) panic if
// called on a tx-bound clone — the slice-12 accept path doesn't
// use them.
func NewOwnershipRepositoryOn(tx pgx.Tx) *OwnershipRepository {
	return &OwnershipRepository{db: tx, pool: nil}
}

func (r *OwnershipRepository) q() *gen.Queries { return gen.New(r.db) }

func (r *OwnershipRepository) GetActive(ctx context.Context, deviceID uuid.UUID) (ownership.Ownership, error) {
	row, err := r.q().GetActiveOwnership(ctx, deviceID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ownership.Ownership{}, ownership.ErrNotFound
		}
		return ownership.Ownership{}, fmt.Errorf("get active ownership: %w", err)
	}
	return ownershipFromRow(row), nil
}

func (r *OwnershipRepository) GetByID(ctx context.Context, id uuid.UUID) (ownership.Ownership, error) {
	row, err := r.q().GetOwnership(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ownership.Ownership{}, ownership.ErrNotFound
		}
		return ownership.Ownership{}, fmt.Errorf("get ownership: %w", err)
	}
	return ownershipFromRow(row), nil
}

func (r *OwnershipRepository) Assign(ctx context.Context, deviceID, ownerID, assignedBy uuid.UUID, notes string) (ownership.Ownership, error) {
	if l := len(notes); l > ownership.MaxNotesLength {
		return ownership.Ownership{}, fmt.Errorf("notes exceeds %d chars (got %d)", ownership.MaxNotesLength, l)
	}
	row, err := r.q().AssignOwnership(ctx, gen.AssignOwnershipParams{
		DeviceID:   deviceID,
		OwnerID:    ownerID,
		AssignedAt: toTimestamptz(time.Now().UTC()),
		AssignedBy: assignedBy,
		Notes:      notes,
	})
	if err != nil {
		return ownership.Ownership{}, mapAssignErr(err)
	}
	return ownershipFromRow(row), nil
}

func (r *OwnershipRepository) Unassign(ctx context.Context, deviceID, unassignedBy uuid.UUID) error {
	by := unassignedBy
	rows, err := r.q().UnassignActiveByDevice(ctx, gen.UnassignActiveByDeviceParams{
		DeviceID:     deviceID,
		UnassignedAt: toTimestamptz(time.Now().UTC()),
		UnassignedBy: &by,
	})
	if err != nil {
		return fmt.Errorf("unassign ownership: %w", err)
	}
	if rows == 0 {
		return ownership.ErrNotFound
	}
	return nil
}

func (r *OwnershipRepository) Reassign(ctx context.Context, deviceID, newOwnerID, by uuid.UUID, notes string) (ownership.Ownership, error) {
	if l := len(notes); l > ownership.MaxNotesLength {
		return ownership.Ownership{}, fmt.Errorf("notes exceeds %d chars (got %d)", ownership.MaxNotesLength, l)
	}

	var out ownership.Ownership
	err := WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		q := gen.New(tx)
		now := time.Now().UTC()

		// Best-effort unassign of the existing active row (if any).
		// We don't error on zero rows — Reassign is also the natural
		// path for an unowned device.
		byCopy := by
		if _, err := q.UnassignActiveByDevice(ctx, gen.UnassignActiveByDeviceParams{
			DeviceID:     deviceID,
			UnassignedAt: toTimestamptz(now),
			UnassignedBy: &byCopy,
		}); err != nil {
			return fmt.Errorf("reassign: unassigning previous: %w", err)
		}

		row, err := q.AssignOwnership(ctx, gen.AssignOwnershipParams{
			DeviceID:   deviceID,
			OwnerID:    newOwnerID,
			AssignedAt: toTimestamptz(now),
			AssignedBy: by,
			Notes:      notes,
		})
		if err != nil {
			return mapAssignErr(err)
		}
		out = ownershipFromRow(row)
		return nil
	})
	if err != nil {
		return ownership.Ownership{}, err
	}
	return out, nil
}

func (r *OwnershipRepository) HistoryByDevice(ctx context.Context, deviceID uuid.UUID) ([]ownership.Ownership, error) {
	rows, err := r.q().ListOwnershipHistoryByDevice(ctx, deviceID)
	if err != nil {
		return nil, fmt.Errorf("list ownership history: %w", err)
	}
	out := make([]ownership.Ownership, 0, len(rows))
	for _, row := range rows {
		out = append(out, ownershipFromRow(row))
	}
	return out, nil
}

func (r *OwnershipRepository) ActiveDeviceIDsForOwner(ctx context.Context, ownerID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.q().ListActiveOwnedDeviceIDs(ctx, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list active owned device ids: %w", err)
	}
	return ids, nil
}

func ownershipFromRow(g gen.Ownership) ownership.Ownership {
	o := ownership.Ownership{
		ID:         g.ID,
		DeviceID:   g.DeviceID,
		OwnerID:    g.OwnerID,
		AssignedAt: g.AssignedAt.Time,
		AssignedBy: g.AssignedBy,
		Notes:      g.Notes,
	}
	if g.UnassignedAt.Valid {
		t := g.UnassignedAt.Time
		o.UnassignedAt = &t
	}
	if g.UnassignedBy != nil {
		u := *g.UnassignedBy
		o.UnassignedBy = &u
	}
	return o
}

// mapAssignErr translates a low-level Assign failure into a domain
// error. The partial unique index gives us "duplicate key value
// violates unique constraint uq_ownerships_active_per_device" on
// double-active-assign; the FK violations surface as foreign_key_violation
// SQLSTATE 23503.
func mapAssignErr(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "uq_ownerships_active_per_device"):
		return ownership.ErrDeviceAlreadyOwned
	case strings.Contains(msg, "fk_ownerships_owner_id"),
		strings.Contains(msg, "fk_ownerships_device_id"),
		strings.Contains(msg, "fk_ownerships_assigned_by"):
		return fmt.Errorf("%w: %w", ownership.ErrNotFound, err)
	default:
		return fmt.Errorf("assign ownership: %w", err)
	}
}
