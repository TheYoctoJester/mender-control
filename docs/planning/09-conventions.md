# 09 — Conventions (First Iteration)

**Companion to:** all other documents in the set.

This document specifies the conventions that need to be pinned before the first line of code is written. It is **deliberately scoped narrower** than a full conventions document. Detailed conventions for areas that benefit from being firmed up against working code (observability dashboards, frontend patterns, full metrics taxonomy) are deferred until after the first vertical slice lands.

If a convention is not specified here, the implementer is **expected to use Go community defaults and document the choice** in a follow-up revision of this file. Do not invent new patterns silently.

---

## 1. Repository layout

A single repository at the project root, mixed-language.

```
mender-control/
├── README.md
├── Makefile
├── .editorconfig
├── .gitignore
├── go.mod
├── go.sum
├── cmd/
│   ├── api/
│   │   └── main.go              API server entry point
│   ├── worker/
│   │   └── main.go              Worker entry point
│   └── admin/
│       └── main.go              CLI for first-admin creation and ops tasks
├── internal/
│   ├── domain/                  Domain types and interfaces (see 04)
│   │   ├── user/
│   │   ├── device/
│   │   ├── ownership/
│   │   ├── catalog/
│   │   ├── deployment/
│   │   ├── audit/
│   │   ├── config/
│   │   └── pagination/          Shared pagination types
│   ├── store/
│   │   └── postgres/            Repository implementations
│   │       ├── user.go
│   │       ├── device.go
│   │       └── ...
│   ├── api/                     HTTP layer
│   │   ├── server.go
│   │   ├── auth_handlers.go     handlers as methods on Server (see Revised note below)
│   │   ├── user_handlers.go
│   │   ├── middleware/
│   │   └── dto/                 Request/response types (separate from domain)
│   ├── auth/                    Sessions, password hashing, CSRF
│   ├── worker/                  Job kinds and handlers
│   │   ├── jobs.go              Job type registry
│   │   ├── deployment_create.go
│   │   ├── deployment_poll.go
│   │   ├── device_sync.go
│   │   ├── pat_health.go
│   │   └── maintenance.go
│   ├── mender/                  Mender Server integration (see 03)
│   │   ├── client.go
│   │   ├── pat.go
│   │   ├── deployments.go
│   │   ├── devices.go
│   │   ├── releases.go
│   │   ├── webhook.go
│   │   ├── errors.go
│   │   └── recordings/          VCR test recordings
│   ├── config/                  Configuration loading
│   │   └── config.go
│   └── observability/
│       ├── logging.go
│       ├── metrics.go
│       └── tracing.go
├── pkg/                         Reserved; nothing here in v1
├── migrations/                  golang-migrate SQL files
│   ├── 20260101000001_initial_schema.up.sql
│   ├── 20260101000001_initial_schema.down.sql
│   └── ...
├── openapi/
│   └── mender-control.yaml      Generated and hand-edited; checked in
├── frontend/                    Reserved for SPA; placeholder until SPA work begins
│   └── README.md                "Not yet implemented"
├── deploy/
│   ├── docker/
│   │   ├── api.Dockerfile
│   │   ├── worker.Dockerfile
│   │   └── admin.Dockerfile
│   └── helm/                    Helm chart for production deployment
└── docs/
    └── planning/                This document set
        ├── 00-research-findings.md
        ├── 01-overview.md
        └── ...
```

### 1.1 Things to be aware of

- **Go module path is `github.com/TheYoctoJester/mender-control`** (or whatever the actual GitHub org turns out to be — the implementer adjusts on first commit, then the path is locked).
- **No nested Go modules.** The frontend lives under `frontend/` but does not share the Go module. The Helm chart lives under `deploy/helm/` and is its own thing.
- **The `internal/` boundary is enforced.** Nothing under `cmd/` other than `main.go` files. All real logic in `internal/`. Public reusable code (none in v1) would go in `pkg/`.
- **The `pkg/` directory is empty and stays empty in v1.** Resist the temptation to put "shared utilities" there. If something is shared, it goes under `internal/` in a focused package; only stable, reusable libraries go in `pkg/`.

