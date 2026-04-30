//go:build test || integration

package mender

import (
	"context"
	"sync"
)

// FakePATSecretStore is an in-memory PATSecretStore for unit tests.
type FakePATSecretStore struct {
	mu       sync.Mutex
	stored   PATSecret
	hasValue bool
}

func NewFakePATSecretStore() *FakePATSecretStore {
	return &FakePATSecretStore{}
}

func (f *FakePATSecretStore) Get(_ context.Context) (PATSecret, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasValue {
		return PATSecret{}, ErrPATSecretNotFound
	}
	return f.stored, nil
}

func (f *FakePATSecretStore) Save(_ context.Context, s PATSecret) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored = s
	f.hasValue = true
	return nil
}

func (f *FakePATSecretStore) Clear(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored = PATSecret{}
	f.hasValue = false
	return nil
}

// Snapshot returns the currently-stored PAT for inspection in tests.
func (f *FakePATSecretStore) Snapshot() (PATSecret, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stored, f.hasValue
}
