# Mender Control — Progress and Operations

**Last updated:** 2026-05-01 (slice 6 complete).
**Authoritative design source:** `docs/planning/00`–`09`. Read those before
any new slice. This file is operational state and resume notes; the
planning set is the source of truth for what gets built.

---

## TL;DR — where we are

Slice 1 (auth + users + sessions), slice 2 (audit log), slice 3 (crypto
+ system_config + Mender HTTP client + bootstrap probe + PAT persist +
system config read/write), slice 4.1–4.2 (device cache + Mender
device-list + `SyncDevices` function), slice 4.3 (River queue + real
worker binary + recurring `device_sync` job), slice 4.5 (React SPA
admin shell + `internal/spa` static serving + `07-ux-flows` admin
section + `09-conventions` §14 frontend conventions), slice 4.4 (Mender
webhook receiver + `device_event` worker + secret rotation endpoint and
UI), slice 5 (`ownerships` table + `internal/domain/ownership` package
+ `POST/DELETE /ownerships` admin endpoints + `GET /me/devices`
end-user endpoint + `has_owner` filter on admin device list), and
slice 5.5 (`EndUserShell` + `MyDevicesPage` + role-aware routing +
"View as end user" admin affordance), and **slice 6 (`catalog_entries`
table + admin CRUD + `/me/catalog` end-user endpoint + admin Catalog
SPA page + end-user Releases SPA page)** are done, all GPG-signed,
all CI-green.

The customer admin can, **in a browser at `http://<host>:8080`**:
1. Sign in, see "Mender Control" app shell, sign out.
2. List users, search/filter by role, create new users.
3. Browse the audit log with action / severity / from / to filters.
4. Configure branding and operational tunables on `/system`.
5. Bootstrap the Mender Server connection on `/system/mender` (probe
   then persist the PAT; both states surface in the UI).
6. Browse the device cache populated by the worker; assign / change /
   revoke the active owner of any device.
7. Click "View as end user" to render the end-user shell against the
   admin's own session (the data is empty for admins; the affordance
   is for previewing the layout).

An **end user** can, in the same browser, sign in and:
1. Land on `/me/devices` showing devices assigned to them.
2. Sign out.

Admin-only routes (`/devices`, `/users`, `/audit`, `/system`,
`/system/mender`) redirect end users to `/me/devices` rather than
rendering an admin page that 403s every API call.

The same flows still work via curl against `/api/v1/*` — the API
contract is unchanged. `bin/api` serves the SPA at `/` and any
unmatched non-API path; `/assets/*` carries the immutable cache
header; missing assets 404 (no SPA-shell fallback for asset URLs to
avoid masking stale-bundle issues).

The next slice is **7 — Deployments**. The end-user shell already
has the Devices and Releases views (slice 5.5 + slice 6); slice 7
adds the deploy action and per-deployment status polling. After
that, only PAT rotation (slice 8) and the Helm chart (slice 10)
remain.

Other future slices: deployments (7), PAT rotation (8), Helm
chart (10).

---

## Quick start: build and run on the LAN

Tested on Linux. Host LAN IP at the time of writing: `192.168.10.100`.
Substitute with `hostname -I | awk '{print $1}'` or whichever interface
you want to expose.

### 0. Prerequisites already on this host

| Tool | Path | Why |
|---|---|---|
| Go 1.26.2 | `~/.local/go`, symlinked into `~/.local/bin/go` | compiler |
| Docker + compose plugin | system | dev Postgres |
| `golangci-lint` v1.64.8 | `~/.local/bin` | lint |
| `gofumpt`, `goimports` | `~/.local/bin` | formatting |
| `sqlc` v1.31.1 | `~/.local/bin` | query code generation |
| `golang-migrate` | `~/.local/bin` | migration CLI |

If any of those go missing, see *Recreating the toolchain* below.

### 1. Bring up Postgres

```sh
cd /home/tyj/builds/mender-control
make dev-up           # starts mc-dev-postgres on 5432
```

### 2. Generate (or restore) the master encryption key

The PAT and the webhook secret are AES-256-GCM-encrypted at rest under
this key. **If the key is lost, encrypted rows become unreadable** — you
have to re-bootstrap. Persist it.

