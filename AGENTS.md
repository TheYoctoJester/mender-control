# AGENTS.md

Bootstrap notes for AI coding agents working on **Mender Control**.
Primary target: Claude Code. All other tools (Cursor, Aider, Codex
CLI, OpenAI Code Interpreter, etc.) read the same content; any
tool-specific notes are at the bottom.

If you are an AI agent, read this file end-to-end before doing
anything else, then proceed to the resume pointer in the next
section.

## What this repo is

Mender Control is a separately-deployed Go + Postgres + React
product that sits between an existing **Mender Enterprise** tenant
and end users of the devices that tenant manages. It consumes the
Mender Server purely through its public Management API and owns
its own users, device-ownership mapping, curated release catalog,
and audit log. v1 is single-tenant per deployment. It is **not**
a fork or theme of the Mender UI.

The full design lives in `docs/planning/00-` through `09-`. Treat
those documents as the **source of truth** ahead of training-data
intuition: when a planning doc names a Go package, table, endpoint,
or field, that name is a decision — use it verbatim, do not invent
synonyms.

## Resume — read this first

**`docs/PROGRESS.md`** is the live state of play. Read it
end-to-end before starting work. It carries:

- which slices are done / deferred / future (slice table near §
  "Project status")
- a "Polish log" tracking each post-slice fix
- the LAN quickstart (`make dev-up`, master-key generation,
  `bin/admin user create-admin`, `bin/api`, `bin/worker`)
- a "How to start the next session productively" recipe at the
  bottom

Then `git log --oneline | head -20` to confirm what landed last.

## Bootstrap reading order

For a fresh agent, read in this order before writing code:

1. `docs/PROGRESS.md` — current state
2. `README.md` — one-paragraph framing + pointers
3. `docs/planning/00-research-findings.md` — what Mender Server
   actually does (constrains every later decision)
4. `docs/planning/01-overview.md` — product scope, v1 non-goals
5. `docs/planning/02-architecture.md` — runtime topology, tech stack
6. `docs/planning/03-mender-server-integration.md` — PAT lifecycle,
   polling, chunking; the riskiest subsystem
7. `docs/planning/04-domain-model.md` — entities + interfaces
8. `docs/planning/06-database-schema.md` — Postgres schema (read
   alongside 04)
9. `docs/planning/05-api-spec.md` — HTTP surface
10. `docs/planning/09-conventions.md` — code layout, errors,
    logging, configuration, testing, CI

`08-observability.md` and `10-deferred-and-open-questions.md`
are referenced in passing but not yet written. Don't write them
preemptively. `07-ux-flows.md` exists and has been revised
in-place; read it alongside `05-api-spec.md` when touching the SPA.

## Build / test / run

Make targets are the canonical entrypoints
(`docs/planning/09-conventions.md` §2.1):

```sh
make ci             # Go + frontend lint, typecheck, unit + integration
make test           # Go unit + integration with -race
make build          # bin/api, bin/worker, bin/admin (also bundles SPA)
make dev-up         # docker-compose Postgres on :5432
make dev-down       # stop (volume preserved)
make dev-nuke       # stop and wipe volume
make migrate-up     # apply migrations (api binary also auto-migrates)
make fmt vet lint   # individual lint passes
```

Frontend toolchain: Node 22+, pnpm. `cd frontend && pnpm install
&& pnpm typecheck && pnpm test`.

The full LAN run recipe (env vars, listen address, cookie-secure
flag, etc.) lives in `docs/PROGRESS.md` §"Quick start: build and
run on the LAN" — follow that exactly, do not reinvent.

## Schema migrations

`migrations/` was squashed on 2026-05-03 into a single baseline
(`20260504100000_baseline.up.sql`). The historical per-slice
migrations are no longer in the tree — the design notes in
`docs/planning/06-database-schema.md` and the slice walkthroughs
in `docs/PROGRESS.md` still describe how each table came to be,
but the authoritative current-shape DDL is the baseline file.

Operators with a DB that ran the old per-slice migrations need
to point `schema_migrations` at the baseline before running any
new migrations:

```sql
UPDATE schema_migrations SET version = 20260504100000, dirty = false;
```

Fresh installs just `make dev-up && make migrate-up`. New
schema changes go in new `<timestamp>_<name>.up.sql` files
ordered after the baseline.

## Decisions that are easy to violate by accident

These come up across `docs/planning/` repeatedly and are the ones
an AI implementer is most likely to "improve" away. Don't.

