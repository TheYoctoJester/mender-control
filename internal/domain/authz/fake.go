//go:build test || integration

package authz

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Fake is an in-memory authz.Repository for unit tests of dependent
// packages. It mirrors the invariants that matter at the domain
// level: cascade-down capability resolution and roll-up visibility
// over an in-memory DAG, cycle rejection, the custom-role subgraph
// scope guard, and the effective-admin invariant. Reachability is
// computed on demand by BFS over the edge set -- small test graphs
// make a materialised closure unnecessary here.
//
// The catalog and the four platform default roles are seeded to match
// the org_dag_rbac migration so handler tests see production-like
// roles (owner/admin/operator/viewer).
type Fake struct {
	mu       sync.Mutex
	caps     map[string]Capability          // key -> capability
	roles    map[uuid.UUID]*fakeRole         // role id -> role
	assigns  map[assignKey]Assignment        // (user, org, role)
	orgs     map[uuid.UUID]struct{}          // orgs known to the graph
	edges    map[uuid.UUID]map[uuid.UUID]bool // parent -> set(child)
	disabled map[uuid.UUID]bool              // disabled user ids
}

type fakeRole struct {
	meta Role
	caps map[string]struct{} // capability keys
}

type assignKey struct{ User, Org, Role uuid.UUID }

// NewFake builds a Fake pre-seeded with the capability catalog and the
// four default roles.
func NewFake() *Fake {
	f := &Fake{
		caps:     map[string]Capability{},
		roles:    map[uuid.UUID]*fakeRole{},
		assigns:  map[assignKey]Assignment{},
		orgs:     map[uuid.UUID]struct{}{},
		edges:    map[uuid.UUID]map[uuid.UUID]bool{},
		disabled: map[uuid.UUID]bool{},
	}
	for _, c := range seedCatalog {
		f.caps[c.Key] = Capability{ID: uuid.New(), Resource: c.Resource, Action: c.Action, Key: c.Key}
	}
	for _, dr := range seedDefaultRoles {
		caps := map[string]struct{}{}
		for _, k := range dr.capKeys(f) {
			caps[k] = struct{}{}
		}
		f.roles[dr.id] = &fakeRole{
			meta: Role{ID: dr.id, Key: dr.key, Name: dr.name, IsDefault: true, IsAdminGrant: dr.adminGrant, CreatedAt: time.Unix(0, 0).UTC(), UpdatedAt: time.Unix(0, 0).UTC()},
			caps: caps,
		}
	}
	return f
}

// SeedAssignment directly inserts a (user, org, role) assignment,
// bypassing the scope and last-admin guards. Test-bridge helper used
// to mirror legacy organization.Fake memberships onto authz.
func (f *Fake) SeedAssignment(userID, orgID, roleID uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orgs[orgID] = struct{}{}
	f.assigns[assignKey{userID, orgID, roleID}] = Assignment{
		UserID: userID, OrgID: orgID, RoleID: roleID, GrantedAt: time.Unix(0, 0).UTC(),
	}
}

// ClearAssignments removes every assignment for (user, org). Test
// bridge helper.
func (f *Fake) ClearAssignments(userID, orgID uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.assigns {
		if k.User == userID && k.Org == orgID {
			delete(f.assigns, k)
		}
	}
}

// SetUserDisabled marks a user active/disabled for the effective-admin
// count (mirrors users.status). Unknown users default to active.
func (f *Fake) SetUserDisabled(userID uuid.UUID, disabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disabled[userID] = disabled
}

// --- Capability catalog -----------------------------------------------------

