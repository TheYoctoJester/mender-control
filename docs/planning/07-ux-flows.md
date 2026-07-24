# 07. UX flows

This document specifies the user-facing flows of Mender Control. It
captures *what* the user does, not how the screens look — Figma-level
visual design lives outside this set per `01-overview.md` §6.2.

## 0. Status

Slice 4.5 introduced the SPA admin shell against the already-implemented
backend. Only the **customer admin** flows are written below. The
**end-user** flows, ownership management UI, release catalog UI, and
deployment wizard are deferred to a later slice (originally tracked as
slice 9; see `PROGRESS.md` for the current sequence).

When end-user flows are added, they go in §10–§19; system/admin flows
keep §1–§9.

> **Revised on 2026-07-24 (org DAG + RBAC overhaul):** The SPA gained
> organization-management surfaces on the org detail page
> (`/organizations/:id`) and a public invitation-accept page. New flows:
>
> - **Authorization context.** The auth provider holds an
>   `effective_access` capability map (from `/auth/login` and
>   `/auth/me`) and exposes `can(capability, orgID?)` /
>   `orgsWithCapability()`. Shell/route gating and per-control
>   visibility derive from capabilities (admin-of-org is derived as
>   "holds `member:add`"), so inherited (cascaded) rights are honoured.
> - **Hierarchy graph.** A card renders the org with its parents and
>   children as a laid-out graph (react-flow + elkjs, lazy-loaded), with
>   controls to create a sub-org, add a parent (cycle-forming choices
>   excluded), and detach a parent.
> - **Role editor.** Lists platform default roles (read-only) plus the
>   org's custom roles; a dialog authors/edits custom roles by ticking
>   capabilities grouped by resource.
> - **Members.** The members panel assigns any role via a dynamic
>   `role_id` picker (default + custom roles), not a fixed admin/member
>   toggle.
> - **Invitations.** An admin invites by email + role and copies the
>   single-use accept link; the public `/invite/:token` page joins an
>   existing account or creates one with a password.
>
> A global org switcher was scoped but deferred. The flows below predate
> this overhaul; where they describe a flat admin/member membership,
> read it as the capability model above.

---

## 1. Sign in

### 1.1 Goal

Authenticate an existing user against the local user store.

### 1.2 Preconditions

- The user record exists in `users` and `status = 'active'`.
- The user knows their email and password (set by an admin via
  `POST /users` with `initial_password`; welcome-email/reset flows are
  out of v1 scope per `01-overview.md` §5).

### 1.3 Happy path

1. User navigates to any URL on the SPA without a valid session.
2. `RequireAuth` intercepts and redirects to `/login`.
3. User enters email and password, submits.
4. SPA calls `POST /api/v1/auth/login`. On 200, the API sets the
   `mc_session` cookie (HttpOnly, SameSite=Strict, Secure in
   production) and the `mc_csrf` cookie (non-HttpOnly).
5. SPA stores the returned `user` in `AuthContext` and navigates to
   the originally requested path, defaulting to `/devices`.

### 1.4 Errors

| Condition | API status / body | UI behaviour |
|---|---|---|
| Wrong password / unknown user | 401 `unauthenticated` | "Invalid email or password." |
| Account disabled | 403 `forbidden` | "This account is disabled." |
| Validation (bad email format, empty password) | client-side | inline field error |
| Network failure | n/a | "Sign in failed. Check your network connection." |

The server emits a `user.login_failed` audit event on bad credentials
and `user.login` on success, regardless of the SPA's UX.

### 1.5 Sign out

1. User clicks "Sign out" in the app header.
2. SPA calls `POST /api/v1/auth/logout`. The API revokes the session
   row and clears both cookies; the call is idempotent.
3. SPA clears `AuthContext` state and navigates to `/login` even if
   the network call failed.

### 1.6 Session timeout

The session TTL is set in `system_config.session_duration_seconds`
(default 24h). Any 401 from the API after sign-in dispatches the
`mc:unauthorized` event; `AuthProvider` clears state and pages
re-route to `/login`. There is no idle-timer warning in slice 4.5.

---

## 2. Manage users

### 2.1 List

`/users` shows a paged list of every user. Filters: free-text search
(email or display name), role, status. Cursor pagination; default
page size 50.

### 2.2 Create

A "Create user" form on the same page. Fields: email, display name,
role (end_user | customer_admin), initial password (≥12 chars).
Submit → `POST /api/v1/users`.

