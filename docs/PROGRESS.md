# Mender Control — Progress and Operations

**Last updated:** 2026-05-14 (slices 1–8.1 + 11 + 12 + 12.5 + 14
shipped, plus the slice-12.5 device-claim rework, the 2026-05-14
image-uploads slice, and the 2026-05-14 role-scoped dashboards —
org admins and regular users now land on a fleet-shaped overview
with status / device-type counts and drill-down filters. See
"Slice 14.5 — uploaded images + entity avatars (2026-05-14)" and
"Slice 14.6 — role-scoped dashboards (2026-05-14)" below.).
**Authoritative design source:** `docs/planning/00`–`09`. Read those before
any new slice. This file is operational state and resume notes; the
planning set is the source of truth for what gets built.

---

## TL;DR — where we are

Slice 1 (auth + users + sessions), slice 2 (audit log), slice 3 (crypto
+ system_config + Mender HTTP client + bootstrap probe + PAT persist +
system config read/write), slice 4.1–4.2 (device cache + Mender
device-list + `SyncDevices` function), slice 4.3 (River queue + real
worker binary + recurring `device_sync` job), slice 4.5 (React SPA
admin shell + `internal/spa` static serving + `07-ux-flows` admin
section + `09-conventions` §14 frontend conventions), slice 4.4 (Mender
webhook receiver + `device_event` worker + secret rotation endpoint and
UI), slice 5 (`ownerships` table + `internal/domain/ownership` package
+ `POST/DELETE /ownerships` admin endpoints + `GET /me/devices`
end-user endpoint + `has_owner` filter on admin device list), and
slice 5.5 (`EndUserShell` + `MyDevicesPage` + role-aware routing +
"View as end user" admin affordance), and **slice 6 (`catalog_entries`
table + admin CRUD + `/me/catalog` end-user endpoint + admin Catalog
SPA page + end-user Releases SPA page)** are done, all GPG-signed,
all CI-green.

The customer admin can, **in a browser at `http://<host>:8080`**:
1. Sign in, see "Mender Control" app shell, sign out.
2. List users, search/filter by role, create new users.
3. Browse the audit log with action / severity / from / to filters.
4. Configure branding and operational tunables on `/system`.
5. Bootstrap the Mender Server connection on `/system/mender` (probe
   then persist the PAT; both states surface in the UI).
6. Browse the device cache populated by the worker; assign / change /
   revoke the active owner of any device.
7. Click "View as end user" to render the end-user shell against the
   admin's own session (the data is empty for admins; the affordance
   is for previewing the layout).

An **end user** can, in the same browser, sign in and:
1. Land on `/me/devices` showing devices assigned to them.
2. Sign out.

Admin-only routes (`/devices`, `/users`, `/audit`, `/system`,
`/system/mender`) redirect end users to `/me/devices` rather than
rendering an admin page that 403s every API call.

> **Revised on 2026-05-13:** `/me/devices` is now strictly
> owner-only — the slice-11 "see your org's unowned pool" view
> was removed in slice 12.5. Claiming an unowned device is a
> by-key act (the user enters the device's short claim key), not
> a pick-from-list. See the slice 12.5 section near the end of
> this doc.

The same flows still work via curl against `/api/v1/*` — the API
contract is unchanged. `bin/api` serves the SPA at `/` and any
unmatched non-API path; `/assets/*` carries the immutable cache
header; missing assets 404 (no SPA-shell fallback for asset URLs to
avoid masking stale-bundle issues).

Slice 7 (Deployments) shipped on 2026-05-01: admin and end-user
both have a Deploy button on every published catalog entry, the
deployment list / detail pages live under `/deployments` and
`/me/deployments`, and the worker creates each chunk against
Mender Server, polls per-chunk status with the §6.2 adaptive
interval, and rolls per-chunk stats up to the parent. Abort fans
out per-chunk through a background job.

Slice 7.5 (Mender releases cache + browse page + strict catalog
validation) and slice 8 (catalogs as named collections of
releases) shipped on 2026-05-01; slice 8.1 (vocabulary rename to
Channel + Listing, app-store metaphor) followed on 2026-05-02.
The flat slice-6 "catalog entries" model is now Listings (per-
Mender-release wrappers with display metadata) and Channels
(named admin-curated collections). End users see only listings
reachable through a channel they're explicitly subscribed to.

**Slice 9 (PAT rotation) is deferred.** The dev/testing instance
is on a freshly minted PAT with ~340 days to expiry; rotation is
academic until the deployment goes to a real customer or close to
the 1-year boundary. Resume from the "Resuming work" section at
the bottom of this doc when needed — the design notes are still
valid, just not on the critical path.

Active items now: smaller polish + the Helm chart (slice 10).

> **Revised on 2026-05-13:** Slice 12.5 landed as a sequence of
> related commits between 8dd1cb6 and e7b0b3d — by-key claim
> flow, owner-only `/me/devices`, nullable
> `devices.organization_id`, claim-accept auto-place, and the
> pending-claims panel + Copy-to-clipboard LAN-HTTP fix.
> See "Slice 12.5 — …" later in this doc for the full per-commit
> walkthrough and the planning revision notes that ride with it.

### Org DAG + capability RBAC overhaul (2026-07-24, branch `feat/org-dag-rbac`)

A large, breaking overhaul of the user/organization model, kept on a
feature branch. Turns the flat slice-11 org layer into a directed
acyclic graph with capability-based RBAC, an invitation flow, and a
capability-driven SPA. Thirteen GPG-signed commits, each green (Go
unit + integration + lint; frontend typecheck + vitest + build):

- **A** schema + migration (`org_edges`, `org_closure`, `capabilities`,
  `roles`, `role_capabilities`, `role_assignments`; `audit_events`
  gains `organization_id`; seeds catalog + owner/admin/operator/viewer
  defaults; backfills `organization_members` → assignments).
- **B** `internal/domain/authz` domain + Postgres store: closure-aware
  capability resolution, cycle prevention under an advisory lock,
  effective-admin invariant, in-memory Fake.
- **C1–C3** wire authz into the API, add `RequireCapability`, switch
  every org-scoped gate + `org_scope` + inline claim/image checks to
  capabilities, delete `OrgAdminOnly`/`OrgMemberOnly`. Operator trimmed
  to legacy-member powers so migration grants no new access.
- **D1** capability/role/hierarchy/access read endpoints; **D2+D3**
  hierarchy mutations (suborgs, parents, cycle→422) + custom-role CRUD.
- **E** invitation flow (`organization_invitations`; create/list/revoke,
  `/me/invitations`, public token accept) + retired Default-Org
  auto-join.
- **F** SPA: `effective_access`/`can()` auth context, custom-role
  editor, invitations UI + public accept page, react-flow/elkjs
  hierarchy graph, the membership `role_id` migration (member list
  + `/me/organizations` + aggregations now read `role_assignments`),
  and a header org switcher that narrows the Devices list to one org.

**Locked product decisions:** full DAG (multi-parent) from day one;
roles cascade down / resources roll up; hybrid RBAC (immutable platform
defaults + org custom roles); single Mender tenant (multi-tenancy still
deferred); minimal SMTP-free invites; member→Operator preserves
behaviour; audit gains an org dimension; service accounts reserved but
not built.

**Cleanup:**
1. *(done, `eac24a4`)* The membership→authz projection was removed from
   the Postgres org repo (`AddMember`/`UpdateMemberRole`/`RemoveMember`
   no longer write `role_assignments`; `CreateOrganization` keeps the
   closure seed). Still carried forward: the org repo's now-dead
   membership *methods* and the test-harness bridge
   (`organization.Fake` `SetOnMemberChange`/`SetOnOrgCreate`) remain
   until `organization_members` is dropped in a later migration —
   removing them now would churn ~50 test setup sites for no
   production benefit while the table is kept for rollback.
2. *(done, `eac24a4`)* `authz.Unassign` and `RemoveEdge` now use the
   same `newlyMissingAdmin` before/after diff as `SetMemberRole`/
   `RemoveOrgMember`, so they reject only changes that *newly* strand
   an org.
3. *(done)* A global org switcher landed in the admin-shell header: a
   dropdown of the caller's accessible orgs (all orgs for platform
   admins) that narrows the Devices list via `organization_id`
   (persisted per browser; backend intersects the requested org with
   the caller's scope and 403s an out-of-scope request). Other list
   pages can opt in via `useCurrentOrg()`.

### Demo-readiness polish (2026-05-05)

Two grumpy-review passes against the demo path landed a stack of
fixes ahead of stakeholder review. Highlights — see `git log
--oneline` between `58a47ba` (slice-14 doc) and the current HEAD
for the full set:

- **Security**: login no longer enumerates accounts via 401 vs 403
  + bcrypt timing; production refuses cookie_secure=false; production
  refuses plaintext Mender Server URLs; impersonation audit
  attribution stamps the impersonator (real human) as actor and
  surfaces effective_user_id in metadata; cookie-clear path mirrors
  the configured Domain attribute; existence-disclosure tightened
  on listings + claims for non-admins; GET /branding falls back to
  defaults on sysconfig error.
- **Decorative system_config fields wired**: session_duration_seconds
  consulted on every login via a TTL override callback;
  poll_base_interval_seconds drives the deployment poll cadence on
  every tick; daily audit_prune worker job honours
  audit_retention_days.
- **Demo-flow blockers**: README + .env.example refreshed (env names
  + slice status); PAT persist enqueues an immediate device_sync;
  POST /system/mender/sync-devices manual trigger; "Sync now" button
  on Devices page; expandable audit rows reveal metadata; webhook
  bootstrap shows last-delivery confirmation; Overview surfaces a
  PAT-verified freshness pill.
- **SPA polish**: ConfirmDialog replaces 13 native window.confirm()
  sites; Inbox Accept gains the missing confirmation; remember-me
  checkbox; debounced search; per-route page titles; humanised PAT
  state copy; admin_organization_ids in login response (no flicker);
  end-user "All releases" demoted to a deep-link only; impersonation
  banner reads "...as a regular user".

### Polish log (post-slice-8.1)

A grumpy-review pass on 2026-05-02 surfaced two real bugs that
manual click-through had missed; the repair commits sit on `main`
on top of slice 8.1:

- `e5e3fc0` — response-shape contract test (Go reflection over DTOs
  vs `frontend/src/lib/api/types.ts`). Sibling to the URL-drift
  contract test. Caught real drift on `SystemConfig` (missing
  `updated_at` / `updated_by` on the TS side, plus `SystemConfigActor`).
- `2b36d19` — extracted `StatePanel` (loading/error/empty) and
  `Table` (`Th`/`Td`) into `lib/ui/`; migrated 17 pages. Behavioural
  no-op, –35 lines net.
- `d0dd710` — fix end-user `/me/listings` route. The "Releases"
  sidebar nav pointed at `/me/listings` but the Route was registered
  under `path="channel"` (a slice-8.1 rename leftover); end users
  bounced through the catch-all back to `/me/devices` and never
  reached `MyListingsPage`.
- `7b10b09` — fix audit `subject_type` for `channel.*` events. No
  `SubjectChannel` constant existed, so `recordChannelEvent`
  hardcoded `SubjectListing` for every event it emitted, including
  channel.create/update/delete/listing.attach/listing.detach/
  subscriber.add/subscriber.remove. New events stamp the right
  type; pre-fix audit rows are not rewritten (append-only).
- `6bdd3c1` — finished the slice-8.1 vocabulary cleanup that
  hadn't propagated to UI strings ("Channel releases" → "Listings",
  "New channel release" → "New listing", etc.). Replaced
  `window.location.href` with `useNavigate()` in ChannelsPage's
  Manage button.