- **Design against the non-Enterprise Mender API surface** even
  though the product *requires* an Enterprise tenant commercially.
  v1 uses only v1 management endpoints, only static-group /
  explicit-device-list deployment targeting, no dynamic groups,
  no v2 deployments, no PAT scoping. (`00` §2.2, `01` §4)
- **Device ownership lives in this product's Postgres**, never in
  Mender Server groups or tags. At deploy time, MC resolves the
  device-ID list locally and passes it as an explicit
  `devices: [...]` array. (`00` §2.3)
- **Only the worker talks to Mender Server.** `internal/mender`
  is imported only by `internal/worker`, never `internal/api`.
  Enforced by an `internal/` boundary check in CI. (`02` §2.2,
  `03` preamble)
- **`POST /deployments` returns the new deployment ID in the
  `Location` header, not the body.** Parse the header. (`00` §2.5)
- **No deployment-status webhooks exist.** Status comes from a
  polling worker with adaptive intervals and chunking. (`00` §2.4,
  `02` §6.1)
- **PAT is encrypted at rest** (AES-256-GCM, key from a master
  secret loaded at startup, never in DB). Never log it; mask to
  last 4 chars of the PAT *id* even in error paths. (`02` §8,
  `09` §5.2)
- **Audit log is append-only.** No `DELETE` or `UPDATE` on
  `audit_events`. Old entries with stale `subject_type` strings
  are left in place; never rewrite history to clean up a rename.
  (`00` §2.6, `02` §8)

## v1 non-goals (do not extrapolate)

`docs/planning/01-overview.md` §5 has the full list. The ones an
AI implementer is most likely to slip in by mistake:

- No OIDC/SAML/SSO. Built-in user store only.
- No external CRM/ERP/IdP/licensing adapters (interfaces designed
  for, not implemented).
- No end-user-initiated rollback, device claiming, log retrieval,
  or remote troubleshooting.
- No multi-tenancy. One MC instance per Mender tenant.
- No public/stable API contract — MC's API is consumed by MC's own
  SPA only.
- No SSE/WebSockets — frontend polls.
- No GraphQL, gRPC, protobuf, MongoDB, NATS/Redis/Kafka/RabbitMQ,
  ORM, or React meta-framework.
- No air-gapped operation.

If a v1 task seems to require any of these, **escalate** to the
human, don't slip it in.

## Commit style

- **One concern per commit.** Don't bundle a bug fix, a refactor,
  and the test that pins them into one commit.
- **GPG-signed** with the developer's configured key (already set
  in `git config`).
- **Signed-off-by** the human developer (use the email already in
  `git config user.email`).
- **Co-Authored-By** the AI assistant. Match the model identifier
  in use; e.g. `Co-Authored-By: Claude Opus 4.7 <noreply@anthropic.com>`.
  No additional Claude/AI attributions.
- **No `--no-verify`**, no `--no-gpg-sign`. If a hook fails, fix
  the underlying issue and create a new commit.
- **Never amend an already-pushed commit** without explicit human
  go-ahead.
- The project's `CLAUDE.md` is **gitignored** by design (per
  user-global rule about mendersoftware repos) — never `git add` it.

Recent commits in `git log` are good templates: tight subject (50–
70 char), 1–2 short body paragraphs explaining *why*, signed and
co-authored. Don't use emojis.

## House rules

- **Don't create new docs unless asked.** The planning set is
  closed; revisions go in-place with a `> **Revised on YYYY-MM-DD:**`
  inline note (`01-overview.md` §6.3). Out-of-date but
  historically-relevant content moves to a "Historical notes"
  section at the end of the doc, not deleted.
- **Don't run destructive git ops** (`reset --hard`, force-push,
  branch deletion) without explicit human confirmation.
- **Don't add abstractions for hypothetical future requirements.**
  Three similar lines beats a premature interface.
- **Trust internal callers.** Validate at system boundaries
  (HTTP, external API), not between in-tree packages.

## Tool-specific notes

- **Claude Code**: auto-loads `CLAUDE.md` from the repo root if
  present. That file is **gitignored** (per the user-global rule
  for mendersoftware repos) and is a thin Claude-Code-only
  supplement to this one — it can hold per-developer notes, the
  current project's `.env.local` reminders, etc., but the
  authoritative agent bootstrap is *this* file. New Claude
  sessions on this machine will see both; on a fresh clone they
  will only see this one, which is fine.
- **Cursor / Aider / Codex CLI / others**: this file is the
  canonical entry. No tool-specific config files
  (`.cursor/`, `.aider*`, `.codex/`) are tracked; treat their
  absence as deliberate.
- **All tools**: read `docs/PROGRESS.md` next, then proceed to
  the planning docs in the order listed above.