The admin communicates the initial password to the user out of band.
The welcome-email flow is deferred to a later slice; the initial
password field will be removed from the UI when that lands.

### 2.3 Errors

| Condition | API | UI |
|---|---|---|
| Email already in use | 409 `conflict` | "A user with that email already exists." |
| Role not allowed for caller | 403 | (caller is admin in this UI; should not happen) |
| Validation | 422 | inline field errors |

### 2.4 Out of scope in slice 4.5

- Disable/enable user (PATCH endpoint not implemented yet).
- Reset password (admin-driven password reset is a later slice).
- Delete user (cascading semantics not yet specified).

---

## 3. Audit log

### 3.1 Goal

Let the customer admin investigate authentication events, user
management, and system-config changes.

### 3.2 Filters

- Action contains (substring; the API accepts an exact action; we
  expose it as a free-text input for now).
- Severity (info | warning | error).
- From / To (ISO timestamps; the server caps each query at a 90-day
  span).

### 3.3 Display

Reverse-chronological table: timestamp, severity, actor email
("system" if no actor), action code, subject (`{type} {id-prefix}…`).
Cursor pagination; default page size 100.

### 3.4 Out of scope in slice 4.5

- Click-through into the related entity (user, deployment, etc.) —
  later slices will deep-link.
- CSV / JSON export.
- Saved filter presets.

---

## 4. System configuration

### 4.1 Goal

View and edit branding (primary color, logo URL, product name) and
operational tunables (poll base interval, device sync interval, audit
retention, session duration).

### 4.2 UI

Two-column layout. Left column: a `react-hook-form` form with both
sections side by side; **Save changes** persists via
`PATCH /api/v1/system/config`. Right column: a read-only summary of
the Mender bootstrap state (server URL, PAT state pill, expiry,
last-verified, webhook configured), with a link to the dedicated
Mender bootstrap page for the writable surface.

### 4.3 Constraints

- `device_sync_interval_seconds` is read by the worker only on
  startup. Changing it via this page is persisted but does not take
  effect until `bin/worker` restarts. The page surfaces this in a
  helper line.
- `session_duration_seconds` is read by the API on every login;
  changes apply to subsequent sessions immediately.
- `audit_retention_days` and `poll_base_interval_seconds` are not
  yet acted upon by any worker; setting them is a no-op beyond the
  database row. Deferred to slice 4.4 (webhook receiver) and slice 7
  (deployments).

### 4.4 Validation

Enforced by the form's zod schema and re-checked by the API:

- `branding.primary_color`: 6-digit hex (`#000000`).
- `branding.product_name`: 1–128 chars.
- `branding.logo_url`: empty or a valid URL.
- All operational fields: positive integers.

---

## 5. Mender bootstrap

### 5.1 Goal

Configure or rotate the Mender Server URL + PAT. Two-step: probe
first, then persist only if the probe succeeded.

### 5.2 Flow

1. User navigates to `/system/mender`.
2. The form is pre-populated with the currently configured
   `server_url` (from `GET /system/config`).
3. User pastes a PAT. Clicks **Probe connection**.
4. SPA calls `POST /api/v1/system/mender/test`. The API verifies
   the URL+PAT against `/useradm/users/me` and returns reachability,
   identity, plan, tenant, and add-ons.
5. The probe result panel updates. If reachable, the **Persist PAT**
   button enables.
6. User clicks **Persist PAT**. SPA calls
   `PUT /api/v1/system/mender/pat`; the API encrypts the PAT,
   persists it to `mender_pat_secret`, marks `mender_pat_state` as
   `valid`, and emits a `pat.configure` audit event.
7. The SPA invalidates the system-config query so the read-only
   summary on `/system` refreshes.

### 5.3 Errors

| Step | Condition | UI |
|---|---|---|
| Probe | URL unreachable / 4xx / 5xx | error chip in result panel; **Persist** stays disabled |
| Persist | 422 (probe regressed since the user clicked Probe) | error banner with the API message |
| Persist | network failure | retry-able error banner |

### 5.4 Out of scope in slice 4.5

- PAT rotation flow (slice 8). The current UI replaces the active
  PAT outright on Persist; the ramp-down state machine arrives later.
- Deleting the configured PAT (`Clear` button) — possible via the
  underlying repo but not exposed in the UI yet.

---

## 6. Devices (read-only)

### 6.1 Goal

