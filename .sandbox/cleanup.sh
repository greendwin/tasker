#!/usr/bin/env bash
# Remove everything this Installation created in Docker.
#
# `docker compose down -v` is NOT enough, on two counts:
#   1. Images survive it entirely.
#   2. _lib.sh points COMPOSE_FILE at only the ACTIVE variant's override, so
#      `down -v` removes only that variant's volumes. Switch VARIANT from php to
#      python, run `down -v`, and php's vendor and composer caches are orphaned
#      permanently — invisible, and nothing will ever reclaim them.
set -euo pipefail

cd "$(dirname "$0")"
# shellcheck source=scripts/_lib.sh
source scripts/_lib.sh

REMOVE_BASE=0
ASSUME_YES=0
for arg in "$@"; do
    case "$arg" in
        --base) REMOVE_BASE=1 ;;
        -y | --yes) ASSUME_YES=1 ;;
        -h | --help)
            cat >&2 <<USAGE
Usage: ./cleanup.sh [--base] [--yes]

Removes this sandbox's containers, every variant's named volumes, and its
variant images.

  --base  also remove the shared base image(s) this sandbox's variants build
          on. They are shared by every sandbox on this machine on the same
          Ubuntu release, so removing them forces a multi-minute no-cache
          rebuild for all of those.
  --yes   do not prompt.

Never touches ~/.claude, ~/.claude.json, ~/.gemini/antigravity-cli, or any
/extra host directories configured in .mounts — those are host bind mounts
(and local mount config), not volumes.
USAGE
            exit 0 ;;
        *)
            echo "Unknown option: $arg" >&2
            echo "Usage: cleanup.sh [--base] [--yes]" >&2
            exit 1 ;;
    esac
done

command -v docker >/dev/null 2>&1 || {
    echo "Error: docker not found on PATH." >&2
    exit 1
}
docker info >/dev/null 2>&1 || {
    echo "Error: cannot reach the Docker daemon. Is Docker running?" >&2
    exit 1
}

mapfile -t VARIANTS < <(sandbox_variants)
[[ ${#VARIANTS[@]} -gt 0 ]] || {
    echo "Error: no variants/*/compose.override.yml found." >&2
    exit 1
}

# Only the base images this Installation's variants use, never every
# agent-sandbox-base:* tag: other sandboxes may be on a release none of ours is.
BASE_IMAGES=()
for v in "${VARIANTS[@]}"; do
    img=$(sandbox_base_image "$v") || exit 1
    [[ " ${BASE_IMAGES[*]} " == *" ${img} "* ]] || BASE_IMAGES+=("$img")
done

echo "This removes, for project '${COMPOSE_PROJECT_NAME}':"
echo "  containers and named volumes of variants: ${VARIANTS[*]}"
echo "  images: $(printf "%s " "${VARIANTS[@]/#/${COMPOSE_PROJECT_NAME}-}")"
if [[ "$REMOVE_BASE" -eq 1 ]]; then
    echo "  the SHARED base image(s): ${BASE_IMAGES[*]}"
fi
echo "Build caches inside those volumes are lost. Agent auth dirs and /extra host dirs are NOT touched."
echo

if [[ "$ASSUME_YES" -ne 1 && -t 0 ]]; then
    read -r -p "Proceed? [y/N] " reply
    case "$reply" in
        y | Y | yes | YES) ;;
        *) echo "Aborted."; exit 0 ;;
    esac
fi

# Every variant, not just the active one — that is the whole point.
for v in "${VARIANTS[@]}"; do
    echo ">>> docker compose down -v  (variant: ${v})"
    COMPOSE_FILE="docker-compose.yml:variants/${v}/compose.override.yml" \
        docker compose down -v --remove-orphans 2>&1 |
        sed 's/^/    /' || echo "    (reported a problem; continuing)"
done

# Exact image names only. A prefix match would also hit a sibling project named
# ${COMPOSE_PROJECT_NAME}-something and delete its images.
for v in "${VARIANTS[@]}"; do
    img="${COMPOSE_PROJECT_NAME}-${v}:latest"
    if docker image inspect "$img" >/dev/null 2>&1; then
        echo ">>> Removing image ${img}"
        docker image rm "$img" >/dev/null 2>&1 ||
            echo "    could not remove ${img} (still in use?); continuing"
    fi
done

if [[ "$REMOVE_BASE" -eq 1 ]]; then
    for img in "${BASE_IMAGES[@]}"; do
        if docker image inspect "${img}" >/dev/null 2>&1; then
            echo ">>> Removing shared base image ${img}"
            docker image rm "${img}" >/dev/null 2>&1 ||
                echo "    could not remove ${img} — another sandbox's container is probably still running on it."
        else
            echo ">>> Shared base image ${img} is already gone."
        fi
    done
fi

echo
echo "Done. Nothing was removed from ~/.claude, ~/.claude.json, ~/.gemini/antigravity-cli, or /extra host mounts."
