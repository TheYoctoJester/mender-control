# 01 — Mender Control: Overview

**Status:** Planning. Pre-implementation.
**Target reader:** Claude Code or equivalent AI implementer, with a human reviewer.
**Companion documents:** `00-research-findings.md`, `02-architecture.md`, `03-mender-server-integration.md`, `04-domain-model.md`, `05-api-spec.md`, `06-database-schema.md`, `07-ux-flows.md`, `08-observability.md`, `09-conventions.md`, `10-deferred-and-open-questions.md`.

---

## 1. What Mender Control is

Mender Control is a **separately-deployed web application** that sits between an existing Mender Enterprise tenant and the end users of devices managed by that tenant. It exposes a constrained, white-labelled interface through which device operators (the manufacturer's customers) can manage and update their own devices, without ever being granted access to the Mender Server itself.

Mender Control is **not** a fork or theme of the existing Mender UI. It is a new product that integrates with Mender Server through its public Management API. It has its own backend (Go + PostgreSQL), its own frontend (React + TypeScript SPA), its own data model, its own user/identity system, and its own audit log.

In one sentence: **Mender Control is a self-hosted multi-stakeholder portal that turns the Mender Server's manufacturer-oriented model into a customer-end-user-oriented model, on top of the existing Mender APIs.**

## 2. Why Mender Control exists (the gap)

The Mender Server's model assumes the operator of the server *is* the device fleet manufacturer. Its identity, RBAC, deployment, and inventory abstractions are all built around that assumption. Mender Server has no first-class concept of:

- **A device operator** (an end user who owns and operates one or a small handful of devices).
- **A relationship between a device and a non-administrative user** (i.e. ownership).
- **A connection to the manufacturer's customer database** (CRM, ERP, identity provider, billing system).
- **A curated, end-user-visible subset of releases** (Mender Server exposes all artifacts in the tenant to anyone with read access).

A manufacturer who wants to let their own customers self-service device updates therefore cannot simply add those customers as Mender Server users. Doing so would either (a) expose the customer to all of the manufacturer's other customers' devices and releases, or (b) require an exhausting Enterprise RBAC configuration for every individual customer with no scalable way to maintain it.

Mender Control fills the gap. It owns the device-operator identity, the operator-to-device ownership mapping, and the operator-visible release catalog. It uses Mender Server purely as the device-and-deployment substrate underneath.

## 3. Stakeholders and roles

Three categories of stakeholder interact with Mender Control. Two are users; one is not.

### 3.1 The end user (device operator)

The primary user of Mender Control. Owns somewhere between 1 and 100 devices. Logs into Mender Control through a white-labelled domain branded as the manufacturer's product. Has no awareness that Mender Server exists. In v1, an end user can:

- See the devices they own.
- See per-device status, inventory, last-seen timestamp, and current installed release.
- See a curated list of releases applicable to their devices.
- Initiate a deployment of a chosen release to a chosen subset of their devices (where subset can degenerate to one or all).
- See per-device and aggregate progress for their in-flight and historical deployments.
- See their own audit trail.

Out of v1 scope for end users: rollback, log retrieval, remote terminal/file transfer, multi-tenant access, manually claiming a device, modifying release metadata.

> **Revised on 2026-05-13:** "Manually claiming a device" is now *in* scope as of slice 12.5 — via a by-key flow rather than a list-pick UI. End users submit the short `claim_key` printed on / displayed by the device through `POST /api/v1/me/claims/by-key`; an admin still confirms in the Inbox. The reworked end-user capability set is therefore:
>
> - See the devices they own (strictly — `/me/devices` no longer lists the org's unowned pool as of slice 12.5).
> - Claim a device they physically possess by submitting its key.
> - See their own pending claims (a dedicated panel on `/me/devices`) and cancel them.
> - All the existing release-catalog and deployment flows from slices 6–8 + 14.
>
> Out-of-scope items unchanged: rollback, log retrieval, remote terminal/file transfer, multi-tenant access, modifying release metadata.

### 3.2 The customer admin (manufacturer staff)

A user employed by the manufacturer who operates Mender Control on the manufacturer's behalf. Also a user of Mender Server, where they hold a normal manufacturer-side admin role. In Mender Control, a customer admin can:

- Manage end users (create, disable, assign roles, reset passwords).
- Manage device ownership (assign devices to end users, transfer ownership, unassign).
- Manage the release catalog (curate which Mender Server artifacts are visible to end users, with display name, changelog, and channel).
- See fleet-wide health across all end users.
- See all deployments across all end users.
- See the system audit log.
- Manage Mender Control system configuration (PAT, branding, integration settings).

The customer admin's two contexts (Mender Server admin and Mender Control admin) are independent identities in v1. Federation between them is deferred. The customer admin will maintain two logins.

### 3.3 The Mender Server tenant (not a user)

The Mender Server tenant that Mender Control is configured to talk to. Single tenant per Mender Control deployment. Mender Control's backend communicates with this tenant through a single Personal Access Token, minted under a dedicated, narrowly-scoped service user. See `03-mender-server-integration.md` for full detail.

## 4. Architectural posture (summary)

Detail in `02-architecture.md`. Headline points:

- **Single-tenant per deployment.** Each manufacturer (Mender customer) runs one Mender Control instance against one Mender Enterprise tenant. Mender Control itself is not multi-tenant. We do not commingle multiple manufacturers' data.
- **Deployable artifact.** Distributed by Mender as a container image (or set of images) plus a Helm chart for Kubernetes deployment. Mender does not host Mender Control as SaaS in v1; manufacturers run it themselves.
- **Mender Enterprise required.** Mender Control depends on Enterprise-only Mender Server features: RBAC for the dedicated service user, dynamic groups (optional but recommended), the v2 deployments API. This is a **commercial precondition**, not a soft suggestion. Customers running Mender Control must hold a Mender Enterprise subscription.
- **Tech stack.** Go 1.23+ backend, PostgreSQL 16+ data store, React 18 + TypeScript SPA frontend, packaged as containers, deployed via Helm.
- **Built-in everything in v1, with abstraction interfaces.** Ownership data, release catalog, and end-user identity all live in Mender Control's own PostgreSQL database in v1. Each is exposed to the rest of the system through a well-defined Go interface designed against realistic external systems (Salesforce, OIDC, generic SQL adapter), so v1.5+ pluggable adapters can replace the built-in implementation without the rest of the system noticing.

## 5. What Mender Control is **not** doing in v1

Stated explicitly so that Claude Code does not extrapolate or "improve" the product into territory that requires deliberate decisions Mender has not yet made.

**Out of scope for v1, all of the following:**

- **Federated authentication.** No OIDC, no SAML, no SSO. Built-in user store only.
- **External system adapters.** The CRM, ERP, identity provider, and licensing-system integrations are designed-for but not built. Built-in stores only.
- **Custom domains, custom email senders, custom languages.** White-labelling in v1 is limited to logo and color palette.
- **Internationalization/localization.** UI is English-only in v1. (The data model should not assume English, but UI strings are not externalized in v1.)
- **End-user-initiated rollback.** Customer admins (with direct Mender Server access) can roll back; end users cannot.
- **Device claiming by end users.** Manufacturers manually assign devices to end users via the customer-admin UI in v1.

  > **Revised on 2026-05-13:** Reversed in slice 12.5. End users *can* claim a device they physically possess by entering its short `claim_key` via `POST /api/v1/me/claims/by-key`. An admin still confirms each claim in the Inbox (same two-person check as slice 12), so manual admin assignment via `POST /api/v1/ownerships` remains a valid parallel path. The previous list-pick affordance — slice 12's `POST /api/v1/devices/{id}/claim` — was removed. See `04-domain-model.md` §15 (Claim) for the reworked lifecycle and `docs/PROGRESS.md` slice-12.5 section for the per-commit walkthrough.
- **Logs.** Per-deployment device logs from Mender Server are not surfaced to end users in v1. Customer admins can retrieve them via Mender Server directly.
- **Remote troubleshooting.** No remote terminal, file transfer, or port forward features. These exist in Mender Server (with the Troubleshoot add-on) but are not exposed.
- **Telemetry beyond what Mender Server provides.** Mender Control does not collect or display device metrics that are not already in Mender Server's inventory data.
- **Billing, subscription management, support ticketing.** Out of scope entirely.
- **Multi-tenancy.** Mender Control does not support multiple manufacturers in one deployment. If a manufacturer has multiple Mender tenants (e.g., staging vs. production), they run multiple Mender Control instances.

  > **Revised on 2026-05-02:** Slice 11 introduces an MC-internal *organizations* layer — a (user, organization, role) membership edge plus an `organization_id` on every device. This is logical multi-tenancy *within* one MC instance: it lets a single manufacturer carve their fleet into customer/team groupings and delegate org-admin powers without sharing the platform-wide system_config or PAT. The MC instance is still single-tenant against one upstream Mender Server tenant; orgs are an MC-internal concept only.
  >
  > See `04-domain-model.md` §15 (Organizations) and `06-database-schema.md` §- (organizations + organization_members) for the data shape, and `docs/PROGRESS.md` slice 11 row for the implementation log.
  >
  > **Revised on 2026-05-13 (slice 12.5):** `devices.organization_id` is now nullable. The slice-11 invariant "every device belongs to exactly one organization" is gone — worker syncs land devices as `NULL` ("uncategorized"); admins place them via `PATCH /devices/{id}/organization` (which now accepts `{"organization_id": null}` for the inverse). The Default Organization row stays as a normal org, no longer the catch-all default. Ownership and org-placement are orthogonal axes (a device can be owned regardless of placement). When the by-key claim flow accepts a claim against an uncategorized device, the device is auto-placed into the claim's target organization inside the same transaction as the ownership write.
  >
  > **Revised on 2026-07-24 (org DAG + RBAC overhaul, branch `feat/org-dag-rbac`):** The MC-internal organization layer grew substantially. Organizations now form a **directed acyclic graph** (an org may have multiple parents) rather than a flat set; roles **cascade down** the graph (a role assigned at an org applies to it and every descendant) and resources **roll up** (a parent sees its descendants' devices/resources). The flat two-role membership (`admin`/`member`) is replaced by **capability-based RBAC**: a platform capability catalog, immutable platform default roles (owner/admin/operator/viewer), org-authored custom roles, and per-`(user, org)` role assignments. A **minimal invitation flow** (single-use token link, no SMTP) replaces the retired Default-Org auto-join for onboarding. Still single-tenant against one upstream Mender Server tenant — the DAG + RBAC are entirely MC-internal, and multi-tenancy across Mender tenants remains out of scope. `platform_admin` stays the global break-glass identity outside the capability system. See `04-domain-model.md` §16 (authz) and §17 (invitations), `06-database-schema.md` §9 revision, `05-api-spec.md` §1.4 revision, and the `feat/org-dag-rbac` slice log in `docs/PROGRESS.md`.
  >
  > This also supersedes the "no fine-grained permission system" stance recorded in `05-api-spec.md` §1.4; the "no multi-tenancy across upstream tenants" and "no federated auth" non-goals above are unchanged.
- **Mobile apps.** Web UI only. The SPA should be responsive enough for mobile browser use, but no native applications.
- **Public API.** Mender Control's HTTP API is consumed by Mender Control's own SPA. We do not commit to it as a stable public integration surface in v1.
- **Air-gapped operation.** Mender Control needs network connectivity to its configured Mender Server.

If any item on this list becomes interesting later, that is a deliberate v1.5 / v2 conversation, not a license to slip it into v1.

## 6. Document set conventions

The document set is organized so that each file can be loaded into context independently. Cross-references between files are kept to a minimum, and where they exist they name the file and section explicitly (e.g., "see `04-domain-model.md` §3.2"). Repetition of high-level facts across files is intentional.

### 6.1 What "decision-dense" means in these documents

The document set is written for an AI implementer. That has consequences for the writing style:

- **Names are decisions.** When a document names a Go package, a database table, an HTTP endpoint, or a frontend route, that name is the decision. The implementer should use the named identifier, not invent a synonym.
- **Schemas are decisions.** Where a database table or API request/response shape is given, that is the shape. Field names, types, nullability, and indexes are all part of the decision.
- **Conventions are decisions.** When a convention is stated (e.g., "errors are returned as wrapped `error` values, never as panics"), that is the convention to follow throughout the codebase, even where the document doesn't restate it.
- **Open questions are explicit.** Anything that has *not* been decided is called out as an open question (typically in the document where it would otherwise sit) and is also catalogued in `10-deferred-and-open-questions.md`. The implementer should not silently make decisions to fill in those gaps; if the implementer encounters one, escalate it.

### 6.2 What this document set does **not** cover

- **Operational runbooks.** How to upgrade, back up, restore, or troubleshoot a running Mender Control deployment. These are written separately during/after implementation.
- **Detailed design of v1.5+ features.** The pluggable adapters and federation mechanics are *interfaced* in v1 but not *designed* for replacement implementations. That work happens later.
- **Frontend pixel-level design.** UX flows and information architecture are documented, but Figma-level visual design lives outside this set.
- **Mender Server's own internals.** We document only the surface of Mender Server that we use. Anything deeper is Northern.tech's concern.
- **Helm chart specifics.** Configuration, image build, and chart structure live in `09-conventions.md` at the level needed to bootstrap; full chart development is part of implementation.

### 6.3 Versioning of these documents

This document set is the v1 plan. As implementation proceeds, sections will inevitably need correction. The convention is:

- **Substantive corrections** (a decision was wrong, or reality forced a different one) are applied to the original document in place, with a `> **Revised on YYYY-MM-DD:** …` note inline.
- **Additions** (filling in a deferred decision) are also applied in place; the corresponding entry in `10-deferred-and-open-questions.md` is moved to the resolved section.
- **Out-of-date but historically-relevant content** is not deleted; it is moved to a "Historical notes" section at the end of the affected document.

The intention is that this set remains the single planning source of truth through v1, rather than a snapshot that diverges from reality.

## 7. Reading order

For someone (or some implementer) coming to this set fresh:

1. `00-research-findings.md` — Mender Server reality check. Read first to understand the constraints we're designing within.
2. `01-overview.md` — this document.
3. `02-architecture.md` — system topology and component decomposition.
4. `03-mender-server-integration.md` — the integration layer. The riskiest subsystem, dedicated treatment.
5. `04-domain-model.md` — entities, relationships, abstraction interfaces.
6. `06-database-schema.md` — concrete PostgreSQL schema. Read alongside `04`.
7. `05-api-spec.md` — HTTP API surface of Mender Control.
8. `07-ux-flows.md` — major user journeys.
9. `08-observability.md` — what we measure, how we surface it.
10. `09-conventions.md` — code structure, errors, logging, configuration, testing.
11. `10-deferred-and-open-questions.md` — read last. Things explicitly *not* decided.

Implementation order is **not** the same as reading order. Implementation order will be defined in a separate work-breakdown document produced after the planning set is approved.