Browse the device cache. The cache is populated by the worker on the
configured `device_sync_interval_seconds` cadence; the SPA does not
trigger syncs.

### 6.2 UI

A filter row (search, status pill, device type) and a table:
short-id, status pill, device type, installed artifact, last seen.
Cursor pagination with `page_size=50`.

### 6.3 Empty / loading / error states

- **Loading**: spinner-equivalent ("Loading…").
- **Empty (cache-cold)**: a hint that the worker syncs on its
  configured interval and to come back in a moment if the PAT was
  just persisted.
- **Empty (filter)**: "No devices matched."
- **API error**: surface the error message; no retry button — the
  page re-fetches via TanStack Query staleness on focus.

### 6.4 Out of scope in slice 4.5

- Device detail page.
- Status changes (accept / reject / preauthorize) — those require
  Mender Server calls beyond the current `mender.Client` surface.
- Ownership assignment — slice 5.

---

## 7. End-user flows

> **Revised on 2026-05-01:** Slice 5.5 introduced a thin end-user
> shell at `/me/devices`, ahead of the catalog and deployment
> backends. Section 7.1 below documents the live flow; the rest of
> §7 stays deferred until slices 6 and 7 ship the supporting
> endpoints.
>
> **Revised on 2026-05-03:** §7.2-§7.5 are all live now. The
> sub-section descriptions below still say "deferred" inline — left
> as historical record, see the dated revisions inside each section
> for the live state.

The end-user flows the product framing in `01-overview.md` §3 calls
for are:

- §7.1 — View own devices (filtered by ownership). **Live** as of
  slice 5.5.
- §7.2 — See applicable releases per device. **Live** via
  `/me/listings` (slice 6) and `/me/channels` (post-slice-12 polish).
- §7.3 — Initiate a deployment to one or more own devices. **Live**
  via the per-listing Deploy button on `/me/listings` and
  `/me/channels` (slice 7).
- §7.4 — Watch per-device and aggregate deployment progress. **Live**
  at `/me/deployments` and `/me/deployments/:id` (slice 7).
- §7.5 — View own audit trail. **Live** at `/me/audit` ("Activity"
  in the nav; slice 12).

These flows reuse the same auth, CSRF, layout, and TanStack Query
patterns documented in §1 of this document and §14 of
`09-conventions.md`.

### 7.1 View own devices (live in slice 5.5)

> **Revised on 2026-05-13 (slice 12.5):** The visibility rule
> tightened from "owned OR unowned-in-shared-org" (slice 11) to
> strictly owner-only. A user discovers an unowned device by
> holding its `claim_key`, not by browsing a list. Submitted
> claims surface in a dedicated `PendingClaimsCard` above the
> device table (visible only when count > 0), with per-claim
> Cancel. The "Claim a device" entrypoint is a top-of-page
> button that opens `ClaimByKeyDialog`; an org dropdown appears
> in the dialog only when the caller is a member of multiple
> organizations. See `04-domain-model.md` §15 (Claim) for the
> by-key authorization rules and `docs/PROGRESS.md` slice-12.5
> section for the per-commit history.

#### Goal

Let an end user see exactly the devices their customer admin has
assigned to them, with no admin chrome around the view.

#### Routing

- `/me/devices` is the canonical landing path for an end user.
  Login redirects there; manual navigation to any admin path
  (`/devices`, `/users`, `/audit`, `/system`, `/system/mender`)
  redirects to `/me/devices`. There is no 403 page.
