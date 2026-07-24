# 04 — Domain Model

**Companion to:** `02-architecture.md`, `03-mender-server-integration.md`, `06-database-schema.md`.

This document defines Mender Control's domain — the entities, their relationships, and the abstraction interfaces through which the rest of the system reaches them. The persistence-level schema (`06`) and the HTTP API (`05`) follow the structure laid out here.

The package layout for the domain layer is:

```
internal/
  domain/
    user/         User and Session
    device/       Device (cached from Mender Server)
    ownership/    Ownership relationship
    catalog/      Catalog entries (curated releases)
    deployment/   Deployment and MenderDeployment
    audit/        Audit events
    config/       System configuration values
```

Each domain package contains:

- A `model.go` with the entity type and value-object types.
- A `repository.go` with the repository interface (storage-agnostic) and any in-memory test double.
- A `service.go` with domain operations that span more than a single repository call.
- A `events.go` with domain event types if applicable.

Storage implementations live in `internal/store/postgres/`, behind the repository interfaces. The domain packages import nothing from `internal/store` or `internal/mender` — those are downstream of domain.

---

## 1. Entities at a glance

```
                                    ┌──────────────┐
                                    │   User       │
                                    │  (end_user   │
                                    │   or         │
                                    │   admin)     │
                                    └──────┬───────┘
                                           │ 1
                                           │
                                           │ owns
                                           │
                                           │ N
                                    ┌──────▼───────┐
              ┌─────owner_id────────│  Ownership   │
              │                     └──────┬───────┘
              │                            │ N
              │                            │
              │                            │ device
              │                            │
              │                            │ 1
              │                     ┌──────▼───────┐
              │                     │   Device     │  (cached from Mender)
              │                     └──────────────┘
              │
              │
              │ initiated_by_user
              │
              ▼
       ┌──────────────┐         1..N        ┌─────────────────────┐
       │  Deployment  ├────────────────────►│  MenderDeployment   │
       │ (MC's view)  │                     │  (chunk in Mender)  │
       └──────┬───────┘                     └──────────┬──────────┘
              │                                        │
              │ targets                                │ tracks status
              │                                        │ per device
              │ N                                      │
       ┌──────▼───────┐                          ┌─────▼──────────┐
       │  CatalogEntry │                          │ DeviceDeployment│
       │ (curated      │                          │ (per-device     │
       │  release)     │                          │  status cache)  │
       └──────────────┘                          └─────────────────┘
```

Six entities, plus the cross-cutting AuditEvent. Each is described below.

## 2. User

The end user (device operator) and the customer admin are both `User` records, distinguished by `role`. v1 has exactly two roles; the model is set up so adding a third role later is a database migration rather than a refactor.

### 2.1 Type

```go
package user

type Role string

const (
    RoleEndUser       Role = "end_user"
    RoleCustomerAdmin Role = "customer_admin"
)

type Status string

const (
    StatusActive   Status = "active"
    StatusDisabled Status = "disabled"
)

type User struct {
    ID           uuid.UUID
    Email        string
    DisplayName  string
    Role         Role
    Status       Status
    PasswordHash string  // never exposed beyond the repository layer
    LastLoginAt  *time.Time
    CreatedAt    time.Time
    UpdatedAt    time.Time
}
```

### 2.2 Constraints

- `Email` is the unique business identifier. Lowercase-normalized at the repository boundary. RFC 5322 syntactic validation; no DNS verification.
- `DisplayName` is free text up to 256 characters; defaults to the local-part of the email.
- `PasswordHash` uses **bcrypt with cost 12** (configurable via env). Plaintext passwords never leave the API handler.
- A user with status `disabled` cannot log in but their historical records (deployments, ownership history) remain.
- `Role` cannot be changed after creation in v1. Promotions happen by disabling and re-creating. Rationale: avoids a class of bugs where an end user retroactively becomes an admin and gains visibility into deployments they couldn't have seen at the time.

### 2.3 Repository

```go
package user

type Repository interface {
    Create(ctx context.Context, u User) error
    Get(ctx context.Context, id uuid.UUID) (User, error)
    GetByEmail(ctx context.Context, email string) (User, error)
    Update(ctx context.Context, u User) error
    SetPassword(ctx context.Context, id uuid.UUID, hash string) error
    SetStatus(ctx context.Context, id uuid.UUID, status Status) error
    List(ctx context.Context, filter ListFilter) (Page[User], error)
}

type ListFilter struct {
    Role        *Role
    Status      *Status
    Search      string  // matches email or display name
    PageRequest
}
```

The `PageRequest` and `Page[T]` types live in `internal/domain/pagination`; full definition in `06-database-schema.md` §3.

### 2.4 Sessions

A separate type, also in the `user` package, persisted in the `sessions` table:

```go
type Session struct {
    ID        string  // 32-byte random base64; the cookie value
    UserID    uuid.UUID
    CreatedAt time.Time
    ExpiresAt time.Time
    IPAddr    string
    UserAgent string  // truncated to 256 chars
}
```

Sessions are server-side. Lookup is by `ID`. Default expiration: 24 hours. "Remember me" extends to 30 days. Cleanup is a maintenance job that deletes rows where `expires_at < now()`.

### 2.5 Identity abstraction (for v1.5+ federation)

Even though v1 only has the built-in store, the User entity is reached through an abstraction so v1.5 can introduce OIDC/SAML federation without rewriting consumers.

```go
package user

// IdentitySource resolves the authoritative user identity for a given subject.
// In v1, the only implementation is the built-in BcryptIdentitySource backed by
// the local users table. In v1.5+, an OIDCIdentitySource implementation can
// replace or co-exist with it.
type IdentitySource interface {
    // Authenticate returns a User for the given credentials, or
    // an error categorizable via errors.Is.
    Authenticate(ctx context.Context, creds Credentials) (User, error)

    // Resolve returns the User corresponding to a stable external subject,
    // creating the local User row on first sight (just-in-time provisioning)
    // if the source supports it.
    Resolve(ctx context.Context, subject ExternalSubject) (User, error)

    // Capabilities advertises what the source supports.
    Capabilities() IdentitySourceCapabilities
}

type Credentials struct {
    Email    string
    Password string  // empty for non-password sources
}

type ExternalSubject struct {
    Issuer      string  // e.g. "https://idp.customer.example/"
    Subject     string  // the IdP's stable ID
    Email       string
    DisplayName string
    Claims      map[string]any
}

type IdentitySourceCapabilities struct {
    SupportsPasswordAuth         bool
    SupportsExternalProvisioning bool
    SupportsPasswordReset        bool
    SupportsMFA                  bool
}
```