> **Revised on 2026-04-30:** the originally-planned `internal/api/handlers/` subpackage has been folded into `internal/api/` itself, with handler methods on `Server` split into per-resource files (`auth_handlers.go`, `user_handlers.go`, …). Rationale: a separate `handlers/` subpackage would force `Server` and its dependencies to be exported solely for handler injection, which produced more wire-up boilerplate than separation gain at slice 1's scale. `internal/api/middleware/` and `internal/api/dto/` remain subpackages because they are stable, reusable surfaces with no reason to access `Server`'s private state.

## 2. Build and developer tooling

A `Makefile` at the repo root is the canonical entrypoint. The implementer can use Taskfile or `just` instead **only** if there's a strong reason; default to Make for compatibility with developer machines and CI.

### 2.1 Makefile targets

The Makefile must expose at least these targets. The implementer can add more.

| Target            | Effect                                                                          |
|-------------------|---------------------------------------------------------------------------------|
| `make build`      | Compile all binaries to `bin/` (api, worker, admin).                            |
| `make test`       | Run unit tests with race detector. Parallelism = NumCPU.                        |
| `make test-int`   | Run integration tests (Testcontainers + Postgres).                              |
| `make test-all`   | Run unit + integration tests.                                                   |
| `make lint`       | Run golangci-lint with the repository's config.                                 |
| `make fmt`        | Run gofumpt + goimports + sqlfluff (on migrations).                             |
| `make vet`        | Run `go vet ./...`.                                                             |
| `make migrate-up` | Apply pending migrations to the database at `$DATABASE_URL`.                    |
| `make migrate-down N=1` | Roll back the last N migrations.                                          |
| `make migrate-new NAME=desc` | Generate a new migration file pair with the current timestamp.       |
| `make oapi-gen`   | Regenerate Go types and handler stubs from `openapi/mender-control.yaml`.       |
| `make dev-up`     | Start a local dev environment (Postgres + the binaries).                        |
| `make dev-down`   | Stop the local dev environment.                                                 |
| `make ci`         | Target run in CI: lint + vet + test-all.                                        |
| `make image-api`  | Build the API container image.                                                  |
| `make image-worker` | Build the worker container image.                                             |
| `make image-admin` | Build the admin CLI container image.                                           |

### 2.2 Local development environment

`make dev-up` brings up:
- A PostgreSQL 16 container (port 5432, password `dev`, database `mender_control`).
- A mock Mender Server (a minimal Go binary in `internal/mender/mock/`) on port 8443. Used for development; not part of production.
- The API server (port 8080) and worker, both rebuilt and run with hot-reload via `air` or equivalent.

The implementer may choose to skip the mock Mender Server in v1 and require developers to point at a real Mender tenant (via a `.env` file). The mock is a convenience, not a hard requirement.

### 2.3 Linting

`golangci-lint` configured via `.golangci.yml` at the root. Required linters at minimum:

- `errcheck`
- `govet`
- `gosimple`
- `staticcheck`
- `ineffassign`
- `unused`
- `revive` with default rules
- `gosec` with appropriate exceptions for known false positives
- `bodyclose` (HTTP response bodies)
- `sqlclosecheck` (SQL rows)
- `rowserrcheck` (SQL rows error checking)
- `noctx` (calls that should accept context)
- `gocritic` with default rules
- `errorlint` (proper error wrapping)

The implementer adjusts the list as they encounter false positives, but **must not silently disable** linters; document any disabled linter inline in `.golangci.yml` with a justification comment.

### 2.4 Formatting

- Go code: `gofumpt` (stricter superset of gofmt) + `goimports`.
- SQL migrations: `sqlfluff` with PostgreSQL dialect.
- Markdown: prettier or unformatted; not enforced.
- YAML: yamlfmt; enforced for OpenAPI and Helm chart files.

CI fails on unformatted code. Pre-commit hook recommended but optional.

## 3. Configuration

### 3.1 Sources

Configuration is loaded from, in order of decreasing precedence:

1. Command-line flags (a small set; `--config-file`, `--log-level`, `--listen-addr`).
2. Environment variables (the bulk).
3. A YAML file (optional; supplements env vars; useful for non-secret operational defaults).
4. Compiled-in defaults.

### 3.2 Loader

A single struct in `internal/config`:

