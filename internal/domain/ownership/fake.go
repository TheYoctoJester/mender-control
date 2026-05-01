//go:build test || integration

package ownership

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Fake is an in-memory Repository for unit tests. It mirrors the
// Postgres invariants — at most one active row per device, transaction
// semantics on Reassign — but does not enforce the FK to users/devices.
type Fake struct {
	mu  sync.Mutex
	rec []Ownership
}

func NewFake() *Fake { return &Fake{} }

func (f *Fake) GetActive(_ context.Context, deviceID uuid.UUID) (Ownership, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if o, ok := f.activeLocked(deviceID); ok {
		return o, nil
	}
	return Ownership{}, ErrNotFound
}

func (f *Fake) GetByID(_ context.Context, id uuid.UUID) (Ownership, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.rec {
		if o.ID == id {
			return o, nil
		}
	}
	return Ownership{}, ErrNotFound
}

func (f *Fake) Assign(_ context.Context, deviceID, ownerID, assignedBy uuid.UUID, notes string) (Ownership, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.activeLocked(deviceID); exists {
		return Ownership{}, ErrDeviceAlreadyOwned
	}
	o := Ownership{
		ID:         uuid.New(),
		DeviceID:   deviceID,
		OwnerID:    ownerID,
		AssignedAt: time.Now().UTC(),
		AssignedBy: assignedBy,
		Notes:      notes,
	}
	f.rec = append(f.rec, o)
	return o, nil
}

func (f *Fake) Unassign(_ context.Context, deviceID, unassignedBy uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, o := range f.rec {
		if o.DeviceID == deviceID && o.UnassignedAt == nil {
			now := time.Now().UTC()
			by := unassignedBy
			f.rec[i].UnassignedAt = &now
			f.rec[i].UnassignedBy = &by
			return nil
		}
	}
	return ErrNotFound
}

func (f *Fake) Reassign(ctx context.Context, deviceID, newOwnerID, by uuid.UUID, notes string) (Ownership, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, o := range f.rec {
		if o.DeviceID == deviceID && o.UnassignedAt == nil {
			now := time.Now().UTC()
			byCopy := by
			f.rec[i].UnassignedAt = &now
			f.rec[i].UnassignedBy = &byCopy
			break
		}
	}
	o := Ownership{
		ID:         uuid.New(),
		DeviceID:   deviceID,
		OwnerID:    newOwnerID,
		AssignedAt: time.Now().UTC(),
		AssignedBy: by,
		Notes:      notes,
	}
	f.rec = append(f.rec, o)
	return o, nil
}

func (f *Fake) HistoryByDevice(_ context.Context, deviceID uuid.UUID) ([]Ownership, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Ownership, 0)
	for _, o := range f.rec {
		if o.DeviceID == deviceID {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].AssignedAt.Equal(out[j].AssignedAt) {
			return out[i].AssignedAt.After(out[j].AssignedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	return out, nil
}

func (f *Fake) ActiveDeviceIDsForOwner(_ context.Context, ownerID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]uuid.UUID, 0)
	for _, o := range f.rec {
		if o.OwnerID == ownerID && o.UnassignedAt == nil {
			out = append(out, o.DeviceID)
		}
	}
	return out, nil
}

func (f *Fake) activeLocked(deviceID uuid.UUID) (Ownership, bool) {
	for _, o := range f.rec {
		if o.DeviceID == deviceID && o.UnassignedAt == nil {
			return o, true
		}
	}
	return Ownership{}, false
}
