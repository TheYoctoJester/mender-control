//go:build test || integration

package channel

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
// packages. It owns the four entity sets (listings, channels,
// channel_listings, subscribers) plus an optional owned-types
// lookup so the end-user listing filter can join the device-type
// predicate without an ownership-package import.
type Fake struct {
	mu              sync.Mutex
	listings        map[uuid.UUID]Listing
	channels        map[uuid.UUID]Channel
	channelListings []ChannelListing
	subscribers     []Subscription
	orgSubs         []OrgSubscription
	users           map[uuid.UUID]Subscriber
	orgs            map[uuid.UUID]OrgSubscriber
	memberOrgs      func(ctx context.Context, userID uuid.UUID) []uuid.UUID
	owned           func(ctx context.Context, ownerID uuid.UUID) []string
}

func NewFake() *Fake {
	return &Fake{
		listings:   map[uuid.UUID]Listing{},
		channels:   map[uuid.UUID]Channel{},
		users:      map[uuid.UUID]Subscriber{},
		orgs:       map[uuid.UUID]OrgSubscriber{},
		owned:      func(_ context.Context, _ uuid.UUID) []string { return nil },
		memberOrgs: func(_ context.Context, _ uuid.UUID) []uuid.UUID { return nil },
	}
}

// SetMemberOrgsLookup wires the org-membership lookup for the
// end-user visibility predicate. Tests exercising org-subscribed
// channels register one; otherwise visibility falls through the
// direct-user path alone.
func (f *Fake) SetMemberOrgsLookup(fn func(ctx context.Context, userID uuid.UUID) []uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.memberOrgs = fn
}

// SetOrgDirectory mirrors SetUserDirectory but for organizations:
// production joins the organizations table to surface name +
// description on the channel-detail "Organizations" section, the
// fake asks the test for the mapping.
func (f *Fake) SetOrgDirectory(orgs []OrgSubscriber) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orgs = map[uuid.UUID]OrgSubscriber{}
	for _, o := range orgs {
		f.orgs[o.OrganizationID] = o
	}
}

// SetOwnedTypesLookup wires a function that returns the device_type
// strings the user actively owns. Tests that exercise the end-user
// listing feed register one; tests that don't can leave the
// default "no owned types" lookup in place.
func (f *Fake) SetOwnedTypesLookup(fn func(ctx context.Context, ownerID uuid.UUID) []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owned = fn
}

// SetUserDirectory is the test-side counterpart of joining users
// for ListSubscribers. Production reads from the users table; the
// fake asks the caller to register a user-id → Subscriber mapping.
func (f *Fake) SetUserDirectory(users []Subscriber) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users = map[uuid.UUID]Subscriber{}
	for _, u := range users {
		f.users[u.UserID] = u
	}
}

// --- Listings ---------------------------------------------------------------

func (f *Fake) GetListing(_ context.Context, id uuid.UUID) (Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.listings[id]
	if !ok {
		return Listing{}, ErrNotFound
	}
	return l, nil
}

func (f *Fake) GetListingByMenderReleaseName(_ context.Context, name string) (Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.listings {
		if l.MenderReleaseName == name {
			return l, nil
		}
	}
	return Listing{}, ErrNotFound
}

func (f *Fake) CreateListing(_ context.Context, l Listing) (Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.listings {
		if existing.MenderReleaseName == l.MenderReleaseName {
			return Listing{}, ErrAlreadyExists
		}
	}
	if l.ID == uuid.Nil {
		l.ID = uuid.New()
	}
	now := time.Now().UTC()
	if l.CreatedAt.IsZero() {
		l.CreatedAt = now
	}
	l.UpdatedAt = now
	f.listings[l.ID] = l
	return l, nil
}

func (f *Fake) UpdateListing(_ context.Context, l Listing) (Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.listings[l.ID]; !ok {
		return Listing{}, ErrNotFound
	}
	l.UpdatedAt = time.Now().UTC()
	f.listings[l.ID] = l
	return l, nil
}