```go
package config

type Config struct {
    Listen        ListenConfig         `yaml:"listen"`
    Database      DatabaseConfig       `yaml:"database"`
    Mender        MenderConfig         `yaml:"mender"`
    Auth          AuthConfig           `yaml:"auth"`
    Worker        WorkerConfig         `yaml:"worker"`
    Observability ObservabilityConfig  `yaml:"observability"`
    SMTP          SMTPConfig           `yaml:"smtp"`
}
```

Loading:

```go
func Load(ctx context.Context) (*Config, error) {
    // 1. Compiled defaults
    // 2. YAML overlay (if --config-file given or MENDER_CONTROL_CONFIG_FILE set)
    // 3. Env-var overlay (every field has an `env:"VAR_NAME"` tag)
    // 4. Flag overlay (only the small set)
    // 5. Validate; return on error
}
```

The `caarlos0/env` library handles env-var loading; the implementer wires YAML loading by hand (small enough to not need a library). Validation lives in a `Validate()` method on `Config` and on each sub-struct, returning a multi-error.

### 3.3 Secret handling

Secrets are loaded from environment variables, never from YAML. The implementer documents required env vars in a `.env.example` file at the repo root and in the README.

Required env vars at minimum:

- `MENDER_CONTROL_DATABASE_URL` — Postgres connection string.
- `MENDER_CONTROL_MASTER_KEY` — base64-encoded 32-byte key for AES-GCM.
- `MENDER_CONTROL_SESSION_SIGNING_KEY` — base64-encoded 32-byte key for session-cookie signing (separate from master key).
- `MENDER_CONTROL_SMTP_PASSWORD` — if SMTP is configured.

### 3.4 Configuration changes at runtime

Operational config (the contents of `system_config` table) can change at runtime via the API. The application reads it on each request that needs it, with a 10-second in-memory cache to avoid hammering the DB. There is no SIGHUP-reload pattern; restarting the process picks up env-var changes.

## 4. Errors

### 4.1 The basic pattern

Errors are returned, wrapped with context, and matched at the boundary that handles them. We use `fmt.Errorf` with `%w` for wrapping, `errors.Is` and `errors.As` for matching.

```go
// Library code:
if err := repo.Get(ctx, id); err != nil {
    return fmt.Errorf("loading user %s: %w", id, err)
}

// Sentinel errors for domain conditions:
var (
    ErrNotFound      = errors.New("not found")
    ErrAlreadyExists = errors.New("already exists")
    ErrConflict      = errors.New("conflict")
)

// Type errors when matching needs more than identity:
type ValidationError struct {
    Field   string
    Message string
}

func (e *ValidationError) Error() string {
    return fmt.Sprintf("validation: %s: %s", e.Field, e.Message)
}
```

### 4.2 Conventions

- **Every error message starts lowercase**, no trailing punctuation. (`fmt.Errorf("loading user %s: %w", ...)` — never `Loading user...` or `loading user!`.)
- **Wrap with context that names the operation**, not the variable. "loading user" is good; "user.Get" is not.
- **Sentinel errors are package-level vars** named `ErrFoo`. Domain packages export theirs (`user.ErrNotFound`, `device.ErrNotFound`). The `errors.Is` chain crosses package boundaries fine.
- **Never use `panic` in normal flow.** Panics are for "this should be impossible" assertions only. The recovery middleware in the API server catches them and returns 500, but they should not be expected.
- **No `log.Fatal` outside `main`.** Library code returns errors; only `main()` may exit non-zero.
- **`errors.Is(err, ErrFoo)`**, not `err == ErrFoo`. The latter breaks under wrapping.

### 4.3 The Mender Server integration's typed errors

Per `03-mender-server-integration.md` §10, the integration layer has a typed error with a category enum. That pattern is local to `internal/mender/errors.go` and not used elsewhere. Other domains use sentinel errors and validation errors as in §4.1.

### 4.4 HTTP error mapping

Handlers translate domain errors to the API error envelope (`05-api-spec.md` §1.6) via a single helper:

```go
package api

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
    switch {
    case errors.Is(err, user.ErrNotFound):
        writeJSON(w, http.StatusNotFound, errorEnvelope("not_found", err.Error()))
    case errors.Is(err, user.ErrAlreadyExists):
        writeJSON(w, http.StatusConflict, errorEnvelope("conflict", err.Error()))
    // ...
    default:
        // Log the underlying error; return a generic 500.
        slog.ErrorContext(r.Context(), "internal error", "error", err)
        writeJSON(w, http.StatusInternalServerError, errorEnvelope("internal_error", "an internal error occurred"))
    }
}
```

