#!/usr/bin/env bash
# One-shot: ensure images are built, container is up, then drop into the agent client.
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
        --client)
            [[ $# -ge 2 ]] || { echo "Error: --client requires a value (claude or antigravity)" >&2; exit 1; }
            SANDBOX_CLIENT="$2"
            shift 2
            ;;
        --client=*)
            SANDBOX_CLIENT="${1#*=}"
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

CLIENT_CMD=$(sandbox_client_cmd "$SANDBOX_CLIENT")

# The identity is fixed into the container by `compose up` below, so this is
# the one place that refuses over it (ADR-0003). An agent left without an
# identity invents one, and fabricated authorship is hard to undo once pushed.
# Where no Developer Identity can exist at all, launch on the placeholder.
case "$SANDBOX_IDENTITY_SOURCE" in
    placeholder)
        echo "Note: no git on this host, or $(cd .. && pwd) is not the root of a git repository — commits in the Sandbox use the placeholder identity Claude Agent <agent@claude.ai>." >&2
        ;;
    unresolved)
        cat >&2 <<MSG
Error: host git cannot inspect $(cd .. && pwd), so the Sandbox cannot tell
whose identity to commit as. Git said:

$(sed 's/^/    /' <<<"$SANDBOX_IDENTITY_ERROR")

Fix that (for "dubious ownership", the command git suggests above), or
uncomment and fill in GIT_USER_NAME and GIT_USER_EMAIL in:

    $(pwd)/.env
MSG
        exit 1
        ;;
    developer)
        if [[ -z "$GIT_USER_NAME" || -z "$GIT_USER_EMAIL" ]]; then
            cat >&2 <<MSG
Error: no complete git identity for $(cd .. && pwd)
  (user.name: ${GIT_USER_NAME:-<missing>}, user.email: ${GIT_USER_EMAIL:-<missing>})

The agent's commits are authored as you, so the Sandbox needs your name and
email. Either set them in host git:

    git config --global user.name "Your Name"
    git config --global user.email "you@example.com"

(or without --global, inside the repository, for this repository only), or
uncomment and fill in GIT_USER_NAME and GIT_USER_EMAIL in:

    $(pwd)/.env
MSG
            exit 1
        fi
        ;;
esac

sandbox_check_mounts || exit 1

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

# Pre-create host auth/config directories so Docker does not create them as root.
mkdir -p "${HOME}/.claude" "${HOME}/.gemini/antigravity-cli" "${HOME}/.gemini/config"

docker compose up -d

exec docker compose exec "${WORKDIR_ARGS[@]}" agent "$CLIENT_CMD" --dangerously-skip-permissions "${ARGS[@]}"
