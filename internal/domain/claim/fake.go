//go:build test || integration

package claim

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Fake is an in-memory Repository for unit tests. Mirrors the
// invariants the Postgres impl gets from constraints + indexes:
// at most one pending claim per (claimant, device); resolved rows
// keep their resolved_at and resolved_by stamped; AutoReject*
// returns the rows it touched so callers can emit per-row audit.
type Fake struct {
	mu      sync.Mutex
	claims  map[uuid.UUID]Claim
	users   map[uuid.UUID]userRow
	devices map[uuid.UUID]deviceRow
}

type userRow struct {
	Email       string
	DisplayName string
}

type deviceRow struct {
	Name string
	Type string
}

func NewFake() *Fake {
	return &Fake{
		claims:  map[uuid.UUID]Claim{},
		users:   map[uuid.UUID]userRow{},
		devices: map[uuid.UUID]deviceRow{},
	}
}

// SetUserDirectory wires the (user_id → email/display_name)
// lookup the Detail-shape responses need. Mirrors what the
// Postgres repo gets via a JOIN on users.
func (f *Fake) SetUserDirectory(users map[uuid.UUID]struct{ Email, DisplayName string }) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users = map[uuid.UUID]userRow{}
	for id, u := range users {
		f.users[id] = userRow{Email: u.Email, DisplayName: u.DisplayName}
	}
}

// SetDeviceDirectory wires the (device_id → name/type) lookup the
// admin Inbox row needs. Same role as SetUserDirectory.
func (f *Fake) SetDeviceDirectory(devices map[uuid.UUID]struct{ Name, Type string }) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.devices = map[uuid.UUID]deviceRow{}
	for id, d := range devices {
		f.devices[id] = deviceRow{Name: d.Name, Type: d.Type}
	}
}

func (f *Fake) Create(_ context.Context, c Claim) (Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.claims {
		if existing.Status == StatusPending &&
			existing.ClaimantID == c.ClaimantID &&
			existing.DeviceID == c.DeviceID {
			return Claim{}, ErrAlreadyPending
		}
	}
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	now := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	if c.UpdatedAt.IsZero() {
		c.UpdatedAt = now
	}
	if c.Status == "" {
		c.Status = StatusPending
	}
	if !c.Status.Valid() {
		return Claim{}, ErrInvalidStatus
	}
	f.claims[c.ID] = c
	return c, nil
}

func (f *Fake) Get(_ context.Context, id uuid.UUID) (Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.claims[id]
	if !ok {
		return Claim{}, ErrNotFound
	}
	return c, nil
}

func (f *Fake) Cancel(_ context.Context, id, claimantID uuid.UUID) (Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.claims[id]
	if !ok || c.ClaimantID != claimantID {
		// Hide existence from non-claimants by collapsing both
		// "not your row" and "not in the table" to ErrNotFound.
		return Claim{}, ErrNotFound
	}
	if c.Status != StatusPending {
		return Claim{}, ErrNotPending
	}
	now := time.Now().UTC()
	c.Status = StatusCancelled
	c.ResolvedAt = &now
	by := claimantID
	c.ResolvedBy = &by
	c.UpdatedAt = now
	f.claims[id] = c
	return c, nil
}

func (f *Fake) Resolve(_ context.Context, id uuid.UUID, status Status, by *uuid.UUID, note string) (Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.claims[id]
	if !ok {
		return Claim{}, ErrNotFound
	}
	if c.Status != StatusPending {
		return Claim{}, ErrNotPending
	}
	if !status.IsTerminal() {
		return Claim{}, ErrInvalidStatus
	}
	now := time.Now().UTC()
	c.Status = status
	c.ResolvedAt = &now
	c.ResolvedBy = by
	c.ResolutionNote = note
	c.UpdatedAt = now
	f.claims[id] = c
	return c, nil
}

