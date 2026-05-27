#!/bin/sh
# Wrapper around the evaluation compose stack. Idempotent — safe to
# re-run. Always operates from the directory the script lives in.
set -eu

cd "$(dirname "$0")"

usage() {
    cat <<EOF
Mender Control — evaluation bundle

Usage:
  ./run.sh           Start the stack (loads bundled image on first run).
  ./run.sh --check   Preflight: verify prerequisites without changing anything.
  ./run.sh --logs    Tail container logs.
  ./run.sh --stop    Stop containers (preserves all data).
  ./run.sh --wipe    Stop and wipe everything (postgres volume + state/).
  ./run.sh --help    Show this help.

Environment overrides (optional):
  MC_EVAL_PORT       Host port for the API. Default: 8080.
  MC_ADMIN_EMAIL     Admin email at first boot. Default: admin@example.local.
  MC_ADMIN_PASSWORD  Admin password at first boot. Default: auto-generated.
EOF
}

preflight() {
    rc=0
    echo "Preflight check:"

    # docker binary
    if command -v docker >/dev/null 2>&1; then
        ver=$(docker --version 2>/dev/null | awk '{print $3}' | tr -d ',')
        echo "  ok    docker present (${ver:-unknown version})"
    else
        echo "  FAIL  docker not installed or not on PATH"
        rc=1
    fi

    # compose v2
    if docker compose version >/dev/null 2>&1; then
        cver=$(docker compose version --short 2>/dev/null)
        echo "  ok    docker compose v2 present (${cver:-unknown version})"
    else
        echo "  FAIL  docker compose v2 missing — Compose v1 is not supported"
        rc=1
    fi

    # daemon reachable
    if docker info >/dev/null 2>&1; then
        echo "  ok    docker daemon reachable"
    else
        echo "  FAIL  docker daemon not reachable"
        echo "        start Docker, or add your user to the 'docker' group:"
        echo "        sudo usermod -aG docker \$USER  (then log out + back in)"
        rc=1
    fi

    # architecture
    arch=$(uname -m 2>/dev/null || echo unknown)
    case "$arch" in
    x86_64|amd64)
        echo "  ok    host arch $arch matches bundled image (linux/amd64)"
        ;;
    *)
        echo "  WARN  host arch $arch does NOT match bundled image (linux/amd64)"
        echo "        Docker may run it via emulation; expect slow / unstable behaviour."
        ;;
    esac

    # port
    PORT="${MC_EVAL_PORT:-8080}"
    port_in_use=0
    if command -v ss >/dev/null 2>&1; then
        if ss -ltn 2>/dev/null | awk '{print $4}' | grep -qE "[:.]$PORT\$"; then
            port_in_use=1
        fi
    elif command -v lsof >/dev/null 2>&1; then
        if lsof -iTCP:"$PORT" -sTCP:LISTEN >/dev/null 2>&1; then
            port_in_use=1
        fi
    elif command -v netstat >/dev/null 2>&1; then
        if netstat -ltn 2>/dev/null | awk '{print $4}' | grep -qE "[:.]$PORT\$"; then
            port_in_use=1
        fi
    else
        echo "  WARN  cannot check port $PORT (need ss, lsof, or netstat)"
    fi
    if [ "$port_in_use" = "1" ]; then
        echo "  FAIL  port $PORT already in use — set MC_EVAL_PORT=<n> to override"
        rc=1
    else
        echo "  ok    port $PORT free on host"
    fi

    # image.tar OR image already loaded
    if docker image inspect mender-control-eval:latest >/dev/null 2>&1; then
        echo "  ok    image mender-control-eval:latest already loaded"
    elif [ -r image.tar ]; then
        sz=$(du -h image.tar 2>/dev/null | awk '{print $1}')
        echo "  ok    image.tar present (${sz:-unknown size}); will load on start"
    else
        echo "  FAIL  image.tar missing AND mender-control-eval:latest not loaded"
        rc=1
    fi

    # disk in cwd (postgres volume + state/ + extracted bundle all live somewhere
    # near here on most setups — a loose ~500 MB floor is plenty for an eval).
    avail_kb=$(df -Pk . 2>/dev/null | awk 'NR==2 {print $4}')
    if [ -n "$avail_kb" ] && [ "$avail_kb" -lt 524288 ]; then
        echo "  WARN  disk free near bundle is $((avail_kb / 1024)) MB (recommend ≥500 MB)"
    elif [ -n "$avail_kb" ]; then
        echo "  ok    disk free near bundle: $((avail_kb / 1024)) MB"
    fi

    echo
    if [ $rc -eq 0 ]; then
        echo "Preflight passed. Run './run.sh' to start the stack."
    else
        echo "Preflight failed. Fix items marked FAIL, then re-run './run.sh --check'."
    fi
    return $rc
}

case "${1:-up}" in
--help|-h)
    usage; exit 0 ;;
--check)
    preflight; exit $? ;;
--stop)
    docker compose stop; exit 0 ;;
--logs)
    docker compose logs -f; exit 0 ;;
--wipe)
    docker compose down -v 2>/dev/null || true
    rm -rf state
    echo "wiped: docker volumes dropped, state/ removed."
    exit 0 ;;
up)
    ;;
*)
    echo "unknown argument: $1" >&2
    usage >&2
    exit 2
    ;;
esac

# Quick preflight on the load-bearing prerequisites before doing anything
# stateful. --check covers the full set; this is just enough to fail fast
# with a clean message.
if ! command -v docker >/dev/null 2>&1; then
    echo "error: docker is not installed or not on PATH. Run './run.sh --check' for details." >&2
    exit 1
fi
if ! docker compose version >/dev/null 2>&1; then
    echo "error: docker compose v2 is required (got: $(docker --version)). Run './run.sh --check'." >&2
    exit 1
fi
if ! docker info >/dev/null 2>&1; then
    echo "error: docker daemon not reachable. Run './run.sh --check' for hints." >&2
    exit 1
fi

# Load the bundled image if it isn't already present locally.
if ! docker image inspect mender-control-eval:latest >/dev/null 2>&1; then
    if [ ! -f image.tar ]; then
        echo "error: mender-control-eval:latest is not loaded and image.tar is missing." >&2
        exit 1
    fi
    echo "loading bundled image (one-time)..."
    docker load -i image.tar
fi

mkdir -p state
docker compose up -d

echo "waiting for first-run setup..."
i=0
while [ $i -lt 60 ] && [ ! -f state/admin-credentials.txt ]; do
    i=$((i + 1)); sleep 1
done

PORT="${MC_EVAL_PORT:-8080}"
echo "waiting for API on port $PORT..."
i=0
while [ $i -lt 60 ]; do
    if curl -sf "http://localhost:$PORT/healthz" >/dev/null 2>&1; then break; fi
    i=$((i + 1)); sleep 1
done

echo
echo "==============================================="
if [ -f state/admin-credentials.txt ]; then
    sed "s|http://localhost:8080|http://localhost:$PORT|g" state/admin-credentials.txt
else
    echo "First-run init didn't write state/admin-credentials.txt."
    echo "Inspect: docker compose logs init"
fi
echo "==============================================="
echo "Stop with:   ./run.sh --stop"
echo "Reset with:  ./run.sh --wipe"