The implementer extends the switch as new error categories are introduced.

## 5. Logging

`log/slog` from the standard library, structured JSON output in production, human-readable text in development.

### 5.1 Initialization

A single logger is configured at startup in `internal/observability/logging.go`:

```go
func Init(env string, level slog.Level) *slog.Logger {
    var handler slog.Handler
    if env == "development" {
        handler = slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level})
    } else {
        handler = slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
    }
    logger := slog.New(handler)
    slog.SetDefault(logger)
    return logger
}
```

### 5.2 Conventions

- **Use the context-aware variants**: `slog.InfoContext(ctx, ...)`, never `slog.Info(...)`. The context carries the request ID and user ID.
- **Attach attributes as key-value pairs**, not via formatting: `slog.InfoContext(ctx, "user logged in", "user_id", id)`, not `slog.Infof("user %s logged in", id)`.
- **Use snake_case keys**, matching the JSON conventions of API responses: `user_id`, `deployment_id`, `request_id`.
- **Never log secrets, PATs, passwords, session IDs, or webhook secrets.** Log identifiers, never tokens. The PAT in particular must be masked even in error paths (log only the last 4 chars of its ID).
- **Standard log levels**:
  - `DEBUG` — diagnostic detail; off in production by default.
  - `INFO` — normal operations: request received, job started, deployment created.
  - `WARN` — recoverable problems: rate limit hit, retry occurred, webhook missing.
  - `ERROR` — unrecoverable problems for a single operation: handler returning 500, job moved to dead letter, PAT invalid.
- **`FATAL` does not exist in slog.** Use `ERROR` and let the caller decide to exit.

### 5.3 Request-scoped logging

The request-ID middleware injects a logger into the request context:

```go
ctx = slog.NewContext(ctx, slog.With("request_id", requestID))
```

Subsequent calls to `slog.InfoContext(ctx, ...)` automatically include `request_id`. The authentication middleware adds `user_id` once authenticated. Worker jobs add `job_id` and `job_kind`.

## 6. Database access

### 6.1 Connection pooling

`pgxpool.New` at startup, sized via `MENDER_CONTROL_DB_MAX_CONNS` (default 25). A single pool per process, shared across all repositories. The pool is owned by `internal/store/postgres` and injected into every repository constructor.

### 6.2 Query layer

`sqlc` for query generation. Each domain package's repository implementation lives in `internal/store/postgres/<entity>.go`, using sqlc-generated types from `internal/store/postgres/queries/`.

```
internal/store/postgres/
├── pgxpool.go               Pool initialization
├── queries/                 .sql files for sqlc input
│   ├── users.sql
│   ├── devices.sql
│   └── ...
├── gen/                     Generated by sqlc; do not edit
│   ├── db.go
│   ├── models.go
│   ├── users.sql.go
│   └── ...
├── user.go                  Repository implementation; wraps generated code
├── device.go
└── ...
```

`sqlc.yaml` at the repo root configures the generation. The implementer writes the SQL; sqlc generates type-safe Go.

### 6.3 Transactions

A helper at `internal/store/postgres/tx.go`:

```go
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
    tx, err := pool.Begin(ctx)
    if err != nil {
        return fmt.Errorf("beginning tx: %w", err)
    }
    defer tx.Rollback(ctx) // safe to call after commit; no-op
    if err := fn(tx); err != nil {
        return err
    }
    return tx.Commit(ctx)
}
```

Service-layer code that needs multi-statement transactions calls `WithTx` and passes the `pgx.Tx` to repository methods that accept either a `*pgxpool.Pool` or a `pgx.Tx` (via the `pgx.DB` interface).

### 6.4 Migrations

`golang-migrate/migrate` v4. The migrations CLI is wrapped in `make migrate-*` targets. Migrations are run by the API server at startup (only — the worker does not run migrations).

The implementer creates a small wrapper in `internal/store/postgres/migrate.go` that calls into `migrate` programmatically, so the same code path runs in tests via Testcontainers.

