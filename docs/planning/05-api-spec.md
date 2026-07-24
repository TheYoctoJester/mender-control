# 05 — HTTP API Specification

**Companion to:** `04-domain-model.md`, `06-database-schema.md`, `07-ux-flows.md`.

This document specifies the HTTP API exposed by Mender Control's API server. The API is consumed by Mender Control's own SPA. It is **not** a public integration surface in v1; we do not commit to backwards compatibility for third-party consumers.

The implementer must produce an OpenAPI 3.1 file (`openapi/mender-control.yaml`) consistent with this document, used for client code generation and zod schema derivation. If the OpenAPI file disagrees with this document, the document wins until the document is corrected.

---

## 1. Conventions

### 1.1 Base URL and versioning

All endpoints live under `/api/v1/`. The version segment is mandatory and immutable for v1. We do not anticipate a v2 in v1's lifetime. If a v2 is ever needed, both versions will be served simultaneously during a transition window.

### 1.2 Content type

- Request bodies: `application/json; charset=utf-8` (except `multipart/form-data` for file uploads, which we do not have in v1).
- Response bodies: `application/json; charset=utf-8` for all 2xx and 4xx responses.
- The frontend SPA bundle is served at `/` with `text/html`, with all unmatched non-API paths falling back to `index.html` (SPA history mode).
- Static assets (JS, CSS, images) are served at `/assets/*` with appropriate MIME types and far-future cache headers (the build pipeline produces hashed filenames).

### 1.3 Authentication and CSRF

- Authentication is **session cookie** based. The cookie is named `mc_session`, `HttpOnly`, `Secure`, `SameSite=Strict`, `Path=/`. Its value is the opaque session ID matching `sessions.id`.
- State-changing requests (POST, PUT, PATCH, DELETE) require a CSRF token in the `X-CSRF-Token` header. The token is a server-issued opaque string returned in the `mc_csrf` cookie at session creation; the client echoes it in the header on each state-changing request. Standard double-submit pattern.
- The `mc_csrf` cookie is **not** `HttpOnly` (so client JS can read it) but is `Secure` and `SameSite=Strict`.
- Endpoints that don't require authentication are explicitly marked. Everything else requires a valid session.
- The webhook endpoint (`POST /api/v1/webhooks/mender`) does not use session cookies; it authenticates via HMAC-SHA256 of the body in `X-Men-Signature`. See §13.

### 1.4 Authorization model

Every protected endpoint is scoped to one of three authorization classes:

- **`public`** — no authentication required.
- **`user`** — any authenticated user (end user or customer admin).
- **`admin`** — customer admin only.

Some `user`-scoped endpoints further filter results based on the user's role. For instance, `GET /api/v1/devices` returns all devices for an admin and only owned devices for an end user. These per-endpoint filters are noted explicitly.

There is no fine-grained permission system in v1 beyond these three classes. The role is determined from the session's user record at request time; role changes (which we don't support in v1) would not affect existing sessions until the next sign-in.

> **Revised on 2026-07-24 (org DAG + RBAC overhaul):** The "no fine-grained permission system" stance is superseded for org-scoped endpoints. There are now three enforcement tiers:
>
> - **`platform_admin`** — the global break-glass role (`users.role`). Bypasses every org check; gates the platform-only admin subtree (user management, system config, Mender PAT, channels/listings/releases, impersonation, top-level org create/list). Unchanged.
> - **Capability gate** — every org-scoped route is guarded by `RequireCapability(<capability>, <org-from-URL>)`. A non-platform-admin passes iff a role assigned at that org **or any ancestor** grants the capability (the grant cascades down the DAG). Capabilities are `resource:action` keys from a fixed catalog (`GET /api/v1/capabilities`); default roles (owner/admin/operator/viewer) and org-authored custom roles bundle them. The model is purely additive (grants only, no deny).
> - **Self / always-available** — `/auth/*`, `PATCH /me`, and the `/me/*` endpoints operate on the caller's own resources and need no capability.
>
> Authorization is resolved fresh per request (never cached on the session), so a role or edge change takes effect immediately. `/auth/login`, `/auth/me`, and the impersonation responses carry an `effective_access` map (`{org_id: [capability_key, ...]}`) so the SPA gates its UI on capabilities; `admin_organization_ids` is retained but deprecated. New/changed endpoints are documented in their sections: org hierarchy (`/organizations/{id}/suborgs`, `/parents`, `/ancestors`, `/descendants`, `/children`), roles (`/capabilities`, `/organizations/{id}/roles`), invitations (`/organizations/{id}/invitations`, public `POST /invitations/{token}/accept`, `/me/invitations`), access introspection (`/me/access`, `/users/{id}/access`), and the member endpoints now taking `role_id` instead of `role`. Enforced in `internal/api/middleware/authz.go` + `internal/domain/authz`.

### 1.5 Request validation

- Field types and required-ness are enforced server-side by `validator/v10` on the request DTO. The frontend uses zod schemas derived from the OpenAPI file for client-side validation, but server-side validation is authoritative.
- String fields enforce both length and content where applicable (e.g., email format, color hex).
- Unknown fields in request bodies are **rejected** with HTTP 400 and an `unknown_fields` error code, listing the offending fields. This catches typos and frontend/backend version skew early.
- IDs in path parameters must be valid UUIDs (RFC 4122 v4). Malformed IDs return 400 with `code: invalid_id` before any DB lookup.

### 1.6 Standard response envelope

All 2xx responses return either:
- A single object: `{...resource fields...}`
- A page: `{ "items": [...], "next_cursor": "...", "total": <int|null> }`

There is no top-level `data` envelope. The shape is the resource directly.

All 4xx and 5xx responses return:

