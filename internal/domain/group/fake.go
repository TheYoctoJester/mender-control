//go:build test || integration

package group

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Fake is an in-memory Repository for unit tests of dependent
// packages. Mirrors the Postgres invariants that matter at the
// domain level: name uniqueness per org, FK cascade on group
// delete, and the device-org consistency check on AddMember.
type Fake struct {
	mu            sync.Mutex
	groups        map[uuid.UUID]Group
	memberships   map[membershipKey]Membership
	deviceOrgLook func(ctx context.Context, deviceID uuid.UUID) (*uuid.UUID, bool)
}

type membershipKey struct {
	GroupID, DeviceID uuid.UUID
}

func NewFake() *Fake {
	return &Fake{
		groups:      map[uuid.UUID]Group{},
		memberships: map[membershipKey]Membership{},
		deviceOrgLook: func(_ context.Context, _ uuid.UUID) (*uuid.UUID, bool) {
			return nil, false
		},
	}
}

// SetDeviceOrgLookup wires a (device id → current organization id,
// exists) function the fake uses to enforce ErrDeviceOrgMismatch on
// AddMember. Tests that don't exercise the cross-org branch can
// leave the default (always "not found") in place.
func (f *Fake) SetDeviceOrgLookup(fn func(ctx context.Context, deviceID uuid.UUID) (*uuid.UUID, bool)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deviceOrgLook = fn
}

// --- Groups ----------------------------------------------------------------

func (f *Fake) GetGroup(_ context.Context, id uuid.UUID) (Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[id]
	if !ok {
		return Group{}, ErrNotFound
	}
	return g, nil
}

func (f *Fake) CreateGroup(_ context.Context, g Group) (Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.groups {
		if existing.OrganizationID == g.OrganizationID && strings.EqualFold(existing.Name, g.Name) {
			return Group{}, ErrAlreadyExists
		}
	}
	if g.ID == uuid.Nil {
		g.ID = uuid.New()
	}
	now := time.Now().UTC()
	if g.CreatedAt.IsZero() {
		g.CreatedAt = now
	}
	if g.UpdatedAt.IsZero() {
		g.UpdatedAt = now
	}
	f.groups[g.ID] = g
	return g, nil
}

func (f *Fake) UpdateGroup(_ context.Context, g Group) (Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	prev, ok := f.groups[g.ID]
	if !ok {
		return Group{}, ErrNotFound
	}
	for id, existing := range f.groups {
		if id == g.ID {
			continue
		}
		if existing.OrganizationID == prev.OrganizationID && strings.EqualFold(existing.Name, g.Name) {
			return Group{}, ErrAlreadyExists
		}
	}
	prev.Name = g.Name
	prev.Description = g.Description
	prev.UpdatedAt = time.Now().UTC()
	f.groups[g.ID] = prev
	return prev, nil
}

func (f *Fake) DeleteGroup(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.groups[id]; !ok {
		return ErrNotFound
	}
	delete(f.groups, id)
	for k := range f.memberships {
		if k.GroupID == id {
			delete(f.memberships, k)
		}
	}
	return nil
}