## 7. HTTP

### 7.1 Router

`go-chi/chi` v5. A single mux registered in `internal/api/server.go`. Sub-routers per resource.

### 7.2 Handler shape

Handlers are methods on a `Server` struct that holds dependencies. They follow this shape:

```go
type Server struct {
    config    *config.Config
    users     user.Repository
    sessions  *auth.SessionStore
    // ... other deps
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
    var req dto.CreateUserRequest
    if err := decodeJSON(r, &req); err != nil {
        WriteError(w, r, err)
        return
    }

    user, err := s.users.Create(r.Context(), req.ToDomain())
    if err != nil {
        WriteError(w, r, err)
        return
    }

    writeJSON(w, http.StatusCreated, dto.UserResponse(user))
}
```

- DTOs live in `internal/api/dto/`. They are distinct from domain types: domain types model the world, DTOs model the wire.
- `decodeJSON` enforces no-unknown-fields, max body size (1 MB default), and required content-type.
- `writeJSON` sets headers and writes the body.

### 7.3 OpenAPI workflow

The implementer:
1. Authors `openapi/mender-control.yaml` consistent with `05-api-spec.md`.
2. Runs `make oapi-gen` to generate Go server interfaces in `internal/api/oapi/` via `oapi-codegen` with the `chi-server` generator.
3. Implements the generated interfaces.
4. Runs `make oapi-gen` again whenever the spec changes.

The OpenAPI file is **checked into source control**. It is the contract.

## 8. Testing

### 8.1 Unit tests

Co-located with code: `internal/domain/user/user_test.go` next to `user.go`. Standard `_test.go` convention.

Use `testify/require` for assertions in unit tests. Prefer `require.ErrorIs(t, err, expected)` over manual checks. Table-driven tests are encouraged where they fit; not required.

Do **not** use `testify/mock` or `gomock`. Instead, hand-write small fakes that implement the repository interface. The fakes live in `internal/domain/<entity>/fake.go` (with build tag `//go:build test`) so they're available to other packages' tests.

### 8.2 Integration tests

Postgres-backed tests via Testcontainers in `internal/store/postgres/*_test.go`. A test helper at `internal/store/postgres/testhelper.go` (build tag `//go:build integration`) starts a container per test package.

Integration tests run via `make test-int` and in CI on every PR. Unit and integration are not interleaved.

### 8.3 End-to-end tests

A small `e2e/` directory at the repo root contains tests that bring up the full system (API + worker + Postgres) via Docker Compose and exercise multi-step flows. Run on demand and nightly; not on every PR.

### 8.4 Naming

- Test functions: `TestX_y` where X is the type or function under test and y is the scenario. Example: `TestUserService_CreateRejectsDuplicateEmail`.
- Subtest names: human-readable strings, not snake_case identifiers. Example: `t.Run("rejects empty email", ...)`.

### 8.5 Mender integration tests

Per `03-mender-server-integration.md` §9: VCR recordings checked into `internal/mender/recordings/`. Re-recorded manually against a real Mender Enterprise tenant when needed. Documented in `internal/mender/recordings/README.md` (the implementer writes it).

## 9. Concurrency

- **Every blocking operation takes `context.Context` as the first argument.** No exceptions in v1 code.
- **`ctx` cancellation must be honored.** Check `ctx.Err()` in long-running loops; pass to all downstream calls.
- **No global mutable state.** No global maps, no `init()` mutations. Singletons are constructed in `main()` and injected.
- **Goroutines must be supervised.** Never `go fn()` and forget; use a `sync.WaitGroup` or a worker-pool helper. The River library handles its own goroutines for job processing; we don't add unmanaged ones.
- **Channels are an implementation detail, not an API.** Public package APIs use synchronous functions returning errors, not channels. Channels appear inside packages where they're useful for fan-in/fan-out, but they don't cross package boundaries.

## 10. Dependencies

### 10.1 Adding a new dependency

Adding a Go module dependency is a deliberate choice. The implementer should:

1. Check whether the standard library or an existing dependency already covers the need.
2. Prefer dependencies that are: actively maintained, single-purpose, well-documented, and have no transitive bloat.
3. Add the dependency in a single commit with a justification in the commit message.

