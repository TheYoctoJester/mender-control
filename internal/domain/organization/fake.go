//go:build test || integration

package organization

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Fake is an in-memory Repository for unit tests of dependent
// packages. Mirrors the Postgres invariants that matter at the
// domain level: name uniqueness, ≥1 admin per org, FK cascade of
// memberships when an org is deleted, ErrNotEmpty when a device
// is still attached.
type Fake struct {
	mu              sync.Mutex
	orgs            map[uuid.UUID]Organization
	members         map[memberKey]Member
	users           map[uuid.UUID]userRow
	deviceCount func(ctx context.Context, orgID uuid.UUID) int
	// Bridge hooks let a test harness mirror membership/org lifecycle
	// onto the authz Fake (role assignments + closure) without every
	// test being rewritten. Nil unless SetOn* is called.
	onOrgCreate    func(orgID uuid.UUID)
	onMemberChange func(userID, orgID uuid.UUID, role Role, removed bool)
}

// SetOnOrgCreate registers a hook fired after an organization is
// created (including SeedDefault). Test bridge only.
func (f *Fake) SetOnOrgCreate(fn func(orgID uuid.UUID)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onOrgCreate = fn
}

// SetOnMemberChange registers a hook fired after a membership is
// added, updated, or removed. Test bridge only.
func (f *Fake) SetOnMemberChange(fn func(userID, orgID uuid.UUID, role Role, removed bool)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onMemberChange = fn
}

type memberKey struct {
	UserID, OrgID uuid.UUID
}

type userRow struct {
	Email       string
	DisplayName string
	GlobalRole  string
}

func NewFake() *Fake {
	return &Fake{
		orgs:        map[uuid.UUID]Organization{},
		members:     map[memberKey]Member{},
		users:       map[uuid.UUID]userRow{},
		deviceCount: func(_ context.Context, _ uuid.UUID) int { return 0 },
	}
}

// SetUserDirectory wires a (user_id → email/display/role) lookup
// the fake uses to enrich ListMembers output. Mirrors what the
// Postgres repo does via a JOIN on users.
func (f *Fake) SetUserDirectory(users map[uuid.UUID]struct{ Email, DisplayName, GlobalRole string }) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.users = map[uuid.UUID]userRow{}
	for id, u := range users {
		f.users[id] = userRow{Email: u.Email, DisplayName: u.DisplayName, GlobalRole: u.GlobalRole}
	}
}

// SetDeviceCountLookup wires a function that returns how many
// devices currently belong to the named org. The fake needs this
// to honour ErrNotEmpty on Delete; tests that don't care about
// that branch can leave the default (zero) lookup in place.
func (f *Fake) SetDeviceCountLookup(fn func(ctx context.Context, orgID uuid.UUID) int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deviceCount = fn
}

// --- Organizations ---------------------------------------------------------

func (f *Fake) GetOrganization(_ context.Context, id uuid.UUID) (Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orgs[id]
	if !ok {
		return Organization{}, ErrNotFound
	}
	return o, nil
}

func (f *Fake) CreateOrganization(_ context.Context, o Organization) (Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.orgs {
		if strings.EqualFold(existing.Name, o.Name) {
			return Organization{}, ErrAlreadyExists
		}
	}
	if o.ID == uuid.Nil {
		o.ID = uuid.New()
	}
	now := time.Now().UTC()
	if o.CreatedAt.IsZero() {
		o.CreatedAt = now
	}
	if o.UpdatedAt.IsZero() {
		o.UpdatedAt = now
	}
	f.orgs[o.ID] = o
	if f.onOrgCreate != nil {
		f.onOrgCreate(o.ID)
	}
	return o, nil
}

func (f *Fake) UpdateOrganization(_ context.Context, o Organization) (Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	prev, ok := f.orgs[o.ID]
	if !ok {
		return Organization{}, ErrNotFound
	}
	for id, existing := range f.orgs {
		if id == o.ID {
			continue
		}
		if strings.EqualFold(existing.Name, o.Name) {
			return Organization{}, ErrAlreadyExists
		}
	}
	prev.Name = o.Name
	prev.Description = o.Description
	prev.UpdatedAt = time.Now().UTC()
	f.orgs[o.ID] = prev
	return prev, nil
}

