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
// packages. It owns the four entity sets (releases, catalogs,
// memberships, subscribers) plus an optional owned-types lookup so
// the end-user release filter can join the device-type predicate
// without an ownership-package import.
type Fake struct {
	mu          sync.Mutex
	releases    map[uuid.UUID]Release
	catalogs    map[uuid.UUID]Catalog
	memberships []Membership   // catalog_id+release_id pairs
	subscribers []Subscription // catalog_id+user_id pairs
	users       map[uuid.UUID]Subscriber
	owned       func(ctx context.Context, ownerID uuid.UUID) []string
}

func NewFake() *Fake {
	return &Fake{
		releases: map[uuid.UUID]Release{},
		catalogs: map[uuid.UUID]Catalog{},
		users:    map[uuid.UUID]Subscriber{},
		owned:    func(_ context.Context, _ uuid.UUID) []string { return nil },
	}
}

// SetOwnedTypesLookup wires a function that returns the device_type
// strings the user actively owns. Tests that exercise the end-user
// release listing register one; tests that don't can leave the
// default "no owned types" lookup in place.
func (f *Fake) SetOwnedTypesLookup(fn func(ctx context.Context, ownerID uuid.UUID) []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owned = fn
}

// SetUserDirectory is the test-side counterpart of joining users for
// ListSubscribers. Production reads from the users table; the fake
// asks the caller to register a user-id → Subscriber mapping.
func (f *Fake) SetUserDirectory(users []Subscriber) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users = map[uuid.UUID]Subscriber{}
	for _, u := range users {
		f.users[u.UserID] = u
	}
}

// --- Releases ---------------------------------------------------------------

func (f *Fake) GetRelease(_ context.Context, id uuid.UUID) (Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.releases[id]
	if !ok {
		return Release{}, ErrNotFound
	}
	return r, nil
}

func (f *Fake) GetReleaseByName(_ context.Context, name string) (Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.releases {
		if r.MenderReleaseName == name {
			return r, nil
		}
	}
	return Release{}, ErrNotFound
}

func (f *Fake) CreateRelease(_ context.Context, r Release) (Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.releases {
		if existing.MenderReleaseName == r.MenderReleaseName {
			return Release{}, ErrAlreadyExists
		}
	}
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	now := time.Now().UTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	f.releases[r.ID] = r
	return r, nil
}

func (f *Fake) UpdateRelease(_ context.Context, r Release) (Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.releases[r.ID]; !ok {
		return Release{}, ErrNotFound
	}
	r.UpdatedAt = time.Now().UTC()
	f.releases[r.ID] = r
	return r, nil
}

func (f *Fake) DeleteRelease(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.releases[id]; !ok {
		return ErrNotFound
	}
	delete(f.releases, id)
	// Cascade: drop memberships referencing the release.
	f.memberships = filterMemberships(f.memberships, func(m Membership) bool {
		return m.ReleaseID != id
	})
	return nil
}

func (f *Fake) ListReleases(_ context.Context, filter ReleaseListFilter) (pagination.Page[Release], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	out := f.collectReleasesLocked(func(r Release) bool {
		if filter.Search == "" {
			return true
		}
		needle := strings.ToLower(filter.Search)
		hay := strings.ToLower(r.Name + " " + r.MenderReleaseName)
		return strings.Contains(hay, needle)
	})
	return paginate(out, pr.PageSize), nil
}

func (f *Fake) ListReleasesForEndUser(ctx context.Context, ownerID uuid.UUID, filter ReleaseListFilter) (pagination.Page[Release], error) {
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

	// Build the set of releases reachable through visible catalogs
	// the user is subscribed to.
	visibleCatalogs := map[uuid.UUID]struct{}{}
	for _, s := range f.subscribers {
		if s.UserID != ownerID {
			continue
		}
		c, ok := f.catalogs[s.CatalogID]
		if !ok || !c.Visible {
			continue
		}
		visibleCatalogs[c.ID] = struct{}{}
	}
	reachable := map[uuid.UUID]struct{}{}
	for _, m := range f.memberships {
		if _, ok := visibleCatalogs[m.CatalogID]; ok {
			reachable[m.ReleaseID] = struct{}{}
		}
	}

	out := f.collectReleasesLocked(func(r Release) bool {
		if _, ok := reachable[r.ID]; !ok {
			return false
		}
		if len(types) == 0 {
			return false
		}
		for _, dt := range r.DeviceTypes {
			if _, ok := types[dt]; ok {
				return true
			}
		}
		return false
	})
	return paginate(out, pr.PageSize), nil
}

func (f *Fake) IsReleaseVisibleToUser(_ context.Context, releaseID, userID uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	subscribed := map[uuid.UUID]struct{}{}
	for _, s := range f.subscribers {
		if s.UserID == userID {
			c, ok := f.catalogs[s.CatalogID]
			if ok && c.Visible {
				subscribed[c.ID] = struct{}{}
			}
		}
	}
	for _, m := range f.memberships {
		if m.ReleaseID != releaseID {
			continue
		}
		if _, ok := subscribed[m.CatalogID]; ok {
			return true, nil
		}
	}
	return false, nil
}

// --- Catalogs ---------------------------------------------------------------

func (f *Fake) GetCatalog(_ context.Context, id uuid.UUID) (Catalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.catalogs[id]
	if !ok {
		return Catalog{}, ErrNotFound
	}
	return c, nil
}

func (f *Fake) CreateCatalog(_ context.Context, c Catalog) (Catalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.catalogs {
		if existing.Name == c.Name {
			return Catalog{}, ErrAlreadyExists
		}
	}
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	now := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	f.catalogs[c.ID] = c
	return c, nil
}

