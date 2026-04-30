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

// Fake is an in-memory Repository for unit tests. HasOwner filtering is
// implemented as a stub — slice 4.1 has no ownership entity yet, so the
// fake always reports "no owner" and only matches HasOwner = nil or
// HasOwner = false. The check is overridden when slice 5 introduces
// ownerships.
type Fake struct {
	mu      sync.Mutex
	devices map[uuid.UUID]Device
}

func NewFake() *Fake { return &Fake{devices: map[uuid.UUID]Device{}} }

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
		// HasOwner: in slice 4.1 the fake always reports "no owner", so
		// HasOwner = true never matches.
		if filter.HasOwner != nil && *filter.HasOwner {
			continue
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