The v1 `BcryptIdentitySource` reports `SupportsPasswordAuth: true`, `SupportsPasswordReset: true`, the rest false. The interface is shaped so that adding an OIDC source is a matter of implementing `Authenticate` (always returns ErrUnsupported), `Resolve` (the OIDC subject claim → User mapping), and the capability advertisement.

The HTTP authentication layer uses the `IdentitySource` interface, not the `Repository`. `Repository` is for management operations (list, create, set status).

## 3. Device

A locally-cached representation of a device known to the Mender Server. Mender Server is authoritative; Mender Control's `device` rows are a cache, refreshed by the device-sync worker.

### 3.1 Type

```go
package device

type Status string

const (
    StatusAccepted     Status = "accepted"
    StatusPending      Status = "pending"
    StatusRejected     Status = "rejected"
    StatusPreauthd     Status = "preauthorized"
    StatusNoAuth       Status = "noauth"
    StatusDecommiss    Status = "decommissioned"
)

type Device struct {
    ID                 uuid.UUID  // == Mender Server's device ID, treated as opaque
    Name               string     // user-given; may be empty
    Status             Status
    DeviceType         string     // e.g., "raspberrypi4"
    InstalledArtifact  string     // current artifact name on the device
    LastSeenAt         *time.Time
    LastInventorySync  time.Time
    InventoryAttrs     map[string]InventoryAttribute
    Tags               map[string]string  // tags-scope inventory; user-controlled
    CreatedAt          time.Time
    UpdatedAt          time.Time
}
```

> **Revised on 2026-05-13 (slice 12.5):** The struct gained two fields:
>
> - `OrganizationID *uuid.UUID` — slice 11 introduced this as a non-null `uuid.UUID`; slice 12.5 made it optional (`*uuid.UUID`). Nil means uncategorized. Worker syncs of new devices land as nil; admins place via `PATCH /devices/{id}/organization` or implicitly via the claim-accept auto-place path. See `01-overview.md` §5 for the rationale and `06-database-schema.md` §- (devices) for the column shape.
> - `ClaimKey string` — short token (8 hex chars by default, derived from the device UUID) that an end user types to claim ownership of a device they physically possess. Treat as a possession credential. Admins can rotate via `POST /devices/{id}/claim-key/regenerate`. Visibility is admin-only at the API layer (`/me/devices` omits it). See §15 (Claim) below for the by-key flow.

> **Revised on 2026-05-14 (image uploads):** Added `ImageID *uuid.UUID` — nullable FK into the new `uploaded_image` table (see `06-database-schema.md` §9 revision). Surfaced to the SPA as a computed `image_url: "/api/v1/images/<id>" | null` on `DeviceItem`. Three roles can change it: platform admin, org admin of the device's org, and the device's active owner. The same `ImageID` field is also added to `Organization`, `Channel`, and `Listing` in their respective sections.

```go
type InventoryAttribute struct {
    Name  string
    Value any  // string, number, []string per Mender's typing
    Scope string  // "system", "inventory", "tags"
}
```

### 3.2 Constraints

- `ID` is the Mender Server device ID, copied verbatim. UUID v4 form, but treated as an opaque string at the boundary.
- `Name` is set in Mender Control (or written through to Mender Server in v1.5; v1 keeps it Mender-Control-local).
- `InventoryAttrs` is materialized as JSONB; the structured view is for read convenience only. Writes happen through Mender Server, not directly on the cache.
- `LastSeenAt` is derived from inventory's `mender_last_check_in_time` attribute when present, otherwise from the most recent inventory update timestamp.

### 3.3 Repository

```go
package device

type Repository interface {
    Get(ctx context.Context, id uuid.UUID) (Device, error)
    List(ctx context.Context, filter ListFilter) (Page[Device], error)
    Upsert(ctx context.Context, d Device) error  // used by sync worker
    UpsertBatch(ctx context.Context, ds []Device) error
    Delete(ctx context.Context, id uuid.UUID) error  // used when device decommissioned upstream

    // ListForOwner returns devices owned by a specific user, used for the
    // end-user's primary view. Joins ownerships table.
    ListForOwner(ctx context.Context, ownerID uuid.UUID, filter ListFilter) (Page[Device], error)
}

type ListFilter struct {
    Status         *Status
    DeviceType     string
    Search         string  // matches name, ID, or any inventory attribute
    HasOwner       *bool   // nil = either; true = only owned; false = only unassigned
    PageRequest
}
```

> **Revised on 2026-05-13:** The implementation diverged on names. The end-user lookup method is `ListMine(ctx, userID, filter)`, not `ListForOwner`. Slice 11 briefly added a `memberOrgIDs []uuid.UUID` parameter to broaden visibility to unowned org peers; slice 12.5 removed it again and made `ListMine` strictly owner-scoped. `ListFilter` also gained `OwnerID *uuid.UUID` (used by `/me/devices` impl) and `OrganizationIDs []uuid.UUID` (slice-11 admin org-scope filter). `UpsertBatch` was never added — `Upsert` is called per-device by the worker, batching happens at the worker's pagination boundary. Two new methods exist that the doc didn't anticipate:
> - `GetByClaimKey(ctx, key) (Device, error)` — by-key claim resolution.
> - `RegenerateClaimKey(ctx, deviceID, newKey) (string, error)` — admin key rotation.
> - `SetOrganization(ctx, deviceID, *uuid.UUID) error` — dedicated placement path (PATCH + claim-accept). Distinct from `Upsert` so worker re-syncs don't overwrite admin placements; `Upsert`'s ON CONFLICT clause deliberately leaves `organization_id` alone.

### 3.4 Synchronization model

The device-sync worker is responsible for keeping the cache fresh. Three triggers:

1. **Webhook event** for `device-status-changed` or `device-inventory-changed` → enqueue a sync for the specific device.
2. **Time-based fallback** when the webhook is not configured → enqueue a full-fleet sync every 15 minutes.
3. **Bootstrap and reconciliation** at startup → full sync once.

A sync job for a single device:
- Fetches current device state from Mender Server (`GET /devauth/devices/{id}` and `GET /inventory/devices/{id}`).
- Upserts the device row.
- Emits no events (the cache is the source of truth for downstream consumers; events would be redundant).