The dependencies committed to in this document set (Stage 2 §4) are pre-approved. Anything beyond requires deliberation.

### 10.2 Vendor directory

Not used in v1. Standard `go mod` flow.

### 10.3 Renovate or Dependabot

The implementer enables Dependabot for Go and JavaScript ecosystems with weekly cadence. Major-version updates are reviewed manually; minor and patch are auto-merged after CI passes.

## 11. Container images

### 11.1 Base images

Distroless or scratch with a statically-linked Go binary. No Alpine (musl quirks with cgo).

> **Revised on 2026-04-30:** the builder image is `golang:1.25`, not `golang:1.23` as originally written. `golang-migrate/v4` and its transitive dependencies require Go 1.25+, which `go mod tidy` propagates into `go.mod`'s `go` directive. The "Go 1.23+" minimum in `02-architecture.md` §4 is unchanged (1.25 satisfies "1.23 or higher"); only the Dockerfile pin moved.

```dockerfile
# api.Dockerfile
FROM golang:1.25 AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/api /api
USER nonroot:nonroot
ENTRYPOINT ["/api"]
```

Identical pattern for worker and admin.

### 11.2 Image tagging

- `:latest` — never used in production.
- `:vX.Y.Z` — released versions, immutable.
- `:sha-<short-sha>` — every CI build, used for testing.

### 11.3 Image scanning

`trivy` runs in CI on every image build. High and critical CVEs fail the build.

## 12. Versioning

### 12.1 Application version

Semantic versioning. v1.0.0 is the first stable release; pre-release iterations are v0.x.

The version is injected at build time via `-ldflags="-X main.version=$VERSION"` and exposed via:

- The `/healthz` endpoint includes `"version": "..."` in production.
- The `mender-control admin version` command prints it.
- Logs include `version` as a structured field.

### 12.2 Database schema version

Tracked by golang-migrate's own table. Not user-visible.

### 12.3 API version

Per `05-api-spec.md` §1.1: a single `/api/v1/`. No anticipated v2 in v1's lifetime.

## 13. CI

GitHub Actions or equivalent. Required jobs on every PR:

1. **Lint** — `make lint`.
2. **Vet** — `make vet`.
3. **Build** — `make build`.
4. **Unit tests** — `make test`.
5. **Integration tests** — `make test-int` (with Testcontainers + Postgres).
6. **OpenAPI consistency** — verify `make oapi-gen` produces no diff (i.e., generated code is up to date).
7. **Migration check** — apply migrations forward from empty, then backward to empty.
8. **Container build** — verify Dockerfiles build successfully.

Required jobs on `main` branch additionally:
- Container image push.
- Helm chart lint.

Performance, e2e, and image scanning run nightly, not per-PR.

## 14. Frontend conventions

> **Revised on 2026-05-01:** Slice 4.5 introduced the SPA admin shell. This section replaces the "Frontend conventions — deferred" placeholder that previously held this slot. The "Conventions explicitly out of scope for this document" section moved to §15; "The first vertical slice — recommended scope" moved to §16.

These conventions cover the React + TypeScript SPA at `frontend/`. The
backend conventions in §1–§13 still apply to `internal/api`'s SPA-serving
glue (`internal/spa`).

### 14.1 Layout

```
frontend/
├── package.json, pnpm-lock.yaml
├── vite.config.ts                      # dev proxy /api/* → :8080; build → dist/
├── tsconfig.json (+ .app.json, .node.json)
├── tailwind.config.ts, postcss.config.js
├── eslint.config.js, .prettierrc
├── index.html
└── src/
    ├── main.tsx                        # bootstrap: QueryClient, BrowserRouter, AuthProvider
    ├── App.tsx                         # route table + RequireAuth gate
    ├── index.css                       # tailwind directives only
    ├── vite-env.d.ts                   # ambient types
    ├── lib/
    │   ├── api/
    │   │   ├── client.ts               # fetch wrapper, ApiError, CSRF replay
    │   │   └── types.ts                # hand-maintained DTO mirrors
    │   ├── auth/
    │   │   ├── context.tsx             # AuthProvider, AuthContext
    │   │   └── hooks.ts                # useAuth()
    │   ├── queries/                    # one file per resource; TanStack hooks
    │   └── ui/                         # primitives (Button, Card, Input, …)
    └── pages/                          # one component per route
```

