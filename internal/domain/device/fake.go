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
	mu      sync.Mutex
	devices map[uuid.UUID]Device
	owners  map[uuid.UUID]uuid.UUID // device_id -> active owner_id
}

func NewFake() *Fake {
	return &Fake{
		devices: map[uuid.UUID]Device{},
		owners:  map[uuid.UUID]uuid.UUID{},
	}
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

func (f *Fake) Upsert(_ context.Context, d Device) error {
	f.mu.Lock()
	defer f.mu.Unlock()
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
			if _, ok := scope[d.OrganizationID]; !ok {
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

// ListMine mirrors the Postgres ListMyDevices query: union of the
// user's owned devices and unassigned devices in their member
// orgs. Filter status/device_type/search apply on top.
func (f *Fake) ListMine(_ context.Context, userID uuid.UUID, memberOrgIDs []uuid.UUID, filter ListFilter) (pagination.Page[Device], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	memberSet := make(map[uuid.UUID]struct{}, len(memberOrgIDs))
	for _, oid := range memberOrgIDs {
		memberSet[oid] = struct{}{}
	}
	out := make([]Device, 0, len(f.devices))
	for _, d := range f.devices {
		ownerID, hasOwner := f.owners[d.ID]
		ownsIt := hasOwner && ownerID == userID
		_, sharedOrg := memberSet[d.OrganizationID]
		visible := ownsIt || (!hasOwner && sharedOrg)
		if !visible {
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
			match := false
			for _, oid := range filter.OrganizationIDs {
				if d.OrganizationID == oid {
					match = true
					break
				}
			}
			if !match {
				continue
			}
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