A full-fleet sync:
- Paginates through all devices.
- Upserts in batches of 100.
- Identifies devices in the cache that no longer exist upstream and deletes them.

## 4. Ownership

A many-to-one relationship: many `Ownership` rows for one `Device` (only one is active at a time, but history is preserved); each row associates a device with its owning end user during a time interval.

### 4.1 Type

```go
package ownership

type Ownership struct {
    ID          uuid.UUID
    DeviceID    uuid.UUID
    OwnerID     uuid.UUID  // refers to user.User.ID; must be RoleEndUser
    AssignedAt  time.Time
    AssignedBy  uuid.UUID  // a customer admin; refers to user.User.ID
    UnassignedAt *time.Time
    UnassignedBy *uuid.UUID
    Notes       string  // free-form, customer-admin-visible
}
```

### 4.2 Invariants

- A device has **at most one active** ownership at any time. Active means `unassigned_at IS NULL`.
- Reassigning a device unassigns the previous active ownership (sets `unassigned_at = now()`) and creates a new active row, in a single database transaction.
- Owner must be an active user (`Status = active`).
  > **Revised on 2026-05-01:** The constraint previously read "Owner
  > must have `Role = end_user`". Operational reality is that an
  > admin running their own devices for testing or private use should
  > not be forced to create a parallel end_user account. Both roles
  > are now valid owners; the FK in the ownerships table never cared
  > about role. End-user-scoped views (`/me/devices`, `/me/catalog`)
  > still work for admin-as-owner because they filter on
  > `owner_id = caller`, not on role. Impersonation, by contrast,
  > still refuses customer_admin targets — that's a security stance,
  > not an ownership one.
- Notes is plain text, max 1000 chars.

### 4.3 Repository

```go
package ownership

type Repository interface {
    GetActive(ctx context.Context, deviceID uuid.UUID) (*Ownership, error)
    Assign(ctx context.Context, deviceID, ownerID, assignedBy uuid.UUID, notes string) (Ownership, error)
    Unassign(ctx context.Context, deviceID, unassignedBy uuid.UUID) error
    Reassign(ctx context.Context, deviceID, newOwnerID, by uuid.UUID, notes string) (Ownership, error)
    HistoryForDevice(ctx context.Context, deviceID uuid.UUID) ([]Ownership, error)
    DevicesForOwner(ctx context.Context, ownerID uuid.UUID) ([]uuid.UUID, error)
}
```

The `DevicesForOwner` call is the hot path for the end-user UI. It must be fast: the device list query joins `ownerships` (with `unassigned_at IS NULL`) on `owner_id`. Indexed accordingly (see `06-database-schema.md`).

### 4.4 Ownership-source abstraction (for v1.5+ external CRM integration)

The v1 built-in store is one implementation. The interface is designed against the realistic external case where the customer's CRM is authoritative.

```go
package ownership

type Source interface {
    // GetActive returns the current owner of a device, or (nil, nil) if unassigned.
    GetActive(ctx context.Context, deviceID uuid.UUID) (*Ownership, error)

    // DevicesForOwner returns the device IDs currently owned by an end user.
    DevicesForOwner(ctx context.Context, ownerID uuid.UUID) ([]uuid.UUID, error)

    // Assign and Unassign are no-ops if Capabilities().Authoritative == false.
    Assign(ctx context.Context, deviceID, ownerID, assignedBy uuid.UUID, notes string) (Ownership, error)
    Unassign(ctx context.Context, deviceID, unassignedBy uuid.UUID) error

    Capabilities() SourceCapabilities
}

type SourceCapabilities struct {
    // If false, this source is read-only — Mender Control cannot mutate ownership through it.
    Authoritative bool
    // If true, the source is eventually consistent and may take time to reflect writes.
    EventuallyConsistent bool
    // If true, the source emits events Mender Control can subscribe to.
    EmitsEvents bool
    // If true, ownership data should be cached locally with TTL.
    Cacheable bool
}
```

The v1 `BuiltinSource` reports `Authoritative: true`, the rest false. A future `SalesforceSource` would likely report `Authoritative: false, EventuallyConsistent: true, Cacheable: true` and require Mender Control to maintain a local cache with periodic reconciliation.

The service layer adapts to capabilities: if the source is non-authoritative, the customer-admin UI shows ownership as read-only; if it's eventually-consistent, writes warn that it may take a moment to propagate.

## 5. Channels and Listings (revised on 2026-05-02)

> **Revised on 2026-05-01:** Slice 8 split this section's original "CatalogEntry as a flat list" model into a two-level structure (per-release wrapper plus named container). End users see only collections they're explicitly subscribed to (decision (a) from the slice-8 design call); the per-release `channel`/`visible`/`published_at` fields are gone, replaced by per-collection `visible` plus collection membership.
>
> **Revised on 2026-05-02:** The slice-8 vocabulary turned out to be confusing — "catalog" was a generic noun and "catalog release" buried the meaningful distinction. Slice 8.1 renames the entities to match an app-store mental model:
>
>   * **Mender release** = the binary uploaded to Mender Server (unchanged)
>   * **Listing** = the curated wrapper (display name, notes, compatibility) — was *catalog release*
>   * **Channel** = the named admin-curated container — was *catalog*
>   * **Subscriber** = a user who can see a channel's listings (unchanged)
>
> The schema, code, and API paths got a pure rename pass; no behavioural change. Schema lives at `06-database-schema.md` §4.6 (revised in tandem). The original CatalogEntry section is preserved below the historical-notes line at the bottom of this doc.
>
> **Revised on 2026-05-14 (image uploads):** Both `Listing` and `Channel` gained `ImageID *uuid.UUID` (nullable FK to `uploaded_image(id) ON DELETE SET NULL`). API responses surface `image_url`. Platform-admin only — channels and listings are admin-curated surfaces; per-org or per-user image variants are not in v1.

A **Channel** is a named, admin-curated collection of **Listings**. Each Listing wraps one Mender Server release with admin display metadata. End users see listings reachable through any channel they're subscribed to, layered on top of device-type compatibility against their owned devices. The Mender release name is the cross-cutting key — uniqueness on the Listing row, scope check at the deployment-create handler, validated against the worker-owned mender_releases cache (slice 7.5).

### 5.1 Type

