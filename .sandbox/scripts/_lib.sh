# shellcheck shell=bash
# Sourced by every sandbox script. Resolves configuration and exports the
# variables docker-compose.yml interpolates.
#
# Configuration has two lifetimes and lives in two files:
#
#   sandbox.conf  Repo Config — facts about the project (VARIANT, project name,
#                 language versions). Committed, shared by the whole team.
#   .env          Host Config — facts about one machine (HOST_UID, HOST_GID,
#                 USER). Gitignored, never shared.
#
# Load order, last wins:  defaults declared here -> sandbox.conf -> .env
#
# Every knob's default is declared *here*, which is why sandbox.conf is not an
# Upstream-managed file: Upstream can add a setting and every Installation picks
# up its default on the next update with no action from anyone.
#
# Assumes the caller has already cd'd to the sandbox directory.

# Authoritative key sets. install.sh reads these to split a legacy .env; do not
# duplicate them anywhere else.
SANDBOX_REPO_CONFIG_KEYS=(COMPOSE_PROJECT_NAME VARIANT PYTHON_VERSION PHP_VERSION)
SANDBOX_HOST_CONFIG_KEYS=(HOST_UID HOST_GID USER)

# windows | macos | linux.  WSL reports Linux, which is correct: it has real
# UIDs and lands on the zero-setup path.
sandbox_platform() {
    case "$(uname -s)" in
        MINGW* | MSYS* | CYGWIN*) echo windows ;;
        Darwin*) echo macos ;;
        *) echo linux ;;
    esac
}

# Lowercase and reduce to [a-z0-9_-]; empty result falls back to $2.
sandbox_sanitize_name() {
    local out
    out=$(printf '%s' "$1" |
        tr '[:upper:]' '[:lower:]' |
        sed -E 's/[^a-z0-9_-]+/-/g; s/-+/-/g; s/^-+//; s/-+$//')
    if [[ -z "$out" ]]; then
        out="$2"
    fi
    printf '%s' "$out"
}

# The Sandbox Namespace derived from a Consuming Repo's directory name: the
# sanitized name plus a "-sandbox" suffix, so Docker objects are recognizable as
# the sandbox's and never collide with the project's own containers or volumes.
# install.sh repeats this rule verbatim; keep the two in step.
sandbox_default_project_name() {
    local base
    base=$(sandbox_sanitize_name "$1" "")
    case "$base" in
        "" | sandbox) printf 'sandbox' ;;
        *-sandbox) printf '%s' "$base" ;;
        *) printf '%s-sandbox' "$base" ;;
    esac
}

# Every variants/<name>/compose.override.yml, including ones the Consuming Repo
# added itself. Used by cleanup.sh to reach inactive variants' volumes.
sandbox_variants() {
    local override
    for override in variants/*/compose.override.yml; do
        [[ -f "$override" ]] || continue
        basename "$(dirname "$override")"
    done
}

SANDBOX_PLATFORM="$(sandbox_platform)"

# --- 1. defaults -----------------------------------------------------------

# The Sandbox Namespace must be unique per machine: two Installations sharing it
# share a container name, an image tag and every named volume. Derived from the
# Consuming Repo's directory name by the same rule install.sh uses, so the
# derived default and the committed value agree.
COMPOSE_PROJECT_NAME="$(sandbox_default_project_name "$(basename "$(cd .. && pwd)")")"
VARIANT="python"
PYTHON_VERSION="3.10 3.11 3.12"
PHP_VERSION="8.3"

# Shared across all sandboxes (deliberately independent of
# COMPOSE_PROJECT_NAME), so rebuilding it once updates every sandbox.
BASE_IMAGE="agent-sandbox-base:latest"

if [[ "$SANDBOX_PLATFORM" == "windows" ]]; then
    # Deriving here is actively wrong, not merely missing: under MSYS `id -u`
    # returns a synthetic UID unrelated to file ownership under Docker Desktop,
    # and `id -un` can contain dots or spaces that break useradd and the
    # /home/${USER} mount paths. So Host Config is required.
    if [[ ! -f .env ]]; then
        if [[ ! -f .env.template ]]; then
            if [[ -f .env.example ]]; then
                cp .env.example .env.template
            else
                printf '#HOST_UID=1000\n#HOST_GID=1000\n#USER=\n' > .env.template
            fi
        fi
        cat >&2 <<MSG
Error: sandbox/.env not found, and it is required on Windows.

Host UID/GID and username cannot be derived under Git Bash / MSYS, so they must
be stated. A template has been written to:

    $(pwd)/.env.template

Uncomment HOST_UID, HOST_GID and USER there, fill them in (USER lowercase,
[a-z0-9_-]) and rename the file to .env:

    mv .env.template .env
MSG
        exit 1
    fi
else
    HOST_UID="$(id -u)"
    HOST_GID="$(id -g)"
    # id -un, not \$USER: non-interactive shells frequently do not export USER.
    USER="$(sandbox_sanitize_name "$(id -un)" sandbox)"
fi

# --- 2. Repo Config, then 3. Host Config -----------------------------------
# An unknown key in either file is simply set and ignored, so an Installation
# one version ahead of its scripts is not bricked.

set -a
if [[ -f sandbox.conf ]]; then
    # shellcheck disable=SC1091
    source ./sandbox.conf
fi
if [[ -f .env ]]; then
    # shellcheck disable=SC1091
    source ./.env
fi
# Provenance of this Installation. Absent when running from an Upstream clone.
if [[ -f upstream.conf ]]; then
    # shellcheck disable=SC1091
    source ./upstream.conf
fi
set +a

# --- validation ------------------------------------------------------------

: "${COMPOSE_PROJECT_NAME:?Must be set in sandbox.conf}"
: "${VARIANT:?Must be set in sandbox.conf}"
: "${USER:?Must be set (uncommented) in .env}"
: "${HOST_UID:?Must be set (uncommented) in .env}"
: "${HOST_GID:?Must be set (uncommented) in .env}"

if [[ ! "$USER" =~ ^[a-z0-9_-]+$ ]]; then
    echo "Error: USER='${USER}' is not a valid container username." >&2
    echo "Use lowercase [a-z0-9_-] only — it becomes the useradd name and the" >&2
    echo "/home/<user> mount path. Set it in sandbox/.env." >&2
    exit 1
fi

if [[ ! -d "variants/${VARIANT}" ]]; then
    echo "Error: unknown VARIANT='${VARIANT}' — variants/${VARIANT}/ does not exist." >&2
    echo "Available: $(sandbox_variants | tr '\n' ' ')" >&2
    echo "Set VARIANT in sandbox/sandbox.conf." >&2
    exit 1
fi

export COMPOSE_PROJECT_NAME VARIANT PYTHON_VERSION PHP_VERSION BASE_IMAGE
export HOST_UID HOST_GID USER

export COMPOSE_PATH_SEPARATOR=":"
export COMPOSE_FILE="docker-compose.yml:variants/${VARIANT}/compose.override.yml"
