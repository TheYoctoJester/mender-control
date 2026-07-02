# Mender Control

[![CI](https://github.com/TheYoctoJester/mender-control/actions/workflows/ci.yml/badge.svg)](https://github.com/TheYoctoJester/mender-control/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/TheYoctoJester/mender-control?include_prereleases&sort=semver&label=release)](https://github.com/TheYoctoJester/mender-control/releases)

> **⚠️ Experimental.** This project is provided **"AS IS", without
> warranties or conditions of any kind**, and **without any support**.
> It is an experiment, not a supported product — do not deploy it in
> production or rely on it for anything critical. See
> [`LICENSE`](LICENSE) (Apache-2.0), sections 7 and 8.

A self-hosted multi-stakeholder portal that turns the Mender Server's
manufacturer-oriented model into a customer-end-user-oriented model, on top of
the existing Mender APIs. See [`docs/planning/01-overview.md`](docs/planning/01-overview.md)
for the full product framing.

The product is past its core build-out: authentication, users + sessions,
audit log, Mender bootstrap, device cache + worker, ownerships, a curated
release catalog (channels + listings), end-user releases / deployments,
artifact download, organizations as a logical-multi-tenancy scope,
the device-claim workflow, and an admin Inbox. The remaining major
roadmap item is a Helm chart (slice 10).

## Try it

The easiest way to evaluate Mender Control is the self-contained bundle
attached to each [release](https://github.com/TheYoctoJester/mender-control/releases).
You need Docker with Compose v2 on a `linux/amd64` host:

```sh
tar xzf mender-control-eval-*.tar.gz
cd mender-control-eval
./run.sh --check     # preflight
./run.sh             # loads the image and brings up the stack
```

Then open <http://localhost:8080> and sign in with the credentials
`run.sh` prints. `./run.sh --wipe` removes everything.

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
- `openapi/` — hand-edited OpenAPI 3 spec. **Out of date**: captures only
  the slice-1 surface (auth + admin users). The live HTTP contract is the
  handlers under `internal/api/`.
- `deploy/docker/` — container Dockerfiles. `deploy/helm/` is reserved for
  the Helm chart and is currently empty (slice 10, pending).
- `docs/planning/` — the design document set; the source of truth for v1.

## Toolchain

- Go 1.25+ (the module declares `go 1.25.0` in `go.mod`)
- PostgreSQL 16+
- Node 22+ and pnpm 10 (pinned in `frontend/package.json` via
  `packageManager`; let corepack handle it, or install pnpm 10 directly)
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

Before running `bin/api`, generate a master key and put it in `.env.local`
— `bin/api` refuses to start without one:

```sh
head -c 32 /dev/urandom | base64 > .master-key
chmod 600 .master-key
echo "MENDER_CONTROL_MASTER_KEY=$(cat .master-key)" >> .env.local
```

Full step-by-step instructions for running the API on the LAN (admin
creation, the rest of the env-var set, curl flows for every working
endpoint) are in **[`docs/PROGRESS.md`](docs/PROGRESS.md) §Quick start**.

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

Licensed under the Apache License, Version 2.0. See [`LICENSE`](LICENSE)
for the full text and [`NOTICE`](NOTICE) for attribution.

The software is distributed on an "AS IS" basis, **without warranties or
conditions of any kind**, and **without support**.