```json
{
  "error": {
    "code": "<machine_readable_string>",
    "message": "<human_readable_string>",
    "details": { /* optional, varies by error */ }
  },
  "request_id": "<uuid>"
}
```

`request_id` is generated by request-id middleware on every request and echoed in the `X-Request-ID` response header. The frontend logs it; the backend logs it; the customer reports it for support.

### 1.7 Error codes

A controlled vocabulary. The implementer adds codes to this list when the document is revised; ad-hoc codes are not allowed.

| Code                          | HTTP | Meaning                                                        |
|-------------------------------|------|----------------------------------------------------------------|
| `invalid_request`             | 400  | Generic request parsing error.                                 |
| `validation_failed`           | 400  | Body or query failed validation; details lists field errors.   |
| `unknown_fields`              | 400  | Body contains unknown fields; details lists them.              |
| `invalid_id`                  | 400  | Path parameter is not a valid UUID.                            |
| `unauthenticated`             | 401  | No session or session expired.                                 |
| `csrf_invalid`                | 401  | CSRF token missing or mismatched.                              |
| `forbidden`                   | 403  | Authenticated but lacks the required role.                     |
| `not_found`                   | 404  | Resource does not exist or is not visible to this user.        |
| `conflict`                    | 409  | Operation conflicts with current state.                        |
| `resource_locked`             | 409  | Resource is locked by an in-progress operation (e.g. rotating PAT). |
| `unprocessable_entity`        | 422  | Request well-formed but semantically invalid.                  |
| `rate_limited`                | 429  | Client is being throttled.                                     |
| `internal_error`              | 500  | Server-side error; details intentionally vague.                |
| `service_degraded`            | 503  | A dependency (DB, Mender Server) is unavailable.               |

Exception: `404` for cross-user resource access is intentionally indistinguishable from "doesn't exist." An end user requesting a deployment they don't own gets `404`, not `403`. Rationale: prevents inferring the existence of resources owned by other users.

### 1.8 Pagination

Endpoints that return collections use cursor pagination per `06-database-schema.md` §3. Query parameters:

- `cursor` — opaque string. Empty for the first page.
- `page_size` — integer, default 50, max 1000.
- `sort_by` — endpoint-specific allowlist.
- `sort_dir` — `asc` or `desc`.

Response:

```json
{
  "items": [...],
  "next_cursor": "<opaque>",
  "total": <int|null>
}
```

`total` is `null` for queries where computing the total is expensive (e.g., the global device list at scale). For queries where total is cheap and useful (audit log filtered by user), it's an integer.

### 1.9 Filtering

Filters are query parameters specific to the endpoint. Common ones:

- `status` — filter by status enum.
- `q` — full-text search; the search column is endpoint-defined.
- Endpoint-specific filters listed in each section below.

Filters compose with AND semantics. There is no OR or NOT in v1. If a filter combination is needed that requires more expressive predicates, it's a v1.5 question.

### 1.10 Rate limiting

The API server applies rate limits per session, defaulting to:

- 100 requests/minute for `user`-scoped endpoints.
- 200 requests/minute for `admin`-scoped endpoints.
- 10 requests/minute for `public` authentication endpoints (login, password reset request).

Rate limits are advisory in v1: implemented in-memory per replica (so 4 replicas effectively gives 4x the limit). True multi-replica rate limiting would require Redis or similar; deferred. The implementer adds rate-limiting middleware now; tightening it is a v1.5 task.

429 responses include `Retry-After` (seconds until next allowed request) and `X-RateLimit-Remaining` headers.

### 1.11 Date and time format

All timestamps in JSON responses are ISO 8601 UTC with millisecond precision: `"2026-04-30T12:34:56.789Z"`. The trailing `Z` is required. Requests accept the same format; `Z` and `+00:00` are both accepted on input; non-UTC offsets are rejected.

### 1.12 IDs

UUIDs in JSON responses are lowercase with dashes, RFC 4122 canonical: `"5d3a7e3f-1234-4abc-9def-0123456789ab"`. Requests accept lowercase or uppercase; the server normalizes.

### 1.13 OpenAPI artifacts

The implementer produces the following alongside the code:

- `openapi/mender-control.yaml` — OpenAPI 3.1 spec.
- Backend handlers reference the spec types where ergonomic (via `oapi-codegen` or hand-written DTOs that match).
- Frontend uses `openapi-zod-client` (or equivalent) to generate zod schemas and a typed client at build time.

The OpenAPI spec is the wire contract; this document is the design intent. They must agree.

---

## 2. Authentication endpoints

### 2.1 `POST /api/v1/auth/login` — `public`

Establish a session with email and password.

Request:
```typescript
{
  email: string,         // RFC 5322; lowercased server-side
  password: string,      // 8–256 chars
  remember_me?: boolean  // default false
}
```

Response 200:
```typescript
{
  user: {
    id: UUID,
    email: string,
    display_name: string,
    role: "end_user" | "customer_admin",
  }
}
```

Sets `mc_session` and `mc_csrf` cookies. Session expiration: `system_config.session_duration_seconds` (default 24h), or 30 days if `remember_me: true`.

Errors:
- `401 unauthenticated` — Invalid credentials. The response is identical for "wrong password" and "user does not exist" — no enumeration.
- `403 forbidden` — User exists but is `disabled`.
- `429 rate_limited` — Too many attempts; in-memory per IP.

### 2.2 `POST /api/v1/auth/logout` — `user`

Invalidates the current session. Idempotent.

Request: empty body.

Response 204.

Clears `mc_session` and `mc_csrf` cookies via Set-Cookie with past expiration.

### 2.3 `GET /api/v1/auth/me` — `user`

Returns the current authenticated user. Used by the SPA on bootstrap to determine login state and role.

