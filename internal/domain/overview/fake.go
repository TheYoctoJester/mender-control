//go:build test || integration

package overview

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Fake is an in-memory Repository for tests that don't need a
// Postgres-backed aggregator. The seeded Snapshot is returned
// verbatim with GeneratedAt overwritten to time.Now. Org/owner-
// scoped snapshots are seeded by org-id / user-id key; missing
// keys yield a zero snapshot.
type Fake struct {
	mu      sync.Mutex
	snap    Snapshot
	orgs    map[uuid.UUID]OrgSnapshot
	owners  map[uuid.UUID]OwnerSnapshot
}

func NewFake() *Fake {
	return &Fake{
		orgs:   map[uuid.UUID]OrgSnapshot{},
		owners: map[uuid.UUID]OwnerSnapshot{},
	}
}

func (f *Fake) Set(s Snapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap = s
}

// SetForOrg seeds the snapshot returned when SnapshotForOrgs is
// called with a slice containing orgID. Tests with multi-org
// admins compose results by seeding each org individually.
func (f *Fake) SetForOrg(orgID uuid.UUID, s OrgSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orgs[orgID] = s
}

// SetForOwner seeds the snapshot returned for a single user.
func (f *Fake) SetForOwner(userID uuid.UUID, s OwnerSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owners[userID] = s
}

func (f *Fake) Snapshot(_ context.Context) (Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.snap
	out.GeneratedAt = time.Now().UTC()
	return out, nil
}

func (f *Fake) SnapshotForOrgs(_ context.Context, orgIDs []uuid.UUID) (OrgSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	merged := OrgSnapshot{
		DeviceTypes: []TypeCount{},
		GeneratedAt: time.Now().UTC(),
	}
	typeCounts := map[string]int{}
	for _, id := range orgIDs {
		s, ok := f.orgs[id]
		if !ok {
			continue
		}
		merged.Devices.Total += s.Devices.Total
		merged.Devices.Accepted += s.Devices.Accepted
		merged.Devices.Pending += s.Devices.Pending
		merged.Devices.Rejected += s.Devices.Rejected
		merged.Devices.Preauthorized += s.Devices.Preauthorized
		merged.Devices.Noauth += s.Devices.Noauth
		for _, t := range s.DeviceTypes {
			typeCounts[t.DeviceType] += t.Count
		}
	}
	for k, v := range typeCounts {
		merged.DeviceTypes = append(merged.DeviceTypes, TypeCount{DeviceType: k, Count: v})
	}
	return merged, nil
}

func (f *Fake) SnapshotForOwner(_ context.Context, userID uuid.UUID) (OwnerSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.owners[userID]
	if !ok {
		return OwnerSnapshot{GeneratedAt: time.Now().UTC()}, nil
	}
	out := s
	out.GeneratedAt = time.Now().UTC()
	return out, nil
}