```go
package catalog

type Channel string

const (
    ChannelStable Channel = "stable"
    ChannelBeta   Channel = "beta"
    ChannelInternal Channel = "internal"  // not visible to end users
)

type CatalogEntry struct {
    ID                  uuid.UUID
    Name                string  // display name (e.g. "WidgetOS 3.2.1")
    MenderReleaseName   string  // exact Mender release name, used in deployment.artifact_name
    Description         string  // markdown-rendered, end-user-visible
    Changelog           string  // markdown-rendered, end-user-visible
    Channel             Channel
    Visible             bool
    DeviceTypes         []string  // compatible device types (mirrors Mender's device_types_compatible)
    PublishedAt         *time.Time
    PublishedBy         *uuid.UUID  // a customer admin
    CreatedAt           time.Time
    UpdatedAt           time.Time
}
```

### 5.2 Constraints

- `Name`, `MenderReleaseName`, `Description`, `Changelog` are all max 256 characters except `Description` and `Changelog` which extend to 8192 characters (markdown).
- `MenderReleaseName` corresponds to a real release in the Mender Server; uniqueness within Mender Control is enforced (one CatalogEntry per Mender release).
- `Visible = false` hides the entry from end users entirely; customer admins can still see it.
- `Channel` is metadata for end-user UI grouping. End users see all visible channels; the customer admin can configure per-end-user channel filtering in v1.5 if needed.
- `PublishedAt = nil` means the entry is a draft; not visible to end users regardless of `Visible` flag.

### 5.3 Repository

```go
package catalog

type Repository interface {
    Get(ctx context.Context, id uuid.UUID) (CatalogEntry, error)
    GetByMenderReleaseName(ctx context.Context, name string) (CatalogEntry, error)
    Create(ctx context.Context, e CatalogEntry) error
    Update(ctx context.Context, e CatalogEntry) error
    Delete(ctx context.Context, id uuid.UUID) error
    List(ctx context.Context, filter ListFilter) (Page[CatalogEntry], error)

    // ListForEndUser returns entries that are: published, visible, and
    // compatible with at least one of the user's owned devices.
    ListForEndUser(ctx context.Context, userID uuid.UUID, filter ListFilter) (Page[CatalogEntry], error)
}
```

`ListForEndUser` is the hot path for the end-user catalog view. Implementation joins `catalog_entries` with `ownerships` and `devices` to filter by device-type compatibility.

### 5.4 Catalog-source abstraction (for v1.5+ release-management integration)