- `d1039a9` — pinned both fixes with tests:
  `TestChannelAuditSubjectTypes` (Go) drives every channel/listing
  handler and asserts the subject type pair on the resulting audit
  events; `routing.test.ts` (Vitest) regex-parses `App.tsx`,
  `AppShell.tsx`, and `EndUserShell.tsx` and asserts every NavLink
  target resolves to a registered Route. Both verified to fail
  when the corresponding fix is reverted. The Vitest test plugs the
  exact gap left by the Go URL-contract test, which only checks
  frontend↔backend paths, not SPA-internal routing.

End-user "Channels" view shipped on 2026-05-03 in the post-rebrand
polish round: `/me/channels` groups subscribed channels with their
device-type-compatible listings, and the end-user nav promotes it
to "Releases" while the flat per-listing view (`/me/listings`)
stays one click away as "All releases". Closes the slice-8.1
grumpy-review finding #7.

The same round closed up `07-ux-flows.md`'s §7.5 (audit) which had
shipped earlier as part of slice 12 but stayed labelled "deferred"
in the doc. §7.2-§7.5 are now all marked live in-place with dated
revision notes.

Slice 14 (artifact download for manual standalone install,
2026-05-05) added a "Download" button next to "Deploy" on every
listing surface. Click → signed-URL fetch via the new
`MenderArtifactClient` interface → browser opens the URL and the
`.mender` file downloads from Mender's artifact storage. End
users only see the button for listings reachable through their
subscription chain and matching their owned device types; admins
see it for every listing. New audit action
`listing.artifact_download`. Documented as the second
deliberate exception to the "only worker talks to Mender" rule
in `02-architecture.md` §2.2.

### Slice 11 — organizations as a user/device scope (2026-05-02)

A user-driven extension that revisits the `01-overview.md` §5
"no multi-tenancy" non-goal in a deliberate, documented way (see
the inline `> **Revised on 2026-05-02:**` note in §5). Slice 11
adds a logical-multi-tenancy layer **inside** one MC instance —
the deployment is still single-tenant against one upstream Mender
Server tenant; "organizations" group users + devices below that.

Decisions resolved with the user before implementation:

1. **Devices belong to an org; user assignment is optional.**
2. **Roles live in a (user, organization, role) membership table**;
   the global `users.role` shrinks to `{platform_admin, regular}`.
3. **Channels stay global** — slice 11 deliberately doesn't scope
   the catalog by organization. Org admins curate fleets, not
   listings, in this iteration.

Commits on top of `b8b332c`:

- `9021371` — schema migration + `internal/domain/organization`
  package + global role rename. Single migration adds
  `organizations`, `organization_members`, `devices.organization_id`
  with a column-level DEFAULT that pins worker-synced devices to
  the auto-created Default Organization. The Postgres role enum
  rename and a "Default Organization" bootstrap row ride along.
- `2939fa2` — Postgres `OrganizationRepository` via sqlc; ≥1-admin
  invariant enforced in a transaction; `ErrNotEmpty` on delete when
  devices still reference the org. Integration tests cover CRUD,
  duplicate-name, the FK-on-delete guard, the last-admin invariant
  on both `RemoveMember` and `UpdateMemberRole`, and the duplicate-
  member 23505 path.
- `8e186ed` — `AdminOnly → PlatformAdminOnly` rename plus new
  `OrgAdminOnly` and `OrgMemberOnly` middleware that resolve the
  caller's membership for the URL-bound org id. `audit.SubjectOrganization`
  added to the model.
- `5fb85db` — `/api/v1/organizations` REST surface + `/me/organizations`
  + per-org members subroutes. `recordOrganizationEvent` emits the
  new `organization.create / update / delete /
  organization.member.add / remove / role_change` actions, all
  stamped `subject_type="organization"`.
- `eaca607` — opens `/devices` and `/devices/{id}` to org admins
  with org scoping (regular users still get 403). Adds the
  cross-org guard on `/ownerships` (target user must share an org
  with the device, else 422) and a platform-admin-only `PATCH
  /devices/{id}/organization` that moves a device between orgs and
  atomically unassigns any active ownership held by a user no
  longer in the destination org.
