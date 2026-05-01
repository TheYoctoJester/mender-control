//go:build test || integration

package release

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// Fake is an in-memory Repository for handler tests. It mirrors the
// Postgres invariants closely enough to drive end-to-end flows: name
// is the unique key, Upsert overwrites, and PruneStaleSince drops
// rows whose LastSyncedAt is older than the supplied timestamp.
type Fake struct {
	mu  sync.Mutex
	rec map[string]Release
}

func NewFake() *Fake {
	return &Fake{rec: map[string]Release{}}
}

func (f *Fake) Get(_ context.Context, name string) (Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rec[name]
	if !ok {
		return Release{}, ErrNotFound
	}
	return r, nil
}

func (f *Fake) List(_ context.Context, filter ListFilter) ([]Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Release, 0, len(f.rec))
	needle := strings.ToLower(filter.Search)
	for _, r := range f.rec {
		if needle != "" && !strings.Contains(strings.ToLower(r.Name), needle) {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		// Sort by ModifiedAt DESC NULLS LAST, then Name DESC, matching
		// the SQL ORDER BY in queries/mender_releases.sql.
		ai, aj := out[i].ModifiedAt, out[j].ModifiedAt
		switch {
		case ai != nil && aj != nil && !ai.Equal(*aj):
			return ai.After(*aj)
		case ai != nil && aj == nil:
			return true
		case ai == nil && aj != nil:
			return false
		}
		return out[i].Name > out[j].Name
	})
	if filter.PageSize > 0 && len(out) > filter.PageSize {
		out = out[:filter.PageSize]
	}
	return out, nil
}

func (f *Fake) Upsert(_ context.Context, r Release) (Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	if existing, ok := f.rec[r.Name]; ok {
		r.CreatedAt = existing.CreatedAt
	} else if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	if r.LastSyncedAt.IsZero() {
		r.LastSyncedAt = now
	}
	r.UpdatedAt = now
	f.rec[r.Name] = r
	return r, nil
}

func (f *Fake) PruneStaleSince(_ context.Context, syncStartedAt time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var pruned int64
	for k, r := range f.rec {
		if r.LastSyncedAt.Before(syncStartedAt) {
			delete(f.rec, k)
			pruned++
		}
	}
	return pruned, nil
}