func (f *Fake) ListCapabilities(_ context.Context) ([]Capability, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Capability, 0, len(f.caps))
	for _, c := range f.caps {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// --- Roles ------------------------------------------------------------------

func (f *Fake) GetRole(_ context.Context, id uuid.UUID) (Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.getRoleLocked(id)
}

func (f *Fake) getRoleLocked(id uuid.UUID) (Role, error) {
	r, ok := f.roles[id]
	if !ok {
		return Role{}, ErrRoleNotFound
	}
	out := r.meta
	out.Capabilities = nil
	for k := range r.caps {
		if c, ok := f.caps[k]; ok {
			out.Capabilities = append(out.Capabilities, c)
		}
	}
	sort.Slice(out.Capabilities, func(i, j int) bool { return out.Capabilities[i].Key < out.Capabilities[j].Key })
	return out, nil
}

func (f *Fake) ListRoles(_ context.Context, orgID uuid.UUID) ([]Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Role, 0)
	for id, r := range f.roles {
		if r.meta.OrgID == nil || *r.meta.OrgID == orgID {
			role, _ := f.getRoleLocked(id)
			out = append(out, role)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (f *Fake) CreateCustomRole(_ context.Context, orgID uuid.UUID, key, name, description string, capabilityKeys []string) (Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.validateKeysLocked(capabilityKeys); err != nil {
		return Role{}, err
	}
	for _, r := range f.roles {
		if r.meta.OrgID != nil && *r.meta.OrgID == orgID && r.meta.Key == key {
			return Role{}, ErrRoleExists
		}
	}
	id := uuid.New()
	org := orgID
	caps := map[string]struct{}{}
	for _, k := range capabilityKeys {
		caps[k] = struct{}{}
	}
	now := time.Now().UTC()
	f.roles[id] = &fakeRole{
		meta: Role{ID: id, OrgID: &org, Key: key, Name: name, Description: description, CreatedAt: now, UpdatedAt: now},
		caps: caps,
	}
	return f.getRoleLocked(id)
}

func (f *Fake) UpdateCustomRole(_ context.Context, roleID uuid.UUID, name, description string, capabilityKeys []string) (Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.roles[roleID]
	if !ok {
		return Role{}, ErrRoleNotFound
	}
	if r.meta.IsDefault {
		return Role{}, ErrRoleImmutable
	}
	if err := f.validateKeysLocked(capabilityKeys); err != nil {
		return Role{}, err
	}
	r.meta.Name = name
	r.meta.Description = description
	r.meta.UpdatedAt = time.Now().UTC()
	r.caps = map[string]struct{}{}
	for _, k := range capabilityKeys {
		r.caps[k] = struct{}{}
	}
	return f.getRoleLocked(roleID)
}

func (f *Fake) DeleteCustomRole(_ context.Context, roleID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if r.meta.IsDefault {
		return ErrRoleImmutable
	}
	for k := range f.assigns {
		if k.Role == roleID {
			return ErrRoleInUse
		}
	}
	delete(f.roles, roleID)
	return nil
}

// --- Assignments ------------------------------------------------------------

func (f *Fake) Assign(_ context.Context, userID, orgID, roleID uuid.UUID, grantedBy *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if r.meta.OrgID != nil && !f.reachesLocked(*r.meta.OrgID, orgID) {
		return ErrRoleOutOfScope
	}
	f.assigns[assignKey{userID, orgID, roleID}] = Assignment{
		UserID: userID, OrgID: orgID, RoleID: roleID, GrantedAt: time.Now().UTC(), GrantedBy: grantedBy,
	}
	return nil
}

func (f *Fake) Unassign(_ context.Context, userID, orgID, roleID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := assignKey{userID, orgID, roleID}
	a, ok := f.assigns[key]
	if !ok {
		return nil
	}
	r := f.roles[roleID]
	if r == nil || !r.meta.IsAdminGrant {
		delete(f.assigns, key)
		return nil
	}
	before := f.orgsMissingAdminLocked(orgID)
	delete(f.assigns, key)
	if newlyMissingAdmin(before, f.orgsMissingAdminLocked(orgID)) {
		f.assigns[key] = a // restore
		return ErrLastAdmin
	}
	return nil
}

func (f *Fake) SetMemberRole(_ context.Context, userID, orgID, roleID uuid.UUID, grantedBy *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	if r.meta.OrgID != nil && !f.reachesLocked(*r.meta.OrgID, orgID) {
		return ErrRoleOutOfScope
	}
	before := f.orgsMissingAdminLocked(orgID)
	// Snapshot the user's assignments in this org for rollback.
	removed := map[assignKey]Assignment{}
	for k, a := range f.assigns {
		if k.User == userID && k.Org == orgID {
			removed[k] = a
			delete(f.assigns, k)
		}
	}
	newKey := assignKey{userID, orgID, roleID}
	f.assigns[newKey] = Assignment{UserID: userID, OrgID: orgID, RoleID: roleID, GrantedAt: time.Now().UTC(), GrantedBy: grantedBy}
	if newlyMissingAdmin(before, f.orgsMissingAdminLocked(orgID)) {
		delete(f.assigns, newKey)
		for k, a := range removed {
			f.assigns[k] = a
		}
		return ErrLastAdmin
	}
	return nil
}

func (f *Fake) RemoveOrgMember(_ context.Context, userID, orgID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := f.orgsMissingAdminLocked(orgID)
	removed := map[assignKey]Assignment{}
	for k, a := range f.assigns {
		if k.User == userID && k.Org == orgID {
			removed[k] = a
			delete(f.assigns, k)
		}
	}
	if newlyMissingAdmin(before, f.orgsMissingAdminLocked(orgID)) {
		for k, a := range removed {
			f.assigns[k] = a
		}
		return ErrLastAdmin
	}
	return nil
}

// newlyMissingAdmin reports whether a mutation stranded an org that
// previously had an effective admin (an already-adminless org staying
// adminless is not a violation).
func newlyMissingAdmin(before, after []uuid.UUID) bool {
	was := make(map[uuid.UUID]struct{}, len(before))
	for _, id := range before {
		was[id] = struct{}{}
	}
	for _, id := range after {
		if _, ok := was[id]; !ok {
			return true
		}
	}
	return false
}

func (f *Fake) ListAssignmentsForUser(_ context.Context, userID uuid.UUID) ([]Assignment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Assignment, 0)
	for k, a := range f.assigns {
		if k.User == userID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *Fake) ListAssignmentsForOrg(_ context.Context, orgID uuid.UUID) ([]Assignment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Assignment, 0)
	for k, a := range f.assigns {
		if k.Org == orgID {
			out = append(out, a)
		}
	}
	return out, nil
}

// --- Organization DAG -------------------------------------------------------

func (f *Fake) SeedOrgClosure(_ context.Context, orgID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.orgs[orgID] = struct{}{}
	return nil
}

func (f *Fake) AddEdge(_ context.Context, parentID, childID uuid.UUID, _ *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if parentID == childID {
		return ErrWouldCreateCycle
	}
	if f.reachesLocked(childID, parentID) {
		return ErrWouldCreateCycle
	}
	f.orgs[parentID] = struct{}{}
	f.orgs[childID] = struct{}{}
	if f.edges[parentID] == nil {
		f.edges[parentID] = map[uuid.UUID]bool{}
	}
	f.edges[parentID][childID] = true
	return nil
}

func (f *Fake) RemoveEdge(_ context.Context, parentID, childID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.edges[parentID] == nil || !f.edges[parentID][childID] {
		return nil
	}
	before := f.orgsMissingAdminLocked(childID)
	delete(f.edges[parentID], childID)
	if newlyMissingAdmin(before, f.orgsMissingAdminLocked(childID)) {
		f.edges[parentID][childID] = true // restore
		return ErrLastAdmin
	}
	return nil
}

func (f *Fake) Ancestors(_ context.Context, orgID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]uuid.UUID, 0)
	for id := range f.orgs {
		if id != orgID && f.reachesLocked(id, orgID) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (f *Fake) Descendants(_ context.Context, orgID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.descendantsLocked(orgID, false), nil
}

func (f *Fake) IsAncestor(_ context.Context, ancestorID, descendantID uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reachesLocked(ancestorID, descendantID), nil
}

func (f *Fake) ChildEdges(_ context.Context, parentID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]uuid.UUID, 0)
	for c := range f.edges[parentID] {
		out = append(out, c)
	}
	return out, nil
}