- `b8b332c` — SPA pages + queries: `OrganizationsPage` (list +
  create + delete with the 422 surfaced cleanly),
  `OrganizationDetailPage` (rename + members table with role
  picker + last-admin error), `lib/queries/organizations.ts`,
  `lib/api/types.ts` extensions, and `admin_organization_ids` on
  `/auth/me` so the SPA can gate the admin shell on org-admin
  status without an extra round-trip.
- `624a886` — role-aware route gates and sidebar:
  `RequireAdminLike` replaces the platform-admin-only gate;
  `lib/auth/routes.ts` gains `AccessRole`, `isOrgAdmin`,
  `isAdminLike`, and an updated `isAccessible`/`roleHome` that
  bounces an org admin onto `/devices`. `AppShell` splits sections
  into platform-admin and org-admin variants; the org-admin one is
  fleet-only.

Frontend test count moved 33 → 41; Go suite gained the org repo
unit tests, the org handler tests (platform-admin happy path,
org-admin scoped to own org, last-admin 422), the device-scoping
tests, and the cross-org ownership-guard test.

What's intentionally **not** in slice 11:

- **Org-scoped audit log.** `/api/v1/audit` stays platform-admin-
  only. Filtering audit by org membership requires every event to
  carry an org context, which only some events naturally have.
- **Channel/listing-to-org.** User picked the "channels stay
  global" option; revisit if real customer use surfaces the gap.
- **Webhook / inventory-tag → org auto-routing.** Devices land in
  the Default Organization on first sync; an admin moves them
  manually via `PATCH /devices/{id}/organization`.
- **Org-admin demotion / impersonation across orgs.** Out of
  scope; the platform admin owns those flows.

### Slice 12 — device claim workflow + admin Inbox (2026-05-02)

> **Revised on 2026-05-13:** The list-pick UX described in this
> section is gone — slice 12.5 replaced it with a by-key flow
> and removed the device-id-based POST/DELETE claim endpoints.
> Per-commit detail of the reworked surface lives under "Slice
> 12.5 — by-key claim + nullable device org" near the end of
> this doc; everything below stays as the historical record of
> the original slice-12 shape.

The follow-on to slice 11. Slice 11 made unowned org devices
*visible* to members; slice 12 makes them *claimable*. A regular
member clicks Claim on an unassigned device, an org admin sees
the request in the new admin Inbox and clicks Accept or Reject.
Accepting writes the ownership row in the same transaction.

Decisions resolved with the user:

1. **Many pending claims per device.** Several members can claim
   simultaneously; admin picks one. The other pending rows are
   auto-rejected with `reason=sibling_accepted` in the same
   transaction.
2. **No self-accept.** An org admin who wants a device for
   themselves uses the existing `POST /api/v1/ownerships` direct
   path. Self-accept on the claim flow is rejected at 422 to
   keep the two-person check meaningful.
3. **Generic admin "Inbox".** Slice 12 ships `/inbox` and a
   sidebar badge. Today the only entry type is `device_claim`;
   the typed `InboxItem` envelope leaves room for future types
   (PAT expiring, deployment failed) without a redesign.

Commits:

- `9feebc6` — `device_claims` schema (with the partial-unique
  pending index that admits re-claim after rejection),
  `internal/domain/claim` package, in-memory Fake honouring the
  invariants. Domain unit tests cover pending-uniqueness,
  re-claim-after-cancel, AutoRejectAllForDevice, and the
  Resolve-only-from-pending guard.
- `f440924` — Postgres `ClaimRepository` via sqlc. Repo holds a
  `gen.DBTX` so a tx-bound clone is just `NewClaimRepositoryOn(tx)`.
  Integration tests pin the partial-unique invariant at the
  SQL level, the FK cascade on org delete, and the cascade
  auto-reject query touching every pending row.
- `4db10a8` — claim CRUD endpoints (`POST /devices/{id}/claim`,
  `DELETE /devices/{id}/claim`, `GET /me/claims`,
  `GET /devices/{id}/claims`) plus DTO additions and the
  `recordClaim` audit helper. Platform admins are 422'd off
  the create path; non-members get 404 (existence not
  disclosed); already-owned devices 422.
- `f943651` — accept/reject handlers with the cross-repo
  transaction. New `ClaimAcceptTxRunner` interface with two
  implementations (no-tx for tests, real pgx tx for production)
  lets the accept handler stitch claim resolve + ownership
  write + sibling auto-reject into a single Postgres
  transaction. `OwnershipRepository` rebuilt to take a
  `gen.DBTX` so tx-bound clones work.
- `df3b289` — cascade auto-rejects on the three pre-existing
  flows: direct ownership assign, device move between orgs,
  member removal from an org. Each emits per-row
  `claim.auto_reject` audit events with `reason` metadata.
- `2739284` — `GET /me/inbox` + `?summary=true`. Platform admins
  see all orgs' pending claims; org admins see their orgs'
  only; regular members see an empty inbox.
- `80639db` — SPA types, query hooks (`useCreateClaim`,
  `useCancelMyClaim`, `useAcceptClaim`, `useRejectClaim`,
  `useMyClaims`, `useListClaimsForDevice`, `useInbox`,
  `useInboxSummary`), and the `/inbox` page rendering pending
  claims with Accept/Reject affordances. `App.tsx` and
  `lib/auth/routes.ts` open the route to platform admins and
  org admins.
- `09a2b69` — claim affordances on the device pages plus the
  sidebar Inbox badge. `MyDevicesPage` rows gain a Claim button
  on unassigned devices and a "claim pending" pill + Cancel for
  rows the caller already claimed. `MyDeviceDetailPage` gains a
  ClaimBanner that switches between pending / rejected /
  unowned-no-claim states. `DeviceDetailPage` (admin) adds a
  PendingClaimsCard with per-row Accept/Reject. AppShell
  sidebar gains an Inbox entry with a numeric badge polled
  every 30s via `useInboxSummary`.

Audit emission summary (all stamped `subject_type=device` so
queries by device id stay simple, claim id rides in metadata):

| Action | Actor | Triggered by |
|---|---|---|
| `claim.create` | claimant | end-user click |
| `claim.cancel` | claimant | end-user click |
| `claim.accept` | accepter | admin click |
| `claim.reject` | accepter | admin click |
| `claim.auto_reject` | system / cascade trigger | direct assign / device move / member removal / sibling accepted |

What's intentionally **not** in slice 12:

- **Email or push notifications.** v1 surfaces pending claims via
  the Inbox badge polling only.
- **Auto-expire of stale pending claims** (TTL-based cleanup).
  Manual cancel remains the only escape.
- **A truly generic notification framework.** The Inbox ships
  with one entry type today; the typed `InboxItem` shape leaves
  room for future entry types (PAT expiring, deployment failed,
  etc.) but those land as their own slices.
- **Per-org claims tab** on `OrganizationDetailPage`. The Inbox
  already aggregates across an admin's orgs; per-org filtering
  is a small follow-up if real use needs it.
- **End-user `/me/claims` history page.** Active claims show in
  the device list and the per-device banner; a full history view
  follows if real use surfaces the need.
- **Bulk accept/reject** in the Inbox. One-at-a-time only.

### Slice 14.6 — role-scoped dashboards (2026-05-14)

Org admins and regular users get a dashboard landing page that
shows a top-level picture of the collection of devices they
manage, with drill-down into the existing list views.

Before: the post-login redirect sent org admins to `/devices` (the
admin list) and regular users to `/me/devices` (their own
ownership list). Both surfaces are useful but they're flat tables
— there was no at-a-glance answer to "how many of my devices are
accepted?" without scrolling and counting.

After: org admins land on `/dashboard`, regular users on
`/me/dashboard`. Platform admins keep `/overview` (unchanged).

User-locked decisions (asked before implementation):