The frontend lives outside the Go module (`pkg/` and `internal/` are Go-only).
The compiled bundle is copied into `internal/spa/dist/` by `make build-frontend`
so `//go:embed` picks it up. `internal/spa/dist/*` is gitignored except for
`.gitkeep`.

### 14.2 Tech stack (locked from `02-architecture.md` §4)

- React 18, TypeScript 5, Vite 5, pnpm.
- Tailwind 3, `@radix-ui/react-*` primitives.
- TanStack Query for server state. `useState`/`useReducer` only for local UI.
- `react-router-dom` v6 (browser router, history mode).
- `react-hook-form` + `zod` (via `@hookform/resolvers`) for forms.
- Recharts (kept in dependencies for future dashboards; unused in slice 4.5).
- Vitest + jsdom for tests.

Explicitly **not** allowed without an architecture revision:
Redux/MobX/Zustand, Next.js or any meta-framework, SSR, GraphQL, Web
Components, jQuery.

### 14.3 Same-origin model — no CORS

Per `05-api-spec.md` §1, CORS is denied in v1. The SPA is same-origin in
production (the API binary serves the bundle) and same-origin in
development (the Vite dev server proxies `/api/*`, `/healthz`, `/readyz`
to `localhost:8080` per `vite.config.ts`).

Adding CORS middleware on the backend or `mode: "cors"` to fetch calls is
a slice-9-equivalent change and requires escalation.

### 14.4 Auth, sessions, CSRF

- Session cookie `mc_session` is `HttpOnly`, `SameSite=Strict`, `Secure`
  in production. The SPA never reads or writes it.
- CSRF cookie `mc_csrf` is intentionally **not** HttpOnly. The SPA reads
  it from `document.cookie` and echoes it as `X-CSRF-Token` on every
  state-changing request. Implemented in `lib/api/client.ts` (`readCookie`
  + `apiRequest`); no other code path constructs the header.
- A 401 from any request other than `/auth/login` dispatches a
  `mc:unauthorized` window event. `AuthProvider` listens and clears
  cached user state; pages then re-route to `/login`.
- `AuthProvider` runs `GET /auth/me` on mount and on focus-equivalent
  events to keep client-side auth state coherent.

### 14.5 Pages, routes, queries

- One page component per route, in `src/pages/`. Route table lives in
  `src/App.tsx`. The `RequireAuth` wrapper guards everything except
  `/login`.
- Server state lives in TanStack Query hooks under `src/lib/queries/`,
  one file per resource. Hooks return the raw query result; pages
  render their own loading / error / empty states. Mutations invalidate
  the relevant query keys on success; pages do not call
  `queryClient.invalidateQueries` directly.
- Mirror the Go DTO types in `src/lib/api/types.ts` by hand. OpenAPI
  codegen is on the roadmap but not wired up in slice 4.5 — keep the
  type definitions narrow and domain-shaped, not "anything the API might
  ever return".

### 14.6 Forms

- Forms use `react-hook-form` with `zodResolver` from `@hookform/resolvers`.
- Schemas live in the same file as the page that uses them — slice 4.5
  has no shared schemas yet. Promote to `lib/schemas/` only when two
  pages need the same one.
- Field components in `lib/ui/` (`Field`, `Input`, `Select`) accept a
  `label`, `htmlFor`, optional `hint`, optional `error`. Errors come
  from `formState.errors`. Use `noValidate` on the `<form>` so the
  browser does not fight the schema validation.

### 14.7 Styling

- Tailwind utility classes inline; no CSS modules; no styled-components.
- Use the `cn()` helper in `lib/ui/cn.ts` (clsx + tailwind-merge) when
  combining classes conditionally.
- Components follow the shape of `Button`, `Input`, `Card` — `forwardRef`
  for native-element wrappers; named exports; class strings live in
  small constant maps when there's a variant axis.

### 14.8 Testing

- Vitest with the jsdom environment. `src/test/setup.ts` imports
  `@testing-library/jest-dom`. `pnpm test` runs the suite once;
  `pnpm test:watch` for development.
- Cover units of behavior, not snapshots. The slice 4.5 baseline is the
  api-client test in `lib/api/client.test.ts` — exercises CSRF replay,
  401 handling, the no-CSRF case for safe methods, and 204 returns.