```sh
# First time only:
head -c 32 /dev/urandom | base64 > .master-key
chmod 600 .master-key
echo 'MENDER_CONTROL_MASTER_KEY='"$(cat .master-key)" >> .env.local
```

`.env.local` is gitignored. The same file already holds
`MENDER_TEST_SERVER_URL` and `MENDER_TEST_PAT` for VCR fixture
recording (slice 3.3+).

### 3. Compile the binaries

```sh
make build            # produces bin/api, bin/worker, bin/admin
```

`bin/worker` is a real process as of slice 4.3 — see *Running the
worker* below.

### 4. Apply migrations and create the first customer admin

The `bin/admin` binary applies any pending migrations before doing
anything else, so this also brings the schema up to date.

```sh
set -a; source .env.local; set +a
export MENDER_CONTROL_DATABASE_URL=postgres://mender_control:dev@localhost:5432/mender_control?sslmode=disable
export MENDER_CONTROL_ENV=development

echo 'admin-pw-please-change-me' | bin/admin user create-admin \
    --email josef@example.com \
    --display-name 'Josef' \
    --password-stdin
```

### 5. Start the API on the LAN

```sh
set -a; source .env.local; set +a
export MENDER_CONTROL_DATABASE_URL=postgres://mender_control:dev@localhost:5432/mender_control?sslmode=disable
export MENDER_CONTROL_ENV=development
export MENDER_CONTROL_COOKIE_SECURE=false   # required for HTTP cookie testing
export MENDER_CONTROL_LISTEN_ADDR=0.0.0.0:8080

bin/api
```

Notes:
- `MENDER_CONTROL_LISTEN_ADDR=0.0.0.0:8080` binds to every interface so
  another LAN host can reach it. The compiled-in default is `:8080`,
  which already means "all interfaces", but stating `0.0.0.0` makes it
  explicit and survives bind-config drift.
- `MENDER_CONTROL_COOKIE_SECURE=false` lets cookies travel over plain
  HTTP. **Never set this in production** — the bootstrap will reject it
  if `MENDER_CONTROL_ENV=production` is set without HTTPS termination.
- The host's firewall must allow inbound 8080. On Debian/Ubuntu with
  ufw: `sudo ufw allow from 192.168.10.0/24 to any port 8080`.

### 6. From another LAN machine, exercise the working flows

Replace `192.168.10.100` with the host's actual LAN IP (`hostname -I`
on the API host).

```sh
LAN=192.168.10.100:8080
JAR=/tmp/mc-cookies.jar; rm -f "$JAR"

# Health
curl -fsS http://$LAN/healthz

# Login (admin)
curl -sS -c "$JAR" -X POST http://$LAN/api/v1/auth/login \
    -H 'Content-Type: application/json' \
    -d '{"email":"josef@example.com","password":"admin-pw-please-change-me"}'

# Pull the CSRF cookie value into a header for state-changing calls
CSRF=$(awk '/mc_csrf/ {print $7}' "$JAR" | head -1)

# Who am I
curl -sS -b "$JAR" http://$LAN/api/v1/auth/me

# List users (admin only)
curl -sS -b "$JAR" http://$LAN/api/v1/users

# Test Mender connection (live probe; needs the PAT in your .env.local)
curl -sS -b "$JAR" -X POST http://$LAN/api/v1/system/mender/test \
    -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" \
    -d "{\"server_url\":\"https://hosted.mender.io\",\"pat\":\"$MENDER_TEST_PAT\"}"

# Persist the PAT (encrypted at rest)
curl -sS -b "$JAR" -X PUT http://$LAN/api/v1/system/mender/pat \
    -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" \
    -d "{\"server_url\":\"https://hosted.mender.io\",\"pat\":\"$MENDER_TEST_PAT\"}"

# Read system config (PAT + webhook secret are masked)
curl -sS -b "$JAR" http://$LAN/api/v1/system/config

# Update branding
curl -sS -b "$JAR" -X PATCH http://$LAN/api/v1/system/config \
    -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" \
    -d '{"branding":{"primary_color":"#ff6600","product_name":"My Portal"}}'

# Audit trail of everything you just did
curl -sS -b "$JAR" http://$LAN/api/v1/audit

# Devices cache (populated by the worker on the configured cadence)
curl -sS -b "$JAR" http://$LAN/api/v1/devices

# Logout
curl -sS -b "$JAR" -X POST http://$LAN/api/v1/auth/logout -H "X-CSRF-Token: $CSRF"
```