- **Scope** = devices + claims + deployments. The dashboards
  surface device-by-status + (for org admins) device-by-type +
  pending-claims badge + the actor's last-5 deployments.
- **Routing** = new routes, switch the landings. `/devices` and
  `/me/devices` stay reachable from the sidebar as drill-down
  targets. Easy to revert by flipping `roleHome()` back.
- **Drill-down** = URL-based filters. The two device lists keep
  their `status` and `device_type` filter values in `?status=…&
  device_type=…`, so a card link like `/devices?status=accepted`
  arrives pre-filtered and the browser back button restores the
  dashboard with one click.

The "recent deployments" card is scoped to deployments the actor
*initiated*. "Deployments to my org's devices" would need a GIN
index on `target_device_ids` and a per-load JSONB containment
scan; not worth the cost for a card that just shows the last 5.
The label "Your recent deployments" makes the scope explicit.

Endpoints:

| Method | Path | Notes |
|---|---|---|
| `GET` | `/api/v1/org-overview` | any auth; data scoped to caller's admin orgs. `admin_org_count = 0` is the "no admin scope" signal. |
| `GET` | `/api/v1/me/overview` | any auth; data scoped to caller's actively-owned devices. |

Both return `{ devices: {by-status counts}, pending_claims_count,
recent_deployments: DeploymentItem[], generated_at }`; the org
variant adds `device_types: {device_type, count}[]` and
`admin_org_count`. The `recent_deployments` shape reuses
`DeploymentItem` from the existing deployments DTO.

Empty-state handling:

- Org admin endpoint: regular user with no admin memberships gets
  a 200 with all-zero counts and `admin_org_count = 0`. The SPA
  reads that signal and renders an "ask a platform admin to grant
  you admin role on an organization" card instead of zero-filled
  metric tiles (which would look like real data with bad values).
- `/me/overview` endpoint: new user with no owned devices and no
  claims gets 200 with zeros; the cards render with "you haven't
  started a deployment yet" copy.

New repo methods (`internal/domain/overview.Repository`):

- `SnapshotForOrgs(ctx, orgIDs) (OrgSnapshot, error)` — device
  counts by status + top-N device-type breakdown across the orgs
  in the set. Empty slice short-circuits to all-zeros without a
  DB round-trip.
- `SnapshotForOwner(ctx, userID) (OwnerSnapshot, error)` — device
  counts by status scoped via the `ownerships` partial-unique
  index.

Frontend additions:

- `frontend/src/lib/ui/useUrlFilter.ts` — generic hook binding a
  single URL search-param to a useState-shaped getter/setter. Both
  list pages now use it for `status` + `device_type`.
- `DashboardPage` and `MyDashboardPage` — reuse the existing
  Overview Card / BigNumber / StatGrid pattern. Each stat row
  links into `/devices?status=…` or `/me/devices?status=…`.
- `roleHome()` updated; `ADMIN_PREFIXES` + `ORG_ADMIN_PREFIXES`
  gained `/dashboard`; `AppShell` (org-admin nav) and
  `EndUserShell` gained Dashboard entries above Devices.

Commits, in order:

| sha | what |
|---|---|
| `19fa377` | overview repo: `SnapshotForOrgs` + `SnapshotForOwner` with sqlc queries + postgres tests |
| `a86df65` | api: `/api/v1/me/overview` + `/api/v1/org-overview` handlers + 7 integration tests |
| `eab1920` | refactor: URL-backed status + device_type filters on the two device lists |
| `78e7a8c` | spa: `DashboardPage` + `MyDashboardPage` + query hooks + TS types |
| `4a3fa00` | spa: route wiring, sidebar entries, `roleHome()` update + tests |

What's intentionally **not** in this slice:

- **Per-org dashboard**. Org admins of multiple orgs see an
  aggregate across all their admin orgs. A per-org view would
  belong under `/organizations/{id}/dashboard` and is a separate
  product question.
- **Deployments-targeting-my-devices view.** Recent-deployments
  filters by `initiated_by`; "deployments hitting any device in
  my org" needs a GIN index on `target_device_ids` and a more
  expensive query.
- **Time-series charts**. The cards are point-in-time aggregates.
  Trend lines (devices added per day, deployment success rate
  over time) are v2 — a separate `outbox_events` /
  audit-aggregator concern.
- **Customizable card layout**. Cards are positionally fixed.

### Slice 14.5 — uploaded images + entity avatars (2026-05-14)

Adds a single image-storage primitive plus per-entity avatar slots
so the branding logo no longer has to be an external URL and so
every Organization / Device / Channel / Listing can carry a small
visual mark in the UI.

Architecture choices (user-locked before implementation, see
`(internal planning notes)`):

- **Postgres `bytea`** stores the bytes. No filesystem volume, no
  S3 dependency — bin/api stays self-contained, matching the
  precedent for encrypted secrets (`mender_pat_secret`,
  `system_config.mender_webhook_secret`).
- **Server-side downscale + re-encode to PNG**. Inputs accepted
  are PNG / JPEG / GIF / WebP; output mime is always `image/png`
  so the storage row's MIME column can be a tight CHECK. Pipeline
  is in `internal/imageio` and uses `golang.org/x/image/draw`
  (Catmull-Rom) for the resize. Max edge is 1024 px for the
  branding logo, 512 px for entity avatars.
- **Content-addressed reads.** `GET /api/v1/images/{id}` is
  public (so the LoginPage can render the brand logo pre-auth),
  returns `Cache-Control: public, max-age=31536000, immutable`
  with `ETag` = the image id, and honours `If-None-Match` → 304.
  `Upsert` dedups by sha256.

Permission matrix (server, authoritative):