func (f *Fake) DeleteListing(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.listings[id]; !ok {
		return ErrNotFound
	}
	delete(f.listings, id)
	f.channelListings = filterChannelListings(f.channelListings, func(m ChannelListing) bool {
		return m.ListingID != id
	})
	return nil
}

func (f *Fake) ListListings(_ context.Context, filter ListingListFilter) (pagination.Page[Listing], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()
	out := f.collectListingsLocked(func(l Listing) bool {
		if filter.Search == "" {
			return true
		}
		needle := strings.ToLower(filter.Search)
		hay := strings.ToLower(l.Name + " " + l.MenderReleaseName)
		return strings.Contains(hay, needle)
	})
	return paginate(out, pr.PageSize), nil
}

func (f *Fake) ListListingsForEndUser(ctx context.Context, ownerID uuid.UUID, filter ListingListFilter) (pagination.Page[Listing], error) {
	f.mu.Lock()
	owned := f.owned
	memberOrgs := f.memberOrgs
	f.mu.Unlock()
	types := map[string]struct{}{}
	for _, t := range owned(ctx, ownerID) {
		types[t] = struct{}{}
	}
	memberSet := map[uuid.UUID]struct{}{}
	for _, oid := range memberOrgs(ctx, ownerID) {
		memberSet[oid] = struct{}{}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	pr := filter.PageRequest.Normalized()

	visibleChannels := f.visibleChannelsForUserLocked(ownerID, memberSet)
	reachable := map[uuid.UUID]struct{}{}
	for _, m := range f.channelListings {
		if _, ok := visibleChannels[m.ChannelID]; ok {
			reachable[m.ListingID] = struct{}{}
		}
	}

	out := f.collectListingsLocked(func(l Listing) bool {
		if _, ok := reachable[l.ID]; !ok {
			return false
		}
		if len(types) == 0 {
			return false
		}
		for _, dt := range l.DeviceTypes {
			if _, ok := types[dt]; ok {
				return true
			}
		}
		return false
	})
	return paginate(out, pr.PageSize), nil
}

func (f *Fake) IsListingVisibleToUser(ctx context.Context, listingID, userID uuid.UUID) (bool, error) {
	f.mu.Lock()
	memberOrgs := f.memberOrgs
	f.mu.Unlock()
	memberSet := map[uuid.UUID]struct{}{}
	for _, oid := range memberOrgs(ctx, userID) {
		memberSet[oid] = struct{}{}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	subscribed := f.visibleChannelsForUserLocked(userID, memberSet)
	for _, m := range f.channelListings {
		if m.ListingID != listingID {
			continue
		}
		if _, ok := subscribed[m.ChannelID]; ok {
			return true, nil
		}
	}
	return false, nil
}

// visibleChannelsForUserLocked computes the set of visible
// channel IDs the user can see — direct subscriptions UNION
// org-subscription via membership. Caller holds f.mu.
func (f *Fake) visibleChannelsForUserLocked(userID uuid.UUID, memberOrgs map[uuid.UUID]struct{}) map[uuid.UUID]struct{} {
	out := map[uuid.UUID]struct{}{}
	for _, s := range f.subscribers {
		if s.UserID != userID {
			continue
		}
		if c, ok := f.channels[s.ChannelID]; ok && c.Visible {
			out[c.ID] = struct{}{}
		}
	}
	for _, os := range f.orgSubs {
		if _, ok := memberOrgs[os.OrganizationID]; !ok {
			continue
		}
		if c, ok := f.channels[os.ChannelID]; ok && c.Visible {
			out[c.ID] = struct{}{}
		}
	}
	return out
}

// --- Channels ---------------------------------------------------------------

func (f *Fake) GetChannel(_ context.Context, id uuid.UUID) (Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.channels[id]
	if !ok {
		return Channel{}, ErrNotFound
	}
	return c, nil
}

func (f *Fake) CreateChannel(_ context.Context, c Channel) (Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.channels {
		if existing.Name == c.Name {
			return Channel{}, ErrAlreadyExists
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
	f.channels[c.ID] = c
	return c, nil
}

func (f *Fake) UpdateChannel(_ context.Context, c Channel) (Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	existing, ok := f.channels[c.ID]
	if !ok {
		return Channel{}, ErrNotFound
	}
	for _, other := range f.channels {
		if other.ID != c.ID && other.Name == c.Name {
			return Channel{}, ErrAlreadyExists
		}
	}
	c.CreatedAt = existing.CreatedAt
	c.UpdatedAt = time.Now().UTC()
	f.channels[c.ID] = c
	return c, nil
}

func (f *Fake) DeleteChannel(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.channels[id]; !ok {
		return ErrNotFound
	}
	delete(f.channels, id)
	f.channelListings = filterChannelListings(f.channelListings, func(m ChannelListing) bool {
		return m.ChannelID != id
	})
	f.subscribers = filterSubscriptions(f.subscribers, func(s Subscription) bool {
		return s.ChannelID != id
	})
	return nil
}

func (f *Fake) ListChannels(_ context.Context, filter ChannelListFilter) ([]Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Channel, 0, len(f.channels))
	needle := strings.ToLower(filter.Search)
	for _, c := range f.channels {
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

// --- Channel ↔ Listing -----------------------------------------------------

func (f *Fake) AttachListing(_ context.Context, channelID, listingID uuid.UUID, addedBy *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.channels[channelID]; !ok {
		return ErrNotFound
	}
	if _, ok := f.listings[listingID]; !ok {
		return ErrNotFound
	}
	for _, m := range f.channelListings {
		if m.ChannelID == channelID && m.ListingID == listingID {
			return nil // idempotent
		}
	}
	f.channelListings = append(f.channelListings, ChannelListing{
		ChannelID: channelID,
		ListingID: listingID,
		AddedAt:   time.Now().UTC(),
		AddedBy:   addedBy,
	})
	return nil
}

func (f *Fake) DetachListing(_ context.Context, channelID, listingID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.channelListings)
	f.channelListings = filterChannelListings(f.channelListings, func(m ChannelListing) bool {
		return !(m.ChannelID == channelID && m.ListingID == listingID)
	})
	if len(f.channelListings) == before {
		return ErrNotAttached
	}
	return nil
}

func (f *Fake) ListChannelListings(_ context.Context, channelID uuid.UUID) ([]Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Listing, 0)
	for _, m := range f.channelListings {
		if m.ChannelID != channelID {
			continue
		}
		if l, ok := f.listings[m.ListingID]; ok {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *Fake) ListChannelsForListing(_ context.Context, listingID uuid.UUID) ([]Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Channel, 0)
	for _, m := range f.channelListings {
		if m.ListingID != listingID {
			continue
		}
		if c, ok := f.channels[m.ChannelID]; ok {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// --- Subscriptions ----------------------------------------------------------

func (f *Fake) AddSubscriber(_ context.Context, channelID, userID uuid.UUID, subscribedBy *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.channels[channelID]; !ok {
		return ErrNotFound
	}
	for _, s := range f.subscribers {
		if s.ChannelID == channelID && s.UserID == userID {
			return nil
		}
	}
	f.subscribers = append(f.subscribers, Subscription{
		ChannelID:    channelID,
		UserID:       userID,
		SubscribedAt: time.Now().UTC(),
		SubscribedBy: subscribedBy,
	})
	return nil
}

func (f *Fake) RemoveSubscriber(_ context.Context, channelID, userID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.subscribers)
	f.subscribers = filterSubscriptions(f.subscribers, func(s Subscription) bool {
		return !(s.ChannelID == channelID && s.UserID == userID)
	})
	if len(f.subscribers) == before {
		return ErrNotSubscribed
	}
	return nil
}

func (f *Fake) AddOrgSubscriber(_ context.Context, channelID, orgID uuid.UUID, subscribedBy *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.channels[channelID]; !ok {
		return ErrNotFound
	}
	for _, s := range f.orgSubs {
		if s.ChannelID == channelID && s.OrganizationID == orgID {
			return nil // idempotent, mirrors Postgres ON CONFLICT
		}
	}
	f.orgSubs = append(f.orgSubs, OrgSubscription{
		ChannelID:      channelID,
		OrganizationID: orgID,
		SubscribedAt:   time.Now().UTC(),
		SubscribedBy:   subscribedBy,
	})
	return nil
}

func (f *Fake) RemoveOrgSubscriber(_ context.Context, channelID, orgID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.orgSubs)
	out := f.orgSubs[:0]
	for _, s := range f.orgSubs {
		if s.ChannelID == channelID && s.OrganizationID == orgID {
			continue
		}
		out = append(out, s)
	}
	f.orgSubs = out
	if len(f.orgSubs) == before {
		return ErrOrgNotSubscribed
	}
	return nil
}

func (f *Fake) ListOrgSubscribers(_ context.Context, channelID uuid.UUID) ([]OrgSubscriber, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]OrgSubscriber, 0)
	for _, s := range f.orgSubs {
		if s.ChannelID != channelID {
			continue
		}
		o, ok := f.orgs[s.OrganizationID]
		if !ok {
			o = OrgSubscriber{OrganizationID: s.OrganizationID}
		}
		o.SubscribedAt = s.SubscribedAt
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *Fake) ListSubscribers(_ context.Context, channelID uuid.UUID) ([]Subscriber, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Subscriber, 0)
	for _, s := range f.subscribers {
		if s.ChannelID != channelID {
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

func (f *Fake) ListChannelsForUser(_ context.Context, userID uuid.UUID) ([]Channel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Channel, 0)
	for _, s := range f.subscribers {
		if s.UserID != userID {
			continue
		}
		if c, ok := f.channels[s.ChannelID]; ok {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *Fake) ListChannelsForEndUser(ctx context.Context, userID uuid.UUID) ([]Channel, error) {
	f.mu.Lock()
	memberOrgs := f.memberOrgs
	f.mu.Unlock()
	memberSet := map[uuid.UUID]struct{}{}
	for _, oid := range memberOrgs(ctx, userID) {
		memberSet[oid] = struct{}{}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	visible := f.visibleChannelsForUserLocked(userID, memberSet)
	out := make([]Channel, 0, len(visible))
	for id := range visible {
		if c, ok := f.channels[id]; ok {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID.String() < out[j].ID.String()
	})
	return out, nil
}

func (f *Fake) ListChannelListingsForEndUser(ctx context.Context, userID, channelID uuid.UUID) ([]Listing, error) {
	f.mu.Lock()
	owned := f.owned
	f.mu.Unlock()
	types := map[string]struct{}{}
	for _, t := range owned(ctx, userID) {
		types[t] = struct{}{}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if len(types) == 0 {
		return []Listing{}, nil
	}
	out := make([]Listing, 0)
	for _, m := range f.channelListings {
		if m.ChannelID != channelID {
			continue
		}
		l, ok := f.listings[m.ListingID]
		if !ok {
			continue
		}
		matches := false
		for _, dt := range l.DeviceTypes {
			if _, ok := types[dt]; ok {
				matches = true
				break
			}
		}
		if !matches {
			continue
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	return out, nil
}

// --- helpers ----------------------------------------------------------------

func (f *Fake) collectListingsLocked(pred func(Listing) bool) []Listing {
	out := make([]Listing, 0, len(f.listings))
	for _, l := range f.listings {
		if pred(l) {
			out = append(out, l)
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

func paginate(rows []Listing, pageSize int) pagination.Page[Listing] {
	if len(rows) > pageSize {
		rows = rows[:pageSize]
	}
	total := len(rows)
	return pagination.Page[Listing]{Items: rows, Total: &total}
}

func filterChannelListings(in []ChannelListing, keep func(ChannelListing) bool) []ChannelListing {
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
