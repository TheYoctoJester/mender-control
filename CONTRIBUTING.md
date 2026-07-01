# Contributing to Mender Control

Thanks for your interest. First, set expectations honestly:

> **Mender Control is experimental and unsupported.** It is provided
> "AS IS" with no warranty (see [`LICENSE`](LICENSE)). Issues and pull
> requests are welcome, but there is no service-level promise on
> triage, review, or merge timelines.

## Before you start

- The **design is the source of truth.** The numbered documents under
  [`docs/planning/`](docs/planning/) are decision-dense: when a doc
  names a Go package, table, endpoint, or field, that name is the
  decision — reuse it rather than inventing a synonym.
- [`AGENTS.md`](AGENTS.md) is the fastest orientation: what the repo
  is, the reading order, the build/test/run commands, and the
  load-bearing decisions that are easy to "improve" away. It is
  written for AI coding agents but reads just as well for humans.
- [`docs/PROGRESS.md`](docs/PROGRESS.md) is the live state of play —
  which parts are done, deferred, or future.

Please open an issue to discuss anything non-trivial before investing
in a large change, so it doesn't collide with the design or the v1
non-goals listed in `docs/planning/01-overview.md` §5.

## Development setup

Make targets are the canonical entrypoints:

```sh
make dev-up        # PostgreSQL via Docker on :5432
make migrate-up    # apply schema
make build         # bin/api, bin/worker, bin/admin (also bundles the SPA)
make test          # Go unit + integration with -race
make ci            # full gate: Go + frontend lint, typecheck, unit + integration
```

Frontend: Node 22+ and pnpm — `cd frontend && pnpm install && pnpm typecheck && pnpm test`.

Toolchain versions and the full LAN run recipe (env vars, master-key
generation, admin creation) are in `docs/PROGRESS.md`.

**Run `make ci` and make sure it is green before opening a pull
request.** CI runs the same gate.

## Commit and pull-request conventions

- **One concern per commit.** Don't bundle a bug fix, a refactor, and
  its test into a single commit.
- **Conventional-style subjects**, matching the existing history:
  `feat(scope): …`, `fix(scope): …`, `docs: …`, `chore: …`. Keep the
  subject to ~50–70 characters; use the body to explain *why*. No
  emojis.
- **Sign off every commit** (`git commit -s`) to certify the
  [Developer Certificate of Origin](https://developercertificate.org/).
  Your `Signed-off-by` line asserts you have the right to submit the
  work under the project's license.
- **GPG-signed commits** are used throughout this repo and are
  preferred for contributions.
- Do not use `--no-verify`; if a hook fails, fix the cause and commit
  again rather than bypassing it.

To contribute:

1. Fork the repository and create a topic branch off `main`.
2. Make your change with tests; keep `make ci` green.
3. Open a pull request describing what changed and why, linking any
   related issue.

## License

By contributing, you agree that your contributions are licensed under
the [Apache License, Version 2.0](LICENSE), the same terms that cover
the project.
