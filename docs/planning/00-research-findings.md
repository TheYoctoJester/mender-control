# Research Findings — Mender Server Capabilities (Stage 1)

**Purpose:** Surface anything from current Mender Server documentation that contradicts or sharpens decisions made in the design conversation, before drafting the main document set.

**Sources:** Mender public docs at `docs.mender.io`, the `mender-server` monorepo on GitHub, Mender's blog posts on the v4.0 Service Provider release, and forum posts on the Mender Hub. Findings reflect Mender Server **v4.1** (latest tag, January 2026) and the Hosted Mender API surface.

---

## 1. Things that confirm prior decisions

- **PATs work the way we assumed.** Created via `POST /api/management/v1/useradm/settings/tokens` with a name and expiration; revoked via `DELETE …/tokens/{id}`. They are JWTs and are sent as `Authorization: Bearer …`.
- **The single-PAT-per-deployment model is supported.** The PAT is a long-lived JWT meant for programmatic access to the Management APIs, exactly the use case we have.
- **Static device groups exist in all plans.** Releases, artifacts, deployments, devices, inventory, audit log, users, webhooks all have well-defined Management API surfaces. The shape of `POST /api/management/v1/deployments/deployments` accepts `name`, `artifact_name`, `devices: [deviceID,…]`, and optional `phases: [{batch_size, start_ts}]` — i.e. a flat list of device IDs is the canonical way to target a subset, which is exactly what our subset-selection design needs.
- **Mender Server is mostly Go + MongoDB + NATS, with a TypeScript frontend.** This validates that "Go backend + Postgres + TypeScript SPA" for Mender Control is consistent with Mender's engineering culture and won't surprise their team.
- **Webhooks for device lifecycle and inventory changes exist** (`device-status-changed` in the `deviceauth` scope, `device-inventory-changed` in the `inventory` scope), with HMAC-SHA256 signature in `X-Men-Signature`. Useful for keeping Mender Control's view of device state fresh without polling those.

## 2. Things that contradict or sharpen prior decisions

These each have implications I want to flag explicitly.

### 2.1 PAT lifecycle is more constrained than we assumed

- **Maximum expiration is 1 year.** `expires_in` is in seconds, capped at 31,536,000.
- **PATs are auto-revoked when the owning user's plan or enabled add-ons change.** Any time the customer upgrades/downgrades their Mender plan or toggles an add-on, every PAT minted by that user dies. Mender Control will see 401s from that moment on.
- **PATs are NOT auto-revoked when the owning user is disabled in their IdP.** If the customer uses SSO and offboards the user that minted the PAT, Mender Control keeps working with a token tied to a logically-deleted user. This is an audit and security wart that Mender Control should make visible.
- **PATs cannot be created via the API for users authenticated through GitHub/Google/Microsoft SSO** — only through the Mender UI. So the bootstrap flow for those tenants has a manual step.

**Implication for the design:**
- PAT rotation is a v1 concern, not v1.5. The design must include automated rotation (Mender Control mints a new PAT before the old one expires, swaps it in, then revokes the old) **and** a manual rotation path for cases where the existing PAT has died unexpectedly (plan change, IdP offboarding).
- Mender Control's bootstrap UX must walk the customer admin through the PAT-creation step, with explicit handling for the "your account uses SSO so you must do this in the Mender UI" branch.
- Mender Control should expose PAT health (days to expiry, last-known-valid timestamp) prominently to the customer admin.

### 2.2 RBAC, dynamic groups, Service Provider tenants, and the v2 deployments API are all Enterprise-only

This is a single, important fact that takes several forms:

- **RBAC requires the Mender Enterprise plan.** On non-Enterprise plans there is effectively one role (admin), so any PAT will inherit full admin permissions on the Mender tenant. We cannot scope the PAT to "deployments only" on non-Enterprise.
- **Dynamic device groups (filter-based) require Enterprise.** Non-Enterprise plans only support static groups (explicit list of device IDs).
- **The v2 deployments API is Enterprise-only**, including the more capable filtering on `GET /deployments`. Mender deprecates v1 GET deployments endpoints but the v2 replacements are not available below Enterprise.
- **Service Provider tenant (the two-level hierarchy with parent + child tenants) requires Enterprise.**