- DOM/component tests: render with `@testing-library/react`, assert via
  `getByRole`/`getByLabel`; avoid testing implementation details.
- Network in tests: prefer mocking `fetch` directly (as the api-client
  test does) to keep tests fast and free of msw setup. Use msw for full
  page integration tests when those arrive.

### 14.9 Build pipeline

- `pnpm build` runs `tsc -b` then `vite build`. Output lands in
  `frontend/dist/`. Source maps on; the bundle is small enough that
  shipping them avoids a "make build-frontend without sourcemaps then
  with" foot-gun.
- `make build-frontend` (Makefile target) installs deps with
  `--frozen-lockfile`, builds, then syncs `frontend/dist/` →
  `internal/spa/dist/`. `make build` depends on it, so `bin/api` always
  embeds the latest bundle.
- `make ci` runs `lint-frontend`, `typecheck-frontend`, `test-frontend`
  in addition to the Go suites.

### 14.10 Things deliberately not done in slice 4.5

- No SSR, no static prerendering. The SPA is a single bundle.
- No service worker / PWA shell.
- No i18n. Strings are inline English; promote to a translation file
  only when there's a second locale in scope.
- No design tokens beyond Tailwind defaults; no logo / brand assets.
  `system_config.branding.primary_color` is read but not applied to
  the chrome yet — slice 4.5+ wires it in.
- No Playwright e2e suite. Promised in the slice 4.5 plan as a smoke
  test follow-up; not blocking this slice.

## 15. Conventions explicitly out of scope for this document

> **Revised on 2026-05-01:** Renumbered from §14 when frontend
> conventions arrived in slice 4.5. The "Frontend conventions" bullet is
> removed; see §14.

These will be added in future revisions of this document or in
`08-observability.md` once a vertical slice has been implemented.

- **Detailed observability.** Specific metric names, dashboard structure, alert thresholds, span attribute conventions. Deferred to `08`.
- **Helm chart conventions.** Values structure, templating patterns. Deferred to when the chart is built.
- **Operational runbook.** How to back up, restore, upgrade, rotate keys. Deferred to operations.
- **Security threat model.** Beyond the architecture-level posture in `02-architecture.md` §8.
- **Performance tuning.** Index tuning, query optimization, autovacuum settings. Empirical; addressed once load patterns are real.

## 16. The first vertical slice — recommended scope

> **Revised on 2026-05-01:** Renumbered from §15 when frontend
> conventions arrived in §14. This slice description is historical at
> this point — slice 1 landed back in slice 1 (commit `9f4767a` and
> earlier). It stays here as a worked example of the vertical-slicing
> approach that subsequent slices follow.

To establish the patterns above against working code, the recommended first slice is:

**Goal:** A user can sign in, sign out, and the customer admin can list users via the API. Sessions persist across restarts.

**Scope:**
- Repository scaffolding (Makefile, go.mod, CI).
- The `pgcrypto` migration plus the `users` and `sessions` tables (only those two).
- The `internal/domain/user` package with `User`, `Session`, and `Repository`.
- The Postgres implementations.
- The `internal/auth` package with `SessionStore`, password hashing, CSRF.
- The `internal/api` package with the auth middleware, error helpers, and these endpoints:
  - `POST /api/v1/auth/login`
  - `POST /api/v1/auth/logout`
  - `GET /api/v1/auth/me`
  - `GET /api/v1/users` (admin only)
  - `POST /api/v1/users` (admin only)
- The `cmd/api` and `cmd/admin` binaries.
- Unit tests for everything; integration tests for the repository and the handlers.
- A working Dockerfile for the API.
- A README with `make dev-up` instructions.

**Out of scope for the first slice:**
- The worker and any background jobs.
- The Mender integration layer.
- Devices, ownerships, catalog, deployments, audit log.
- The SPA.
- The Helm chart.
- OpenAPI codegen wiring (write the YAML by hand for the few endpoints; codegen wires up in slice 2).

This slice is intentionally small. Its purpose is to validate the conventions in this document by exercising every layer end-to-end. Once it lands, this document gets a revision pass to correct anything that didn't survive contact with reality, and subsequent slices proceed against the corrected conventions.