### 7. Running the worker

In a second terminal, with the same env exported:

```sh
set -a; source .env.local; set +a
export MENDER_CONTROL_DATABASE_URL=postgres://mender_control:dev@localhost:5432/mender_control?sslmode=disable
export MENDER_CONTROL_ENV=development

bin/worker
```

The worker reads `system_config.device_sync_interval_seconds` (default
900s = 15min), schedules a recurring `device_sync` River job, and runs
one immediately on startup. Logs include `device sync complete
devices_fetched=N devices_upserted=N pages=N` per run.

Auth-category errors from Mender (revoked/expired PAT) flip
`mender_pat_state` to `invalid` and stop further sync attempts until
the operator runs `PUT /system/mender/pat` again. The unit tests in
`internal/worker/device_sync_test.go` pin this behaviour.

The worker re-reads `device_sync_interval_seconds` only at startup —
changing the interval via `PATCH /system/config` requires a worker
restart for the new cadence to take effect. Documented limitation;
revisit if it becomes a problem.

---

## What works in detail

| Endpoint | Auth | Notes |
|---|---|---|
| `POST /api/v1/auth/login` | public | wrong pwd → 401, disabled → 403, unknown user → 401, all emit `user.login_failed` audit event |
| `POST /api/v1/auth/logout` | user | idempotent; clears cookies; emits `user.logout` |
| `GET /api/v1/auth/me` | user | returns id/email/display_name/role/last_login_at |
| `GET /api/v1/auth/csrf` | user | refresh the CSRF token without ending the session |
| `GET /api/v1/users` | admin | cursor pagination, role/status/q filters, sort_by/sort_dir |
| `POST /api/v1/users` | admin | requires `initial_password` (welcome-email path is slice 5+); 409 on duplicate; emits `user.create` |
| `GET /api/v1/audit` | admin | filters: from/to/actor_id/action/subject_type/subject_id/severity; 90-day max range |
| `POST /api/v1/system/mender/test` | admin | live probe of Mender URL+PAT; returns reachable+identity+plan+addons; 200 even on probe failure |
| `PUT /api/v1/system/mender/pat` | admin | probes, encrypts, persists; emits `pat.configure`; 422 on probe failure |
| `GET /api/v1/system/config` | admin | masked (no PAT plaintext, no webhook secret) |
| `PATCH /api/v1/system/config` | admin | branding + operational fields; emits `system.config_change` |
| `GET /api/v1/devices` | admin | cached devices; status/device_type/q filters; cursor pagination |
| `GET /healthz` `/readyz` | public | k8s probes |

**Sessions persist across API restart** — slice 1's acceptance criterion.
This was verified in the slice 1 commit and again at the end of slice 3.

---

## Project status — slices

| Slice | Description | State |
|---|---|---|
| 1 | Repo scaffold, auth, users, sessions, conventions in code | ✅ done |
| 2 | Audit log subsystem; emission from auth + user-create | ✅ done |
| 3.1 | AES-256-GCM crypto helper | ✅ done |
| 3.2 | `system_config` table + repo with encrypted webhook secret | ✅ done |
| 3.3 | Mender HTTP client, error categorization, bootstrap probe, VCR fixtures | ✅ done |
| 3.4a | `POST /system/mender/test` admin probe endpoint | ✅ done |
| 3.4b | `PUT /system/mender/pat` persist + `mender_pat_secret` table | ✅ done |
| 3.4c | `GET / PATCH /system/config` | ✅ done |
| 4.1 | `devices` cache table + domain + Postgres repo + admin list endpoint | ✅ done |
| 4.2 | Mender inventory device-list endpoint + `SyncDevices` function + VCR | ✅ done |
| 4.3 | River queue + worker binary running jobs + `device_sync` recurring job | ✅ done |
| 4.5 | Frontend admin shell + SPA static serving + `07-ux-flows` admin section | ✅ done |
| 4.4 | Webhook receiver (`POST /api/v1/webhooks/mender`) for event-driven sync | ✅ done |
| 5 | Ownership entity + `POST/DELETE /ownerships` + `GET /me/devices` (backend) | ✅ done |
| 5.5 | End-user SPA shell at `/me/devices` + role-aware routing + admin "View as end user" | ✅ done |
| 6 | Catalog (release curation) — backend + admin SPA + end-user Releases page | ✅ done |
| **7** | **Deployments — chunking + status polling + abort** | **next** |
| 8 | PAT rotation flow (`mender_pat_pending`, `mender_pat_revoking`) | future |
| 9 | Frontend end-user shell + ownership/catalog/deployment UI | future |
| 10 | Helm chart | future |

