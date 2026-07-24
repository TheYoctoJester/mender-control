//go:build test || integration

package invitation

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Fake is an in-memory invitation.Repository for unit tests.
type Fake struct {
	mu      sync.Mutex
	byID    map[uuid.UUID]Invitation
	byToken map[string]uuid.UUID
}

func NewFake() *Fake {
	return &Fake{byID: map[uuid.UUID]Invitation{}, byToken: map[string]uuid.UUID{}}
}

func (f *Fake) Create(_ context.Context, inv Invitation, tokenHash string) (Invitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = time.Now().UTC()
	}
	if inv.Status == "" {
		inv.Status = StatusPending
	}
	f.byID[inv.ID] = inv
	f.byToken[tokenHash] = inv.ID
	return inv, nil
}

func (f *Fake) ListForOrg(_ context.Context, orgID uuid.UUID) ([]Invitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Invitation, 0)
	for _, inv := range f.byID {
		if inv.OrganizationID == orgID {
			out = append(out, inv)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (f *Fake) ListPendingForEmail(_ context.Context, email string) ([]Invitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Invitation, 0)
	for _, inv := range f.byID {
		if inv.Email == email && inv.Status == StatusPending {
			out = append(out, inv)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (f *Fake) GetByTokenHash(_ context.Context, tokenHash string) (Invitation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.byToken[tokenHash]
	if !ok {
		return Invitation{}, ErrNotFound
	}
	return f.byID[id], nil
}

func (f *Fake) Revoke(_ context.Context, id, orgID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	inv, ok := f.byID[id]
	if !ok || inv.OrganizationID != orgID {
		return ErrNotFound
	}
	if inv.Status != StatusPending {
		return ErrNotPending
	}
	inv.Status = StatusRevoked
	f.byID[id] = inv
	return nil
}

func (f *Fake) MarkAccepted(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	inv, ok := f.byID[id]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	inv.Status = StatusAccepted
	inv.AcceptedAt = &now
	f.byID[id] = inv
	return nil
}
