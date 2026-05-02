# Mender Control

A self-hosted multi-stakeholder portal that turns the Mender Server's
manufacturer-oriented model into a customer-end-user-oriented model, on top of
the existing Mender APIs. See [`docs/planning/01-overview.md`](docs/planning/01-overview.md)
for the full product framing.

This repository is in **slice 4.2** of the v1 implementation: auth + users +
sessions + audit log + Mender bootstrap probe + PAT persistence + system
config + device cache + a `SyncDevices` function that pulls from Mender.
**The worker subsystem (slice 4.3) is the next step**; until it lands, the
device cache is populated only by manual code invocation.

Current operational state, end-to-end test recipe, and resume notes for the
next session live in **[`docs/PROGRESS.md`](docs/PROGRESS.md)**. Read that
first if you're picking up after a break.

AI coding agents (Claude Code, Cursor, Aider, Codex CLI, …) should start at
**[`AGENTS.md`](AGENTS.md)** for the bootstrap reading order, build/test/run
commands, and the load-bearing decisions that are easy to "improve" away.

## Layout

The repository follows the layout in [`docs/planning/09-conventions.md`](docs/planning/09-conventions.md) §1:

- `cmd/{api,worker,admin}/` — three binary entry points.
- `internal/` — all real logic.
- `migrations/` — `golang-migrate` SQL files.
- `openapi/` — hand-edited OpenAPI 3 spec.
- `deploy/{docker,helm}/` — container Dockerfiles and Helm chart.
- `docs/planning/` — the design document set; the source of truth for v1.

## Toolchain

- Go 1.23+
- PostgreSQL 16+
- Docker (for `make dev-up` and Testcontainers integration tests)

Optional but recommended: `golangci-lint`, `gofumpt`, `goimports`, `sqlc`,
`golang-migrate`, `sqlfluff`.

## Getting started

```sh
make dev-up        # Start PostgreSQL via Docker
make migrate-up    # Apply schema
make build         # Compile binaries to bin/
make ci            # Lint + vet + tests (unit + integration)
```

Full step-by-step instructions for running the API on the LAN (master key
generation, admin creation, curl flows for every working endpoint) are in
**[`docs/PROGRESS.md`](docs/PROGRESS.md) §Quick start**.

Required environment variables for running the API server are documented in
[`.env.example`](.env.example).

## Documentation

The numbered planning documents under `docs/planning/` are decision-dense:
when a doc names a Go package, table, endpoint, or field, that name is the
decision. Reading order:

1. `00-research-findings.md` — Mender Server reality check.
2. `01-overview.md` — product framing, v1 scope.
3. `02-architecture.md` — runtime topology, tech stack.
4. `03-mender-server-integration.md` — the riskiest subsystem.
5. `04-domain-model.md` — entities and abstraction interfaces.
6. `06-database-schema.md` — concrete PostgreSQL schema.
7. `05-api-spec.md` — HTTP API surface.
8. `09-conventions.md` — code structure, errors, logging, configuration, testing.

## License

TBD.