func (f *Fake) DeleteOrganization(ctx context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.orgs[id]; !ok {
		return ErrNotFound
	}
	if n := f.deviceCount(ctx, id); n > 0 {
		return ErrNotEmpty
	}
	delete(f.orgs, id)
	for k := range f.members {
		if k.OrgID == id {
			delete(f.members, k)
		}
	}
	return nil
}

func (f *Fake) ListOrganizations(_ context.Context, filter ListFilter) ([]Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Organization, 0, len(f.orgs))
	q := strings.ToLower(strings.TrimSpace(filter.Search))
	for _, o := range f.orgs {
		if q != "" && !strings.Contains(strings.ToLower(o.Name), q) {
			continue
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if filter.PageSize > 0 && len(out) > filter.PageSize {
		out = out[:filter.PageSize]
	}
	return out, nil
}

// --- Membership ------------------------------------------------------------

func (f *Fake) AddMember(_ context.Context, userID, orgID uuid.UUID, role Role) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !role.Valid() {
		return ErrNotFound // domain validation: caller should have caught
	}
	if _, ok := f.orgs[orgID]; !ok {
		return ErrNotFound
	}
	key := memberKey{UserID: userID, OrgID: orgID}
	if _, exists := f.members[key]; exists {
		return ErrAlreadyMember
	}
	f.members[key] = Member{
		UserID:         userID,
		OrganizationID: orgID,
		Role:           role,
		JoinedAt:       time.Now().UTC(),
	}
	if f.onMemberChange != nil {
		f.onMemberChange(userID, orgID, role, false)
	}
	return nil
}

func (f *Fake) RemoveMember(_ context.Context, userID, orgID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := memberKey{UserID: userID, OrgID: orgID}
	m, ok := f.members[key]
	if !ok {
		return ErrNotFound
	}
	if m.Role == RoleAdmin && f.countAdminsLocked(orgID) <= 1 {
		return ErrLastAdmin
	}
	delete(f.members, key)
	if f.onMemberChange != nil {
		f.onMemberChange(userID, orgID, m.Role, true)
	}
	return nil
}

func (f *Fake) UpdateMemberRole(_ context.Context, userID, orgID uuid.UUID, role Role) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !role.Valid() {
		return ErrNotFound
	}
	key := memberKey{UserID: userID, OrgID: orgID}
	m, ok := f.members[key]
	if !ok {
		return ErrNotFound
	}
	if m.Role == role {
		return nil
	}
	if m.Role == RoleAdmin && role == RoleMember && f.countAdminsLocked(orgID) <= 1 {
		return ErrLastAdmin
	}
	m.Role = role
	f.members[key] = m
	if f.onMemberChange != nil {
		f.onMemberChange(userID, orgID, role, false)
	}
	return nil
}

func (f *Fake) ListMembers(_ context.Context, orgID uuid.UUID) ([]MemberDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]MemberDetail, 0)
	for k, m := range f.members {
		if k.OrgID != orgID {
			continue
		}
		ur := f.users[m.UserID]
		out = append(out, MemberDetail{
			Member:      m,
			Email:       ur.Email,
			DisplayName: ur.DisplayName,
			GlobalRole:  ur.GlobalRole,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Email < out[j].Email
	})
	return out, nil
}

func (f *Fake) ListMembershipsForUser(_ context.Context, userID uuid.UUID) ([]Member, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Member, 0)
	for k, m := range f.members {
		if k.UserID == userID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].JoinedAt.After(out[j].JoinedAt)
	})
	return out, nil
}

func (f *Fake) MembershipFor(_ context.Context, userID, orgID uuid.UUID) (Member, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.members[memberKey{UserID: userID, OrgID: orgID}]
	if !ok {
		return Member{}, ErrNotFound
	}
	return m, nil
}

func (f *Fake) CountAdmins(_ context.Context, orgID uuid.UUID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.orgs[orgID]; !ok {
		return 0, ErrNotFound
	}
	return f.countAdminsLocked(orgID), nil
}

func (f *Fake) countAdminsLocked(orgID uuid.UUID) int {
	n := 0
	for k, m := range f.members {
		if k.OrgID == orgID && m.Role == RoleAdmin {
			n++
		}
	}
	return n
}

// SeedDefault primes the fake with the slice-11 default
// organization at the well-known UUID. Tests that need a parent
// org for membership checks can call this in setup.
func (f *Fake) SeedDefault() Organization {
	o, _ := f.CreateOrganization(context.Background(), Organization{
		ID:   DefaultOrganizationID,
		Name: "Default Organization",
	})
	return o
}