| Resource | platform_admin | org admin (of subject's org) | active owner | other |
|---|---|---|---|---|
| Branding logo | PUT/DEL | — | — | — |
| Organization image | PUT/DEL | PUT/DEL | — | — |
| Device image | PUT/DEL | PUT/DEL | PUT/DEL | — |
| Channel image | PUT/DEL | — | — | — |
| Listing image | PUT/DEL | — | — | — |
| `GET /api/v1/images/{id}` | public — no auth |

The device-image gate is the OR-of-conditions case that doesn't
fit any single middleware; the handler does the check inline,
mirroring the claim-accept pattern at
`internal/api/claim_handlers.go:442-452`. Unauthorised callers
collapse to 404 (not 403) so device existence is not leaked.

Schema (migration `20260514120000_image_uploads`):

- New table `uploaded_image (id, mime, bytes, size_bytes, width,
  height, sha256 UNIQUE, created_at, created_by → users.id ON
  DELETE SET NULL)`. Mime is locked to `image/png` by CHECK.
- Nullable `image_id UUID` on `organizations`, `devices`,
  `channels`, `listings` with `REFERENCES uploaded_image(id) ON
  DELETE SET NULL` — image rows outlive their referrers; orphan
  GC is a v2 concern.
- `system_config` is unchanged. The branding upload writes
  `/api/v1/images/<id>` into the existing `branding_logo_url`
  column, so the external-CDN-URL path stays intact for installs
  that prefer it.

New audit actions (all `severity=info`; metadata carries
`image_id`, `mime`, `size_bytes`, `width`, `height`, `sha256` on
the *_set events and `previous_image_id` or `previous_logo_url`
on *_clear):

| Action | Subject |
|---|---|
| `branding.logo_set` / `branding.logo_clear` | `SubjectSystem` ("system") |
| `organization.image_set` / `organization.image_clear` | `SubjectOrganization` |
| `device.image_set` / `device.image_clear` | `SubjectDevice` |
| `channel.image_set` / `channel.image_clear` | `SubjectChannel` |
| `listing.image_set` / `listing.image_clear` | `SubjectListing` |

API surface (all PUT bodies are `multipart/form-data` with field
`file`; CSRF-protected like every other state-changing endpoint):

- `GET /api/v1/images/{id}` (public)
- `PUT|DELETE /api/v1/system/branding-logo` (platform admin)
- `PUT|DELETE /api/v1/organizations/{id}/image` (OrgAdminOnly)
- `PUT|DELETE /api/v1/devices/{id}/image` (inline gate)
- `PUT|DELETE /api/v1/channels/{id}/image` (platform admin)
- `PUT|DELETE /api/v1/listings/{id}/image` (platform admin)

Upload error mapping (set by `acceptImageUpload`):

- `413 Payload Too Large` — body > 2 MiB.
- `415 Unsupported Media Type` — MIME sniff rejects (non-image
  payload).
- `422 Unprocessable Entity` — decode failure after MIME sniff
  passed.
- `400 Bad Request` — multipart body without a `file` part.

Frontend surface:

- `frontend/src/lib/ui/ImageUploader.tsx` — reusable controlled
  picker (thumbnail + Choose/Replace/Remove + inline error). Used
  by SystemConfigPage (logo) and every detail page
  (Organization, Device, Channel, Listing — admin variant — and
  MyDeviceDetailPage for the owner-side device flow).
- `EntityThumb` (sibling export from the same file) renders a
  24×24 thumbnail with a neutral placeholder; consumed by the
  four list pages so the entity name has a visual anchor.
- DTOs gained `image_url: string | null`
  (`/api/v1/images/<id>` or `null`); same on the TS types in
  `frontend/src/lib/api/types.ts`. `BrandingResponse.logo_url`
  was already there.

DTO + TS contract: the existing `TestResponseShapesMatchTypeScript`
in `internal/api/response_contract_test.go` covers the four
extended types — DeviceListItem / Listing / Channel / Organization
— and the slice was sequenced so it stayed green every commit.

Commits, in order:

| sha | what |
|---|---|
| `272b06d` | migration: `uploaded_image` table + nullable `image_id` FK on org/device/channel/listing |
| `1687275` | `internal/imageio.Process` — decode/resize/re-encode pipeline with PNG/JPEG/GIF/WebP input, 2 MiB cap, max-edge resize, PNG output, sha256 over output |
| `8fadeed` | `ImageRepository` (Upsert+Get+GetMeta + per-entity setters), `internal/domain/image` package, audit action constants; entity SELECTs extended to carry `image_id` end-to-end |
| `cfd6e52` | API handlers + routes + integration tests for every permission boundary plus the 413/415/422/400 error paths |
| `8f46c03` | `image_url` plumbed onto OrganizationResponse / DeviceItem / ListingResponse / ChannelResponse; TS types caught up |
| `fc107a6` | `apiUpload` + `ImageUploader` + SystemConfigPage wires the brand-logo upload; the external-URL field remains as an escape hatch |
| `9116d8c` | uploader mounted on every entity detail surface; `EntityThumb` renders thumbnails on each list page; per-entity query keys invalidated on change |
| `68d5d9e` | postgres-backed regression tests for `Upsert` dedup and SET → entity-read → CLEAR round-trips on all four entities |

What's intentionally **not** in this slice:

- **Orphan-image GC.** A row whose only referrers all cleared
  their `image_id` (or were deleted) stays in `uploaded_image`.
  Dedup by sha256 keeps the cost bounded, and a background
  reaper is straightforward to add when it matters.
- **WebP / AVIF output.** Pure-Go WebP encoders are sparse and
  AVIF needs CGO; PNG covers the avatar/logo use case fine.
  Photographic uploads will round-trip larger than they came in,
  which is acceptable for v1 because branding marks and entity
  avatars are not photographic in practice.
- **Client-side cropping.** Server downscales to a max-edge
  bounding box, preserving aspect; the caller picks an
  appropriately-cropped source if they want a square avatar.
- **Per-user profile avatars.** The slice covers entities the
  user-facing model already enumerates (orgs, devices, channels,
  listings) plus the brand logo. Personal avatars are out of
  scope and would belong on `users.image_id`.

### Slice 12.5 — by-key claim + nullable device org (2026-05-13)

A focused product rework on top of slices 11 + 12 that addresses
two related observations:

1. The slice-12 "browse the org's unowned pool and click Claim"
   UX leaked every org peer's devices to every member — a real
   information-disclosure problem the moment more than one
   customer team shares an MC tenant.
2. `devices.organization_id` was `NOT NULL DEFAULT 'default-org'`,
   so every device was always "in some org" and the Default
   Organization row was a fake catch-all rather than a real
   bucket. The two assignment axes (user-ownership and
   org-placement) were inconsistent: one had a clean nil state,
   the other faked it with a sentinel.

The reworked model:

- Every device has a short `claim_key` (8 hex chars). The
  initial value is derived from the device UUID; admins can
  rotate it. Treat the key as a possession credential: the
  manufacturer prints/displays it, the end user types it in to
  claim ownership.
- `/me/devices` is strictly devices the caller actively owns.
  Submitted claims show up in a dedicated "Pending claims"
  panel above the device table; the user cancels from there.
- `devices.organization_id` is nullable. Worker syncs land
  devices as `NULL` ("uncategorized"). An admin places a device
  via `PATCH /devices/{id}/organization {"organization_id": …}`
  (including `null` to clear placement). The claim-accept path
  auto-places uncategorized devices into the claim's target org
  inside the same transaction as the ownership write.
- Multi-org claimants must declare `organization_id` in the
  by-key request body; single-org claimants get auto-selection;
  zero-org claimants get a 422.

Commits, in order:

| sha | what |
|---|---|
| `8dd1cb6` | migration: `devices.claim_key` column with UUID-derived backfill + unique index |
| `b428d38` | backend: by-key + key-regenerate handlers, audit action `claim.key_regenerate`, admin-only `claim_key` field on responses |
| `87f51dd` | SPA: `ClaimByKeyDialog` replaces inline-Claim buttons; admin `ClaimKeyCard` with Copy + Regenerate |
| `fe75d18` | tests: 7 integration tests covering by-key success/refusal paths + regenerate |
| `4906357` | remove `POST/DELETE /api/v1/devices/{id}/claim`; cancel moves to `DELETE /api/v1/me/claims/{id}` |
| `ce6eeb1` | `/me/devices` becomes strictly owner-only; `ListMine` drops `memberOrgIDs`; `ClaimBanner` removed from `MyDeviceDetailPage` |
| `e572d11` | `PendingClaimsCard` on `/me/devices` so submitted claims are visible/cancellable |
| `3531817` | clipboard helper with `document.execCommand("copy")` fallback for LAN-HTTP origins (claim key, initial password, webhook secret all benefit) |
| `f40a322` | migration: drop `NOT NULL` + `DEFAULT` on `devices.organization_id` |
| `ddf069a` | backend: nullable org propagation, `SetOrganization` repo method (fixes a latent PATCH-is-a-no-op bug), claim-accept auto-place inside the tx runner, audit action `device.organization_set` |
| `a3e83a9` | SPA: `Uncategorized` pill on admin device list + detail, Move dialog gains "Uncategorize (clear placement)", `ClaimByKeyDialog` gains a conditional org picker |
| `e7b0b3d` | tests: 5 integration tests covering auto-place, multi-org pick, 0-org refusal, PATCH-to-null |

New audit actions (both stamped `subject_type=device`):

| Action | Actor | Severity | Triggered by |
|---|---|---|---|
| `claim.key_regenerate` | org admin or platform admin | warning | admin rotation; metadata carries `previous_key` |
| `device.organization_set` | platform admin OR system | info | admin PATCH (`reason="admin_patch"`) OR claim accept (`reason="claim_accept"`); metadata carries `previous_org_id`, `new_org_id` |

API surface changes:

- New: `POST /api/v1/me/claims/by-key`, `DELETE /api/v1/me/claims/{id}`, `POST /api/v1/devices/{id}/claim-key/regenerate`.
- Removed: `POST /api/v1/devices/{id}/claim`, `DELETE /api/v1/devices/{id}/claim`.
- Modified: `PATCH /api/v1/devices/{id}/organization` accepts `organization_id: null` (and now actually persists — was silently a no-op pre-slice-12.5).
- DTO change: `DeviceItem.claim_key` is populated only on admin-side responses (`/devices`, `/devices/{id}`); `/me/devices` omits it because physical possession of the key is the auth signal for end users. `DeviceItem.organization_id` is now nullable.

What's intentionally **not** in slice 12.5:

- **Per-org claim_key namespace.** Keys are globally unique
  (enforced by `uq_devices_claim_key`); a future multi-tenant
  setup might want per-org collision tolerance, but the v1
  device population is small enough that 32-bit entropy is
  fine.
- **Worker-side regen on 23505 collision.** The migration
  comment mentions it as a future-proofing fallback;
  uncommented for now since the birthday-collision risk on a
  realistic device population is negligible.
- **`/me/claims` history page.** Pending claims are surfaced
  via the new panel; resolved claims live in `/me/audit`.

---

## Quick start: build and run on the LAN

Tested on Linux. Host LAN IP at the time of writing: `192.168.10.100`.
Substitute with `hostname -I | awk '{print $1}'` or whichever interface
you want to expose.

### 0. Prerequisites already on this host

| Tool | Path | Why |
|---|---|---|
| Go 1.26.2 | `~/.local/go`, symlinked into `~/.local/bin/go` | compiler |
| Docker + compose plugin | system | dev Postgres |
| `golangci-lint` v1.64.8 | `~/.local/bin` | lint |
| `gofumpt`, `goimports` | `~/.local/bin` | formatting |
| `sqlc` v1.31.1 | `~/.local/bin` | query code generation |
| `golang-migrate` | `~/.local/bin` | migration CLI |

If any of those go missing, see *Recreating the toolchain* below.

### 1. Bring up Postgres

```sh
cd /home/tyj/builds/mender-control
make dev-up           # starts mc-dev-postgres on 5432
```

### 2. Generate (or restore) the master encryption key

The PAT and the webhook secret are AES-256-GCM-encrypted at rest under
this key. **If the key is lost, encrypted rows become unreadable** — you
have to re-bootstrap. Persist it.

```sh
# First time only:
head -c 32 /dev/urandom | base64 > .master-key
chmod 600 .master-key
echo 'MENDER_CONTROL_MASTER_KEY='"$(cat .master-key)" >> .env.local
```

`.env.local` is gitignored. The same file already holds
`MENDER_TEST_SERVER_URL` and `MENDER_TEST_PAT` for VCR fixture
recording (slice 3.3+).

### 3. Compile the binaries

```sh
make build            # produces bin/api, bin/worker, bin/admin
```

`bin/worker` is a real process as of slice 4.3 — see *Running the
worker* below.

### 4. Apply migrations and create the first customer admin

The `bin/admin` binary applies any pending migrations before doing
anything else, so this also brings the schema up to date.

```sh
set -a; source .env.local; set +a
export MENDER_CONTROL_DATABASE_URL=postgres://mender_control:dev@localhost:5432/mender_control?sslmode=disable
export MENDER_CONTROL_ENV=development

echo 'admin-pw-please-change-me' | bin/admin user create-admin \
    --email josef@example.com \
    --display-name 'Josef' \
    --password-stdin
```

### 5. Start the API on the LAN

```sh
set -a; source .env.local; set +a
export MENDER_CONTROL_DATABASE_URL=postgres://mender_control:dev@localhost:5432/mender_control?sslmode=disable
export MENDER_CONTROL_ENV=development
export MENDER_CONTROL_COOKIE_SECURE=false   # required for HTTP cookie testing
export MENDER_CONTROL_LISTEN_ADDR=0.0.0.0:8080

bin/api
```

Notes:
- `MENDER_CONTROL_LISTEN_ADDR=0.0.0.0:8080` binds to every interface so
  another LAN host can reach it. The compiled-in default is `:8080`,
  which already means "all interfaces", but stating `0.0.0.0` makes it
  explicit and survives bind-config drift.
- `MENDER_CONTROL_COOKIE_SECURE=false` lets cookies travel over plain
  HTTP. **Never set this in production** — the bootstrap will reject it
  if `MENDER_CONTROL_ENV=production` is set without HTTPS termination.
- The host's firewall must allow inbound 8080. On Debian/Ubuntu with
  ufw: `sudo ufw allow from 192.168.10.0/24 to any port 8080`.

### 6. From another LAN machine, exercise the working flows

Replace `192.168.10.100` with the host's actual LAN IP (`hostname -I`
on the API host).

