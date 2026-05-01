//go:build test || integration

package catalog

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Fake mirrors the Postgres invariants for unit tests of dependent
// packages: uniqueness on mender_release_name, optional end-user
// filtering by device-type overlap. End-user filtering takes an
// extra owned-types lookup function so the fake stays free of
// ownership-package imports.
type Fake struct {
	mu      sync.Mutex
	entries map[uuid.UUID]CatalogEntry
	owned   func(ctx context.Context, ownerID uuid.UUID) []string
}

func NewFake() *Fake {
	return &Fake{
		entries: map[uuid.UUID]CatalogEntry{},
		owned:   func(_ context.Context, _ uuid.UUID) []string { return nil },
	}
}

// SetOwnedTypesLookup wires a function that, given an owner ID,
// returns the device_type strings the user actively owns. Tests
// that exercise ListForEndUser register one; tests that don't can
// leave the default "no owned types" lookup in place.
func (f *Fake) SetOwnedTypesLookup(fn func(ctx context.Context, ownerID uuid.UUID) []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owned = fn
}

func (f *Fake) Get(_ context.Context, id uuid.UUID) (CatalogEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.entries[id]
	if !ok {
		return CatalogEntry{}, ErrNotFound
	}
	return e, nil
}

func (f *Fake) GetByReleaseName(_ context.Context, name string) (CatalogEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.entries {
		if e.MenderReleaseName == name {
			return e, nil
		}
	}
	return CatalogEntry{}, ErrNotFound
}

func (f *Fake) Create(_ context.Context, e CatalogEntry) (CatalogEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.entries {
		if existing.MenderReleaseName == e.MenderReleaseName {
			return CatalogEntry{}, ErrAlreadyExists
		}
	}
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	now := time.Now().UTC()
	if e.CreatedAt.IsZero() {
		e.CreatedAt = now
	}
	e.UpdatedAt = now
	f.entries[e.ID] = e
	return e, nil
}

func (f *Fake) Update(_ context.Context, e CatalogEntry) (CatalogEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.entries[e.ID]; !ok {
		return CatalogEntry{}, ErrNotFound
	}
	e.UpdatedAt = time.Now().UTC()
	// MenderReleaseName is immutable from the API surface; the
	// repository test pins this. The fake doesn't enforce it
	// because the API layer enforces it with a clearer error.
	f.entries[e.ID] = e
	return e, nil
}

func (f *Fake) Delete(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.entries[id]; !ok {
		return ErrNotFound
	}
	delete(f.entries, id)
	return nil
}

func (f *Fake) List(_ context.Context, filter ListFilter) (pagination.Page[CatalogEntry], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	out := f.collectLocked(func(e CatalogEntry) bool {
		if filter.Channel != nil && e.Channel != *filter.Channel {
			return false
		}
		if filter.Visible != nil && e.Visible != *filter.Visible {
			return false
		}
		if filter.Search != "" {
			needle := strings.ToLower(filter.Search)
			hay := strings.ToLower(e.Name + " " + e.MenderReleaseName)
			if !strings.Contains(hay, needle) {
				return false
			}
		}
		return true
	})
	return paginate(out, pr.PageSize), nil
}

func (f *Fake) ListForEndUser(ctx context.Context, ownerID uuid.UUID, filter ListFilter) (pagination.Page[CatalogEntry], error) {
	f.mu.Lock()
	owned := f.owned
	f.mu.Unlock()
	types := map[string]struct{}{}
	for _, t := range owned(ctx, ownerID) {
		types[t] = struct{}{}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	out := f.collectLocked(func(e CatalogEntry) bool {
		if !e.Visible || e.PublishedAt == nil || e.Channel == ChannelInternal {
			return false
		}
		for _, dt := range e.DeviceTypes {
			if _, ok := types[dt]; ok {
				return true
			}
		}
		return false
	})
	return paginate(out, pr.PageSize), nil
}

func (f *Fake) collectLocked(pred func(CatalogEntry) bool) []CatalogEntry {
	out := make([]CatalogEntry, 0, len(f.entries))
	for _, e := range f.entries {
		if pred(e) {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	return out
}

func paginate(rows []CatalogEntry, pageSize int) pagination.Page[CatalogEntry] {
	if len(rows) > pageSize {
		rows = rows[:pageSize]
	}
	total := len(rows)
	return pagination.Page[CatalogEntry]{Items: rows, Total: &total}
}
