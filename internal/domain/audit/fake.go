//go:build test || integration

package audit

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Fake is an in-memory Repository for use in unit tests of dependent
// packages. It preserves insertion order and supports the filters used by
// the read endpoint.
type Fake struct {
	mu                  sync.Mutex
	events              []Event
	endUserOwnedDevices func(userID uuid.UUID) []string
}

func NewFake() *Fake { return &Fake{} }

func (f *Fake) Append(_ context.Context, e Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return nil
}

func (f *Fake) List(_ context.Context, filter ListFilter) (pagination.Page[Event], error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	pr := filter.PageRequest.Normalized()
	matches := make([]Event, 0, len(f.events))
	for _, e := range f.events {
		if filter.From != nil && e.OccurredAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && e.OccurredAt.After(*filter.To) {
			continue
		}
		if filter.ActorID != nil {
			if e.ActorID == nil || *e.ActorID != *filter.ActorID {
				continue
			}
		}
		if filter.SubjectType != "" && e.Subject.Type != filter.SubjectType {
			continue
		}
		if filter.SubjectID != "" && e.Subject.ID != filter.SubjectID {
			continue
		}
		if filter.Action != "" && e.Action != filter.Action {
			continue
		}
		if filter.Severity != nil && e.Severity != *filter.Severity {
			continue
		}
		if len(filter.OrganizationIDs) > 0 {
			if e.OrganizationID == nil {
				continue
			}
			found := false
			for _, o := range filter.OrganizationIDs {
				if o == *e.OrganizationID {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		matches = append(matches, e)
	}

	sort.Slice(matches, func(i, j int) bool {
		if !matches[i].OccurredAt.Equal(matches[j].OccurredAt) {
			return matches[i].OccurredAt.After(matches[j].OccurredAt)
		}
		return matches[i].ID.String() > matches[j].ID.String()
	})

	if len(matches) > pr.PageSize {
		matches = matches[:pr.PageSize]
	}
	total := len(matches)
	return pagination.Page[Event]{Items: matches, Total: &total}, nil
}

// SetOwnedDevicesLookup wires a function that returns the device
// IDs (as strings — matching audit_events.subject_id) the user
// actively owns. Tests that exercise ListForEndUser register one;
// tests that don't can leave the default (no devices) in place.
func (f *Fake) SetOwnedDevicesLookup(fn func(userID uuid.UUID) []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.endUserOwnedDevices = fn
}

// ListForEndUser implements the /me/audit predicate: events where
// the user is the actor, OR the subject is a device they own. Time
// filters apply; the user-supplied filters that the admin path
// uses (ActorID, SubjectType, SubjectID, Action, Severity) are
// ignored to keep the predicate simple and consistent with the
// SQL implementation.
func (f *Fake) ListForEndUser(_ context.Context, userID uuid.UUID, filter ListFilter) (pagination.Page[Event], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	owned := map[string]struct{}{}
	if f.endUserOwnedDevices != nil {
		for _, id := range f.endUserOwnedDevices(userID) {
			owned[id] = struct{}{}
		}
	}
	matches := make([]Event, 0, len(f.events))
	for _, e := range f.events {
		if filter.From != nil && e.OccurredAt.Before(*filter.From) {
			continue
		}
		if filter.To != nil && e.OccurredAt.After(*filter.To) {
			continue
		}
		isActor := e.ActorID != nil && *e.ActorID == userID
		isOwnedDevice := e.Subject.Type == SubjectDevice
		if isOwnedDevice {
			_, isOwnedDevice = owned[e.Subject.ID]
		}
		if !isActor && !isOwnedDevice {
			continue
		}
		matches = append(matches, e)
	}
	sort.Slice(matches, func(i, j int) bool {
		if !matches[i].OccurredAt.Equal(matches[j].OccurredAt) {
			return matches[i].OccurredAt.After(matches[j].OccurredAt)
		}
		return matches[i].ID.String() > matches[j].ID.String()
	})
	if len(matches) > pr.PageSize {
		matches = matches[:pr.PageSize]
	}
	total := len(matches)
	return pagination.Page[Event]{Items: matches, Total: &total}, nil
}

// Snapshot returns a copy of the recorded events for inspection in tests.
func (f *Fake) Snapshot() []Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Event, len(f.events))
	copy(out, f.events)
	return out
}

// MustHave asserts that exactly one recorded event matches the supplied
// predicate, returning that event. Returns the zero Event and false if no
// match (used together with t.Fatal in tests; not in production code).
func (f *Fake) Find(predicate func(Event) bool) (Event, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.events {
		if predicate(e) {
			return e, true
		}
	}
	return Event{}, false
}

// Reset is for tests that share a Fake across subtests.
func (f *Fake) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = nil
}

// DeleteOlderThan implements the retention compaction. Drops every
// recorded event whose OccurredAt predates cutoff; returns the count
// removed for the worker's logging path.
func (f *Fake) DeleteOlderThan(_ context.Context, cutoff time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := f.events[:0]
	var removed int64
	for _, e := range f.events {
		if e.OccurredAt.Before(cutoff) {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	f.events = kept
	return removed, nil
}