```sh
LAN=192.168.10.100:8080
JAR=/tmp/mc-cookies.jar; rm -f "$JAR"

# Health
curl -fsS http://$LAN/healthz

# Login (admin)
curl -sS -c "$JAR" -X POST http://$LAN/api/v1/auth/login \
    -H 'Content-Type: application/json' \
    -d '{"email":"josef@example.com","password":"admin-pw-please-change-me"}'

# Pull the CSRF cookie value into a header for state-changing calls
CSRF=$(awk '/mc_csrf/ {print $7}' "$JAR" | head -1)

# Who am I
curl -sS -b "$JAR" http://$LAN/api/v1/auth/me

# List users (admin only)
curl -sS -b "$JAR" http://$LAN/api/v1/users

# Test Mender connection (live probe; needs the PAT in your .env.local)
curl -sS -b "$JAR" -X POST http://$LAN/api/v1/system/mender/test \
    -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" \
    -d "{\"server_url\":\"https://hosted.mender.io\",\"pat\":\"$MENDER_TEST_PAT\"}"

# Persist the PAT (encrypted at rest)
curl -sS -b "$JAR" -X PUT http://$LAN/api/v1/system/mender/pat \
    -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" \
    -d "{\"server_url\":\"https://hosted.mender.io\",\"pat\":\"$MENDER_TEST_PAT\"}"

# Read system config (PAT + webhook secret are masked)
curl -sS -b "$JAR" http://$LAN/api/v1/system/config

# Update branding
curl -sS -b "$JAR" -X PATCH http://$LAN/api/v1/system/config \
    -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" \
    -d '{"branding":{"primary_color":"#ff6600","product_name":"My Portal"}}'

# Audit trail of everything you just did
curl -sS -b "$JAR" http://$LAN/api/v1/audit

# Devices cache (populated by the worker on the configured cadence)
curl -sS -b "$JAR" http://$LAN/api/v1/devices

# Logout
curl -sS -b "$JAR" -X POST http://$LAN/api/v1/auth/logout -H "X-CSRF-Token: $CSRF"
```

### 7. Running the worker

In a second terminal, with the same env exported:

```sh
set -a; source .env.local; set +a
export MENDER_CONTROL_DATABASE_URL=postgres://mender_control:dev@localhost:5432/mender_control?sslmode=disable
export MENDER_CONTROL_ENV=development

bin/worker
```

The worker reads `system_config.device_sync_interval_seconds` (default
900s = 15min), schedules a recurring `device_sync` River job, and runs
one immediately on startup. Logs include `device sync complete
devices_fetched=N devices_upserted=N pages=N` per run.

Auth-category errors from Mender (revoked/expired PAT) flip
`mender_pat_state` to `invalid` and stop further sync attempts until
the operator runs `PUT /system/mender/pat` again. The unit tests in
`internal/worker/device_sync_test.go` pin this behaviour.

The worker re-reads `device_sync_interval_seconds` only at startup —
changing the interval via `PATCH /system/config` requires a worker
restart for the new cadence to take effect. Documented limitation;
revisit if it becomes a problem.

---

## What works in detail