> **Revised on 2026-05-01:** Slice 9 (was "SPA frontend") is split. A new
> slice **4.5** delivers the admin-side SPA on top of the already-shipped
> backend (auth, users, audit, system config, Mender bootstrap, devices
> read). The original slice 9 is re-scoped to the end-user shell plus the
> UIs for ownership/catalog/deployments, which depend on slices 5-8.
> Rationale: `01-overview.md` makes the SPA part of v1 product framing,
> not a deferred concern; deferring everything to a single slice 9 was
> a sequencing oversight. See plan
> `(internal planning notes)`.

**Doc revisions** added inline (per `01-overview.md` §6.3):

- `09-conventions.md` §11.1 — Dockerfile bumped to `golang:1.25` (transitive dep `go 1.25.0`).
- `09-conventions.md` §1.1 — handlers fold into `internal/api/` instead of a `handlers/` subpackage.
- `04-domain-model.md` §7.2 — audit action vocabulary gained `user.login` / `user.login_failed` / `user.logout`.

The slice-4.2 commit message also documents a *non-doc* deviation: the
device-sync uses only `/api/management/v1/inventory/devices` instead of
joining devauth + inventory. Reason: v1 devauth `GET /devices` returns
404 on Hosted Mender 7.5.7-2437221786+1, and v2 devauth is
Enterprise-only — using v2 would violate `00-research-findings.md`
§2.2's "design against the non-Enterprise API surface" principle.
Inventory's `identity.status` attribute carries the auth status, which
is enough.

---

## Operational facts to keep around

### PATs minted on the user's Hosted Mender tenant during this session

| Name | Created | Expiry | Stored | Status |
|---|---|---|---|---|
| `mender-control-claude-test` | 2026-04-30 ~20:53 | 2026-05-30 | nowhere (was for one-off recording) | **revoke when convenient** |
| `mender-control-claude-test-2` | 2026-04-30 ~20:53 | 2026-05-30 | `.env.local` (gitignored) | active |

Both can be revoked from the Mender UI at hosted.mender.io → Settings →
Personal access tokens. New PATs can be minted any time via the same
UI; drop the new value into `.env.local` and re-record fixtures.

### Hosted Mender tenant facts (observed during recording)

- Tenant: `nt_Example` (`000000000000000000000000`)
- Plan: `enterprise`
- Add-ons enabled: troubleshoot, configure, monitor
- User: `00000000-0000-0000-0000-000000000000` / `user@example.com`
- Server version observed: `7.5.7-2437221786+1`
- v1 devauth `GET /devices` is gone; v2 devauth works but is Enterprise-only

### Files gitignored at the repo root

- `CLAUDE.md` — Claude Code's per-project instructions; not committed per
  the user's global rule about mendersoftware repos.
- `.env.local` — local secrets (PAT, master key, etc.).
- `.env`, `*.local` — for any other dev-time overrides.

### Dev Postgres container

- Image: `postgres:16-alpine`
- Container name: `mc-dev-postgres`
- Port: `5432`
- DB / user / password: `mender_control` / `mender_control` / `dev`
- Volume: `mc-dev-pgdata` — `make dev-down` stops the container and
  preserves the volume (admin user, encrypted PAT, devices, audit log
  all survive). Use `make dev-nuke` to drop the volume too — only
  needed for a fresh-schema run.

### VCR cassettes

Under `internal/mender/recordings/`:

- `probe_success.yaml` — `GET /useradm/users/me`, 200
- `probe_bad_pat.yaml` — `GET /useradm/users/me`, 401
- `inventory_devices.yaml` — `GET /inventory/devices?page=1&per_page=5`, 200

CI replays them deterministically. To refresh after a Mender server
upgrade or schema change, see `internal/mender/recordings/README.md`.

