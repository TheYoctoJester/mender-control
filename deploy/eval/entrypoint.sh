#!/bin/sh
# Eval-bundle entrypoint. Multiplexes the three roles needed by the
# compose stack:
#
#   init    First-run setup: generate master key, create platform admin,
#           write credentials to /state. Idempotent.
#   api     Run bin/api (loads master key from /state).
#   worker  Run bin/worker (loads master key from /state).
#
# /state is the shared bind mount from the host. Postgres data lives in
# a docker named volume, not here — /state only carries the master key
# and the printed admin credentials.
set -eu

STATE="${MC_STATE_DIR:-/state}"
mkdir -p "$STATE"

# Every role needs the master key in env if it exists. Init writes it.
if [ -f "$STATE/master-key" ]; then
    MENDER_CONTROL_MASTER_KEY="$(cat "$STATE/master-key")"
    export MENDER_CONTROL_MASTER_KEY
fi

case "${1:-api}" in
init)
    # Master key — generate once, persist forever (else the encrypted
    # PAT row becomes unreadable on next boot).
    if [ ! -f "$STATE/master-key" ]; then
        head -c 32 /dev/urandom | base64 > "$STATE/master-key"
        chmod 600 "$STATE/master-key"
        MENDER_CONTROL_MASTER_KEY="$(cat "$STATE/master-key")"
        export MENDER_CONTROL_MASTER_KEY
        echo "init: generated new master key"
    fi

    # Platform admin — create once.
    if [ ! -f "$STATE/admin-credentials.txt" ]; then
        ADMIN_EMAIL="${MC_ADMIN_EMAIL:-admin@example.local}"
        ADMIN_DISPLAY="${MC_ADMIN_DISPLAY:-Administrator}"
        if [ -n "${MC_ADMIN_PASSWORD:-}" ]; then
            ADMIN_PASSWORD="$MC_ADMIN_PASSWORD"
        else
            # 18 random bytes → ~24 base64 chars, stripped of url-unfriendly punct.
            ADMIN_PASSWORD="$(head -c 18 /dev/urandom | base64 | tr -d '+/=' | cut -c1-24)"
        fi

        echo "init: creating platform admin $ADMIN_EMAIL"
        printf '%s' "$ADMIN_PASSWORD" | /usr/local/bin/mc-admin user create-admin \
            --email "$ADMIN_EMAIL" \
            --display-name "$ADMIN_DISPLAY" \
            --password-stdin

        cat > "$STATE/admin-credentials.txt" <<EOF
Mender Control — evaluation instance

URL:      http://localhost:8080
Email:    $ADMIN_EMAIL
Password: $ADMIN_PASSWORD

Next step: log in, then go to System > Mender bootstrap and paste
your Mender Server PAT.

(This file is generated on first run; ./run.sh --wipe resets it.)
EOF
        # Bind-mounted into the host as root:root. Leave readable so
        # run.sh (running as the host user) can print credentials.
        chmod 644 "$STATE/admin-credentials.txt"
    fi

    echo
    cat "$STATE/admin-credentials.txt"
    echo
    ;;
api)
    exec /usr/local/bin/mc-api
    ;;
worker)
    exec /usr/local/bin/mc-worker
    ;;
admin)
    # Escape hatch: allow ad-hoc `docker compose run --rm api admin <args>`.
    shift
    exec /usr/local/bin/mc-admin "$@"
    ;;
*)
    echo "entrypoint: unknown command '$1' (expected: init|api|worker|admin)" >&2
    exit 2
    ;;
esac
