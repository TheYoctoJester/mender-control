//go:build test || integration

package device

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Fake is an in-memory Repository for unit tests. The active-owner
// table is held inline (rather than via an injected ownership repo) so
// the fake stays a single, dependency-free type.
type Fake struct {
	mu        sync.Mutex
	devices   map[uuid.UUID]Device
	owners    map[uuid.UUID]uuid.UUID // device_id -> active owner_id
	groupLook func(deviceID uuid.UUID, groupIDs []uuid.UUID) bool
}

func NewFake() *Fake {
	return &Fake{
		devices: map[uuid.UUID]Device{},
		owners:  map[uuid.UUID]uuid.UUID{},
		groupLook: func(_ uuid.UUID, _ []uuid.UUID) bool {
			return false
		},
	}
}

// SetGroupMembershipLookup wires a (device id, group ids) → bool
// function the fake uses to apply the GroupIDs filter. Tests that
// don't exercise group filtering can leave the default in place;
// the default rejects every match so List with non-empty GroupIDs
// returns an empty result instead of leaking unfiltered rows.
func (f *Fake) SetGroupMembershipLookup(fn func(deviceID uuid.UUID, groupIDs []uuid.UUID) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.groupLook = fn
}

// SetActiveOwner records the active owner of a device for List filter
// purposes. Pass a zero uuid.UUID to clear.
func (f *Fake) SetActiveOwner(deviceID, ownerID uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ownerID == uuid.Nil {
		delete(f.owners, deviceID)
		return
	}
	f.owners[deviceID] = ownerID
}

func (f *Fake) Get(_ context.Context, id uuid.UUID) (Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[id]
	if !ok {
		return Device{}, ErrNotFound
	}
	return d, nil
}

func (f *Fake) GetByClaimKey(_ context.Context, key string) (Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, d := range f.devices {
		if d.ClaimKey == key {
			return d, nil
		}
	}
	return Device{}, ErrNotFound
}

func (f *Fake) RegenerateClaimKey(_ context.Context, deviceID uuid.UUID, newKey string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[deviceID]
	if !ok {
		return "", ErrNotFound
	}
	d.ClaimKey = newKey
	f.devices[deviceID] = d
	return newKey, nil
}

func (f *Fake) SetOrganization(_ context.Context, id uuid.UUID, orgID *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.devices[id]
	if !ok {
		return ErrNotFound
	}
	if orgID == nil {
		d.OrganizationID = nil
	} else {
		v := *orgID
		d.OrganizationID = &v
	}
	f.devices[id] = d
	return nil
}

func (f *Fake) Upsert(_ context.Context, d Device) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Mirror the migration column DEFAULT: if the caller didn't
	// set ClaimKey, derive it from the first 8 hex chars of the
	// device UUID (sans dashes). Keeps existing tests, which seed
	// devices without thinking about claim keys, working unchanged.
	if d.ClaimKey == "" {
		s := strings.ReplaceAll(d.ID.String(), "-", "")
		if len(s) >= 8 {
			d.ClaimKey = s[:8]
		} else {
			d.ClaimKey = s
		}
	}
	f.devices[d.ID] = d
	return nil
}

func (f *Fake) Delete(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.devices, id)
	return nil
}

func (f *Fake) ListDeviceTypes(_ context.Context, orgIDs []uuid.UUID) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	scope := map[uuid.UUID]struct{}{}
	for _, oid := range orgIDs {
		scope[oid] = struct{}{}
	}
	seen := map[string]struct{}{}
	for _, d := range f.devices {
		if d.DeviceType == "" {
			continue
		}
		if len(scope) > 0 {
			// Uncategorized devices have no org and so fall
			// outside any organization scope.
			if d.OrganizationID == nil {
				continue
			}
			if _, ok := scope[*d.OrganizationID]; !ok {
				continue
			}
		}
		seen[d.DeviceType] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	sort.Strings(out)
	return out, nil
}

// ListMine mirrors the Postgres ListMyDevices query: strictly
// owner-only. Org-peer visibility was removed alongside the
// by-key claim rework — a user discovers an unowned device by
// holding its claim key, not by browsing the org's pool.
func (f *Fake) ListMine(_ context.Context, userID uuid.UUID, filter ListFilter) (pagination.Page[Device], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	out := make([]Device, 0, len(f.devices))
	for _, d := range f.devices {
		ownerID, hasOwner := f.owners[d.ID]
		if !hasOwner || ownerID != userID {
			continue
		}
		if filter.Status != nil && d.Status != *filter.Status {
			continue
		}
		if filter.DeviceType != "" && d.DeviceType != filter.DeviceType {
			continue
		}
		if filter.Search != "" {
			needle := strings.ToLower(filter.Search)
			hay := strings.ToLower(d.Name + " " + d.DeviceType + " " + d.InstalledArtifact)
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		if len(filter.GroupIDs) > 0 && !f.groupLook(d.ID, filter.GroupIDs) {
			continue
		}
		o := ownerID
		d.ActiveOwnerID = &o
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if len(out) > pr.PageSize {
		out = out[:pr.PageSize]
	}
	total := len(out)
	return pagination.Page[Device]{Items: out, Total: &total}, nil
}

func (f *Fake) List(_ context.Context, filter ListFilter) (pagination.Page[Device], error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	pr := filter.PageRequest.Normalized()
	out := make([]Device, 0, len(f.devices))
	for _, d := range f.devices {
		if filter.Status != nil && d.Status != *filter.Status {
			continue
		}
		if filter.DeviceType != "" && d.DeviceType != filter.DeviceType {
			continue
		}
		if filter.Search != "" {
			needle := strings.ToLower(filter.Search)
			hay := strings.ToLower(d.Name + " " + d.DeviceType + " " + d.InstalledArtifact)
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		ownerID, hasOwner := f.owners[d.ID]
		if filter.HasOwner != nil && *filter.HasOwner != hasOwner {
			continue
		}
		if filter.OwnerID != nil {
			if !hasOwner || ownerID != *filter.OwnerID {
				continue
			}
		}
		if len(filter.OrganizationIDs) > 0 {
			// Uncategorized devices (nil OrganizationID) fall
			// outside any organization scope.
			if d.OrganizationID == nil {
				continue
			}
			match := false
			for _, oid := range filter.OrganizationIDs {
				if *d.OrganizationID == oid {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		if len(filter.GroupIDs) > 0 && !f.groupLook(d.ID, filter.GroupIDs) {
			continue
		}
		if hasOwner {
			o := ownerID
			d.ActiveOwnerID = &o
		}
		out = append(out, d)
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if len(out) > pr.PageSize {
		out = out[:pr.PageSize]
	}
	total := len(out)
	return pagination.Page[Device]{Items: out, Total: &total}, nil
}