func (f *Fake) ParentEdges(_ context.Context, childID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]uuid.UUID, 0)
	for parent, children := range f.edges {
		if children[childID] {
			out = append(out, parent)
		}
	}
	return out, nil
}

// --- Authz primitives -------------------------------------------------------

func (f *Fake) HasCapabilityAt(_ context.Context, userID, orgID uuid.UUID, capabilityKey string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k := range f.assigns {
		if k.User != userID {
			continue
		}
		if !f.reachesLocked(k.Org, orgID) {
			continue
		}
		if r, ok := f.roles[k.Role]; ok {
			if _, has := r.caps[capabilityKey]; has {
				return true, nil
			}
		}
	}
	return false, nil
}

func (f *Fake) VisibleOrgIDs(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	set := map[uuid.UUID]struct{}{}
	for k := range f.assigns {
		if k.User != userID {
			continue
		}
		for _, d := range f.descendantsLocked(k.Org, true) {
			set[d] = struct{}{}
		}
	}
	out := make([]uuid.UUID, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out, nil
}

func (f *Fake) VisibleOrgIDsForCapability(_ context.Context, userID uuid.UUID, capabilityKey string) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	set := map[uuid.UUID]struct{}{}
	for k := range f.assigns {
		if k.User != userID {
			continue
		}
		r, ok := f.roles[k.Role]
		if !ok {
			continue
		}
		if _, has := r.caps[capabilityKey]; !has {
			continue
		}
		for _, d := range f.descendantsLocked(k.Org, true) {
			set[d] = struct{}{}
		}
	}
	out := make([]uuid.UUID, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	return out, nil
}

func (f *Fake) CountEffectiveAdmins(_ context.Context, orgID uuid.UUID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.countEffectiveAdminsLocked(orgID), nil
}

// OrgsStrandedByDisablingUser returns orgs that would have zero
// effective admins if userID were deactivated: descendants-or-self of
// every org where the user holds an admin-grant, for which no OTHER
// active user is an effective admin.
func (f *Fake) OrgsStrandedByDisablingUser(_ context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	targets := map[uuid.UUID]struct{}{}
	for k := range f.assigns {
		if k.User != userID {
			continue
		}
		r, ok := f.roles[k.Role]
		if !ok || !r.meta.IsAdminGrant {
			continue
		}
		for _, d := range f.descendantsLocked(k.Org, true) {
			targets[d] = struct{}{}
		}
	}
	var stranded []uuid.UUID
	for org := range targets {
		if !f.hasOtherEffectiveAdminLocked(org, userID) {
			stranded = append(stranded, org)
		}
	}
	return stranded, nil
}

// hasOtherEffectiveAdminLocked reports whether any active user other
// than exclude is an effective admin of orgID.
func (f *Fake) hasOtherEffectiveAdminLocked(orgID, exclude uuid.UUID) bool {
	for k := range f.assigns {
		if k.User == exclude {
			continue
		}
		r, ok := f.roles[k.Role]
		if !ok || !r.meta.IsAdminGrant || f.disabled[k.User] {
			continue
		}
		if f.reachesLocked(k.Org, orgID) {
			return true
		}
	}
	return false
}

// --- internals --------------------------------------------------------------

func (f *Fake) validateKeysLocked(keys []string) error {
	for _, k := range keys {
		if _, ok := f.caps[k]; !ok {
			return ErrUnknownCapability
		}
	}
	return nil
}

// reachesLocked reports whether a can reach d (a is ancestor-or-self
// of d) by walking edges. Reflexive.
func (f *Fake) reachesLocked(a, d uuid.UUID) bool {
	if a == d {
		return true
	}
	seen := map[uuid.UUID]bool{a: true}
	stack := []uuid.UUID{a}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for c := range f.edges[n] {
			if c == d {
				return true
			}
			if !seen[c] {
				seen[c] = true
				stack = append(stack, c)
			}
		}
	}
	return false
}

