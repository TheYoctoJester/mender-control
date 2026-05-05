# 02 — Architecture

**Companion to:** `01-overview.md`, `03-mender-server-integration.md`, `04-domain-model.md`.

This document describes the runtime topology of Mender Control, its internal components, the boundaries between them, and the rationale for the technical choices. It does **not** specify the database schema (`06`), the HTTP API (`05`), or the integration with Mender Server (`03`); those are dedicated documents.

---

## 1. Deployment topology

A Mender Control deployment consists of:

- **One or more API server replicas** (Go binary, stateless, behind a load balancer).
- **One or more worker replicas** (Go binary, stateless, processes background jobs).
- **One PostgreSQL 16+ database** (with replication and backup managed by the customer; not part of Mender Control's responsibilities).
- **One static asset bundle** (the React SPA, served by the API server or a CDN).
- **One Mender Enterprise tenant** (external; consumed via HTTPS).
- **(Optional, deferred to v1.5) One customer identity provider** (OIDC/SAML; not present in v1).

The intended deployment substrate is **Kubernetes**, configured via a Helm chart distributed by Mender alongside the container images. Single-host Docker Compose is supported only for development and evaluation, not production.

```
                       ┌─────────────────┐
   end users ───────►  │   Load          │
   customer admins ──► │   Balancer      │
                       │   (TLS termini) │
                       └────────┬────────┘
                                │
                  ┌─────────────┼─────────────┐
                  ▼             ▼             ▼
           ┌──────────┐  ┌──────────┐  ┌──────────┐
           │  API     │  │  API     │  │  API     │   N replicas
           │ server   │  │ server   │  │ server   │   (stateless)
           └────┬─────┘  └────┬─────┘  └────┬─────┘
                │             │              │
                └─────────────┼──────────────┘
                              │
              ┌───────────────┼───────────────┐
              ▼               ▼               ▼
       ┌──────────┐    ┌──────────┐    ┌──────────┐
       │ worker   │    │ worker   │    │ worker   │   M replicas
       │          │    │          │    │          │   (stateless)
       └────┬─────┘    └────┬─────┘    └────┬─────┘
            │               │               │
            └───────────────┼───────────────┘
                            │
                            ▼
                  ┌────────────────────┐
                  │   PostgreSQL 16+   │
                  │  (work queue +     │
                  │   domain data)     │
                  └────────────────────┘

                    HTTPS │
                          ▼
                ┌──────────────────────┐
                │  Mender Enterprise   │
                │   tenant (external)  │
                └──────────────────────┘
```

The API server and worker share the same code base and the same database. They are different binary entry points (`cmd/api` and `cmd/worker`) over the same `internal/` packages. We do **not** split into microservices. The system's actual coupling boundary is the Mender Server API, not anything internal.

## 2. Components

Five logical components, one external dependency.

### 2.1 API server (`cmd/api`)

A stateless Go HTTP service. Responsibilities:

- Serve the SPA static bundle (single-file deployment; no separate frontend service).
- Serve the Mender Control HTTP API at `/api/v1/...` (specified in `05-api-spec.md`).
- Authenticate incoming requests (cookie-based session, validated against the database).
- Authorize requests (RBAC at the Mender Control level — separate from Mender Server's RBAC).
- Read from and write to PostgreSQL via the domain layer.
- Enqueue background jobs into the PostgreSQL-backed work queue.
- **Never** call Mender Server directly inside an HTTP request handler. All Mender Server calls happen in the worker. (Rationale: keeps API latency bounded; isolates Mender Server outages from interactive UX; centralizes rate-limit handling.)

Stateless means: no in-memory caches that affect correctness, no sticky sessions, no node-local files. A request can be served by any replica.

### 2.2 Worker (`cmd/worker`)

A stateless Go background-job processor. Responsibilities:

- Pick up jobs from the PostgreSQL work queue and execute them.
- Make all outbound calls to Mender Server (deployment creation, status polling, inventory sync, release listing, audit log retrieval, PAT rotation).
- Update PostgreSQL with the results.
- Emit domain events (audit log entries, internal state transitions).

The worker is the **only** code path that talks to Mender Server. The API server enqueues a job; the worker performs the call. This is a hard rule, enforced by package boundaries: `internal/mender` is imported only by `internal/worker`, never by `internal/api`.

> **Revised on 2026-05-05:** Two narrow exceptions to the
> "worker only" rule live in `internal/api`. Both are
> synchronous, read-only `internal/mender` callers that
> construct a fresh `mender.Client` on demand (no long-lived
> state on the api side):
>
> 1. **`MenderProber`** (slice 3) — bootstrap probe for
>    `POST /system/mender/test` and `PUT /system/mender/pat`.
>    The admin-supplied PAT must be validated synchronously
>    before the api persists it; an async worker round-trip
>    would make the customer-admin onboarding UX painful.
> 2. **`MenderArtifactClient`** (slice 14, 2026-05-05) —
>    artifact-download path for
>    `GET /listings/{id}/artifact` and the `/me/` sibling.
>    Click-to-signed-URL must be synchronous; a worker
>    round-trip with status polling would dominate the
>    perceived latency for a humdrum download.
>
> Both exceptions stay narrow: read-only Mender calls only,
> no state mutation on the Mender side. Future Mender writes
> (deployment create, PAT rotation, etc.) continue to go
> through the worker. The CI import-boundary check would need
> updating if it's ever added; today it's documented but not
> enforced (the codebase relies on convention).

#### 2.2.1 Worker job categories

The worker handles five categories of job:

1. **Deployment lifecycle.** "Create a Mender deployment from this Mender Control deployment intent." Single-shot, idempotent. Chunks into multiple Mender Server deployments if device count exceeds threshold (see §6 below and `03-mender-server-integration.md` §5).
2. **Deployment status polling.** "For this in-flight Mender deployment, fetch current status and per-device statistics." Recurring while in-flight; stops on terminal status.
3. **Device sync.** "Refresh our cached view of the Mender Server's device list and inventory." Recurring on a schedule, plus event-triggered by the inbound webhook receiver (see §3).
4. **PAT lifecycle.** "Check PAT health, rotate if approaching expiration, re-mint after a manual recovery." See `03-mender-server-integration.md` §3.
5. **Maintenance.** Audit log compaction, expired session cleanup, soft-deleted record purging, work queue garbage collection.

#### 2.2.2 Job queue choice

We use **River** (`riverqueue.com`, `github.com/riverqueue/river`) as the work queue. Rationale:

- Postgres-backed. No new infrastructure dependency.
- Go-native. First-class typed jobs.
- Active maintenance, good ergonomics.
- Adequate scaling characteristics for our workload (1–10K background jobs/minute is comfortably within its envelope).

We do **not** use NATS, Redis, RabbitMQ, or any other external broker in v1. Rationale: Mender Server itself uses NATS internally, but Mender Control's queueing needs are simpler, and adding a broker doubles the deployment surface for no proportionate gain at our scale. If load characteristics demand it later, swapping River for an external broker is a contained refactor (a `JobQueue` interface mediates).

### 2.3 PostgreSQL

PostgreSQL 16 or higher. Single logical database. Two schemas:

- `mender_control` — domain data and application state.
- `river` — River's work queue tables. (Created and migrated by River's own tooling.)

We do not use cross-database connections, foreign data wrappers, logical replication for application logic, or any other Postgres feature beyond standard tables, indexes, foreign keys, partial indexes, JSONB columns, and `gen_random_uuid()`. Schema migrations use **golang-migrate** (`github.com/golang-migrate/migrate`), with SQL files versioned in the repository.

### 2.4 SPA frontend

React 18 + TypeScript SPA, built with **Vite**. Served as static files by the API server (or fronted by a CDN if the customer prefers). Single bundle, no SSR, no Next.js. Dependencies kept minimal:

- `react`, `react-dom` — core.
- `react-router-dom` — client-side routing.
- `@tanstack/react-query` — server-state caching and refetching.
- `react-hook-form` — form state.
- `zod` — runtime validation, shared with backend via OpenAPI codegen (see `05-api-spec.md`).
- `tailwindcss` — styling.
- `@radix-ui/react-*` — unstyled primitives for accessible UI components.
- `recharts` — charts (deployment progress, fleet health).

We do **not** use: Redux, MobX, or any global state library beyond React Query. We do **not** use any UI component library that ships pre-styled (no MUI, Chakra, Ant Design); white-labelling is easier with Tailwind + Radix.

### 2.5 Inbound webhook receiver

Hosted inside the API server (not a separate process). Endpoint: `POST /api/v1/webhooks/mender`. Receives Mender Server's `device-status-changed` and `device-inventory-changed` webhook events, validates the HMAC-SHA256 signature in `X-Men-Signature` against the configured shared secret, and enqueues a "device sync" job. Does not block on the sync.

This is the one place where Mender Server's outbound traffic touches Mender Control. Detailed in `03-mender-server-integration.md` §6.

## 3. Communication patterns

A request from an end user follows this path:

```
Browser → API server → PostgreSQL → API server → Browser
                          │
                          └──► (sometimes) enqueue worker job

Worker  ←  PostgreSQL job queue
Worker  ─► Mender Server (HTTPS)
Worker  ─► PostgreSQL (write results)

Mender Server ─► API server (webhook) ─► PostgreSQL (enqueue sync job)
                                                  │
                                                  ▼
                                              Worker processes
```

Three patterns of inter-component communication, in order of frequency:

1. **HTTP (browser ↔ API server).** Cookie-authenticated, JSON request/response. The only public network ingress.
2. **SQL (API server ↔ PostgreSQL, worker ↔ PostgreSQL).** Connection-pooled, prepared statements via pgx.
3. **HTTPS (worker → Mender Server, Mender Server → API server).** PAT-authenticated outbound; HMAC-validated inbound.

There is no direct API-server-to-worker communication. Coordination happens via PostgreSQL (the work queue table for ingestion, domain tables for results).

## 4. Tech stack — full statement and rationale

| Layer            | Choice                                              | Why                                                                                                                                                                  |
|------------------|-----------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Backend language | Go 1.23+                                            | Matches Mender's engineering culture and hiring pool. Static typing. Excellent HTTP and SQL story. Minimal runtime overhead in containerized deployments.            |
| HTTP router      | `github.com/go-chi/chi/v5`                          | Lightweight, idiomatic, plays well with `net/http`. Avoids the controversy around stdlib `http.ServeMux`'s recent feature additions.                                 |
| DB driver        | `github.com/jackc/pgx/v5` + `pgxpool`               | Postgres-native, faster than `database/sql`, exposes Postgres features (JSONB, COPY, LISTEN/NOTIFY). Standard choice in the Go Postgres ecosystem.                  |
| Query layer      | Hand-written SQL + `sqlc` (`github.com/sqlc-dev/sqlc`) | Generates type-safe Go from SQL. We write SQL; we don't fight an ORM. Avoids the runtime reflection surface of ORMs like GORM.                                       |
| Migrations       | `github.com/golang-migrate/migrate/v4`              | SQL-file based. Versioned. Bidirectional. Standalone CLI for ops.                                                                                                    |
| Job queue        | `github.com/riverqueue/river`                       | Postgres-backed. Type-safe Go API. No new infrastructure.                                                                                                            |
| Logging          | `log/slog` (stdlib)                                 | Structured. Context-aware. Standardized in Go 1.21+.                                                                                                                 |
| Metrics          | `github.com/prometheus/client_golang`               | Prometheus is the de facto standard for self-hosted observability.                                                                                                   |
| Tracing          | `go.opentelemetry.io/otel` (OpenTelemetry)          | Vendor-neutral. Customers may already have an OTLP collector.                                                                                                        |
| Configuration    | `env` + YAML; loader via `github.com/caarlos0/env`  | 12-factor env vars for secrets and runtime overrides; YAML for structure. No Viper (too heavy for our needs).                                                        |
| HTTP client      | stdlib `net/http` + `github.com/hashicorp/go-retryablehttp` for the Mender client | Retry+backoff is essential for the Mender integration; rolling our own is unnecessary risk.                                                                          |
| Validation       | Hand-written in domain types; `github.com/go-playground/validator/v10` for HTTP DTOs | Domain types validate themselves via constructors; HTTP boundary uses tag-based validation for ergonomic request parsing.                                            |
| Testing          | stdlib `testing` + `github.com/stretchr/testify`    | Standard combination. Postgres-backed integration tests via Testcontainers (`github.com/testcontainers/testcontainers-go`).                                          |
| Frontend         | React 18 + TypeScript 5.x                           | Stated decision.                                                                                                                                                     |
| Build tool       | Vite 5+                                             | Fast, modern, no quirks. Industry standard for non-framework React.                                                                                                  |
| Package manager  | pnpm                                                | Fast, disk-efficient, deterministic. Acceptable to use npm if pnpm is contentious; do not use yarn.                                                                  |
| Component layer  | Tailwind + Radix UI primitives                      | Theming (color/logo) is straightforward in Tailwind. Radix gives us accessibility for free.                                                                          |
| State management | TanStack Query for server state, useState/useReducer for local UI | No global client-state library.                                                                                                                                      |
| Forms            | react-hook-form + zod                               | zod schemas can be derived from the OpenAPI spec, giving end-to-end type safety.                                                                                     |
| Routing          | react-router-dom v6                                 | Standard.                                                                                                                                                            |
| Charts           | Recharts                                            | Sufficient for our dashboards. Composable. TypeScript types.                                                                                                         |

### 4.1 Things explicitly **not** in the stack

- **No GORM, ent, gorm-gen, sqlboiler, or other ORM.** SQL is our query language.
- **No GraphQL.** REST/JSON only.
- **No gRPC.** Internal calls go through SQL or in-process function calls.
- **No protobuf.** JSON is the wire format.
- **No Kafka, RabbitMQ, Redis, NATS** in v1. PostgreSQL is the queue and the cache.
- **No MongoDB.** Even though Mender uses it. Our domain is relational.
- **No Server-Sent Events or WebSockets in v1.** The frontend polls. (Reconsider in v1.5 if real-time updates become a UX bottleneck.)
- **No Next.js, Remix, or any React meta-framework.** Vite + react-router suffices.
- **No CSS-in-JS (styled-components, emotion).** Tailwind only.

## 5. Process model

Within the API server process:

- One HTTP server (chi) listening on the configured port.
- One pgxpool connected to PostgreSQL (max connections configurable; default 25).
- One River client (writer; for enqueueing only — the API server does not consume jobs).
- Background goroutines: a session-cleaner (every 5 min), a metrics-flush, an OpenTelemetry exporter.

Within the worker process:

- One pgxpool connected to PostgreSQL (default max connections 25).
- One River client (consumer; with worker functions registered for each job kind).
- Background goroutines as above for metrics and tracing.
- A configurable concurrency limit per job kind (defaults: deployment-create 4, status-poll 16, device-sync 4, pat-rotation 1, maintenance 1).

Both processes accept SIGTERM and gracefully drain in-flight work before exiting. Both expose `/healthz` and `/readyz` HTTP endpoints suitable for Kubernetes probes (the worker exposes these on a separate port; default 8081).

## 6. Scaling characteristics and design ceilings

The single most consequential constraint on the architecture is the scale ceiling: a single Mender Control deployment may need to serve up to ~10,000 end users with up to 100 devices each, totaling potentially a million devices, all going through one PAT to one Mender Server tenant. The architecture must support that ceiling without making the common case (1–10 devices, a handful of end users) feel sluggish.

### 6.1 Where the scale pressure shows up

- **Polling load on Mender Server.** Discussed at length in `03-mender-server-integration.md` §4. Headline: the polling worker uses adaptive intervals, batches by deployment rather than per-device, and respects Mender Server's rate limits.
- **Device list size in the UI.** A customer admin might see all million devices. Server-side pagination, search, and filter; never load the full list into memory client-side. API responses paginate at 100 items default, 1000 max.
- **Deployment device-count.** Targeting more than ~5,000 devices in a single Mender Server deployment is unverified and risky. The integration layer **chunks** large deployments transparently; one Mender Control deployment maps to one or more Mender Server deployments. End user and customer admin see one logical deployment with aggregated progress. Detailed in `03-mender-server-integration.md` §5.
- **Database row counts.** A million devices × ten deployments-in-history = ten million `device_deployments` rows. Indexable; partition-able if necessary in v1.5+.

### 6.2 Where the architecture deliberately accepts scale assumptions

- **PostgreSQL for the work queue.** Comfortable up to ~thousands of jobs/minute. Should we ever exceed this (e.g., status-polling at the absolute scale ceiling), the `JobQueue` interface allows replacement with NATS or similar. Not a v1 concern.
- **Single PostgreSQL primary.** Read replicas are a v1.5 optimization. v1 assumes a single primary with adequate vertical capacity (16+ vCPU, NVMe, 128 GB RAM at the high end).
- **API-server replicas behind a load balancer.** No sticky sessions. No node-local cache. Add replicas to scale request throughput.
- **Worker replicas.** Same. Add replicas to scale background throughput. The job queue's per-kind concurrency limits prevent thundering-herd toward Mender Server even with many worker replicas.

### 6.3 Where the architecture punts and says "v1.5"

- **Read replica for analytics queries.** Fleet rollup dashboards may eventually need a separate read path. Not in v1.
- **Per-tenant sharding.** Mender Control is single-tenant. If Mender ever wants to host Mender Control as SaaS for many manufacturers, sharding becomes a question. Not in v1.
- **Edge caching of static assets.** Single-deployment Helm chart in v1 serves SPA from the API server. Adding a CDN is a customer-side decision.
- **Geo-distributed deployment.** Not in v1.

## 7. Failure modes and degradation

Documented per dependency. Each row is "if this dependency fails, what happens to Mender Control."

| Dependency                | Failure mode                | What happens to Mender Control                                                                                                                                                  |
|---------------------------|-----------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| PostgreSQL                | Unreachable                 | API returns 503 to all requests. Worker stops processing. Health checks fail. Recovery is automatic when PostgreSQL returns.                                                   |
| PostgreSQL                | Read-only (failover lag)    | Read requests succeed; writes return 503 with `error: "service degraded, try again"`. Worker pauses jobs that require writes.                                                  |
| Mender Server             | Unreachable                 | Existing UI continues to function from cached data. New deployment requests are accepted (enqueued) but not started; workers retry with exponential backoff up to 24h.        |
| Mender Server             | PAT invalid (plan change)   | Worker emits an alert event; surfaced in customer-admin UI as a system warning; deployment-creation jobs pause until PAT is restored. End users see a banner.                  |
| Mender Server             | Rate limited                | Worker honors `Retry-After` header (or backs off if absent). Status polling intervals lengthen automatically.                                                                   |
| Customer's external IdP   | (v1.5+, not in v1)          | N/A in v1.                                                                                                                                                                       |
| Webhook secret mismatch   | All inbound webhooks rejected | Logged; surfaced as a system warning in customer-admin UI. Mender Control falls back to time-based polling for device sync.                                                    |

The general principle: **degrade visibly, never silently**. If something is broken, the customer admin should be able to see it on a dedicated system-status panel. End users should see a top-level banner if their experience is degraded.

## 8. Security posture (architecture-level)

Detail in `09-conventions.md`. Summary at the architecture level:

- **All inbound HTTP is TLS-terminated** at the load balancer or ingress. Mender Control does not handle TLS internally.
- **No secrets in code.** PAT, webhook secret, database password, session signing key, etc., are all loaded from environment variables or mounted secret files at startup.
- **PAT is stored encrypted at rest** in PostgreSQL using AES-256-GCM with a key derived from a master secret loaded at startup. The master secret is never in the database.
- **Sessions are server-side.** The cookie is an opaque session ID; the session record lives in PostgreSQL with a server-controlled expiration. No JWT for end-user sessions.
- **No raw HTML rendering of user input.** React's default escaping is the baseline; backend output is JSON only.
- **CSRF protection** via SameSite=Strict cookies and an explicit double-submit token on state-changing requests. Detail in `05-api-spec.md`.
- **Audit log is append-only.** No DELETE on `audit_events`. Compaction at v1.5+; retention is configurable.

## 9. Configuration surface (overview)

Mender Control has roughly three categories of configuration:

1. **Bootstrap configuration**, set once at deploy time and rarely changed: database URL, listen address, master encryption key, log level. Loaded from environment variables.
2. **Operational configuration**, changed by the customer admin via the UI and stored in the database: branding (logo, colors), default deployment-creation policy, polling intervals, retention windows, PAT itself, webhook secret.
3. **System-level overrides**, set by ops when needed: feature flags, debug toggles, rate-limit overrides. Stored in a `system_config` table; defaults compiled in.

The full configuration reference goes in `09-conventions.md`. The architecture-level point is that we do **not** require ops to redeploy to change any operational setting. The customer admin can edit branding, rotate the PAT, change polling intervals, and adjust retention from the UI.

## 10. Open architectural questions (carried forward to `10`)

- **Whether to use Postgres LISTEN/NOTIFY** to wake workers immediately when a job is enqueued, or to rely on River's polling. Default to River's polling for v1; reconsider if latency to first execution becomes a UX issue.
- **Whether SPA deployment will eventually want a CDN-based path** for large customers serving end users globally. Punt to v1.5.
- **Whether to expose a separate admin-only UI route at a different path or domain.** Currently, customer-admin and end-user share `/`, with role-gated views. Splitting into `/admin/*` is straightforward later if desired.