Response 200:
```typescript
{
  id: UUID,
  email: string,
  display_name: string,
  role: "end_user" | "customer_admin",
  last_login_at: string | null
}
```

### 2.4 `POST /api/v1/auth/password-reset/request` — `public`

Initiates a password reset by sending a token to the user's email. Always returns 204, regardless of whether the email exists. (Prevents enumeration.)

Request:
```typescript
{
  email: string
}
```

Response 204.

The application:
1. If the user exists and is active, generates a 32-byte random token, stores its SHA-256 hash with a 1-hour expiration, and sends an email with the plaintext token in a reset URL.
2. If the user does not exist or is disabled, does nothing visible to the client.
3. Rate-limits per email (1 reset email / 5 minutes) and per IP.

The email-sending mechanism is configured via the standard SMTP env vars; if not configured, the API logs the reset URL at WARNING level (a v1 limitation; production deployments must configure SMTP).

### 2.5 `POST /api/v1/auth/password-reset/confirm` — `public`

Completes password reset.

Request:
```typescript
{
  token: string,         // the plaintext token from the email
  new_password: string   // 8–256 chars
}
```

Response 204.

Errors:
- `400 validation_failed` — Token format or password constraints violated.
- `401 unauthenticated` — Token unknown, expired, or already consumed.

On success: the user's `password_hash` is replaced; all of that user's existing sessions are invalidated.

### 2.6 `POST /api/v1/auth/password` — `user`

Change own password.

Request:
```typescript
{
  current_password: string,
  new_password: string  // 8–256 chars
}
```

Response 204.

On success, all of the user's other sessions are invalidated; the current session remains valid.

---

## 3. User management endpoints (admin)

### 3.1 `GET /api/v1/users` — `admin`

List users. Supports filtering and pagination.

Query parameters:
- `role` — `end_user` or `customer_admin`
- `status` — `active` or `disabled`
- `q` — search across email and display_name
- `cursor`, `page_size`, `sort_by` (`created_at`, `email`, `last_login_at`), `sort_dir`

Response 200: page of users.
```typescript
{
  items: Array<{
    id: UUID,
    email: string,
    display_name: string,
    role: "end_user" | "customer_admin",
    status: "active" | "disabled",
    last_login_at: string | null,
    created_at: string,
    device_count: number  // count of currently-owned devices; 0 for admins
  }>,
  next_cursor: string,
  total: number | null
}
```

### 3.2 `POST /api/v1/users` — `admin`

Create a new user.

Request:
```typescript
{
  email: string,
  display_name: string,
  role: "end_user" | "customer_admin",
  initial_password?: string,    // if omitted, a reset email is sent
  send_welcome_email: boolean   // default true
}
```

Response 201:
```typescript
{
  id: UUID,
  email: string,
  display_name: string,
  role: "end_user" | "customer_admin",
  status: "active",
  created_at: string
}
```

Errors:
- `409 conflict` — Email already in use.
- `422 unprocessable_entity` — Email format invalid; password too weak; etc.

Audit event: `user.create`.

### 3.3 `GET /api/v1/users/{id}` — `admin`

Get a single user by ID.

Response 200: same shape as list item but with full detail (no `device_count`; see `GET /api/v1/users/{id}/devices`).

### 3.4 `PATCH /api/v1/users/{id}` — `admin`