Mirrors the ownership pattern. The interface allows an external system (the manufacturer's release management tooling) to be authoritative for the catalog.

```go
package catalog

type Source interface {
    Get(ctx context.Context, id uuid.UUID) (CatalogEntry, error)
    List(ctx context.Context, filter ListFilter) (Page[CatalogEntry], error)
    Create(ctx context.Context, e CatalogEntry) error
    Update(ctx context.Context, e CatalogEntry) error
    Delete(ctx context.Context, id uuid.UUID) error

    Capabilities() SourceCapabilities
}
```

The v1 `BuiltinSource` is fully featured. An external implementation might, for instance, treat Mender release names with a specific prefix (`customer-visible/*`) as automatically catalogued, with read-only behavior in Mender Control.

### 5.5 Why CatalogEntry references Mender Release by name, not by ID

Mender's deployment creation API takes `artifact_name` as a string, not an artifact ID. Mender resolves the artifact at deployment time from the named release based on each device's type. This means Mender Control should also reference releases by name rather than maintain a separate artifact-ID mapping. The downside: if a Mender release is renamed upstream (uncommon but possible), the link breaks. v1 accepts this risk and surfaces broken links via a periodic catalog-validation worker.

## 6. Deployment and MenderDeployment

The deployment domain has two related entities to handle the chunking decision from `03-mender-server-integration.md` §5.

### 6.1 Deployment (Mender Control's view)

```go
package deployment

type Status string

const (
    StatusPending        Status = "pending"
    StatusInProgress     Status = "in_progress"
    StatusFinished       Status = "finished"
    StatusAborted        Status = "aborted"
    StatusFailed         Status = "failed"
    StatusPartialFailure Status = "partial_failure"  // some chunks failed at creation
)

type Deployment struct {
    ID                 uuid.UUID
    Name               string  // user-given
    InitiatedByUserID  uuid.UUID  // end user or customer admin
    CatalogEntryID     uuid.UUID
    TargetDeviceIDs    []uuid.UUID  // resolved at creation time, frozen
    Status             Status
    ChunkSize          int  // captured at creation time for reproducibility
    CreatedAt          time.Time
    StartedAt          *time.Time  // when first MenderDeployment became inprogress
    FinishedAt         *time.Time
    Statistics         AggregatedStatistics
}

type AggregatedStatistics struct {
    Total            int
    Pending          int
    Downloading      int
    Installing       int
    Rebooting        int
    Success          int
    Failed           int
    NoArtifact       int
    AlreadyInstalled int
    Aborted          int
    Decommissioned   int
}
```

The status names (`pending`, `downloading`, etc.) match Mender's per-device deployment statuses.

### 6.2 MenderDeployment (per-chunk Mender Server deployment)

```go
package deployment

type MenderDeployment struct {
    ID                 uuid.UUID  // local ID
    DeploymentID       uuid.UUID  // parent
    ChunkIndex         int  // 0-based
    ChunkTotal         int
    MenderDeploymentID string  // ID returned by Mender Server (from Location header)
    DeviceIDs          []uuid.UUID
    Status             string  // raw status from Mender Server
    CreationStatus     string  // local: pending_create, created, create_failed
    CreationError      string  // populated if CreationStatus == create_failed
    LastPolledAt       *time.Time
    Statistics         AggregatedStatistics
    CreatedAt          time.Time
    UpdatedAt          time.Time
}
```

### 6.3 Constraints and invariants

- Once a Deployment is created, `TargetDeviceIDs` is frozen. Mender Server will not pick up newly-eligible devices (unlike a dynamic-group deployment, which we do not use).
- A Deployment cannot have its catalog entry changed after creation.
- A Deployment can be **aborted** at any point before `Finished`; aborting fans out abort to each MenderDeployment.
- Statistics are updated by the polling worker. The Deployment's aggregated statistics are computed by summing across child MenderDeployments.
- The Deployment's `Status` is derived: `pending` if no MenderDeployment is past `pending`; `in_progress` if at least one is `inprogress` and not all are terminal; `finished` if all MenderDeployments are terminal and all device deployments are non-error; `failed` if all are terminal and any device deployment is in failure state; `partial_failure` if at least one MenderDeployment failed to create at all; `aborted` if explicitly aborted.

### 6.4 Repository

```go
package deployment

type Repository interface {
    Create(ctx context.Context, d Deployment) error
    Get(ctx context.Context, id uuid.UUID) (Deployment, error)
    Update(ctx context.Context, d Deployment) error
    List(ctx context.Context, filter ListFilter) (Page[Deployment], error)
    ListForUser(ctx context.Context, userID uuid.UUID, filter ListFilter) (Page[Deployment], error)

    CreateMenderDeployment(ctx context.Context, md MenderDeployment) error
    GetMenderDeployments(ctx context.Context, deploymentID uuid.UUID) ([]MenderDeployment, error)
    UpdateMenderDeployment(ctx context.Context, md MenderDeployment) error

    // ListInflightMenderDeployments returns chunks needing polling.
    ListInflightMenderDeployments(ctx context.Context, limit int) ([]MenderDeployment, error)
}
```

### 6.5 DeviceDeployment (per-device, per-deployment status)

A read-optimized denormalization of per-device deployment state. Populated by the polling worker.

```go
package deployment

type DeviceDeployment struct {
    DeploymentID         uuid.UUID
    MenderDeploymentID   uuid.UUID  // local ID of the chunk
    DeviceID             uuid.UUID
    Status               string  // Mender's per-device status
    SubState             string  // Mender's substate (e.g. "downloading 23%")
    StartedAt            *time.Time
    FinishedAt           *time.Time
    UpdatedAt            time.Time
}
```

Used for: per-device progress display, end-user "what's happening to my devices" view, customer-admin diagnostics. Compound primary key `(deployment_id, device_id)`. Populated by polling and webhook-triggered syncs.

## 7. AuditEvent

Cross-cutting domain entity. Append-only.

### 7.1 Type

```go
package audit

type Severity string

const (
    SeverityInfo    Severity = "info"
    SeverityWarning Severity = "warning"
    SeverityError   Severity = "error"
)

type Event struct {
    ID         uuid.UUID
    OccurredAt time.Time
    ActorID    *uuid.UUID  // null for system actions
    ActorEmail string  // denormalized; survives user deletion
    Action     string  // e.g., "deployment.create", "user.disable", "pat.rotate"
    Subject    Subject
    Severity   Severity
    Metadata   map[string]any
}

type Subject struct {
    Type string  // "user", "device", "deployment", "catalog_entry", "pat", "system"
    ID   string  // UUID for entities; well-known string for system actions
}
```

### 7.2 Action vocabulary (incomplete; the implementer extends this)

A controlled vocabulary of action names. Format: `<subject_type>.<verb>`. Some examples:

- `user.create`, `user.disable`, `user.enable`, `user.role_change` (forbidden in v1; logs an attempted change), `user.password_reset`
- `user.login`, `user.login_failed`, `user.logout` *(added 2026-04-30 in slice 2)*
- `device.sync`, `device.tag_set`, `device.tag_unset`
- `ownership.assign`, `ownership.unassign`, `ownership.reassign`
- `catalog.create`, `catalog.update`, `catalog.publish`, `catalog.unpublish`, `catalog.delete`
- `deployment.create`, `deployment.abort`, `deployment.chunk_create_failed`
- `pat.configure`, `pat.rotate`, `pat.revoke`, `pat.invalidated`
- `system.bootstrap`, `system.config_change`, `system.webhook_received`

The implementer must use existing actions where they fit, and document any new ones in this file when the document set is revised.

> **Revised on 2026-04-30:** the slice 2 audit wire-up introduced three authentication-related actions — `user.login`, `user.login_failed`, `user.logout` — that the original vocabulary did not enumerate. They use `subject_type=user` (subject_id = the user's UUID) for successful login/logout. `user.login_failed` uses `subject_type=system` with `subject_id` set to the email attempted, so unknown-user attempts have a non-empty subject without claiming to refer to a real user row. ActorID is left nil even when the failing user was found, so the audit log mirrors the API's deliberately-indistinguishable failure surface.

> **Revised on 2026-05-02 (slice 12):** Claim workflow added five actions, all stamped `subject_type=device` with `claim_id`, `claimant_id`, `organization_id` in metadata:
> - `claim.create` — claimant submits a claim (severity `info`).
> - `claim.cancel` — claimant cancels their own pending claim (severity `info`).
> - `claim.accept` — admin accepts; metadata also carries `ownership_id` (severity `info`).
> - `claim.reject` — admin rejects with optional reason in metadata (severity `info`).
> - `claim.auto_reject` — system path; metadata carries `reason` (`sibling_accepted`, `device_assigned`, `device_moved`, `member_removed`) (severity `info`).

> **Revised on 2026-05-13 (slice 12.5):** Two new actions:
> - `claim.key_regenerate` — org admin or platform admin rotates a device's `claim_key`. Subject is the device; metadata carries `previous_key` and `organization_id`. Severity `warning` because rotation typically follows a leak suspicion or a key burned in error.
> - `device.organization_set` — emitted by `PATCH /devices/{id}/organization` (`reason="admin_patch"`) and by the claim-accept auto-place path (`reason="claim_accept"`). Subject is the device; metadata carries `previous_org_id` and `new_org_id`, either of which may be `null`. Severity `info`.
> The existing `claim.create` event gained a `method` metadata field on the new path: `"by_key"` for `POST /me/claims/by-key`, omitted on legacy callers (the device-id endpoint is gone but the metadata key remains useful for forward compatibility).

### 7.3 Repository

```go
package audit

type Repository interface {
    Append(ctx context.Context, e Event) error
    List(ctx context.Context, filter ListFilter) (Page[Event], error)
}

type ListFilter struct {
    From       *time.Time
    To         *time.Time
    ActorID    *uuid.UUID
    SubjectType string
    SubjectID   string
    Action      string
    Severity    *Severity
    PageRequest
}
```

There is no `Update` or `Delete` on the audit repository. Compaction (deleting events older than the configurable retention window) is a separate maintenance job that operates directly on the table, not through the repository interface.

## 8. SystemConfig

Singleton-ish entity for system-level configuration that lives in the database (vs. environment variables).

### 8.1 Type

```go
package config

type SystemConfig struct {
    // Mender integration
    MenderServerURL    string
    MenderPATState     PATState  // see 03-mender-server-integration.md §3.1
    MenderPATExpiresAt *time.Time
    MenderPATLastVerifiedAt *time.Time
    MenderWebhookSecret string  // encrypted

    // Branding
    BrandingPrimaryColor string  // hex
    BrandingLogoURL      string  // relative or absolute
    BrandingProductName  string

    // Operational
    PollBaseInterval     time.Duration
    DeviceSyncInterval   time.Duration
    AuditRetention       time.Duration
    SessionDuration      time.Duration

    UpdatedAt   time.Time
    UpdatedBy   *uuid.UUID
}

type PATState string

const (
    PATStateUnconfigured     PATState = "unconfigured"
    PATStateValid            PATState = "valid"
    PATStateExpiringSoon     PATState = "expiring_soon"
    PATStateExpiringImminent PATState = "expiring_imminent"
    PATStateInvalid          PATState = "invalid"
    PATStateUnknown          PATState = "unknown"
)
```

The PAT itself (the token plaintext) is stored encrypted in a separate `mender_pat_secret` row, accessible only via the integration package, never via this domain type.

### 8.2 Repository

```go
package config

type Repository interface {
    Get(ctx context.Context) (SystemConfig, error)
    Update(ctx context.Context, c SystemConfig) error  // patch semantics: zero values are skipped
    SetPAT(ctx context.Context, encryptedToken []byte, expiresAt time.Time, by uuid.UUID) error
    GetPAT(ctx context.Context) ([]byte, error)  // returns encrypted; decryption happens in the integration layer
    SetPATState(ctx context.Context, state PATState) error
}
```

There is exactly one `system_config` row, identified by a singleton ID. Reads return defaults if no row has been written yet.

## 9. Cross-cutting: pagination, filtering, search

Every list endpoint exposes a uniform pagination shape:

```go
package pagination

type PageRequest struct {
    Cursor   string  // opaque; empty for first page
    PageSize int     // default 50, max 1000
    SortBy   string  // entity-specific allowlist
    SortDir  Direction
}

type Direction string

const (
    DirAsc  Direction = "asc"
    DirDesc Direction = "desc"
)

type Page[T any] struct {
    Items      []T
    NextCursor string  // empty if no more
    Total      *int    // optional; some queries don't compute total
}
```

Cursor is preferred over offset for two reasons: it remains correct under concurrent writes, and it scales to the device-list size at the ceiling (offset pagination at row 800,000 is slow on Postgres). The cursor encoding is opaque base64 of `(sort_key, id)` — implementer details in `06-database-schema.md`.

Search across entities uses Postgres full-text search (`tsvector`) where applicable. For devices, the search column is a generated column combining name, ID, device_type, and indexed inventory attributes.

## 10. Cross-cutting: tenant context

Mender Control is single-tenant per deployment, but the domain types still carry implicit "tenant scope" — every repository method takes a `ctx` that resolves to the singleton tenant. We do **not** thread a tenant ID through the API. Rationale: simplicity, and avoiding the trap of "we'll multi-tenant it later" decisions becoming load-bearing.

If multi-tenancy is ever introduced (it isn't planned), every repository method picks up a tenant ID at the same call sites where the context flows; the change is mechanical.

> **Revised on 2026-05-02:** Slice 11 added an *organization* layer — see §15 below — that scopes users and devices below the (still-singular) Mender tenant. This is logical multi-tenancy inside one MC instance, not the upstream Mender-Server tenancy this section discusses. The two concepts are distinct: "tenant" continues to mean the upstream Mender Server tenant; "organization" is the new MC-internal grouping. The "mechanical" prediction held up imperfectly: most repositories carry on unchanged, but `device.ListFilter` and the Postgres ListDevices query gained an `organization_ids` knob, and the API/middleware grew an org-admin role check.

## 11. Cross-cutting: soft delete

The default policy is **hard delete** for entities except User, AuditEvent, Ownership.

- **User** soft-delete is `Status = disabled`. No row removal; historical records remain referenced.
- **AuditEvent** never deletes via the domain; only the maintenance job removes old rows.
- **Ownership** never deletes; unassignment sets the end-of-interval timestamp, preserving history.
- **Device** hard-deletes when removed from Mender Server (cache reflects upstream).
- **CatalogEntry** hard-deletes if no Deployment ever referenced it; soft-marks as `archived` (a v1.5 status) once it has historical references. v1 simplification: deletion is blocked if any deployment references it.
- **Deployment** never deletes after creation. Aborting transitions status; deletion does not exist as an operation.

## 12. Domain events (in v1, internal only)

The domain emits events used internally for audit and worker coordination. They are not externally visible via webhook or API in v1; that's a v1.5 question.

```go
package events

type Event interface {
    Kind() string
    OccurredAt() time.Time
}

// Examples — full list compiled during implementation.
type DeploymentCreated struct {
    DeploymentID uuid.UUID
    InitiatedBy  uuid.UUID
    At           time.Time
}

type DeviceOwnershipChanged struct {
    DeviceID     uuid.UUID
    PreviousOwnerID *uuid.UUID
    NewOwnerID   *uuid.UUID
    At           time.Time
}

type PATInvalidated struct {
    PreviousState PATState
    Reason        string
    At            time.Time
}
```

Events are written to PostgreSQL within the same transaction as the state change that produced them, then picked up by an event-dispatcher worker that fans out to:

- The audit log (for events that should be auditable).
- Other interested workers (e.g., DeviceOwnershipChanged → tag-write worker if `mc_owner_id` tag-writing is enabled).

The dispatch mechanism is simple: an `outbox` table with rows keyed by event kind, polled by the dispatcher. River's job queue could carry events too; the choice between `outbox` table and River is a v1 implementation detail. Default: use the same River queue with event-handler jobs. Reconsider only if event volume warrants separation.


## 14. Organization (added in slice 11, 2026-05-02)

Slice 11 added an *organization* entity that scopes users and
devices inside a single MC deployment. This is the slice that
revised the §1.5 / §10 single-tenant non-goal — see the inline
revision note in §10 above.

### 15.1 Type

```go
type Organization struct {
    ID          uuid.UUID
    Name        string   // unique; user-facing
    Description string
    CreatedAt, UpdatedAt time.Time
}
```

> **Revised on 2026-05-14 (image uploads):** Added `ImageID *uuid.UUID` (nullable FK to `uploaded_image(id) ON DELETE SET NULL`). API responses surface `image_url`. Platform admins and the org's own admins can change it; members and outsiders cannot.

A single bootstrap row exists at the well-known UUID
`00000000-0000-0000-0000-000000000001` ("Default Organization"),
created by the slice-11 migration to host pre-org users and
devices. Production code never depends on it being present at
runtime; the migration just makes sure existing rows have a home.

### 15.2 Membership

```go
type Member struct {
    UserID, OrganizationID uuid.UUID
    Role     organization.Role  // "admin" | "member"
    JoinedAt time.Time
}
```

Persisted in `organization_members(user_id, organization_id, role,
joined_at)` — composite primary key on (user_id, organization_id),
both with `ON DELETE CASCADE`. Repository methods
`AddMember` / `RemoveMember` / `UpdateMemberRole` / `ListMembers` /
`ListMembershipsForUser` / `MembershipFor` round out the surface.

**Invariant — at least one admin per org.** Enforced in the domain
layer (transactional read-then-write in the Postgres repo, mutex-
guarded in the Fake), not via SQL trigger. Violations surface as
`ErrLastAdmin` and HTTP 422.

### 15.3 Global role rename

Slice 11 renamed `users.role` from `{customer_admin, end_user}` to
`{platform_admin, regular}`. Per-org role lives on the membership
edge; the global role just distinguishes the platform-wide admin
who manages orgs themselves.

### 15.4 Devices and the org boundary

`Device.OrganizationID` is now non-null. The slice-11 migration
backfills existing rows to the Default Organization and adds a
column-level DEFAULT so the device-sync worker stays org-agnostic
(new arrivals from Mender land in Default; admins move them).

Cross-org guard on ownership: `POST /api/v1/ownerships` requires
the target user to share at least one organization with the device,
else 422. `PATCH /api/v1/devices/{id}/organization` (platform admin
only) reassigns and atomically unassigns any active ownership held
by a user no longer in the device's new org.

> **Revised on 2026-05-13 (slice 12.5):** `Device.OrganizationID`
> is now `*uuid.UUID` (optional). The column-level DEFAULT pinning
> new arrivals to the Default Organization is gone — worker syncs
> land devices as `NULL` ("uncategorized"). The cross-org guard
> on `POST /api/v1/ownerships` only applies when the device has a
> placement; uncategorized devices have no org to enforce
> membership against, so direct admin assignment is allowed.
> `PATCH /api/v1/devices/{id}/organization` accepts
> `{"organization_id": null}` to clear placement; the
> ownership-unassign side effect only fires when moving *into*
> a concrete org whose membership the owner doesn't share.
>
> A new placement path arrived with the by-key claim flow:
> accepting a claim against an uncategorized device atomically
> places the device into the claim's target org (see §15-Claim
> below). This is the only path through which an *org admin*
> (rather than a platform admin) can take a device into their
> org.

### 15.5 Channels and listings stay global

Slice 11 deliberately did **not** scope channels/listings by
organization. The catalog model from slice 8 is unchanged: any
admin curates the catalog at the platform level, and end-users see
listings via explicit channel subscription plus device-type
overlap. The user picked this trade-off explicitly when slice 11
was scoped — see the plan file at `(internal planning notes)`.

If org-scoped catalogs become real customer asks, the natural
extension is `channels.organization_id` plus a denormalized
"viewable channels" join in the end-user listings query.

## 15. Claim (added in slice 12, 2026-05-02)

> **Revised on 2026-05-13 (slice 12.5):** The end-user-facing
> create path changed — the original `POST /api/v1/devices/{id}/claim`
> (which required the user to pick a device id from a visible
> list) is gone. Claim creation is now a possession-of-key act:
> `POST /api/v1/me/claims/by-key { key, note?, organization_id? }`
> resolves the short `Device.ClaimKey` to a device and creates
> the same pending row. The cancel endpoint also moved, from
> `DELETE /api/v1/devices/{id}/claim` to
> `DELETE /api/v1/me/claims/{id}` (scoped by claimant_id at the
> repo). The accept-/reject-/inbox surface is unchanged.
>
> The reworked authorization, lifecycle, cascade, and audit
> rules below all describe the *current* surface; in-place
> revision notes flag where the original 2026-05-02 text was
> updated.

Slice 12 introduces a self-service handshake on top of the
slice-11 organization layer: a regular member of an org can
*claim* an unassigned device, an org admin (or platform admin)
*accepts* or *rejects*, and the system writes the ownership row
on accept. Lives in `device_claims`.

### 15.1 Type

```go
type Claim struct {
    ID, DeviceID, OrganizationID, ClaimantID uuid.UUID
    Status         Status   // pending | accepted | rejected | cancelled | auto_rejected
    Note           string   // claimant-supplied, optional
    ResolvedAt     *time.Time
    ResolvedBy     *uuid.UUID
    ResolutionNote string   // admin-supplied note, or AutoRejectReason for the system path
    CreatedAt, UpdatedAt time.Time
}
```

### 15.2 Lifecycle

```
                cancel (claimant)
                  ↘
   pending  ────  reject (admin)            terminal
                  ↗     ↘
  create    accept (admin) → ownership.assign side-effect
                  ↘     ↘
                auto_reject (system)
                  reasons:
                  - sibling_accepted   (admin accepted another claim on same device)
                  - device_assigned    (admin used POST /ownerships directly)
                  - device_moved       (device moved between orgs)
                  - member_removed     (claimant lost membership in device's org)
```

The "≥1 pending claim per (claimant, device)" invariant is
enforced by a partial unique index in Postgres
(`uq_device_claims_pending`); resolved rows allow re-claim.

### 15.3 Acceptance is multi-repo

Accept must atomically: flip the claim row to `accepted`, write a
new `ownerships` row, and auto-reject every other pending claim
on the device (`reason=sibling_accepted`). The orchestration
lives in `internal/api` because it crosses the claim and
ownership repos. The Postgres path uses a single `pgx.Tx` and
tx-bound clones (`NewClaimRepositoryOn`, `NewOwnershipRepositoryOn`);
the Fake path runs inline against the shared in-memory repos.

> **Revised on 2026-05-13 (slice 12.5):** The tx runner now also
> exposes a tx-bound `device.Repository` clone
> (`NewDeviceRepositoryOn`). When the accepted claim targets an
> uncategorized device, the same tx calls
> `devices.SetOrganization(deviceID, &claim.OrganizationID)` so
> the four state changes (claim resolved, ownership row,
> sibling auto-reject, device placement) commit atomically. If
> the device was manually placed into a different org between
> submit and accept, the handler refuses with 422 ("device was
> placed in a different organization since the claim was
> submitted") — the claimant chose a target and shouldn't be
> silently routed elsewhere.

### 15.4 Cascade rules

The slice-12 rules invalidate stale pending claims at three
existing flows:

- `POST /api/v1/ownerships` — admin assigned the device directly.
  Pending claims on the device flip to `auto_rejected` with reason
  `device_assigned`.
- `PATCH /api/v1/devices/{id}/organization` — device moved orgs.
  Pending claims flip with reason `device_moved`.
- `DELETE /api/v1/organizations/{id}/members/{user_id}` — member
  left org. Their pending claims for that org's devices flip
  with reason `member_removed`.

The accept handler also re-validates at the moment of accept
(claim still pending, claimant still org member, device still
unowned) and 422s if any precondition fails.

### 15.5 Authorization

- Create: any non-platform-admin user who shares an org with
  the device. Platform admins use `POST /ownerships` directly.
- Cancel: only the claimant.
- Accept / Reject: platform admin OR org admin of the claim's
  org. Self-accept (claimant === accepter) is rejected at 422 by
  policy.
- List for-device: platform admin OR org admin of the device's
  org.
- /me/claims: any authenticated user (returns just their own).

> **Revised on 2026-05-13 (slice 12.5):** Create-authorization
> moved from "shares an org with the device" (resolved at the
> device record) to a target-org resolution. For a placed
> device, the rule is unchanged. For an uncategorized device,
> the claimant must declare which org the device should be
> placed into on accept; the request body's optional
> `organization_id` carries that. The handler picks
> automatically when the claimant is a member of exactly one
> org, refuses with 422 when they are a member of none, and
> requires an explicit `organization_id` when they are a member
> of multiple. Non-membership of the chosen org also 422s.
> Cancel-authorization (claimant-only) is unchanged; the
> endpoint URL moved from `DELETE /api/v1/devices/{id}/claim`
> to `DELETE /api/v1/me/claims/{id}` and uses the repo's
> claimant-scoped Cancel — a cross-user cancel attempt
> collapses to 404, same as a random uuid.

### 15.6 Audit

claim.* events stamp `subject_type=device` (matching
`ownership.assign` from slice 5) with `claim_id`,
`claimant_id`, and the relevant relational ids in metadata.
`claim.auto_reject` rides with `reason` set to the AutoRejectReason
string. No `SubjectClaim` was added — keeping the device as the
subject lets queries like "everything that happened to device X"
stay simple.

## 16. Authorization: org DAG + capability RBAC (added 2026-07-24, branch `feat/org-dag-rbac`)

Supersedes the flat two-role membership from §14. Lives in a new
`internal/domain/authz` package; the DAG graph methods live alongside
it in the Postgres store.

**Organization DAG.** Organizations form a directed acyclic graph: an
org may have multiple parents. Edges are `org_edges(parent, child)`;
reachability is a maintained reflexive-transitive closure
`org_closure(ancestor, descendant)`. Cycle-forming edges are rejected
(an edge `(P, C)` is illegal iff `C` already reaches `P`), serialised
by a constant advisory lock so concurrent edge writes can't jointly
form a cycle.

**Semantics.** Roles **cascade down**: a role assigned at org A grants
its capabilities over A and every descendant. Resources **roll up**: a
parent org sees the devices/resources of every descendant (the
visible-org set is the union of descendants-of-or-self over the user's
assignment orgs). The model is purely **additive** — a capability holds
iff some assignment at an ancestor-or-self grants it; there is no deny.

**Types.**
- `Capability{Resource, Action, Key}` — an immutable, seeded catalog
  entry; `Key` is the canonical `resource:action` string.
- `Role{ID, OrgID *uuid.UUID, Key, Name, IsDefault, IsAdminGrant,
  Capabilities}` — `OrgID` nil ⇒ a platform default role (owner, admin,
  operator, viewer; immutable); set ⇒ an org-authored custom role,
  visible only within that org and assignable only within its subgraph.
  `IsAdminGrant` marks the roles that satisfy the effective-admin
  invariant. Operator is scoped to exactly the legacy `member` powers
  (read + device:deploy + deployment abort); group management, claim
  review, claim-key regeneration and device edits are Admin/Owner.
- `Assignment{UserID, OrgID, RoleID, GrantedBy}` — the per-(user, org)
  grant.

**Authorizer service.** `Can(user, orgID, capability)` short-circuits
to allow for `platform_admin` (the global break-glass identity, never
modelled as an assignment), else consults `HasCapabilityAt`.
`VisibleOrgs(user)` returns the roll-up org set. Both are resolved per
request (never cached on the session), so role/edge changes take effect
immediately.

**Effective-admin invariant.** Every org must retain ≥1 *effective*
admin — an active user holding an `is_admin_grant` role at the org or
any ancestor. Guarded on role unassignment/replacement and on edge
removal; the guard fires only when a mutation *newly* strands an org
(had an admin, now none), so a platform-admin-governed org with only
non-admin members is fine. `platform_admin` is the ultimate backstop.

## 17. Invitation (added 2026-07-24)

`internal/domain/invitation`. A minimal, SMTP-free onboarding path
replacing the retired Default-Org auto-join. An org admin invites an
email to a role; the invitee accepts a single-use token
(`Invitation{OrganizationID, Email, RoleID, Status, ExpiresAt}`), which
creates their role assignment. Existing accounts join directly; an
email with no account sets a password at accept time. Tokens are stored
only as SHA-256 digests and expire after seven days. New user creation
is otherwise still platform-admin-only.

## 13. Open domain questions (carried to `10`)

- **Multi-device ownership.** v1 enforces single-owner-per-device. The use case for multi-owner (a household sharing a device) is plausible but not in scope.
- **Group ownership.** v1 owns at the user level. A future "team" or "household" abstraction would sit between user and ownership; not designed in v1.
- **Device-type customization.** v1 takes Mender Server's device_type strings at face value. A future "customer-friendly device type display" is conceivable but not designed.
- **Catalog rollout policies.** v1 has a simple `visible` flag. Future scenarios (gradual rollout to a percentage of end users, channel subscription per user) are plausible.
- **End-user roles beyond plain end-user.** v1 has a single end-user role. Tiered roles (e.g., "household admin" who can assign to other household members) are deferred.
