# Mender Control — evaluation bundle

Self-contained Docker Compose stack: PostgreSQL + Mender Control api +
worker. First boot generates a master key, creates a platform admin
user, and prints credentials. Tested on linux/amd64; the bundled image
is amd64-only.

## Prerequisites

- Docker 24+ with Compose v2 (`docker compose version` should work)
- Port 8080 free on `localhost` (override with `MC_EVAL_PORT`)
- A Mender Server PAT with admin scope — paste it into the SPA after
  first login. (e.g. https://hosted.mender.io → Settings → My profile
  → Personal access tokens)

## Three steps

```sh
tar xf mender-control-eval-*.tar.gz
cd mender-control-eval
./run.sh
```

On first run this loads the bundled image (one-time, ~80 MB),
starts PostgreSQL and the application, generates a master key and
admin credentials, and prints the credentials at the end. Subsequent
runs reuse the loaded image and existing data.

Then open the printed URL, log in with the printed credentials, and
go to **System → Mender bootstrap** to paste your PAT.

If you want to verify everything is in order *before* starting
anything, run `./run.sh --check` first — it reports docker/compose
versions, daemon reachability, host architecture, port availability,
image presence, and free disk, without touching state. The script
does **not** attempt to install Docker for you.

## Other commands

| Command            | Effect                                                     |
| ------------------ | ---------------------------------------------------------- |
| `./run.sh`         | Start (or restart) the stack.                              |
| `./run.sh --check` | Preflight: verify prerequisites; changes nothing.          |
| `./run.sh --stop`  | Stop containers. PostgreSQL and `state/` are preserved.    |
| `./run.sh --logs`  | Tail container logs.                                       |
| `./run.sh --wipe`  | Stop **and** drop the postgres volume **and** the master   |
|                    | key. Use this for a clean restart.                         |

## What's in the bundle

```
image.tar           Bundled image (linux/amd64, ~80 MB).
docker-compose.yml  Stack definition.
run.sh              Wrapper around docker compose.
README.md           This file.
state/              Created on first run. Holds master-key and
                    admin-credentials.txt (mode 600). Bind-mounted
                    into the containers read-only after init.
```

PostgreSQL data lives in a docker-named volume (`<bundle>_pgdata`),
not in `state/`. `./run.sh --wipe` removes both.

## Configuration

Defaults are tuned for "just run it". To override, set environment
variables before `./run.sh`:

| Variable             | Default              | Effect                            |
| -------------------- | -------------------- | --------------------------------- |
| `MC_EVAL_PORT`       | `8080`               | Host port for the API.            |
| `MC_ADMIN_EMAIL`     | `admin@example.local`| First-boot admin login.           |
| `MC_ADMIN_PASSWORD`  | auto-generated       | First-boot admin password.        |
| `MC_ADMIN_DISPLAY`   | `Administrator`      | Admin display name in the SPA.    |

These are only consulted on **first** boot. After `state/master-key`
exists they are ignored. To change credentials later, log in and use
the user-management screens in the SPA, or `./run.sh --wipe` and
start over.

## Troubleshooting

- **Port 8080 already in use.** `MC_EVAL_PORT=8081 ./run.sh`.
- **`docker: command not found`.** Install Docker Engine or Docker
  Desktop and ensure `docker compose version` works (Compose v2 is
  bundled with modern Docker).
- **PAT bootstrap fails in the SPA.** Verify your PAT is admin-scoped
  on the Mender Server side, and that the worker container can reach
  the Mender Server URL: `docker compose exec worker wget -qO- <url>`.
- **Lost admin password.** The first-boot password was written to
  `state/admin-credentials.txt` and to the init container logs
  (`docker compose logs init`). If both are gone, `./run.sh --wipe`
  and start over.
- **"first-run init didn't write state/admin-credentials.txt".**
  Most often: the init container can't reach Postgres (network or
  health-check) or migration failed. Inspect with
  `docker compose logs init` and `docker compose logs postgres`.

## What this is *not*

A production deployment. The eval bundle runs the API in development
mode with `MENDER_CONTROL_COOKIE_SECURE=false` and an
auto-generated dev password. Do not expose port 8080 beyond
`localhost`. The forthcoming Helm chart (slice 10) is the
production deployment path.