func (f *Fake) ListGroups(_ context.Context, filter ListFilter) ([]Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	scope := map[uuid.UUID]struct{}{}
	for _, id := range filter.OrganizationIDs {
		scope[id] = struct{}{}
	}
	q := strings.ToLower(strings.TrimSpace(filter.Search))
	out := make([]Summary, 0, len(f.groups))
	for _, g := range f.groups {
		if len(scope) > 0 {
			if _, ok := scope[g.OrganizationID]; !ok {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(g.Name), q) {
			continue
		}
		count := 0
		for k := range f.memberships {
			if k.GroupID == g.ID {
				count++
			}
		}
		out = append(out, Summary{Group: g, DeviceCount: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if !strings.EqualFold(out[i].Name, out[j].Name) {
			return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	if filter.PageSize > 0 && len(out) > filter.PageSize {
		out = out[:filter.PageSize]
	}
	return out, nil
}

func (f *Fake) SetImage(_ context.Context, id, imageID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[id]
	if !ok {
		return ErrNotFound
	}
	clone := imageID
	g.ImageID = &clone
	g.UpdatedAt = time.Now().UTC()
	f.groups[id] = g
	return nil
}

func (f *Fake) ClearImage(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[id]
	if !ok {
		return ErrNotFound
	}
	g.ImageID = nil
	g.UpdatedAt = time.Now().UTC()
	f.groups[id] = g
	return nil
}

// --- Membership ------------------------------------------------------------

func (f *Fake) AddMember(ctx context.Context, groupID, deviceID uuid.UUID, addedBy *uuid.UUID) (Membership, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[groupID]
	if !ok {
		return Membership{}, ErrNotFound
	}
	// Caller-provided lookup may not know the device — caller is
	// expected to seed the fake before exercising the org-mismatch
	// branch. When the lookup says "not found" we let the insert
	// proceed; the production Postgres path relies on the FK to
	// catch a truly missing device.
	if orgID, found := f.deviceOrgLook(ctx, deviceID); found {
		if orgID == nil || *orgID != g.OrganizationID {
			return Membership{}, ErrDeviceOrgMismatch
		}
	}
	key := membershipKey{GroupID: groupID, DeviceID: deviceID}
	if _, exists := f.memberships[key]; exists {
		return Membership{}, ErrAlreadyMember
	}
	m := Membership{
		GroupID:  groupID,
		DeviceID: deviceID,
		AddedAt:  time.Now().UTC(),
		AddedBy:  addedBy,
	}
	f.memberships[key] = m
	return m, nil
}

func (f *Fake) RemoveMember(_ context.Context, groupID, deviceID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := membershipKey{GroupID: groupID, DeviceID: deviceID}
	if _, ok := f.memberships[key]; !ok {
		return ErrNotFound
	}
	delete(f.memberships, key)
	return nil
}

func (f *Fake) ListMembers(_ context.Context, groupID uuid.UUID, page pagination.PageRequest) (MembersPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.groups[groupID]; !ok {
		return MembersPage{}, ErrNotFound
	}
	out := make([]Membership, 0)
	for k, m := range f.memberships {
		if k.GroupID == groupID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].AddedAt.Equal(out[j].AddedAt) {
			return out[i].AddedAt.After(out[j].AddedAt)
		}
		return out[i].DeviceID.String() > out[j].DeviceID.String()
	})
	p := page.Normalized()
	if p.PageSize > 0 && len(out) > p.PageSize {
		out = out[:p.PageSize]
	}
	return MembersPage{Items: out}, nil
}

func (f *Fake) ListGroupsForDevice(_ context.Context, deviceID uuid.UUID) ([]Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Group, 0)
	for k := range f.memberships {
		if k.DeviceID == deviceID {
			if g, ok := f.groups[k.GroupID]; ok {
				out = append(out, g)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func (f *Fake) ListGroupsForDevices(ctx context.Context, deviceIDs []uuid.UUID) (map[uuid.UUID][]Group, error) {
	out := map[uuid.UUID][]Group{}
	for _, id := range deviceIDs {
		gs, err := f.ListGroupsForDevice(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = gs
	}
	return out, nil
}

func (f *Fake) RemoveDeviceFromGroupsNotInOrg(_ context.Context, deviceID uuid.UUID, newOrgID *uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	affected := make([]uuid.UUID, 0)
	for k := range f.memberships {
		if k.DeviceID != deviceID {
			continue
		}
		g := f.groups[k.GroupID]
		if newOrgID == nil || g.OrganizationID != *newOrgID {
			affected = append(affected, g.ID)
			delete(f.memberships, k)
		}
	}
	sort.Slice(affected, func(i, j int) bool { return affected[i].String() < affected[j].String() })
	return affected, nil
}