// descendantsLocked returns all orgs reachable from root; includeSelf
// controls whether root is included.
func (f *Fake) descendantsLocked(root uuid.UUID, includeSelf bool) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	stack := []uuid.UUID{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for c := range f.edges[n] {
			if !seen[c] {
				seen[c] = true
				stack = append(stack, c)
			}
		}
	}
	out := make([]uuid.UUID, 0, len(seen)+1)
	if includeSelf {
		out = append(out, root)
	}
	for id := range seen {
		out = append(out, id)
	}
	return out
}

func (f *Fake) countEffectiveAdminsLocked(orgID uuid.UUID) int {
	admins := map[uuid.UUID]struct{}{}
	for k := range f.assigns {
		r, ok := f.roles[k.Role]
		if !ok || !r.meta.IsAdminGrant {
			continue
		}
		if f.disabled[k.User] {
			continue
		}
		if f.reachesLocked(k.Org, orgID) {
			admins[k.User] = struct{}{}
		}
	}
	return len(admins)
}

func (f *Fake) orgsMissingAdminLocked(root uuid.UUID) []uuid.UUID {
	var missing []uuid.UUID
	for _, org := range f.descendantsLocked(root, true) {
		if f.countEffectiveAdminsLocked(org) == 0 {
			missing = append(missing, org)
		}
	}
	return missing
}

