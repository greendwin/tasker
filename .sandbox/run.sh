#!/usr/bin/env bash
# One-shot: ensure images are built, container is up, then drop into claude.
set -euo pipefail

cd "$(dirname "$0")"
# shellcheck source=scripts/_lib.sh
source scripts/_lib.sh

WORKDIR=""
ARGS=()
while [[ $# -gt 0 ]]; do
    case "$1" in
        --workdir)
            WORKDIR="$2"
            shift 2
            ;;
        --workdir=*)
            WORKDIR="${1#*=}"
            shift
            ;;
        *)
            ARGS+=("$1")
            shift
            ;;
    esac
done

WORKDIR_ARGS=()
if [[ -n "$WORKDIR" ]]; then
    WORKDIR_ARGS=(--workdir "$WORKDIR")
fi

# Passive update check. The gap this closes is awareness, not effort: updating
# is one command, but nobody knows there is anything to update. Never
# auto-updates (that would rewrite files under a developer mid-session and
# hard-fail every launch off VPN), never blocks, and never fails the launch.
sandbox_update_check() {
    [[ "${SANDBOX_NO_UPDATE_CHECK:-0}" == "1" ]] && return 0
    [[ -f upstream.conf ]] || return 0
    [[ -n "${SANDBOX_ORIGIN:-}" && -n "${SANDBOX_REF:-}" && -n "${SANDBOX_COMMIT:-}" ]] || return 0

    # shellcheck source=scripts/_upstream.sh
    source scripts/_upstream.sh

    local head
    head=$(remote_head "$SANDBOX_ORIGIN" "$SANDBOX_REF") || return 0
    # Empty means unreachable, or SANDBOX_REF is a pinned SHA rather than a
    # branch. Both read as "nothing to say", not as a failure.
    [[ -n "$head" ]] || return 0
    [[ "$head" != "$SANDBOX_COMMIT" ]] || return 0

    # stderr, so it cannot corrupt the handoff into docker compose exec / tmux.
    echo "Sandbox update available: ${SANDBOX_COMMIT:0:7} -> ${head:0:7}" >&2
    echo "  run ./.sandbox/update.sh  (SANDBOX_NO_UPDATE_CHECK=1 to silence)" >&2
}
sandbox_update_check || true

VARIANT_IMAGE="${COMPOSE_PROJECT_NAME}-${VARIANT}:latest"

if ! docker image inspect "${BASE_IMAGE}" >/dev/null 2>&1 \
 || ! docker image inspect "${VARIANT_IMAGE}" >/dev/null 2>&1; then
    scripts/build.sh
fi

docker compose up -d

exec docker compose exec "${WORKDIR_ARGS[@]}" claude-code claude --dangerously-skip-permissions "${ARGS[@]}"