- An admin user is also allowed to visit `/me/devices` (the "View
  as end user" affordance from `AppShell`). The shell renders a
  banner explaining that the data shown is the admin's own
  ownership scope, not a tenant-wide view.
- The `RequireRole` route gate in `frontend/src/App.tsx` enforces
  this; the canonical role-to-path mapping lives in
  `frontend/src/lib/auth/routes.ts` (`roleHome`, `isAccessible`).

#### Display

A single read-only table backed by `GET /api/v1/me/devices`:
- Filter row: search (matches name, ID, or attributes), status
  (any / accepted / pending / preauthorized / rejected / no auth),
  device type.
- Columns: short ID, status pill, device type, installed artifact,
  last seen.

Cursor pagination with `page_size=50`. No deep-link, no per-row
actions yet.

#### Empty / loading / error states

- **Loading**: spinner-equivalent ("Loading…").
- **Empty (end user)**: "No devices have been assigned to you yet.
  Contact your admin if you expect to see one here."
- **Empty (admin previewing)**: "An admin account does not own
  devices directly. To preview a real end-user view, sign in as
  that user."
- **API error**: surface the message; no retry button — TanStack
  Query refetches on focus.

#### Live invalidation

When an admin assigns / revokes ownership on the admin Devices
page, the existing mutation hooks in
`frontend/src/lib/queries/ownerships.ts` invalidate the
`["me", "devices"]` query key prefix. `useListMyDevices` uses that
exact prefix, so a parallel end-user session refetches without any
extra plumbing.

#### Out of scope in slice 5.5

- Per-device detail page.
- Status changes (accept / reject / preauthorize) — those are
  Mender Server calls, not Mender Control's, and slice 5.5 is a
  read-only view.
- Deployment / catalog actions (deferred to §7.2 and §7.3 once
  slices 6 and 7 land).

### 7.2 See applicable releases per device (shipped)

> **Revised on 2026-05-03:** Live since slice 6 (`/me/listings` —
> flat list filtered by visibility + device-type overlap) and the
> post-slice-12 polish round (`/me/channels` — same content
> grouped by subscribed channel). The endpoint name landed as
> `GET /api/v1/me/listings` instead of the originally-planned
> `/me/catalog` after the slice-8.1 catalog→channel/listing
> rename.

### 7.3 Initiate a deployment (shipped)

> **Revised on 2026-05-03:** Live since slice 7. End users get a
> per-listing **Deploy** button on `/me/listings` and
> `/me/channels`; the dialog reuses the same DeployDialog the
> admin shell uses, scoped to the user's owned device-type-
> compatible devices.

### 7.4 Watch deployment progress (shipped)

> **Revised on 2026-05-03:** Live since slice 7. End users land on
> `/me/deployments` (their own rollouts) and drill into
> `/me/deployments/:id`. Polling cadence per
> `03-mender-server-integration.md` §6 is owned by the worker;
> the SPA refetches on focus and on TanStack-Query invalidation.

### 7.5 End-user audit trail (shipped)

`GET /api/v1/me/audit` filters the audit feed to the caller's
actor row plus events whose subject is a device they own (the
"someone touched a device that's mine" case — assignments,
deployments). The SPA exposes it at `/me/audit` ("Activity" in
the end-user nav). Implemented as part of the slice-12 inbox
buildout; see `internal/api/audit_handlers.go::handleListMyAudit`.

### 7.6 Download artifact for manual standalone install (shipped 2026-05-05)

> **Revised on 2026-05-05:** New flow. Live for both end-user
> (`/me/listings`, `/me/channels`) and admin (`/listings`,
> `/channels/{id}`) surfaces.

#### Goal

Let an operator grab the actual `.mender` artifact for a listing
and run `mender install <file>` locally — Mender Client
standalone mode. Useful for bench testing, air-gapped lab setups,
and fixing a device the managed-deployment flow can't reach.

#### Flow

1. User clicks the **Download** button next to **Deploy** on any
   listing row (or per-listing inside a channel card). End users
   only see the button for listings reachable through their
   subscription chain *and* compatible with at least one of
   their actively-owned device types.
2. `DownloadDialog` opens. If the listing targets one device
   type, that's auto-picked; otherwise the user picks from the
   device_types intersection of the listing and (for end users)
   their owned device set.
3. SPA hits `GET /api/v1/listings/{id}/artifact?device_type=X`
   (admin) or `/api/v1/me/listings/{id}/artifact?device_type=X`
   (end user). The api resolves the listing's release, asks
   Mender Server for the artifact list, picks the unique match,
   and mints a download URL via
   `GET /deployments/artifacts/{id}/download`.
4. SPA opens the signed URL in a new tab; the file downloads
   directly from Mender's artifact storage (browser ↔ S3-style,
   bypassing MC). The dialog surfaces `expires_at` so the user
   knows when to retry.

#### Architectural note

The api makes the Mender Server calls directly via the
`MenderArtifactClient` interface (constructed on-demand from the
persisted PAT). This is the second deliberate exception to the
"only worker talks to Mender" rule — see
`02-architecture.md` §2.2 for rationale.

#### Audit

A `listing.artifact_download` event is emitted on every
successful URL mint. Subject = listing; metadata carries
`artifact_id`, `artifact_name`, `device_type`,
`mender_release_name`, and the URL's `expires_at`. End users
see their own downloads on `/me/audit`.