**Implication for the design:**
- We must design Mender Control against the **non-Enterprise (lowest common denominator) Mender Server API surface**, otherwise we silently lock customers into Enterprise pricing. v1 should explicitly use only v1 management endpoints and only static-group / explicit-device-list deployment targeting.
- We can note "Enhanced operation on Mender Enterprise" as a v1.5+ optimization (e.g., scoped PAT, dynamic-group-based deployment), but it must not be load-bearing.

### 2.3 Device ownership cannot be modeled via Mender Server groups

This sharpens the data model question we deferred.

- A device can only be in **one** static group at a time. Static groups exist as long as they have at least one device.
- Dynamic groups are Enterprise-only, as above.
- Inventory attributes have three scopes — `system`, `inventory`, `tags` — and the `tags` scope is intended for user-assigned classification. Each device can have up to 100 inventory attributes per update; the server indexes only the first 100 distinct attribute names across the tenant.

So the question "which user owns this device" is **not** representable as Mender Server groups in any plan. Tags are representable, but querying "devices where tag mc_owner_id = X" is only filterable as a dynamic group, which is Enterprise.

**Implication for the design:**
- The device-ownership mapping **must live in Mender Control's own database**, and the join between user identity and device IDs happens entirely inside Mender Control. At deploy time, Mender Control resolves the list of device IDs from its own state and passes them as the explicit `devices: […]` array to `POST /deployments/deployments`.
- We can optionally also write an `mc_owner_id` tag to the device's Mender Server inventory for cross-reference and audit, but this is bonus, not load-bearing.
- This is consistent with the conversation conclusion ("Mender Control owns its own ownership data") but the research confirms there's no shortcut to outsource it to Mender Server.

### 2.4 No deployment-status webhooks — only device lifecycle and inventory

Webhooks fire for device status changes and inventory changes, but **not for deployment progress.** Forum threads from 2022 and 2025 ask for deployment-status webhooks; Mender has not added them.

**Implication for the design:**
- Mender Control's backend needs a **polling worker** for in-flight deployment status from v1. There is no event-driven path to it.
- At our scale ceiling (1M devices, 10K end users), this polling worker is a non-trivial piece of infrastructure. It needs:
  - Adaptive polling intervals (high frequency while a deployment is `inprogress`, low/none for `finished`).
  - Backpressure handling — Mender Server has configurable per-user rate limits on authenticated requests (Redis-backed). One PAT funneling polling for 10K simultaneous deployments will hit them.
  - A queue/work-distribution model (NATS or equivalent) so polling can be spread across worker replicas.
- This polling worker is the single most concerning piece of the Mender Server integration at scale and deserves its own section in the architecture document.

### 2.5 `POST /deployments` does not return the created deployment's ID

A confirmed annoyance, per a Mender Hub forum post and the schema for the v1 endpoint: the response is 200 (or 201) with **no body containing the deployment ID**. The ID is returned in the `Location` response header (standard REST pattern), so it's recoverable, but Claude Code or any AI implementer is likely to assume a JSON body and write code that doesn't read the header.

**Implication for the design:**
- The integration layer's `CreateDeployment` function must explicitly parse the `Location` header to extract the deployment ID, and the API spec section of the document set must call this out as a "gotcha."

### 2.6 Auditlog retention at the Mender Server side is finite

The Mender frontend has UI changes adding "notification about auditlog retention time" — i.e. audit entries are removed after some retention window. The exact window is plan-dependent and not stable enough to design around.

**Implication for the design:**
- We already concluded audit must live in Mender Control. The research confirms this isn't optional: even if we wanted to lean on Mender Server's audit log, we couldn't rely on long-term retention.

### 2.7 PAT management emits email notifications

A recent backend changelog entry: "Send an email on PAT management events" (useradm). This means when Mender Control mints, rotates, or revokes a PAT on behalf of the customer admin, that admin gets an email from Mender. Worth knowing to avoid spooking customers.

**Implication for the design:**
- Bootstrap docs and the customer-admin onboarding UX should state up front that PAT events generate emails to the Mender Server account holder.

### 2.8 The Mender CLI / single-file artifact pipeline has a 256-character limit on release name, type, and `device_types_compatible`

Recent backend change. Affects release-catalog field validation in Mender Control.