| Endpoint | Auth | Notes |
|---|---|---|
| `POST /api/v1/auth/login` | public | wrong pwd → 401, disabled → 403, unknown user → 401, all emit `user.login_failed` audit event |
| `POST /api/v1/auth/logout` | user | idempotent; clears cookies; emits `user.logout` |
| `GET /api/v1/auth/me` | user | returns id/email/display_name/role/last_login_at |
| `GET /api/v1/auth/csrf` | user | refresh the CSRF token without ending the session |
| `GET /api/v1/users` | admin | cursor pagination, role/status/q filters, sort_by/sort_dir |
| `POST /api/v1/users` | admin | requires `initial_password` (welcome-email path is slice 5+); 409 on duplicate; emits `user.create` |
| `GET /api/v1/audit` | admin | filters: from/to/actor_id/action/subject_type/subject_id/severity; 90-day max range |
| `POST /api/v1/system/mender/test` | admin | live probe of Mender URL+PAT; returns reachable+identity+plan+addons; 200 even on probe failure |
| `PUT /api/v1/system/mender/pat` | admin | probes, encrypts, persists; emits `pat.configure`; 422 on probe failure |
| `GET /api/v1/system/config` | admin | masked (no PAT plaintext, no webhook secret) |
| `PATCH /api/v1/system/config` | admin | branding + operational fields; emits `system.config_change` |
| `GET /api/v1/devices` | admin | cached devices; status/device_type/q filters; cursor pagination |
| `GET /api/v1/images/{id}` | public | content-addressed; `Cache-Control: public, max-age=31536000, immutable`; ETag = id; 304 on `If-None-Match` |
| `PUT/DELETE /api/v1/system/branding-logo` | admin | multipart `file`; rewrites `system_config.branding_logo_url`; emits `branding.logo_set`/`branding.logo_clear` |
| `PUT/DELETE /api/v1/organizations/{id}/image` | org admin | OrgAdminOnly; emits `organization.image_set`/`organization.image_clear` |
| `PUT/DELETE /api/v1/devices/{id}/image` | platform admin OR org admin of device's org OR active owner | inline gate; 404 on mismatch |
| `PUT/DELETE /api/v1/channels/{id}/image` | admin | emits `channel.image_set`/`channel.image_clear` |
| `PUT/DELETE /api/v1/listings/{id}/image` | admin | emits `listing.image_set`/`listing.image_clear` |
| `GET /api/v1/org-overview` | user | org-admin dashboard aggregate; `admin_org_count = 0` signals no-scope empty state |
| `GET /api/v1/me/overview` | user | regular-user dashboard; device counts over actively-owned devices |
| `GET /healthz` `/readyz` | public | k8s probes |

**Sessions persist across API restart** — slice 1's acceptance criterion.
This was verified in the slice 1 commit and again at the end of slice 3.

---

## Project status — slices

| Slice | Description | State |
|---|---|---|
| 1 | Repo scaffold, auth, users, sessions, conventions in code | ✅ done |
| 2 | Audit log subsystem; emission from auth + user-create | ✅ done |
| 3.1 | AES-256-GCM crypto helper | ✅ done |
| 3.2 | `system_config` table + repo with encrypted webhook secret | ✅ done |
| 3.3 | Mender HTTP client, error categorization, bootstrap probe, VCR fixtures | ✅ done |
| 3.4a | `POST /system/mender/test` admin probe endpoint | ✅ done |
| 3.4b | `PUT /system/mender/pat` persist + `mender_pat_secret` table | ✅ done |
| 3.4c | `GET / PATCH /system/config` | ✅ done |
| 4.1 | `devices` cache table + domain + Postgres repo + admin list endpoint | ✅ done |
| 4.2 | Mender inventory device-list endpoint + `SyncDevices` function + VCR | ✅ done |
| 4.3 | River queue + worker binary running jobs + `device_sync` recurring job | ✅ done |
| 4.5 | Frontend admin shell + SPA static serving + `07-ux-flows` admin section | ✅ done |
| 4.4 | Webhook receiver (`POST /api/v1/webhooks/mender`) for event-driven sync | ✅ done |
| 5 | Ownership entity + `POST/DELETE /ownerships` + `GET /me/devices` (backend) | ✅ done |
| 5.5 | End-user SPA shell at `/me/devices` + role-aware routing + admin "View as end user" | ✅ done |
| 6 | Catalog (release curation) — backend + admin SPA + end-user Releases page | ✅ done |
| 7 | Deployments — chunking + status polling + abort (backend + admin/end-user UI) | ✅ done |
| 7.5 | Mender releases cache + browse page + catalog picker validation | ✅ done |
| 8 | Channels as named collections of listings (was Catalogs / Releases; renamed in 8.1) | ✅ done |
| 8.1 | Catalog→Channel + CatalogRelease→Listing vocabulary rename across the stack | ✅ done |
| 9 | PAT rotation flow (`mender_pat_pending`, `mender_pat_revoking`) | deferred |
| 10 | Helm chart | future |
| 11 | Organizations as a user/device scope (logical multi-tenancy inside one MC) | ✅ done |
| 12 | Device claim workflow + admin Inbox (notifications + pending actions) | ✅ done (UX reworked in 12.5) |
| 12.5 | By-key claim flow + owner-only `/me/devices` + nullable `devices.organization_id` + claim-accept auto-place | ✅ done |
| 14.5 | Uploaded images: branding logo + per-entity avatars (org/device/channel/listing); Postgres-backed, content-addressed `/api/v1/images/{id}` | ✅ done |
| 14.6 | Role-scoped dashboards: org admins land on `/dashboard`, regular users on `/me/dashboard`; fleet counts by status + by type, pending-claims badge, recent deployments, URL-based drill-down filters | ✅ done |
| org-dag-rbac | Org DAG (multi-parent) + capability RBAC (default + custom roles, per-`(user,org)` assignments) + invitation flow + capability-driven SPA (hierarchy graph, role editor, invitations, `role_id` membership). Breaking; on branch `feat/org-dag-rbac`. See the dated section above. | ✅ done (on branch, not merged) |

> **Revised on 2026-05-01:** Slice 9 (was "SPA frontend") is split. A new
> slice **4.5** delivers the admin-side SPA on top of the already-shipped
> backend (auth, users, audit, system config, Mender bootstrap, devices
> read). The original slice 9 is re-scoped to the end-user shell plus the
> UIs for ownership/catalog/deployments, which depend on slices 5-8.
> Rationale: `01-overview.md` makes the SPA part of v1 product framing,
> not a deferred concern; deferring everything to a single slice 9 was
> a sequencing oversight. See plan
> `(internal planning notes)`.

**Doc revisions** added inline (per `01-overview.md` §6.3):

- `09-conventions.md` §11.1 — Dockerfile bumped to `golang:1.25` (transitive dep `go 1.25.0`).
- `09-conventions.md` §1.1 — handlers fold into `internal/api/` instead of a `handlers/` subpackage.
- `04-domain-model.md` §7.2 — audit action vocabulary gained `user.login` / `user.login_failed` / `user.logout`.
- `04-domain-model.md` §5 (revised 2026-05-01) — split CatalogEntry into Release + Catalog + Membership + Subscription; per-user assignment, per-release metadata, channel field dropped (catalog membership replaces it).
- `04-domain-model.md` §5 (revised 2026-05-02) — slice 8.1 vocabulary rename: Catalog→Channel, Release/CatalogRelease→Listing across schema, code, and API paths. Behavioural no-op.
- `01-overview.md` §3 + §5 (revised 2026-05-13) — claim-by-key flow, end-user "claim a device" replaces list-pick, uncategorized devices are a valid state.
- `04-domain-model.md` §3 (Device) + §15 (Claim) + §7 (audit) + §15 (Organizations invariant) (revised 2026-05-13) — slice 12.5 by-key flow, ClaimKey field, OrganizationID becomes optional, new audit actions, claim cancel moves to `DELETE /me/claims/{id}`.
- `06-database-schema.md` (revised 2026-05-13) — `devices.organization_id` is nullable, new `devices.claim_key` column with unique index, no schema changes to `device_claims`.
- `07-ux-flows.md` §7.1 (revised 2026-05-13) — `/me/devices` is strictly owner-only; pending-claims surfaced via a dedicated panel; claim entrypoint is the by-key dialog.
- `04-domain-model.md` §3 (Device), §5 (Channels and Listings), §14 (Organization) (revised 2026-05-14) — each gained `ImageID *uuid.UUID`; entities surface `image_url` to the SPA.
- `06-database-schema.md` §9 (revised 2026-05-14) — new `uploaded_image` table (bytes + sha256-deduped metadata, mime locked to `image/png`), nullable `image_id` FK on `organizations`, `devices`, `channels`, `listings`.
- `05-api-spec.md` §14a (added 2026-05-14) — public `GET /api/v1/images/{id}` plus per-subject `PUT/DELETE` upload endpoints, multipart body, 2 MiB cap, server-side downscale + PNG re-encode, error-code mapping, audit-action catalog.
- `05-api-spec.md` §14b (added 2026-05-14) — `GET /api/v1/org-overview` and `GET /api/v1/me/overview` aggregator endpoints backing the role-scoped dashboards. Returns device-by-status + (org-admin only) device-by-type + pending-claims count + recent deployments. `admin_org_count` distinguishes "no admin scope" from "admin but empty".