Update user fields. Only `display_name` is mutable in v1. Email is immutable (it's the identity). Role is immutable.

Request:
```typescript
{
  display_name?: string
}
```

Response 200: updated user.

Audit event: `user.update`.

### 3.5 `PUT /api/v1/users/{id}/status` — `admin`

Enable or disable a user.

Request:
```typescript
{
  status: "active" | "disabled"
}
```

Response 200: updated user.

Side effects on disable:
- All existing sessions for the user are invalidated.
- If disabling an admin, prevent the last admin from being disabled (`409 conflict` with `code: last_admin`).
- Existing ownerships and historical deployments remain.

Audit event: `user.disable` or `user.enable`.

### 3.6 `POST /api/v1/users/{id}/password-reset` — `admin`

Admin-initiated password reset for another user. Generates a token and sends the email. Same flow as the user-initiated reset but skips the rate-limiting and "always 204" response shape.

Request: empty body.

Response 204.

Audit event: `user.password_reset_requested`.

### 3.7 `GET /api/v1/users/{id}/devices` — `admin`

Devices currently owned by a user.

Query parameters: same as `GET /api/v1/devices` minus `has_owner` (forced to `true`).

Response: same shape as `GET /api/v1/devices`.

---

## 4. Device endpoints

### 4.1 `GET /api/v1/devices` — `user`

List devices. Filtered by ownership for end users.

Query parameters:
- `status` — device status enum
- `device_type` — exact match
- `has_owner` — `true` / `false` (admin only; ignored for end users)
- `owner_id` — UUID (admin only)
- `q` — full-text search across name, ID, device_type, inventory attrs
- `cursor`, `page_size`, `sort_by` (`created_at`, `last_seen_at`, `name`), `sort_dir`

For end users, `has_owner=true` and `owner_id=<self>` are forced regardless of query parameters.

Response 200:
```typescript
{
  items: Array<{
    id: UUID,
    name: string,
    status: DeviceStatus,
    device_type: string,
    installed_artifact: string,
    last_seen_at: string | null,
    inventory_attrs: Record<string, unknown>,  // selected attributes only; full attrs via GET {id}
    tags: Record<string, string>,
    owner: {                                   // null for unassigned
      id: UUID,
      email: string,
      display_name: string
    } | null,
    created_at: string
  }>,
  next_cursor: string,
  total: number | null
}
```

The `inventory_attrs` field returned in the list view is **trimmed** to a configurable allowlist (default: `device_type`, `mender_client_version`, `os`, `kernel`) to keep response size bounded. Full attributes are available via `GET /api/v1/devices/{id}`.

### 4.2 `GET /api/v1/devices/{id}` — `user`

Get a single device. End users get 404 if they don't own the device.

Response 200:
```typescript
{
  id: UUID,
  name: string,
  status: DeviceStatus,
  device_type: string,
  installed_artifact: string,
  last_seen_at: string | null,
  last_inventory_sync: string,
  inventory_attrs: Record<string, unknown>,    // full
  tags: Record<string, string>,
  owner: { id, email, display_name } | null,
  recent_deployments: Array<{                   // last 10 deployments touching this device
    deployment_id: UUID,
    deployment_name: string,
    status: DeviceDeploymentStatus,
    started_at: string | null,
    finished_at: string | null
  }>,
  created_at: string,
  updated_at: string
}
```

### 4.3 `PATCH /api/v1/devices/{id}` — `user`

Update mutable device fields. End users can update only `name`. Admins can update `name` and `tags`.

Request:
```typescript
{
  name?: string,
  tags?: Record<string, string>  // admin only; merge semantics: provided keys overwrite, others preserved
}
```

Response 200: updated device.

Side effect (admin only, when `tags` provided): if Mender Control is configured to write tags through to Mender Server (a v1.5 feature; off in v1), enqueue a sync job. In v1, tags written through this endpoint are local-only.

Audit events: `device.update`, `device.tag_set`.

### 4.4 `GET /api/v1/devices/{id}/ownership-history` — `admin`

Ownership history for a device.

Response 200:
```typescript
Array<{
  id: UUID,
  owner: { id, email, display_name },
  assigned_at: string,
  assigned_by: { id, email, display_name },
  unassigned_at: string | null,
  unassigned_by: { id, email, display_name } | null,
  notes: string
}>
```

Sorted by `assigned_at` descending.

---

## 5. Ownership endpoints (admin)

### 5.1 `POST /api/v1/ownerships` — `admin`

Assign a device to an end user. Fails if the device is already owned (use reassign for that).

Request:
```typescript
{
  device_id: UUID,
  owner_id: UUID,         // must be a user with role end_user
  notes?: string
}
```

Response 201:
```typescript
{
  id: UUID,
  device_id: UUID,
  owner_id: UUID,
  assigned_at: string,
  assigned_by: UUID,
  notes: string
}
```

Errors:
- `404 not_found` — Device or user does not exist.
- `409 conflict` — Device is already owned. Use the reassign endpoint.
- `422 unprocessable_entity` — User is not an end user, or is disabled.

Audit event: `ownership.assign`.

### 5.2 `PUT /api/v1/ownerships/by-device/{device_id}` — `admin`

Reassign a device to a different owner (atomic unassign + assign).

Request:
```typescript
{
  new_owner_id: UUID,
  notes?: string
}
```

Response 200: the new ownership record (same shape as `POST` response).

Errors:
- `404 not_found` — Device does not exist.
- `409 conflict` — Device is currently unassigned. Use POST instead.

Audit event: `ownership.reassign`.

### 5.3 `DELETE /api/v1/ownerships/by-device/{device_id}` — `admin`

Unassign a device.

Response 204.

Errors:
- `404 not_found` — Device does not exist or is not currently owned.

Audit event: `ownership.unassign`.

---

## 6. Catalog endpoints

### 6.1 `GET /api/v1/catalog` — `user`

List catalog entries. End users see only `visible=true AND published_at IS NOT NULL` entries that are compatible with at least one of their owned devices. Admins see everything.

Query parameters:
- `channel` — `stable`, `beta`, `internal` (admin only for `internal`)
- `device_type` — entries compatible with this device type
- `visible` — admin only
- `published` — admin only; `true`/`false`/`all`
- `q` — search across name and description
- `cursor`, `page_size`, `sort_by` (`created_at`, `name`, `published_at`), `sort_dir`

Response 200: page of catalog entries.

```typescript
{
  items: Array<{
    id: UUID,
    name: string,
    mender_release_name: string,
    description: string,
    changelog: string,
    channel: "stable" | "beta" | "internal",
    visible: boolean,        // admins see this; for end users always true
    device_types: string[],
    published_at: string | null,
    published_by: { id, email, display_name } | null,
    compatible_owned_device_count: number,  // for end users; total compatible across user's fleet
    created_at: string
  }>,
  next_cursor: string,
  total: number | null
}
```

### 6.2 `GET /api/v1/catalog/{id}` — `user`

Get a single catalog entry. End users get 404 if not visible/published or not compatible.

Response 200: same shape as list item.

### 6.3 `POST /api/v1/catalog` — `admin`

Create a catalog entry referencing a Mender release.

Request:
```typescript
{
  name: string,
  mender_release_name: string,    // must exist in Mender Server (validated)
  description?: string,
  changelog?: string,
  channel: "stable" | "beta" | "internal",
  visible?: boolean,              // default false (creates as draft)
  device_types?: string[]         // if omitted, derived from Mender release on creation
}
```

Response 201: the created entry.

Validation:
- `mender_release_name` must reference an existing Mender release. The handler enqueues a synchronous lookup against Mender Server; cache hit serves immediately, miss waits up to 3s before timing out and rejecting.
- `device_types`, if supplied, must be a subset of the Mender release's `device_types_compatible`.

Errors:
- `404 not_found` — Mender release does not exist.
- `409 conflict` — A catalog entry already exists for this Mender release.

Audit event: `catalog.create`.

### 6.4 `PATCH /api/v1/catalog/{id}` — `admin`

Update a catalog entry. `mender_release_name` is immutable post-creation (creates a new entry instead).

Request:
```typescript
{
  name?: string,
  description?: string,
  changelog?: string,
  channel?: "stable" | "beta" | "internal",
  visible?: boolean,
  device_types?: string[]
}
```

Response 200: updated entry.

Audit event: `catalog.update`.

### 6.5 `POST /api/v1/catalog/{id}/publish` — `admin`

Publish or unpublish a catalog entry.

Request:
```typescript
{
  publish: boolean
}
```

Response 200: updated entry.

`publish: true` sets `published_at = now()`, `published_by = current_user_id`. `publish: false` sets both back to null (unpublishing).

Audit event: `catalog.publish` or `catalog.unpublish`.

### 6.6 `DELETE /api/v1/catalog/{id}` — `admin`

Delete a catalog entry. Forbidden if any deployment references it.

Response 204.

Errors:
- `409 conflict` — Entry has historical deployments. Unpublish instead.

Audit event: `catalog.delete`.

---

## 7. Deployment endpoints

### 7.1 `GET /api/v1/deployments` — `user`

List deployments. End users see only their own; admins see all, with optional `initiated_by` filter.

Query parameters:
- `status` — deployment status enum
- `catalog_entry_id` — UUID
- `initiated_by` — UUID (admin only)
- `created_after`, `created_before` — ISO 8601 timestamps
- `cursor`, `page_size`, `sort_by` (`created_at`, `started_at`, `finished_at`), `sort_dir`

Response 200:
```typescript
{
  items: Array<{
    id: UUID,
    name: string,
    initiated_by: { id, email, display_name },
    catalog_entry: { id, name, mender_release_name },
    status: DeploymentStatus,
    statistics: AggregatedStatistics,
    target_device_count: number,
    chunk_count: number,
    started_at: string | null,
    finished_at: string | null,
    aborted_at: string | null,
    created_at: string
  }>,
  next_cursor: string,
  total: number | null
}
```

### 7.2 `POST /api/v1/deployments` — `user`

Create a deployment.

Request:
```typescript
{
  name: string,
  catalog_entry_id: UUID,
  target_device_ids: UUID[]    // 1..1000000; end users limited to their own devices
}
```

The handler:
1. Validates the catalog entry exists, is visible to the user (if end user), and is published.
2. Validates each device ID exists, is `accepted`, and (for end users) is owned by the requester.
3. Validates each device's `device_type` is in the catalog entry's `device_types`.
4. Resolves the catalog entry to a `mender_release_name`.
5. Inserts the `deployments` row with `status=pending`, `target_device_ids` frozen, `chunk_size` from system config.
6. Inserts N `mender_deployments` rows, one per chunk, with `creation_status=pending_create`.
7. Enqueues a `deployment_create` job for each chunk.
8. Returns 201 with the deployment's full state.

Response 201:
```typescript
{
  id: UUID,
  name: string,
  status: "pending",
  target_device_count: number,
  chunk_count: number,
  /* other fields as in list item */
}
```

Errors:
- `400 validation_failed` — Empty target list, name too long, etc.
- `404 not_found` — Catalog entry or device(s) not visible to user.
- `422 unprocessable_entity` — Devices incompatible with catalog entry; mixed-status devices.

Audit event: `deployment.create`.

### 7.3 `GET /api/v1/deployments/{id}` — `user`

Get a single deployment. End users get 404 if not their own.

Response 200:
```typescript
{
  id: UUID,
  name: string,
  initiated_by: { id, email, display_name },
  catalog_entry: { id, name, mender_release_name, channel },
  status: DeploymentStatus,
  statistics: AggregatedStatistics,
  target_device_count: number,
  chunk_count: number,
  chunks: Array<{
    id: UUID,
    chunk_index: number,
    chunk_total: number,
    mender_deployment_id: string | null,
    creation_status: "pending_create" | "created" | "create_failed",
    creation_error: string,
    statistics: AggregatedStatistics,
    last_polled_at: string | null
  }>,
  started_at: string | null,
  finished_at: string | null,
  aborted_at: string | null,
  aborted_by: { id, email, display_name } | null,
  created_at: string
}
```

### 7.4 `GET /api/v1/deployments/{id}/devices` — `user`

Per-device statuses for a deployment.

Query parameters:
- `status` — filter by per-device status
- `cursor`, `page_size`, `sort_by` (`updated_at`, `device_id`), `sort_dir`

Response 200:
```typescript
{
  items: Array<{
    device: { id, name, device_type, status: DeviceStatus | null }, // device.status null if device deleted
    deployment_status: DeviceDeploymentStatus,
    sub_state: string,
    started_at: string | null,
    finished_at: string | null,
    chunk_index: number
  }>,
  next_cursor: string,
  total: number | null
}
```

### 7.5 `POST /api/v1/deployments/{id}/abort` — `user`

Abort a deployment. End users can only abort their own.

Request: empty body.

Response 200: the updated deployment (status=`aborted` once propagation completes; in the immediate response, status may still be `in_progress` and the operation is async).

Behavior:
- Synchronously: mark the deployment `aborted_at`, `aborted_by`, and enqueue an `abort` job per still-running chunk.
- The worker calls `PUT /deployments/{mender_id}/status` with `{"status": "aborted"}` per chunk.
- Status transitions to `aborted` once all chunks have terminal status.

Errors:
- `409 conflict` — Deployment already in terminal status.

Audit event: `deployment.abort`.

---

## 8. Audit log endpoints (admin)

### 8.1 `GET /api/v1/audit` — `admin`

List audit events.

Query parameters:
- `from`, `to` — ISO 8601 timestamps
- `actor_id` — UUID
- `action` — exact action string
- `subject_type`, `subject_id` — for filtering by affected entity
- `severity` — `info`, `warning`, `error`
- `cursor`, `page_size`, `sort_dir` (`asc` or `desc`; default `desc`)

`sort_by` is fixed at `occurred_at`; not configurable.

Response 200: page of audit events.
```typescript
{
  items: Array<{
    id: UUID,
    occurred_at: string,
    actor: { id: UUID, email: string, display_name: string } | null,  // null for system actions
    action: string,
    subject: { type: string, id: string },
    severity: "info" | "warning" | "error",
    metadata: Record<string, unknown>
  }>,
  next_cursor: string,
  total: number | null
}
```

The audit log endpoint enforces a maximum date-range of 90 days per request (configurable). Wider queries must be paginated across multiple requests.

---

## 9. System configuration endpoints (admin)

### 9.1 `GET /api/v1/system/config` — `admin`

Returns current system configuration. Sensitive fields (PAT, webhook secret) are masked.

Response 200:
```typescript
{
  mender: {
    server_url: string,
    pat_state: "unconfigured" | "valid" | "expiring_soon" | "expiring_imminent" | "invalid" | "unknown",
    pat_expires_at: string | null,
    pat_last_verified_at: string | null,
    webhook_configured: boolean
  },
  branding: {
    primary_color: string,    // "#rrggbb"
    logo_url: string,
    product_name: string
  },
  operational: {
    poll_base_interval_seconds: number,
    device_sync_interval_seconds: number,
    audit_retention_days: number,
    session_duration_seconds: number
  },
  updated_at: string,
  updated_by: { id, email, display_name } | null
}
```

### 9.2 `PATCH /api/v1/system/config` — `admin`

Update system configuration (excluding the PAT and webhook secret, which have dedicated endpoints).

Request:
```typescript
{
  branding?: { primary_color?: string, logo_url?: string, product_name?: string },
  operational?: {
    poll_base_interval_seconds?: number,
    device_sync_interval_seconds?: number,
    audit_retention_days?: number,
    session_duration_seconds?: number
  }
}
```

Response 200: full config (same as GET).

Audit event: `system.config_change`.

### 9.3 `GET /api/v1/system/status` — `admin`

System health and status panel. Aggregates information for the customer-admin's monitoring.

Response 200:
```typescript
{
  mender: {
    pat_state: PATState,
    pat_expires_at: string | null,
    last_successful_call_at: string | null,
    consecutive_errors: number,
    rate_limit_events_last_hour: number
  },
  webhook: {
    configured: boolean,
    last_event_received_at: string | null,
    invalid_signatures_last_hour: number
  },
  workers: {
    in_flight_jobs: number,
    failed_jobs_last_hour: number,
    deployment_creation_lag_seconds: number,    // age of oldest pending_create
    polling_lag_seconds: number                 // age of oldest overdue poll
  },
  database: {
    connected: boolean,
    pool_in_use: number,
    pool_idle: number
  }
}
```

### 9.4 `POST /api/v1/system/mender/test` — `admin`

Probe Mender Server reachability and PAT validity. Used during bootstrap and PAT rotation.

Request:
```typescript
{
  // If supplied, test with these values without persisting them.
  // If omitted, test with the current persisted PAT.
  server_url?: string,
  pat?: string
}
```

Response 200:
```typescript
{
  reachable: boolean,
  identity: { email: string, id: UUID } | null,
  plan: "enterprise" | "professional" | "os" | "unknown" | null,
  permissions: {
    devices_read: boolean,
    deployments_create: boolean,
    releases_read: boolean,
    auditlogs_read: boolean
  },
  errors: string[]
}
```

This is a **read-only probe**; it does not store or modify anything. Used by the bootstrap UX before the admin commits the PAT.

### 9.5 `PUT /api/v1/system/mender/pat` — `admin`

Set or replace the Mender Server PAT.

Request:
```typescript
{
  pat: string,           // the plaintext PAT
  server_url?: string    // optional; if omitted, keeps existing
}
```

Response 200:
```typescript
{
  pat_state: PATState,
  pat_expires_at: string,
  pat_last_verified_at: string
}
```

The handler:
1. Validates the PAT and server URL via the same logic as the test endpoint.
2. On success: encrypts the PAT, atomically replaces `mender_pat_secret`, updates `system_config`.
3. Enqueues an immediate device-sync to verify end-to-end.

Errors:
- `422 unprocessable_entity` — PAT validation failed; details list the missing permissions.

Audit event: `pat.configure`.

### 9.6 `POST /api/v1/system/mender/pat/rotate` — `admin`

Trigger immediate PAT rotation. Manual variant of the automatic flow.

Request: empty body.

Response 202: rotation has started; check status via `GET /system/status`.

```typescript
{
  rotation_id: UUID,    // for correlation in audit log
  expected_completion: string  // ISO 8601 timestamp
}
```

Errors:
- `409 resource_locked` — A rotation is already in progress.

Audit event: `pat.rotate`.

### 9.7 `PUT /api/v1/system/mender/webhook-secret` — `admin`

Set or replace the webhook shared secret.

Request:
```typescript
{
  secret: string    // 32+ chars recommended
}
```

Response 204.

Audit event: `system.config_change` with subject_type=`webhook_secret`.

---

## 10. Health endpoints

### 10.1 `GET /healthz` — `public`

Liveness probe. Returns 200 if the process is alive. Does not check dependencies.

Response: `{"status": "ok"}`

### 10.2 `GET /readyz` — `public`

Readiness probe. Returns 200 if the process is ready to serve traffic, else 503.

Checks:
- Database connection successful (with a short timeout).
- Migrations applied (no pending migrations).
- For the API server: River client initialized.

Response when ready: `{"status": "ok"}`
Response when not ready: `{"status": "not_ready", "reason": "..."}`

### 10.3 `GET /metrics` — `public` (port-restricted)

Prometheus metrics endpoint. Exposed on a separate port (default 9090) restricted to the cluster's monitoring scope. Not on the public API surface.

---

## 11. CSRF token endpoint

### 11.1 `GET /api/v1/auth/csrf` — `user`

Refresh the CSRF token without ending the session. Useful if the client lost its `mc_csrf` cookie.

Response 200:
```typescript
{
  csrf_token: string
}
```

Sets a fresh `mc_csrf` cookie. The previous CSRF token remains valid until session end (rotation could be added later but isn't necessary in v1).

---

## 12. SPA fallback

Any request to `GET /` or any unmatched non-API path returns the SPA `index.html`. The SPA is responsible for client-side routing.

Static assets matching `/assets/*` are served with `Cache-Control: public, max-age=31536000, immutable` (filenames are content-hashed by the build). `index.html` is served with `Cache-Control: no-store` to ensure fresh routing.

---

## 13. Webhook receiver

### 13.1 `POST /api/v1/webhooks/mender` — `public` (HMAC-authenticated)

Receives Mender Server's webhook events. Authenticated via `X-Men-Signature` header containing HMAC-SHA256 of the raw body, with the configured shared secret as key.

The handler:
1. Reads the raw body.
2. Computes expected signature using `system_config.mender_webhook_secret` (decrypted at startup, cached).
3. Constant-time compares with `X-Men-Signature`.
4. On mismatch: `401 csrf_invalid` (reusing the auth-error code; details intentionally vague). Increment `webhook.invalid_signatures` metric.
5. Parse JSON; identify event type. v1 supports:
   - `device-status-changed` — enqueue a `device_sync` job for the device.
   - `device-inventory-changed` — enqueue a `device_sync` job for the device.
   Unknown event types are logged at INFO and acknowledged with 200 (Mender may add events; we don't want to fail those).
6. Return 200 immediately. Body: `{"ok": true}`.

The handler **must** complete in under 1 second on the happy path. No DB transaction; the enqueue is a single insert into the River jobs table, which is fast.

Idempotency: the job kind for `device_sync` is debounced per device — if a sync is already pending for the device, the new event is dropped. Mender Server may retry on non-2xx; on 2xx it does not retry, so debouncing is acceptable.

---

## 14. Cross-cutting middleware order

Middleware is applied in this order on every API request:

1. **Request ID** — generates UUID, sets `X-Request-ID` response header.
2. **Logging** — structured access log on response.
3. **Recovery** — recovers from panics, logs, returns `500 internal_error`.
4. **Security headers** — `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `Strict-Transport-Security: max-age=31536000; includeSubDomains` (in production).
5. **CORS** — denied by default (no cross-origin API access in v1; the SPA is same-origin). Webhook endpoint exempt.
6. **Rate limiting** — per session or per IP, by class.
7. **CSRF** — enforced on state-changing methods after authentication.
8. **Authentication** — session lookup; populates request context.
9. **Authorization** — per-route check against the route's class.
10. **Handler**.

Webhook endpoint skips the CSRF and authentication middleware (it has its own authentication).

---

## 14a. Image uploads (added 2026-05-14)

> Inline revision rather than a full §-by-§ rewrite because the API
> footprint is narrow and self-similar across five subjects.

A single `uploaded_image` row holds the bytes of any image displayed
by the SPA (branding logo + per-entity avatars). All inputs are
re-encoded server-side to PNG. Reads are public and content-addressed;
writes are gated per-subject. See `06-database-schema.md` §9 revision
for the table shape and `04-domain-model.md` §3 / §5 / §14 for the
`ImageID *uuid.UUID` fields on the entities.

Endpoints:

| Method | Path | Auth |
|---|---|---|
| `GET` | `/api/v1/images/{id}` | public |
| `PUT` / `DELETE` | `/api/v1/system/branding-logo` | platform admin |
| `PUT` / `DELETE` | `/api/v1/organizations/{id}/image` | platform admin OR org admin of `{id}` |
| `PUT` / `DELETE` | `/api/v1/devices/{id}/image` | platform admin OR org admin of device's org OR active owner |
| `PUT` / `DELETE` | `/api/v1/channels/{id}/image` | platform admin |
| `PUT` / `DELETE` | `/api/v1/listings/{id}/image` | platform admin |

`GET /api/v1/images/{id}`:

- `200 OK` with the bytes. `Content-Type: image/png`,
  `Content-Length`, `ETag: "<image_id>"`, and
  `Cache-Control: public, max-age=31536000, immutable`. The LoginPage
  relies on the no-auth gate to render the brand logo pre-session.
- `304 Not Modified` when `If-None-Match` matches the ETag (the id).
- `404 Not Found` for an unknown id.

`PUT` endpoints accept `multipart/form-data` with a `file` part. The
body is bounded at **2 MiB** by `http.MaxBytesReader`; the
`internal/imageio` pipeline sniffs MIME (allowlist:
`image/png`, `image/jpeg`, `image/gif`, `image/webp`), decodes,
downscales to a max edge (**512 px** for entity avatars, **1024 px**
for the branding logo), and re-encodes as PNG. The successful
response body is `{ id, url, mime, size_bytes, width, height }` where
`url == "/api/v1/images/<id>"`. Identical bytes dedup by sha256 to
the same `id`.

Error mapping on `PUT`:

| Status | Code | Trigger |
|---|---|---|
| `400 Bad Request` | `invalid_request` | multipart body without a `file` part |
| `413 Payload Too Large` | `unprocessable_entity` | body > 2 MiB |
| `415 Unsupported Media Type` | `unprocessable_entity` | MIME sniff fails the allowlist |
| `422 Unprocessable Entity` | `unprocessable_entity` | decoder rejects the bytes after the sniff |

`DELETE` returns `204 No Content`. Idempotent — deleting an image on
an entity that already has none is still a 204.

The branding-logo upload writes `/api/v1/images/<id>` into the
existing `system_config.branding_logo_url` so the
`PATCH /api/v1/system/config` external-URL path (§9) keeps working
unchanged. Setting `logo_url` to an external URL replaces an
upload-based one; uploading replaces an external one.

Device-image authorization collapses every "not allowed" branch to
`404 Not Found`, mirroring the claim-accept inline check; this avoids
leaking device-id existence to unauthorised callers.

New audit actions (`severity=info`; metadata carries `image_id`,
`mime`, `size_bytes`, `width`, `height`, `sha256` on `_set` events;
`previous_image_id` or `previous_logo_url` on `_clear`):

| Action | Subject type |
|---|---|
| `branding.logo_set` / `branding.logo_clear` | `system` |
| `organization.image_set` / `organization.image_clear` | `organization` |
| `device.image_set` / `device.image_clear` | `device` |
| `channel.image_set` / `channel.image_clear` | `channel` |
| `listing.image_set` / `listing.image_clear` | `catalog_entry` |

`OrganizationResponse`, `DeviceItem`, `ChannelResponse`, and
`ListingResponse` (§§4–6) gain `image_url: string | null` —
`/api/v1/images/<image_id>` when set, `null` otherwise.
`BrandingResponse.logo_url` was already present in §9.

## 14b. Role-scoped dashboards (added 2026-05-14)

> Sibling to the platform-admin `/api/v1/admin/overview` in §13:
> aggregator endpoints that back the org-admin and regular-user
> landing pages introduced in slice 14.6.

The post-login redirect sends each role to its dashboard:

- `platform_admin` → `/overview` (existing `/api/v1/admin/overview`)
- `regular` with `admin_organization_ids` non-empty → `/dashboard`
  (new `/api/v1/org-overview`)
- `regular` with no admin memberships → `/me/dashboard`
  (new `/api/v1/me/overview`)

Both new endpoints require authentication only — no role gate —
and return scoped data based on the actor's session. A regular
user calling `/api/v1/org-overview` without admin memberships
receives a zeroed payload with `admin_org_count = 0`; the SPA
reads that as the "no admin scope, render empty state" signal
rather than as a 403. Mirrors the `/me/inbox` shape from §11.

### 14b.1 `GET /api/v1/org-overview` — `user`

```jsonc
{
  "devices": {
    "total": 38, "accepted": 32, "pending": 4,
    "rejected": 1, "preauthorized": 1, "noauth": 0
  },
  "device_types": [
    { "device_type": "raspberrypi4", "count": 24 },
    { "device_type": "nuc",          "count": 9 },
    { "device_type": "esp32",        "count": 5 }
  ],
  "pending_claims_count": 3,
  "recent_deployments": [ /* DeploymentItem[] — last 5 caller-initiated */ ],
  "admin_org_count": 2,
  "generated_at": "2026-05-14T12:34:56Z"
}
```

Counts aggregate across every org the caller admins. Platform
admins implicitly admin every org. `device_types` is bounded to
the top 8 most populous types (deeper tail is collapsed on the
SPA side or just omitted).

### 14b.2 `GET /api/v1/me/overview` — `user`

```jsonc
{
  "devices": {
    "total": 3, "accepted": 3, "pending": 0,
    "rejected": 0, "preauthorized": 0, "noauth": 0
  },
  "pending_claims_count": 1,
  "recent_deployments": [ /* DeploymentItem[] — last 5 caller-initiated */ ],
  "generated_at": "2026-05-14T12:34:56Z"
}
```

Device counts are scoped via the `ownerships` partial-unique
index (`owner_id = caller AND unassigned_at IS NULL`).
`pending_claims_count` counts the caller's own outstanding
claims. The card has no device-types section because regular
users typically hold a handful of devices — the breakdown
wouldn't add information.

### 14b.3 Recent-deployments scope

The `recent_deployments` arrays on both endpoints are scoped to
deployments the *caller* initiated (`initiated_by_user_id =
actor.id`). "Deployments hitting any device in my org" would
need a GIN index on `deployments.target_device_ids` and a per-
load JSONB containment scan; not worth the cost for a 5-row
card. The SPA labels the card "Your recent deployments" to make
the scope explicit.

### 14b.4 Drill-down contract

The dashboards link into the existing list pages with the filter
encoded in the URL query string:

- Fleet status row → `/devices?status=<status>` or
  `/me/devices?status=<status>`
- Device-type row → `/devices?device_type=<type>`
- Pending-claims card → `/inbox` (org admin) or `/me/devices`
  (regular user; the existing PendingClaimsCard panel lives there)

The two device list pages honour both query parameters via the
slice-14.6 `useUrlFilter` hook — the dashboards arrive pre-
filtered and the browser back button restores the dashboard.

## 15. Open API questions (carried to `10`)

- **WebSocket or SSE for real-time deployment progress.** v1 polls (the SPA refetches on a 5–15s interval depending on view). v1.5 candidate.
- **Bulk endpoints.** `POST /api/v1/ownerships/bulk` for admin onboarding hundreds of devices at once. Not in v1; admins use the single endpoint repeatedly or import via CSV (also not in v1).
- **Export endpoints.** Audit log CSV export, deployment history export. Not in v1.
- **Device commands.** Restart, reconfigure, etc. Not in v1; consumers go to Mender Server directly.
- **Deeper search.** Multi-attribute search with logical operators. Not in v1.
