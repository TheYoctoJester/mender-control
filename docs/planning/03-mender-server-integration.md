# 03 — Mender Server Integration

**Companion to:** `00-research-findings.md`, `02-architecture.md`, `04-domain-model.md`.

This document describes everything Mender Control's backend does to interact with Mender Server. It is the riskiest subsystem in v1 and is given dedicated treatment for that reason.

The integration layer is a single Go package at `internal/mender`. It is imported only by `internal/worker`. The API server never imports it. This is enforced by an `internal/` boundary check in CI.

---

## 1. Prerequisites and bootstrap

### 1.1 Hard prerequisites at the Mender Server side

Before Mender Control can be useful, the customer's Mender Server tenant must satisfy:

1. **Plan is Mender Enterprise.** Verified at bootstrap by calling `GET /api/management/v1/tenantadm/tenants/me` (or the equivalent plan-introspection endpoint) and checking that RBAC and v2 deployments are available. If not, Mender Control's bootstrap aborts with a clear error.
2. **A dedicated service user exists.** Named conventionally `mender-control-service@<customer-domain>`. Mender Control checks for the user but does not create it; the customer admin creates it manually as part of the bootstrap walkthrough.
3. **A custom RBAC role exists** named `mender-control-service`, attached to the service user. The required permissions are listed in §2 below.
4. **A PAT exists** minted under the service user, with name `mender-control` (or any name matching a configurable regex; the default is exact match). Maximum allowed expiration: 1 year.
5. **(Optional, recommended) A webhook integration exists** in Mender Server pointing at Mender Control's `/api/v1/webhooks/mender` endpoint, with a shared secret matching the one Mender Control was configured with.

If (5) is not configured, Mender Control falls back to time-based polling for device-state sync. The fallback is clearly indicated in the customer-admin UI as "webhook not configured — using polling fallback."

### 1.2 Bootstrap UX flow

The customer admin's bootstrap workflow is fully documented in `07-ux-flows.md` §3.

> **Note for the first implementation iteration:** `07-ux-flows.md` is not yet written. The integration layer's bootstrap-related responsibilities listed below are sufficient to implement the backend pieces of bootstrap (the API endpoints in `05-api-spec.md` §9 and the workers behind them). The customer-admin UI flow that drives those endpoints will be specified in `07` once SPA work begins. The implementer should treat this section as the contract the eventual UI must satisfy.

The integration-layer's responsibilities during bootstrap are:

1. Accept the Mender Server URL, the PAT, and the optional webhook secret from the customer admin via the system configuration UI.
2. Verify the URL is reachable and serves a Mender Server (probe: `GET /api/management/v1/useradm/users/me` and check the user identity).
3. Verify the PAT belongs to a user with the expected role permissions (probe each required permission category).
4. Verify the tenant plan is Enterprise (probe: any v2 endpoint or RBAC endpoint; 403 indicates non-Enterprise).
5. Persist the PAT (encrypted at rest, see `02-architecture.md` §8).
6. Schedule the first device sync.
7. If a webhook secret was provided, persist it and instruct the admin to register the webhook in Mender Server.