The slice-4.2 commit message also documents a *non-doc* deviation: the
device-sync uses only `/api/management/v1/inventory/devices` instead of
joining devauth + inventory. Reason: v1 devauth `GET /devices` returns
404 on Hosted Mender 7.5.7-2437221786+1, and v2 devauth is
Enterprise-only — using v2 would violate `00-research-findings.md`
§2.2's "design against the non-Enterprise API surface" principle.
Inventory's `identity.status` attribute carries the auth status, which
is enough.

---

## Operational facts to keep around

### Personal access tokens (PATs)

The API and worker authenticate to the upstream Mender Server with a
Personal Access Token. Mint one from the Mender UI (Settings → Personal
access tokens), drop it into `.env.local`, and re-record fixtures if
needed. Revoke tokens you no longer use from the same screen.

### Upstream Mender tenant facts (from the VCR fixtures)

- Plan: `enterprise`
- Add-ons enabled: troubleshoot, configure, monitor
- Server version observed: `7.5.7-2437221786+1`
- v1 devauth `GET /devices` is gone; v2 devauth works but is Enterprise-only

### Files gitignored at the repo root

- `CLAUDE.md` — Claude Code's per-project instructions; not committed per
  the user's global rule about mendersoftware repos.
- `.env.local` — local secrets (PAT, master key, etc.).
- `.env`, `*.local` — for any other dev-time overrides.

### Dev Postgres container

- Image: `postgres:16-alpine`
- Container name: `mc-dev-postgres`
- Port: `5432`
- DB / user / password: `mender_control` / `mender_control` / `dev`
- Volume: `mc-dev-pgdata` — `make dev-down` stops the container and
  preserves the volume (admin user, encrypted PAT, devices, audit log
  all survive). Use `make dev-nuke` to drop the volume too — only
  needed for a fresh-schema run.

### VCR cassettes

Under `internal/mender/recordings/`:

- `probe_success.yaml` — `GET /useradm/users/me`, 200
- `probe_bad_pat.yaml` — `GET /useradm/users/me`, 401
- `inventory_devices.yaml` — `GET /inventory/devices?page=1&per_page=5`, 200

CI replays them deterministically. To refresh after a Mender server
upgrade or schema change, see `internal/mender/recordings/README.md`.

---

## Recreating the toolchain on a new host

If you're moving this repo to a different machine, you'll need:

```sh
# Go 1.26 (or any 1.25+)
mkdir -p ~/.local && cd ~/.local
curl -fL https://go.dev/dl/go1.26.2.linux-amd64.tar.gz | tar -xz
ln -sf ~/.local/go/bin/go    ~/.local/bin/go
ln -sf ~/.local/go/bin/gofmt ~/.local/bin/gofmt

# Dev tools (parallel install)
GOBIN=$HOME/.local/bin go install github.com/golangci/golangci-lint/cmd/golangci-lint@v1.64.8 &
GOBIN=$HOME/.local/bin go install mvdan.cc/gofumpt@latest &
GOBIN=$HOME/.local/bin go install golang.org/x/tools/cmd/goimports@latest &
GOBIN=$HOME/.local/bin go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest &
GOBIN=$HOME/.local/bin go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest &
wait
```

`go.sum` is committed, so `go build ./...` is reproducible from there.

---

## Resuming work — the next slice

### Slice 9 — PAT rotation flow (deferred)

> Marked deferred on 2026-05-02. Rationale: the live instance's PAT
> has ~340 days to expiry; rotation matters when this product goes
> to a customer or approaches the 1-year boundary. Until then the
> implementation effort is better spent on polish that affects
> daily admin/end-user use. The design below is preserved
> unchanged; resume here when ready.



Goal: keep the Mender Server PAT alive without operator
intervention. The product requires Enterprise; an Enterprise PAT
expires after 90 days (`00-research-findings.md` §2.1). v1 needs
to rotate automatically 60–30 days before expiry, recover
gracefully when a plan change revokes the PAT, and expose a
PAT-health surface in the admin UI.

The high-level shape:

1. Migration: `mender_pat_pending` (a freshly-minted, not-yet-active
   PAT) and `mender_pat_revoking` (the previous PAT, kept around
   long enough to revoke on success). Both AES-256-GCM encrypted
   under the master key, same scheme as `mender_pat_secret`.
2. Worker job `mender_pat_rotate` (recurring): when the active PAT
   is within the rotation window, mint a new one via the Mender
   useradm API, persist into `mender_pat_pending`, swap into
   `mender_pat_secret`, then revoke the old one (best-effort) and
   drop it from `mender_pat_revoking`.
3. `system_config.pat_state` widens from the slice-3 set to also
   include `rotating` (a rotation is in flight) and a `rotation_failed`
   sticky state with the underlying error.
4. Admin UI: extend the System config / Mender bootstrap pages to
   show next-rotation timestamp, rotation history, and a "Rotate
   now" button that just enqueues the job out-of-cadence.
5. Recovery: when the active PAT 401s with a Mender-categorised
   `pat_revoked` error (e.g. plan change), the worker flips
   `pat_state` to `invalid` and surfaces a banner on every admin
   page asking the operator to re-bootstrap. End users see no
   change other than stale device data.
6. Tests: cassette-backed unit tests for the rotation client call,
   integration tests for the state machine in
   `internal/store/postgres`, e2e dry-run against Hosted Mender
   under `MENDER_TEST_*`.

After slice 9, only the Helm chart (slice 10) remains. The
originally-numbered slice 9 (full end-user SPA buildout) is
already absorbed into 5.5 + 6 + 7 + 8 — only an end-user
audit-trail page (`GET /me/audit`) and per-device detail-page
polish remain from its scope.

### How to start the next session productively

1. Read this file end-to-end.
2. `git log --oneline | head -20` — confirm where the tree is.
3. `make ci` — Go + frontend lint, typecheck, unit tests, integration.
4. Read `docs/planning/04-domain-model.md` §6 (deployment) and
   `06-database-schema.md` §4.7-§4.8 (deployments and
   mender_deployments) for slice 7. Pay particular attention to
   `03-mender-server-integration.md` §5 (chunking) and §6
   (polling) — the most consequential design decisions in the
   integration layer.
5. Bring the LAN setup up: `make dev-up`, `bin/admin user create-admin`
   (volume preserved by `make dev-down`; use `make dev-nuke` to wipe), `bin/api`, optionally
   `bin/worker`, then load `http://<host>:8080` in a browser.

If the master key in `.env.local` was lost between sessions, the
encrypted PAT row in `mender_pat_secret` becomes unreadable. Recover
by truncating `mender_pat_secret`, generating a new master key, and
re-running `PUT /system/mender/pat` to re-bootstrap.
