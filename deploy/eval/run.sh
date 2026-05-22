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

case "${1:-up}" in
--help|-h)
    usage; exit 0 ;;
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

# Sanity-check docker.
if ! command -v docker >/dev/null 2>&1; then
    echo "error: docker is not installed or not on PATH." >&2
    exit 1
fi
if ! docker compose version >/dev/null 2>&1; then
    echo "error: docker compose v2 is required (got: $(docker --version))." >&2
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