// --- seed fixtures (kept in sync with the org_dag_rbac migration) -----------

type seedCap struct{ Resource, Action, Key string }

var seedCatalog = []seedCap{
	{"org", "read", CapOrgRead}, {"org", "edit", CapOrgEdit}, {"org", "create-suborg", CapOrgCreateSubOrg},
	{"org", "reparent", CapOrgReparent}, {"org", "delete", CapOrgDelete}, {"org", "view-hierarchy", CapOrgViewHierarchy},
	{"member", "read", CapMemberRead}, {"member", "add", CapMemberAdd}, {"member", "remove", CapMemberRemove},
	{"member", "assign-role", CapMemberAssignRole},
	{"role", "read", CapRoleRead}, {"role", "manage", CapRoleManage},
	{"device", "read", CapDeviceRead}, {"device", "edit", CapDeviceEdit}, {"device", "deploy", CapDeviceDeploy},
	{"device", "reassign-org", CapDeviceReassignOrg}, {"device", "manage-claim-key", CapDeviceManageClaimKey},
	{"group", "read", CapGroupRead}, {"group", "create", CapGroupCreate}, {"group", "edit", CapGroupEdit},
	{"group", "delete", CapGroupDelete}, {"group", "assign-device", CapGroupAssignDevice},
	{"claim", "review", CapClaimReview},
	{"deployment", "read", CapDeploymentRead}, {"deployment", "abort", CapDeploymentAbort},
	{"ownership", "manage", CapOwnershipManage},
	{"audit", "read", CapAuditRead},
}

type seedRole struct {
	id         uuid.UUID
	key, name  string
	adminGrant bool
	// capKeys returns the role's capability keys given the seeded fake
	// (so owner/admin can be expressed as "all"/"all except ...").
	capKeys func(f *Fake) []string
}

var seedDefaultRoles = []seedRole{
	{RoleOwnerID, "owner", "Owner", true, func(f *Fake) []string { return f.allCapKeys() }},
	{RoleAdminID, "admin", "Admin", true, func(f *Fake) []string {
		return f.allCapKeysExcept(CapOrgReparent, CapOrgDelete)
	}},
	{RoleOperatorID, "operator", "Operator", false, func(_ *Fake) []string {
		// Scoped to match the legacy per-org 'member' role: read +
		// deploy + abort. Group mgmt, claim review, claim-key regen and
		// device edits are Admin/Owner only.
		return []string{
			CapOrgRead, CapOrgViewHierarchy, CapMemberRead, CapRoleRead,
			CapDeviceRead, CapDeviceDeploy,
			CapGroupRead, CapDeploymentRead, CapDeploymentAbort,
		}
	}},
	{RoleViewerID, "viewer", "Viewer", false, func(_ *Fake) []string {
		return []string{CapOrgRead, CapOrgViewHierarchy, CapMemberRead, CapRoleRead, CapDeviceRead, CapGroupRead, CapDeploymentRead}
	}},
}

func (f *Fake) allCapKeys() []string {
	out := make([]string, 0, len(seedCatalog))
	for _, c := range seedCatalog {
		out = append(out, c.Key)
	}
	return out
}

func (f *Fake) allCapKeysExcept(except ...string) []string {
	skip := map[string]struct{}{}
	for _, k := range except {
		skip[k] = struct{}{}
	}
	out := make([]string, 0, len(seedCatalog))
	for _, c := range seedCatalog {
		if _, ok := skip[c.Key]; ok {
			continue
		}
		out = append(out, c.Key)
	}
	return out
}