func (f *Fake) UpdateCatalog(_ context.Context, c Catalog) (Catalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	existing, ok := f.catalogs[c.ID]
	if !ok {
		return Catalog{}, ErrNotFound
	}
	for _, other := range f.catalogs {
		if other.ID != c.ID && other.Name == c.Name {
			return Catalog{}, ErrAlreadyExists
		}
	}
	c.CreatedAt = existing.CreatedAt
	c.UpdatedAt = time.Now().UTC()
	f.catalogs[c.ID] = c
	return c, nil
}

func (f *Fake) DeleteCatalog(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.catalogs[id]; !ok {
		return ErrNotFound
	}
	delete(f.catalogs, id)
	f.memberships = filterMemberships(f.memberships, func(m Membership) bool {
		return m.CatalogID != id
	})
	f.subscribers = filterSubscriptions(f.subscribers, func(s Subscription) bool {
		return s.CatalogID != id
	})
	return nil
}

func (f *Fake) ListCatalogs(_ context.Context, filter CatalogListFilter) ([]Catalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Catalog, 0, len(f.catalogs))
	needle := strings.ToLower(filter.Search)
	for _, c := range f.catalogs {
		if needle != "" && !strings.Contains(strings.ToLower(c.Name), needle) {
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	if filter.PageSize > 0 && len(out) > filter.PageSize {
		out = out[:filter.PageSize]
	}
	return out, nil
}

// --- Memberships ------------------------------------------------------------

func (f *Fake) AddMembership(_ context.Context, catalogID, releaseID uuid.UUID, addedBy *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.catalogs[catalogID]; !ok {
		return ErrNotFound
	}
	if _, ok := f.releases[releaseID]; !ok {
		return ErrNotFound
	}
	for _, m := range f.memberships {
		if m.CatalogID == catalogID && m.ReleaseID == releaseID {
			return nil // idempotent
		}
	}
	f.memberships = append(f.memberships, Membership{
		CatalogID: catalogID,
		ReleaseID: releaseID,
		AddedAt:   time.Now().UTC(),
		AddedBy:   addedBy,
	})
	return nil
}

func (f *Fake) RemoveMembership(_ context.Context, catalogID, releaseID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.memberships)
	f.memberships = filterMemberships(f.memberships, func(m Membership) bool {
		return !(m.CatalogID == catalogID && m.ReleaseID == releaseID)
	})
	if len(f.memberships) == before {
		return ErrNotMember
	}
	return nil
}

func (f *Fake) ListMembers(_ context.Context, catalogID uuid.UUID) ([]Release, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Release, 0)
	for _, m := range f.memberships {
		if m.CatalogID != catalogID {
			continue
		}
		if r, ok := f.releases[m.ReleaseID]; ok {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *Fake) ListCatalogsForRelease(_ context.Context, releaseID uuid.UUID) ([]Catalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Catalog, 0)
	for _, m := range f.memberships {
		if m.ReleaseID != releaseID {
			continue
		}
		if c, ok := f.catalogs[m.CatalogID]; ok {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// --- Subscriptions ----------------------------------------------------------

func (f *Fake) AddSubscriber(_ context.Context, catalogID, userID uuid.UUID, subscribedBy *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.catalogs[catalogID]; !ok {
		return ErrNotFound
	}
	for _, s := range f.subscribers {
		if s.CatalogID == catalogID && s.UserID == userID {
			return nil
		}
	}
	f.subscribers = append(f.subscribers, Subscription{
		CatalogID:    catalogID,
		UserID:       userID,
		SubscribedAt: time.Now().UTC(),
		SubscribedBy: subscribedBy,
	})
	return nil
}

func (f *Fake) RemoveSubscriber(_ context.Context, catalogID, userID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.subscribers)
	f.subscribers = filterSubscriptions(f.subscribers, func(s Subscription) bool {
		return !(s.CatalogID == catalogID && s.UserID == userID)
	})
	if len(f.subscribers) == before {
		return ErrNotSubscribed
	}
	return nil
}

func (f *Fake) ListSubscribers(_ context.Context, catalogID uuid.UUID) ([]Subscriber, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Subscriber, 0)
	for _, s := range f.subscribers {
		if s.CatalogID != catalogID {
			continue
		}
		u, ok := f.users[s.UserID]
		if !ok {
			u = Subscriber{UserID: s.UserID}
		}
		u.SubscribedAt = s.SubscribedAt
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Email < out[j].Email })
	return out, nil
}

func (f *Fake) ListCatalogsForUser(_ context.Context, userID uuid.UUID) ([]Catalog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Catalog, 0)
	for _, s := range f.subscribers {
		if s.UserID != userID {
			continue
		}
		if c, ok := f.catalogs[s.CatalogID]; ok {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// --- helpers ----------------------------------------------------------------

func (f *Fake) collectReleasesLocked(pred func(Release) bool) []Release {
	out := make([]Release, 0, len(f.releases))
	for _, r := range f.releases {
		if pred(r) {
			out = append(out, r)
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

func paginate(rows []Release, pageSize int) pagination.Page[Release] {
	if len(rows) > pageSize {
		rows = rows[:pageSize]
	}
	total := len(rows)
	return pagination.Page[Release]{Items: rows, Total: &total}
}

func filterMemberships(in []Membership, keep func(Membership) bool) []Membership {
	out := in[:0]
	for _, m := range in {
		if keep(m) {
			out = append(out, m)
		}
	}
	return out
}

func filterSubscriptions(in []Subscription, keep func(Subscription) bool) []Subscription {
	out := in[:0]
	for _, s := range in {
		if keep(s) {
			out = append(out, s)
		}
	}
	return out
}