func (f *Fake) ListPendingForDevice(_ context.Context, deviceID uuid.UUID) ([]Detail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Detail, 0)
	for _, c := range f.claims {
		if c.DeviceID == deviceID && c.Status == StatusPending {
			out = append(out, f.detailLocked(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (f *Fake) ListPendingForOrgs(_ context.Context, orgIDs []uuid.UUID) ([]Detail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(orgIDs) == 0 {
		return []Detail{}, nil
	}
	orgSet := make(map[uuid.UUID]struct{}, len(orgIDs))
	for _, id := range orgIDs {
		orgSet[id] = struct{}{}
	}
	out := make([]Detail, 0)
	for _, c := range f.claims {
		if c.Status != StatusPending {
			continue
		}
		if _, ok := orgSet[c.OrganizationID]; !ok {
			continue
		}
		out = append(out, f.detailLocked(c))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (f *Fake) CountPendingForOrgs(_ context.Context, orgIDs []uuid.UUID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(orgIDs) == 0 {
		return 0, nil
	}
	orgSet := make(map[uuid.UUID]struct{}, len(orgIDs))
	for _, id := range orgIDs {
		orgSet[id] = struct{}{}
	}
	n := 0
	for _, c := range f.claims {
		if c.Status != StatusPending {
			continue
		}
		if _, ok := orgSet[c.OrganizationID]; ok {
			n++
		}
	}
	return n, nil
}

func (f *Fake) ListForUser(_ context.Context, userID uuid.UUID, includeResolved bool) ([]Detail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Detail, 0)
	for _, c := range f.claims {
		if c.ClaimantID != userID {
			continue
		}
		if !includeResolved && c.Status != StatusPending {
			continue
		}
		out = append(out, f.detailLocked(c))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (f *Fake) PendingForUserAndDevice(_ context.Context, userID, deviceID uuid.UUID) (Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.claims {
		if c.ClaimantID == userID && c.DeviceID == deviceID && c.Status == StatusPending {
			return c, nil
		}
	}
	return Claim{}, ErrNotFound
}

func (f *Fake) AutoRejectAllForDevice(_ context.Context, deviceID uuid.UUID, by *uuid.UUID, reason AutoRejectReason) ([]Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Claim, 0)
	now := time.Now().UTC()
	for id, c := range f.claims {
		if c.DeviceID != deviceID || c.Status != StatusPending {
			continue
		}
		c.Status = StatusAutoRejected
		c.ResolvedAt = &now
		c.ResolvedBy = by
		c.ResolutionNote = string(reason)
		c.UpdatedAt = now
		f.claims[id] = c
		out = append(out, c)
	}
	return out, nil
}

func (f *Fake) AutoRejectForUserInOrg(_ context.Context, userID, orgID uuid.UUID, by *uuid.UUID, reason AutoRejectReason) ([]Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Claim, 0)
	now := time.Now().UTC()
	for id, c := range f.claims {
		if c.ClaimantID != userID || c.OrganizationID != orgID || c.Status != StatusPending {
			continue
		}
		c.Status = StatusAutoRejected
		c.ResolvedAt = &now
		c.ResolvedBy = by
		c.ResolutionNote = string(reason)
		c.UpdatedAt = now
		f.claims[id] = c
		out = append(out, c)
	}
	return out, nil
}

func (f *Fake) AutoRejectAllForUser(_ context.Context, userID uuid.UUID, by *uuid.UUID, reason AutoRejectReason) ([]Claim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Claim, 0)
	now := time.Now().UTC()
	for id, c := range f.claims {
		if c.ClaimantID != userID || c.Status != StatusPending {
			continue
		}
		c.Status = StatusAutoRejected
		c.ResolvedAt = &now
		c.ResolvedBy = by
		c.ResolutionNote = string(reason)
		c.UpdatedAt = now
		f.claims[id] = c
		out = append(out, c)
	}
	return out, nil
}

func (f *Fake) detailLocked(c Claim) Detail {
	u := f.users[c.ClaimantID]
	d := f.devices[c.DeviceID]
	return Detail{
		Claim:               c,
		ClaimantEmail:       u.Email,
		ClaimantDisplayName: u.DisplayName,
		DeviceName:          d.Name,
		DeviceType:          d.Type,
	}
}