---

## Recreating the toolchain on a new host

If you're moving this repo to a different machine, you'll need:

```sh
# Go 1.26 (or any 1.25+)
mkdir -p ~/.local && cd ~/.local
curl -fL https://go.dev/dl/go1.26.2.linux-amd64.tar.gz | tar -xz
ln -sf ~/.local/go/bin/go    ~/.local/bin/go
ln -sf ~/.local/go/bin/gofmt ~/.local/bin/gofmt

# Dev tools (parallel install)
GOBIN=$HOME/.local/bin go install github.com/golangci/golangci-lint/cmd/golangci-lint@v1.64.8 &
GOBIN=$HOME/.local/bin go install mvdan.cc/gofumpt@latest &
GOBIN=$HOME/.local/bin go install golang.org/x/tools/cmd/goimports@latest &
GOBIN=$HOME/.local/bin go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest &
GOBIN=$HOME/.local/bin go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest &
wait
```

`go.sum` is committed, so `go build ./...` is reproducible from there.

---

## Resuming work — the next slice

### Slice 7 — Deployments (chunking + status polling + abort)

Goal: end users (and admins) can deploy a catalog release to a chosen
subset of owned devices. The deployment is chunked at the
configured chunk size (default 5000 devices/chunk per
`03-mender-server-integration.md` §5), polled by a worker job for
status updates, and abortable from the admin UI.

This is the largest single slice in the v1 plan. The high-level
shape:

1. Migration: `deployments` and `mender_deployments` tables per
   `06-database-schema.md` §4.7–§4.8.
2. `internal/domain/deployment/` — entity, repository interface,
   fakes.
3. Postgres impl + sqlc queries.
4. Mender client: `POST /deployments/deployments` per
   `03-mender-server-integration.md` §5. Parse the deployment ID
   from the `Location` header, NOT the body. Per-deployment
   status fetch.
5. River jobs: `deployment_chunk_create`, `deployment_status_poll`
   (adaptive interval per `03` §6), `deployment_abort_one`.
6. API endpoints:
   - `POST /api/v1/deployments` (any auth): create — body has
     `catalog_entry_id` + `device_ids`. End users restricted to
     their own devices; admins can target any.
   - `GET /api/v1/deployments` (admin) and
     `GET /api/v1/me/deployments` (end user, scoped to deployments
     they initiated).
   - `GET /api/v1/deployments/{id}` (auth-aware: end users see
     only their own).
   - `POST /api/v1/deployments/{id}/abort`.
7. Audit codes: `deployment.create`, `deployment.abort`.
8. SPA: end-user "Deploy" wizard from `/me/catalog/{id}` flowing
   into a `/me/deployments` progress page; admin equivalents.
9. Tests: chunking math, polling-cadence transitions, abort
   semantics; postgres-backed integration; live e2e against the
   Hosted Mender tenant.

After slice 7, slices 8 (PAT rotation) and 10 (Helm) are all
that's left of v1. The originally-numbered slice 9 (full end-user
SPA buildout) is mostly absorbed into 5.5 + 6 + 7 — only an
end-user audit-trail page (`GET /me/audit`) and per-device
detail-page polish remain from its scope.

### How to start the next session productively

1. Read this file end-to-end.
2. `git log --oneline | head -20` — confirm where the tree is.
3. `make ci` — Go + frontend lint, typecheck, unit tests, integration.
4. Read `docs/planning/04-domain-model.md` §6 (deployment) and
   `06-database-schema.md` §4.7-§4.8 (deployments and
   mender_deployments) for slice 7. Pay particular attention to
   `03-mender-server-integration.md` §5 (chunking) and §6
   (polling) — the most consequential design decisions in the
   integration layer.
5. Bring the LAN setup up: `make dev-up`, `bin/admin user create-admin`
   (volume preserved by `make dev-down`; use `make dev-nuke` to wipe), `bin/api`, optionally
   `bin/worker`, then load `http://<host>:8080` in a browser.

If the master key in `.env.local` was lost between sessions, the
encrypted PAT row in `mender_pat_secret` becomes unreadable. Recover
by truncating `mender_pat_secret`, generating a new master key, and
re-running `PUT /system/mender/pat` to re-bootstrap.