Bootstrap is **idempotent**: re-running it with the same values is a no-op; with new values, it replaces the configuration after the same validation. The previous PAT is **not** automatically revoked on Mender Server side during reconfiguration; the admin is told to revoke it manually if appropriate. (Rationale: Mender Control should not destroy credentials on the assumption it understands the admin's intent.)

## 2. Required Mender Server permissions

The custom RBAC role `mender-control-service` must grant exactly these permissions, no more, no less. This is the principle of least privilege applied to the dedicated service user.

| Mender Server resource | Permission level | Why                                                                                         |
|------------------------|------------------|---------------------------------------------------------------------------------------------|
| Devices                | Read             | List and inspect devices, fetch inventory.                                                  |
| Device Group Management | Read             | Read device groups (for cross-checking ownership tags if used).                            |
| Device Group Management | Deploy           | Create deployments to device subsets.                                                       |
| Releases               | Read             | List and inspect Mender artifacts and releases.                                             |
| Audit log              | Read             | Optional; used for cross-referencing if Mender Control's audit log is ever questioned.     |
| User management        | (none)           | Mender Control does not create or modify Mender Server users.                              |
| Configure              | (none)           | Out of scope; we do not use Mender Configure.                                               |
| Connect (troubleshoot) | (none)           | Out of scope.                                                                               |
| Releases tag-scoping   | (recommended)    | If the customer admin tags releases (e.g., `customer-visible`), the role can be scoped accordingly to prevent Mender Control from seeing internal-only releases. |

Mender Control's bootstrap probe verifies the first four rows. If any are missing, bootstrap fails with a precise error naming the missing permission.

## 3. PAT lifecycle

The PAT is the single most fragile thing in the integration. This section is exhaustive.

### 3.1 PAT states

A PAT, from Mender Control's point of view, has the following states:

- `unconfigured` — no PAT has been provided yet (initial state at first deploy).
- `valid` — PAT is configured, last verified successful, expiration > 30 days away.
- `expiring_soon` — PAT is configured and verified, but expiration < 30 days away.
- `expiring_imminent` — expiration < 7 days away. Customer admin sees a high-priority alert.
- `invalid` — last call returned 401 from Mender Server. Could be: expired, revoked due to plan change, or the user was disabled in IdP.
- `unknown` — last call failed for non-401 reasons (network, 5xx). Distinct from `invalid` because no rotation should be attempted.

State transitions are evaluated by the PAT health worker (job kind: `pat_health_check`), which runs every 10 minutes. State is persisted in `system_config.mender_pat_state` and exposed via the system-status API.

### 3.2 Rotation

PAT rotation is **automatic** when the state is `valid` and expiration is between 60 and 30 days away. Algorithm:

1. Worker calls `POST /api/management/v1/useradm/settings/tokens` with a name like `mender-control-rotation-<unix_ts>` and `expires_in: 31536000` (1 year, the maximum). Authenticated via the current PAT.
2. New PAT is returned in the response body. (Mender Server returns the token plaintext only at creation time.)
3. New PAT is encrypted and stored as `mender_pat_pending` in the system_config table.
4. Worker performs a verification call (`GET /useradm/users/me`) using the new PAT.
5. On success, the new PAT becomes `mender_pat_active`; the old PAT is moved to `mender_pat_revoking`.
6. Worker calls `DELETE /api/management/v1/useradm/settings/tokens/{old_pat_id}` to revoke the old PAT.
7. On success, `mender_pat_revoking` is cleared.

If any step fails:
- Step 1 failure: log, retry on next health check.
- Step 4 failure: clear `mender_pat_pending`, log, alert. Old PAT remains active.
- Step 6 failure: leave `mender_pat_revoking` set with a `revoke_attempts` counter; retry up to N times before giving up and surfacing as an alert (the customer admin can revoke manually in the Mender UI).

The PAT ID needed in step 6 is captured at step 1 (it is in the response body alongside the token plaintext).

### 3.3 Recovery (PAT became invalid unexpectedly)

When state becomes `invalid`:

1. Workers stop processing jobs that require the PAT (deployment creation, device sync, status polling). Existing data in PostgreSQL continues to be served read-only by the API server.
2. The customer-admin UI surfaces a high-priority alert with a guided recovery flow:
   a. Verify in Mender Server that the service user still exists and has the role.
   b. Generate a new PAT in Mender Server (manual, since the old one is dead and cannot be used to mint a new one through the API).
   c. Paste the new PAT into Mender Control's system configuration.
3. Mender Control re-runs the bootstrap probes. On success, state returns to `valid` and queued jobs resume.
4. **End users see a banner**: "System is updating; some operations may be delayed." Their existing devices and historical deployments remain visible.

The recovery flow is a v1 feature, not deferred. PAT invalidation will happen — at least when customers upgrade or change Mender add-ons — and graceful recovery is required for production operation.

### 3.4 Manual rotation

The customer admin can also rotate the PAT manually from the system configuration UI at any time. The workflow is identical to automatic rotation (§3.2) but triggered on demand. Useful when the customer admin suspects the PAT has leaked and wants to invalidate it immediately.

### 3.5 PAT events

Mender Server emits an email to the service user's email address on every PAT management event (creation, revocation). The bootstrap UX explicitly mentions this so the customer admin can route those emails appropriately or expect them.

## 4. Endpoint usage map

The exhaustive list of Mender Server endpoints Mender Control calls. If an endpoint is not on this list, the integration layer does not call it. The implementer is not authorized to add endpoints to this list silently — adding an endpoint is a design decision and goes through `10-deferred-and-open-questions.md`.

### 4.1 Bootstrap and identity

| Method | Path                                                  | Purpose                                              |
|--------|-------------------------------------------------------|------------------------------------------------------|
| GET    | `/api/management/v1/useradm/users/me`                 | Probe: identity of the PAT-owning user.              |
| GET    | `/api/management/v2/devauth/devices/count`            | Probe: tenant has devices; PAT can read them.        |

### 4.2 PAT lifecycle

| Method | Path                                                                         | Purpose                              |
|--------|------------------------------------------------------------------------------|--------------------------------------|
| POST   | `/api/management/v1/useradm/settings/tokens`                                 | Create new PAT (rotation).           |
| GET    | `/api/management/v1/useradm/settings/tokens`                                 | List PATs (for cleanup of orphans).  |
| DELETE | `/api/management/v1/useradm/settings/tokens/{id}`                            | Revoke PAT (rotation cleanup).       |

### 4.3 Devices and inventory

| Method | Path                                                                | Purpose                                                                |
|--------|---------------------------------------------------------------------|------------------------------------------------------------------------|
| GET    | `/api/management/v2/devauth/devices`                                | Paginated device list. Used by device-sync.                            |
| GET    | `/api/management/v2/devauth/devices/{id}`                           | Single device detail.                                                  |
| GET    | `/api/management/v1/inventory/devices`                              | Inventory data (paginated). Used by device-sync.                       |
| GET    | `/api/management/v1/inventory/devices/{id}`                         | Single device inventory.                                               |
| POST   | `/api/management/v2/inventory/filters/search`                       | (Enterprise) Filter-based device search. Used for fleet-rollup queries.|
| PUT    | `/api/management/v1/inventory/devices/{id}/tags`                    | Set tags on a device (e.g., `mc_owner_id`). Used optionally.            |

### 4.4 Releases and artifacts

| Method | Path                                                          | Purpose                              |
|--------|---------------------------------------------------------------|--------------------------------------|
| GET    | `/api/management/v1/deployments/deployments/releases`         | List releases. The slice-7.5 worker syncs the local cache from this. The artifacts list embedded on each release is also used (slice 14) to discover artifact IDs for the standalone-install download flow. |
| GET    | `/api/management/v1/deployments/deployments/releases?name=<n>` | Filtered to a single release by name. Used by the listing-artifact handler at request time. |
| GET    | `/api/management/v2/deployments/releases`                     | (Enterprise) List releases with filtering. Catalog-curation aid. |
| GET    | `/api/management/v1/deployments/releases/{name}`              | Single release detail.               |
| GET    | `/api/management/v2/deployments/artifacts`                    | (Enterprise) List artifacts.         |
| GET    | `/api/management/v1/deployments/artifacts/{id}`               | Single artifact detail.              |
| GET    | `/api/management/v1/deployments/artifacts/{id}/download`      | Mints a short-lived signed URL pointing at artifact storage. Slice 14 uses this for the end-user/admin "Download" button on listings. Response shape: `{uri, expire}` (RFC3339). The URL is opaque from MC's side; we surface it to the browser unmodified. |

We do **not** upload artifacts via the API. Mender Control consumes existing artifacts; it does not produce them. (Customer admins continue to upload artifacts via Mender Server's own UI or `mender-cli`.)

> **Revised on 2026-05-05:** The two `releases?name=<n>` and
> `artifacts/{id}/download` endpoints are called from
> `internal/api`, not the worker — the second deliberate
> exception to the "only worker talks to Mender Server" rule
> documented in `02-architecture.md` §2.2. Synchronous click
> latency drives the choice; the path is read-only.

### 4.5 Deployments

| Method | Path                                                                          | Purpose                                                |
|--------|-------------------------------------------------------------------------------|--------------------------------------------------------|
| POST   | `/api/management/v1/deployments/deployments`                                  | Create a deployment. **Returns deployment ID via the `Location` header.** |
| GET    | `/api/management/v2/deployments/deployments`                                  | List deployments (Enterprise).                         |
| GET    | `/api/management/v1/deployments/deployments/{id}`                             | Deployment detail.                                     |
| GET    | `/api/management/v1/deployments/deployments/{id}/devices`                     | Per-device deployment statuses.                        |
| GET    | `/api/management/v1/deployments/deployments/{id}/statistics`                  | Aggregated statistics.                                 |
| PUT    | `/api/management/v1/deployments/deployments/{id}/status`                      | Abort a deployment.                                    |

### 4.6 Audit log (optional)

| Method | Path                                              | Purpose                                              |
|--------|---------------------------------------------------|------------------------------------------------------|
| GET    | `/api/management/v1/auditlogs/logs`               | Cross-reference our own audit. Optional; not used in normal flow. |

### 4.7 Webhook (inbound, served by Mender Control)

Mender Server is the caller; Mender Control is the receiver.

| Method | Path                                       | Purpose                                                              |
|--------|--------------------------------------------|----------------------------------------------------------------------|
| POST   | (Mender Control) `/api/v1/webhooks/mender` | Receive `device-status-changed` and `device-inventory-changed` events. |

## 5. Deployment chunking

The single most consequential design decision in this layer.

### 5.1 The problem

A single Mender Control deployment may target up to ~1,000,000 devices (one customer, all end users, all devices). Mender Server's `POST /deployments` documented behavior accepts an explicit `devices: [...]` array of device IDs, but its actual capacity for very large arrays is not documented, and operating against an undocumented limit at the high end of our scale is unsafe.

### 5.2 The decision

The integration layer **chunks** deployments larger than `MENDER_DEPLOYMENT_CHUNK_SIZE` devices (default: 5,000; configurable). One Mender Control "deployment intent" maps to N Mender Server deployments, where N = ceil(device_count / chunk_size). End users and customer admins see the deployment intent; the Mender Server deployments are an implementation detail.

### 5.3 The implementation

The domain has two related entities (full detail in `04-domain-model.md` §3):

- **Deployment** (Mender Control's view): one row per user-initiated deployment.
- **MenderDeployment** (Mender Server-side child): one row per Mender Server deployment created on behalf of a Mender Control Deployment. A Deployment has 1..N MenderDeployments.

The deployment-creation worker job:

1. Reads the Deployment row, including the resolved list of target device IDs.
2. Splits the device list into chunks of `MENDER_DEPLOYMENT_CHUNK_SIZE`.
3. For each chunk, calls `POST /api/management/v1/deployments/deployments` with:
   - `name`: `{deployment.name} [chunk {i+1}/{n}]` (Mender Server-side display name).
   - `artifact_name`: derived from the chosen catalog entry.
   - `devices`: the chunk.
4. Reads the `Location` response header to extract the Mender deployment ID.
5. Inserts a `mender_deployments` row referencing the parent `deployments.id` and storing the Mender deployment ID.
6. The Deployment status is `pending` until at least one MenderDeployment is `inprogress`; `inprogress` while any MenderDeployment is `inprogress`; `finished` only when all MenderDeployments are terminal.
7. Aggregated statistics are computed by summing per-MenderDeployment statistics.

If any chunk creation fails, the Deployment goes into `partial_failure` status and the worker retries failed chunks. A Deployment with at least one successful MenderDeployment can still proceed (i.e. partial failure does not block successful chunks). The customer admin sees the partial-failure status and can retry the failed chunks or abort the entire Deployment.

### 5.4 Tradeoffs

- **End user atomicity is preserved.** From the user's view, "deploy v3.2 to all 1,247 of my devices" is one operation with one progress bar, even if it's three Mender deployments behind the scenes.
- **Order is not guaranteed across chunks.** Devices in chunk 2 may finish before devices in chunk 1. This matches Mender Server's behavior (devices update when they next poll, regardless of which deployment they're in).
- **Aborting is fan-out.** Aborting the Mender Control Deployment requires aborting each child MenderDeployment.
- **Chunk size is conservative.** 5,000 is well below any plausible Mender limit and well above the common case (1–100 devices). It's tunable via env var if Mender confirms a higher safe limit.

### 5.5 An open question we live with

The default chunk size is a guess pending verification with Mender. It is explicitly listed in `10-deferred-and-open-questions.md` as a question to verify with Mender's team during early implementation. In the meantime, conservative is correct.

## 6. Polling worker

Mender Server has no deployment-status webhook. We poll.

### 6.1 What we poll

For every MenderDeployment with non-terminal status (`pending` or `inprogress`), the polling worker periodically calls:

- `GET /deployments/{id}/statistics` to update aggregate counts.
- `GET /deployments/{id}/devices?per_page=...` (paginated) to update per-device statuses, but only when statistics show a change since last poll.

The two-tier approach (statistics first, per-device only on change) is essential for staying within rate limits at the scale ceiling.

### 6.2 Polling intervals

Adaptive. Per MenderDeployment, the next poll is scheduled with delay:

```
delay = base_interval * (1 + age_factor) * (1 + idle_factor)
```

Where:
- `base_interval` = 30 seconds (configurable).
- `age_factor` = `min(deployment_age_seconds / 3600, 5)` — older deployments poll less frequently. Caps at 6× base.
- `idle_factor` = `min(consecutive_unchanged_polls, 5)` — deployments with no recent change poll less frequently. Resets to 0 on any change.

This gives a quick poll rate (30s) for newly-created deployments and a slow rate (~3 minutes maximum) for long-running, idle deployments. Deployments transitioning to terminal status are removed from the polling set entirely.

### 6.3 Rate-limit handling

Mender Enterprise applies per-user rate limits to authenticated requests, configurable on the server side. Mender Control's HTTP client wraps `retryablehttp` with custom 429 handling:

- On 429 with `Retry-After: N`, the client sleeps for N seconds, then retries.
- On 429 without `Retry-After`, the client backs off exponentially starting at 5 seconds, capping at 5 minutes.
- The polling worker responds to 429s by **lengthening intervals globally** for 5 minutes (a circuit-breaker pattern). All polls are doubled in delay during the cool-down.

The implementer must not silently swallow 429s. They are logged at INFO level, surfaced in metrics (`mender_api_rate_limited_total`), and contribute to a derived "Mender Server stress" indicator in the system-status panel.

### 6.4 Concurrency

The polling worker is concurrency-limited at 16 simultaneous polls (configurable via `MENDER_POLL_CONCURRENCY`). With 10,000 simultaneous in-flight Mender Control Deployments × ~5 chunks each = up to 50,000 MenderDeployments to poll, but with adaptive intervals the steady-state poll rate is bounded around (50,000 / 60 seconds average interval) ≈ 833 polls/second. This is comfortably above what a single PAT can sustain through Mender Server's typical rate limits. **This is one of the open questions** worth verifying with Mender; if the limit is lower, we lengthen `base_interval` and accept slower status updates.

### 6.5 Poll batching alternative

A possible v1.5 optimization: rather than per-MenderDeployment polls, use `GET /deployments?status=inprogress` to retrieve all in-flight deployments in one paginated query. This trades fewer requests for larger response payloads. Worth measuring before committing. Not in v1.

## 7. Webhook receiver

Inbound webhook from Mender Server. Hosted by the API server (not the worker; webhooks need to ack synchronously and quickly).

### 7.1 Endpoint

```
POST /api/v1/webhooks/mender
```

Authenticated via `X-Men-Signature` (HMAC-SHA256 of the raw body, with the configured shared secret as the key). The handler:

1. Reads the raw body.
2. Computes the expected signature.
3. Constant-time compares with the header value.
4. On mismatch: 401, log a warning, increment a metric. Do not return any details.
5. On match: parse the JSON body, identify the event type.
6. Enqueue a `device_sync` job with the device ID extracted from the event.
7. Return 200 immediately. Do not block on processing.

The handler is **lock-free and storage-free in the hot path**. It only validates and enqueues. Actual processing happens in the worker.

### 7.2 Idempotency

Mender Server may retry a webhook event if the receiver doesn't acknowledge it. The worker's `device_sync` job is idempotent — it fetches the latest state and overwrites the cached row, so duplicate executions are harmless.

The webhook handler does **not** itself deduplicate events. Doing so would require a synchronous read; the worker can deduplicate downstream by debouncing rapid syncs for the same device (the job queue's per-key debounce: at most one queued sync per device at a time).

### 7.3 Webhook misconfiguration handling

If the customer admin has not configured a webhook in Mender Server (or the signature is wrong), Mender Control falls back to time-based polling for device sync. The worker schedules a periodic full device list refresh every 15 minutes. This is sufficient for our scale and consistency requirements but adds up to 15 minutes of latency to device-state changes.

The system-status UI shows whether the webhook is healthy (events received in the last hour) so the customer admin can detect misconfiguration.

## 8. Headers, parsing quirks, and gotchas

A non-exhaustive list of things that have surfaced in research and that must be handled correctly. Each is a one-line concrete instruction to the implementer.

- **Always** parse the `Location` response header on `POST /deployments/deployments`. The deployment ID is **not** in the response body. If the header is missing, treat as a server error and retry.
- **Always** set `Accept: application/json` on requests that return JSON. Some endpoints behave subtly differently if the header is absent.
- **Always** log the `request_id` from response bodies in error cases; it is Mender's correlation key for support tickets.
- **Never** embed the PAT in a URL. Always in the `Authorization: Bearer …` header.
- **Never** log the PAT, even at TRACE level. Log a hash or the last four characters of its ID.
- **Pagination** uses `page` and `per_page` query parameters across most management endpoints. `per_page` is generally capped at 500; do not exceed.
- **Date-time fields** in Mender's responses are ISO 8601 UTC strings. Parse with Go's `time.RFC3339Nano`.
- **Device IDs** are UUID v4 strings. Treat as opaque; do not parse semantics from them.
- **Empty arrays** are sometimes returned as `null` rather than `[]`. The Go client must treat `null` and `[]` equivalently when deserializing into `[]Foo`.
- **The `tags` inventory scope** is required for setting user-managed tags. Setting tags in the `inventory` scope will silently get overwritten by the device on next inventory poll. (We use this if/when we write `mc_owner_id` tags.)
- **Inventory updates from the device override server-set values for the same scope.** Server-side tag writes use the `tags` scope precisely because the device does not write to that scope.

## 9. Testing strategy

Three layers.

### 9.1 Unit tests (mocked HTTP)

The `internal/mender` package's HTTP client is fronted by an interface so tests can substitute a fake. Every call site has unit tests covering happy path and the error categories from §10 below. No real network in unit tests.

### 9.2 Contract tests against a recorded Mender Server

We maintain a set of recorded HTTP exchanges (request/response pairs) captured against a real Mender Enterprise tenant for each major Mender Server version we support. The contract tests replay these recordings to verify our parser still works against the real wire format.

The recordings are checked into the repository under `testdata/mender-recordings/`. The exact tooling is `github.com/dnaeon/go-vcr` (or equivalent).

When a Mender Server version is bumped, the recordings are re-captured against a real tenant. This is a manual step; automation is a v1.5 concern.

### 9.3 Integration tests against a live Mender Server

A small subset of tests run against a real Mender Server (typically the Docker Compose evaluation setup, or a dedicated CI tenant). These cover end-to-end correctness for the most important flows: bootstrap, deployment creation, polling, abort, PAT rotation. Run on demand and in nightly CI, not on every PR.

## 10. Error categorization

Every Mender API call categorizes errors into one of these. The categorization drives retry policy, alerting, and user-visible messaging.

| Category               | Trigger                                              | Retry policy                                       | User impact                                          |
|------------------------|------------------------------------------------------|----------------------------------------------------|------------------------------------------------------|
| `transient_network`    | Connection refused, timeout, DNS failure             | Retry with exponential backoff, max 24h            | None until 5 min elapsed, then degraded banner       |
| `transient_5xx`        | 500, 502, 503, 504                                   | Retry with exponential backoff, max 1h             | None until persistent                                |
| `rate_limited`         | 429                                                  | Honor `Retry-After`; if absent, exponential, max 5m | Polling intervals lengthen globally                  |
| `auth_invalid`         | 401                                                  | Stop. Mark PAT state as `invalid`.                 | High-priority alert; recovery flow shown              |
| `auth_forbidden`       | 403                                                  | Stop. Log the request; surface to customer admin.   | "Mender Server permissions changed"; manual review     |
| `client_error`         | 400, 422                                             | Do not retry. Treat as a Mender Control bug.       | Worker job moves to `dead_letter`; surfaced to admin |
| `not_found`            | 404                                                  | Depends on context. Often: the entity was deleted upstream; reconcile and don't retry. | Sometimes a sync removes a device row.               |
| `conflict`             | 409                                                  | Do not retry. Reconcile.                           | Usually surfaces as a domain-level error.            |
| `payload_too_large`    | 413                                                  | Do not retry. Treat as a chunking/sizing bug.       | Logged as a Mender Control defect.                   |
| `unknown`              | Any other unexpected response                        | Treat as `transient_5xx`. Log loudly.              | Visible if persistent.                               |

The categorization is implemented as an `Error` type in `internal/mender/errors.go` with the category as a typed enum. Higher layers switch on the category.

## 11. Configuration surface

Configuration values relevant to this layer (environment variables; defaults shown):

| Variable                              | Default                  | Purpose                                                |
|---------------------------------------|--------------------------|--------------------------------------------------------|
| `MENDER_SERVER_URL`                   | (required)               | Base URL of Mender Server.                             |
| `MENDER_DEPLOYMENT_CHUNK_SIZE`        | `5000`                   | Maximum devices per Mender Server deployment.          |
| `MENDER_POLL_BASE_INTERVAL`           | `30s`                    | Base polling interval for in-flight deployments.       |
| `MENDER_POLL_CONCURRENCY`             | `16`                     | Maximum concurrent polls.                              |
| `MENDER_DEVICE_SYNC_INTERVAL`         | `15m`                    | Fallback time-based device sync interval.              |
| `MENDER_PAT_HEALTH_CHECK_INTERVAL`    | `10m`                    | How often to check PAT validity and rotate proactively.|
| `MENDER_PAT_AUTO_ROTATE_AT`           | `60d`                    | Days before expiry to attempt automatic rotation.      |
| `MENDER_API_TIMEOUT`                  | `30s`                    | Per-request timeout for outbound calls.                |
| `MENDER_API_MAX_RETRIES`              | `5`                      | Maximum retries for `transient_*` categories.          |
| `MENDER_RECORDINGS_PATH`              | (unset; tests only)      | Path to VCR recordings directory.                      |

The PAT and webhook secret are stored in the database (encrypted) and managed via the UI; they are not environment variables.

## 12. Out of scope for this document

- The shape of the Mender Control HTTP API exposed to the SPA. That is `05-api-spec.md`.
- The PostgreSQL schema for `deployments`, `mender_deployments`, `device_deployments`, `system_config`. That is `06-database-schema.md`.
- The customer-admin bootstrap UI. That is `07-ux-flows.md`.
- The system-status panel design. That is `07-ux-flows.md` and `08-observability.md`.
- The Mender Server side of the relationship (Northern.tech's responsibility).