**Implication for the design:**
- Mender Control's catalog-entry input validation should mirror this 256-char limit on equivalent fields, so we don't accept catalog entries that will fail on upload.

## 3. Things that surprised me but don't change the design

- **Mender Server's own GUI is React + TypeScript** (frontend folder confirmed in monorepo). Reuse-the-design-system is technically possible at the component level, but you've already decided "fully separate" — fine, just noting that the door isn't fully shut on selective reuse if priorities change.
- **Mender Server uses MongoDB + NATS, not Postgres.** Our domain (users, ownership, catalog metadata) is much more relational than Mender's, so Postgres remains the right choice for Mender Control. Don't reflexively follow Mender's data layer.
- **Hosted Mender is updated continuously**; on-prem releases follow the v4.x cadence (current latest v4.1.0, Jan 2026). API stability is reasonable: Mender commits to backwards-compatible changes within a major version. We can target v4.x for v1.
- **Tenant tokens** are a separate concept from PATs — they identify the tenant to a Mender Client during device authentication and are not relevant to Mender Control's backend at all. Don't conflate the two.

## 4. Open questions that the research didn't fully resolve

These should be flagged in the document set's "Open Questions" section and verified with Mender or by hands-on testing during early implementation:

1. **Whether Mender Server's per-user/per-PAT rate limits will accommodate Mender Control's polling workload at 1M-device scale.** Configurable rate limits exist (`useradm.ratelimits.auth`) but the actual default thresholds on Hosted Mender and the recommendation for high-throughput PAT clients are not in the public docs. Worth a direct conversation with Mender's team before scaling beyond a pilot deployment.
2. **Whether Mender Server has tenant-level limits we haven't seen** — e.g., max in-flight deployments, max releases, max devices per static group. The "static group containing a list of Device IDs" doesn't have a documented size limit, but at the ceiling (1M devices) we may discover one.
3. **`POST /deployments` performance for very large `devices` arrays.** A deployment to all of one customer's 1M devices in a single API call might or might not be supported in practice. We may need to chunk into multiple deployments behind the scenes; that's a v1 design decision worth verifying.
4. **Whether the `device-inventory-changed` webhook fires often enough to be useful as a near-real-time data plane** for keeping Mender Control's local view fresh, or whether we need to combine it with periodic reconciliation polling.
5. **Whether Mender's audit log API exposes enough information** to be a useful data source even in the limited window it retains — i.e., is there value in mirroring it into Mender Control as a backup of our own audit, or do we own audit completely?

## 5. Net impact on the document set

The document set I'll produce next will reflect the following adjustments to what we discussed:

- The integration layer toward Mender Server gets its own document and is treated as a first-class subsystem, not a thin client. It owns: PAT lifecycle, rate-limit handling, polling workers, header-parsing quirks, and graceful handling of plan-change-induced PAT revocation.
- Device ownership is unambiguously stated as Mender-Control-owned data; Mender Server is not authoritative for any user-related concept.
- We design against the non-Enterprise Mender Server API surface. Enterprise enhancements (scoped PAT, dynamic groups, v2 deployments) are noted as future opportunities but never required.
- A polling-and-reconciliation worker is part of the v1 architecture, not deferred.
- The bootstrap UX (PAT creation, SSO branch, rotation, plan-change recovery) is a named workflow with its own UX-flow section.

## 6. Stage gate — please confirm

Before I move on to Stage 2 (top-level overview + architecture + domain model + abstractions), I need you to confirm or push back on:

1. **Designing v1 against the non-Enterprise API surface** (no v2 deployments, no dynamic groups, no RBAC scoping of the PAT). Is that the intended target, or did you have Enterprise in mind?
2. **PAT lifecycle as a v1 concern**, with automated rotation, manual rotation fallback, and a visible PAT-health surface in Mender Control. Acceptable as v1 scope, or defer rotation to v1.5?
3. **The polling worker as a first-class v1 subsystem**, given Mender's lack of deployment-status webhooks. Acceptable as v1 scope?
4. **Treating the integration layer toward Mender Server as a separate document in the set**, rather than folding it into a generic architecture chapter. (I think this is right given AI-implementer orientation, but flagging because it's a structural choice.)

If you have an opinion on the open questions in §4 — particularly whether you have any direct line to Mender's team to verify the scaling questions — that's also useful to know now rather than later.
