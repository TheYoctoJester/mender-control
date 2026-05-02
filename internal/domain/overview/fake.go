//go:build test || integration

package overview

import (
	"context"
	"sync"
	"time"
)

// Fake is an in-memory Repository for tests that don't need a
// Postgres-backed aggregator. The seeded Snapshot is returned
// verbatim with GeneratedAt overwritten to time.Now.
type Fake struct {
	mu   sync.Mutex
	snap Snapshot
}

func NewFake() *Fake { return &Fake{} }

func (f *Fake) Set(s Snapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap = s
}

func (f *Fake) Snapshot(_ context.Context) (Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.snap
	out.GeneratedAt = time.Now().UTC()
	return out, nil
}
