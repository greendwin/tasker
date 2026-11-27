#!/usr/bin/env bash
# Refresh this Installation from Upstream, in place.
#
# Run from inside a Consuming Repo:  ./.sandbox/update.sh [--ref <ref>]
set -euo pipefail

# --- relocate ---------------------------------------------------------------
# bash reads a script incrementally, by byte offset. Overwriting this file while
# it runs makes the interpreter resume at the old offset in new bytes and
# execute garbage. `mv` (rename(2)) would normally sidestep that by leaving the
# open inode intact — but on Windows that is an MSYS emulation that fails when a
# non-MSYS process such as antivirus holds a handle, leaving a half-updated
# Installation. So copy out and re-exec from a temp dir first: the one failure
# mode that corrupts the Updater itself stops being platform-dependent.

if [[ "${SANDBOX_UPDATER_RELOCATED:-0}" != "1" ]]; then
    SANDBOX_INSTALL_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
    SANDBOX_UPDATER_TMP=$(mktemp -d "${TMPDIR:-/tmp}/sandbox-update.XXXXXX")
    mkdir -p "$SANDBOX_UPDATER_TMP/scripts"
    cp "$SANDBOX_INSTALL_DIR/update.sh" "$SANDBOX_UPDATER_TMP/update.sh"
    cp "$SANDBOX_INSTALL_DIR/scripts/_upstream.sh" "$SANDBOX_UPDATER_TMP/scripts/_upstream.sh"
    export SANDBOX_UPDATER_RELOCATED=1 SANDBOX_INSTALL_DIR SANDBOX_UPDATER_TMP
    exec bash "$SANDBOX_UPDATER_TMP/update.sh" "$@"
fi

INSTALL="$SANDBOX_INSTALL_DIR"
TMP="$SANDBOX_UPDATER_TMP"
STAGING="$INSTALL/.staging"

# shellcheck source=scripts/_upstream.sh
source "$TMP/scripts/_upstream.sh"

cleanup() {
    local rc=$?
    rm -rf "$STAGING"
    cd /
    rm -rf "$TMP" 2>/dev/null || true
    return $rc
}
trap cleanup EXIT

# --- arguments --------------------------------------------------------------

REF_OVERRIDE=""
while [[ $# -gt 0 ]]; do
    case "$1" in
        --ref)
            [[ $# -ge 2 ]] || sandbox_die "--ref needs a value."
            REF_OVERRIDE="$2"; shift 2 ;;
        --ref=*) REF_OVERRIDE="${1#*=}"; shift ;;
        -h | --help)
            cat >&2 <<USAGE
Usage: ./.sandbox/update.sh [--ref <branch|tag|sha>]

Refreshes every Upstream-owned file in this Installation to the Tracked Ref.
Files this repo added itself are never touched; sandbox.conf and .env are never
overwritten. --ref re-points the Installation and persists the choice, which is
how you pin back to a known-good commit after a bad update.
USAGE
            exit 0 ;;
        *) sandbox_die "unknown option: $1" ;;
    esac
done

# --- provenance -------------------------------------------------------------

[[ -f "$INSTALL/upstream.conf" ]] || sandbox_die \
    "${INSTALL}/upstream.conf not found — this is not a managed Installation.
       Install it from an Upstream clone with:  ./install.sh <this-repo>"

# shellcheck disable=SC1091
source "$INSTALL/upstream.conf"
: "${SANDBOX_ORIGIN:?missing from upstream.conf}"
: "${SANDBOX_REF:?missing from upstream.conf}"
SANDBOX_COMMIT="${SANDBOX_COMMIT:-}"

if [[ -n "$REF_OVERRIDE" ]]; then
    SANDBOX_REF="$REF_OVERRIDE"
    echo ">>> Re-pointing this Installation at ref '${SANDBOX_REF}'"
fi

# --- fetch ------------------------------------------------------------------
# Everything that can fail — network, VPN, a bad ref — fails here, before a
# single file in the Installation has been touched.

echo ">>> Fetching ${SANDBOX_ORIGIN} at ${SANDBOX_REF}"
SHA=$(fetch_upstream "$SANDBOX_ORIGIN" "$SANDBOX_REF" "$TMP/upstream")

if [[ "$SHA" == "$SANDBOX_COMMIT" && -z "$REF_OVERRIDE" ]]; then
    echo "Already up to date at ${SHA}."
    exit 0
fi

[[ -d "$TMP/upstream/sandbox" ]] ||
    sandbox_die "ref '${SANDBOX_REF}' has no sandbox/ directory — wrong origin?"

echo ">>> ${SANDBOX_COMMIT:-(unknown)} -> ${SHA}"
echo ">>> Every Upstream-owned file in ${INSTALL} will be OVERWRITTEN."
echo "    There is no merge. Your own VCS is the undo mechanism."
echo "    Untouched: sandbox.conf, .env, and anything this repo added itself."
echo

# --- stage ------------------------------------------------------------------
# Staging lives inside the Installation so every rename stays on one filesystem.

# Perforce leaves unopened files read-only on disk, and that includes the
# Installation directory itself — so make room before staging into it.
chmod u+w "$INSTALL" 2>/dev/null || true
rm -rf "$STAGING"
mkdir -p "$STAGING"
cp -R "$TMP/upstream/sandbox/." "$STAGING/"
rm -rf "$STAGING/.git"

# The whole tree must be present before the first file moves, so an interrupted
# fetch cannot leave a half-updated Installation.
STAGED_COUNT=$(manifest_from_tree "$STAGING" | wc -l | tr -d '[:space:]')
[[ "$STAGED_COUNT" -gt 0 ]] || sandbox_die "staged tree is empty — aborting."

install_tree "$STAGING" "$INSTALL" "$INSTALL/upstream.manifest"
write_upstream_conf "$INSTALL" "$SANDBOX_ORIGIN" "$SANDBOX_REF" "$SHA"

# --- report -----------------------------------------------------------------

echo
echo "Updated ${INSTALL} to ${SHA}."
echo
echo "A Dockerfile may have changed, and run.sh only builds when an image is"
echo "MISSING — so without a rebuild the container keeps running the old image"
echo "and this update appears to have done nothing. Rebuild with:"
echo
echo "    cd ${INSTALL} && ./scripts/build.sh && docker compose up -d --force-recreate"
echo
echo "In a Perforce workspace, the changed files are modified on disk but open"
echo "in no changelist, so the next 'p4 sync' silently reverts them. Run:"
echo
echo "    p4 reconcile -f ${INSTALL}/..."
