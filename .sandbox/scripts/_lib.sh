# shellcheck shell=bash
# Sourced by every sandbox script. Resolves configuration and exports the
# variables docker-compose.yml interpolates.
#
# Configuration has two lifetimes and lives in two files:
#
#   sandbox.conf  Repo Config — facts about the project (VARIANT, project name,
#                 language versions). Committed, shared by the whole team.
#   .env          Host Config — facts about one machine (HOST_UID, HOST_GID,
#                 USER, GIT_USER_NAME, GIT_USER_EMAIL). Gitignored, never shared.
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
SANDBOX_REPO_CONFIG_KEYS=(COMPOSE_PROJECT_NAME VARIANT PYTHON_VERSION PHP_VERSION GO_VERSION)
SANDBOX_HOST_CONFIG_KEYS=(HOST_UID HOST_GID USER GIT_USER_NAME GIT_USER_EMAIL SANDBOX_CLIENT)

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

# Strip leading/trailing whitespace, so a blank-looking value counts as empty.
sandbox_trim() {
    local s="$1"
    s="${s#"${s%%[![:space:]]*}"}"
    s="${s%"${s##*[![:space:]]}"}"
    printf '%s' "$s"
}

# Decides the commit identity the container gets (ADR-0003) and sets
# SANDBOX_IDENTITY_SOURCE to which case applied:
#
#   override     .env (or sandbox.conf) states both GIT_USER_NAME and _EMAIL
#   placeholder  no git on the host, or the Consuming Repo is not the root of a
#                git repo of its own —
#                there is no Developer Identity to find, so nothing is passed
#                in and the image's baked `Claude Agent` identity applies
#   developer    host git resolves it for the Consuming Repo, so repo-local and
#                includeIf rules apply; either value may still be empty, which
#                run.sh refuses (this loader never fails over identity)
#   unresolved   host git cannot tell whether the Consuming Repo is a repo
#                (e.g. "dubious ownership"); git's own message is left in
#                SANDBOX_IDENTITY_ERROR and run.sh refuses
#
# "Is a git repo" means the Consuming Repo is the root of its own working tree.
# Discovery walks up, so a non-git Consuming Repo under, say, a dotfiles repo in
# $HOME would otherwise borrow that repo's identity.
#
# Values only — never config files, helpers or sockets.
sandbox_resolve_identity() {
    GIT_USER_NAME=$(sandbox_trim "${GIT_USER_NAME:-}")
    GIT_USER_EMAIL=$(sandbox_trim "${GIT_USER_EMAIL:-}")
    SANDBOX_IDENTITY_ERROR=""

    local prefix rc=0
    if [[ -n "$GIT_USER_NAME" && -n "$GIT_USER_EMAIL" ]]; then
        SANDBOX_IDENTITY_SOURCE=override
    elif ! command -v git >/dev/null 2>&1; then
        SANDBOX_IDENTITY_SOURCE=placeholder
    else
        # LC_ALL=C: the "not a git repository" test below matches git's message.
        prefix=$(LC_ALL=C git -C .. rev-parse --show-prefix 2>&1) || rc=$?
        if [[ $rc -ne 0 ]]; then
            if [[ "$prefix" == *"not a git repository"* ]]; then
                SANDBOX_IDENTITY_SOURCE=placeholder
            else
                SANDBOX_IDENTITY_SOURCE=unresolved
                SANDBOX_IDENTITY_ERROR=$prefix
            fi
        elif [[ -n "$prefix" ]]; then
            # Inside some enclosing repo, not a repo of its own.
            SANDBOX_IDENTITY_SOURCE=placeholder
        else
            SANDBOX_IDENTITY_SOURCE=developer
        fi
    fi

    if [[ "$SANDBOX_IDENTITY_SOURCE" == developer ]]; then
        [[ -n "$GIT_USER_NAME" ]] ||
            GIT_USER_NAME=$(sandbox_trim "$(git -C .. config user.name 2>/dev/null)")
        [[ -n "$GIT_USER_EMAIL" ]] ||
            GIT_USER_EMAIL=$(sandbox_trim "$(git -C .. config user.email 2>/dev/null)")
    fi

    # docker-compose.yml passes these through by name, so an unset variable
    # stays unset in the container. Empty would be worse than unset: git
    # errors on an empty ident instead of falling back to the baked one.
    unset GIT_AUTHOR_NAME GIT_AUTHOR_EMAIL GIT_COMMITTER_NAME GIT_COMMITTER_EMAIL
    if [[ "$SANDBOX_IDENTITY_SOURCE" =~ ^(override|developer)$ \
        && -n "$GIT_USER_NAME" && -n "$GIT_USER_EMAIL" ]]; then
        export GIT_AUTHOR_NAME="$GIT_USER_NAME" GIT_AUTHOR_EMAIL="$GIT_USER_EMAIL"
        export GIT_COMMITTER_NAME="$GIT_USER_NAME" GIT_COMMITTER_EMAIL="$GIT_USER_EMAIL"
    fi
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
PHP_VERSION="8.4"
# A minor (1.27) tracks its newest patch at build time; a patch (1.27.3) pins.
GO_VERSION="1.27"

# Default agent client inside the container: claude | antigravity (or agy).
SANDBOX_CLIENT="claude"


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

# Only sandbox.conf / .env may set BASE_IMAGE; _lib.sh exports it, so a value
# inherited from a parent shell must not pass for one.
unset BASE_IMAGE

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

# Kept apart so it also applies to variants other than the active one.
SANDBOX_BASE_IMAGE_OVERRIDE="${BASE_IMAGE:-}"

sandbox_resolve_identity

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
    echo "Set VARIANT in sandbox/sandbox.conf (or override it in sandbox/.env)." >&2
    exit 1
fi

# The Ubuntu release a variant's base image is built on: the content of
# variants/<name>/ubuntu-version, or 26.04 when the file is absent.
sandbox_ubuntu_version() {
    local f="variants/$1/ubuntu-version" v
    if [[ ! -f "$f" ]]; then
        printf '26.04\n'
        return 0
    fi
    v=$(tr -d '[:space:]' < "$f")
    if [[ ! "$v" =~ ^[0-9]+\.[0-9]+$ ]]; then
        echo "Error: ${f}: '${v}' is not an Ubuntu release like 24.04." >&2
        return 1
    fi
    printf '%s\n' "$v"
}

# Shared across all sandboxes (deliberately independent of
# COMPOSE_PROJECT_NAME), so rebuilding it once updates every sandbox on the
# same Ubuntu release. A BASE_IMAGE set in config replaces only the default
# release's base: a variant that pins a release in ubuntu-version always gets
# agent-sandbox-base:<release>, so the override cannot put it on the wrong one.
sandbox_base_image() {
    if [[ -n "$SANDBOX_BASE_IMAGE_OVERRIDE" && ! -f "variants/$1/ubuntu-version" ]]; then
        printf '%s\n' "$SANDBOX_BASE_IMAGE_OVERRIDE"
        return 0
    fi
    local v
    v=$(sandbox_ubuntu_version "$1") || return 1
    printf 'agent-sandbox-base:%s\n' "$v"
}

UBUNTU_VERSION=$(sandbox_ubuntu_version "$VARIANT") || exit 1
BASE_IMAGE=$(sandbox_base_image "$VARIANT") || exit 1

# Maps SANDBOX_CLIENT (claude | antigravity | agy) to its container binary.
sandbox_client_cmd() {
    case "$1" in
        claude) printf 'claude\n' ;;
        antigravity | agy) printf 'agy\n' ;;
        *)
            echo "Error: unknown SANDBOX_CLIENT='$1' — expected 'claude' or 'antigravity' (or 'agy')." >&2
            return 1
            ;;
    esac
}

sandbox_client_cmd "$SANDBOX_CLIENT" >/dev/null || exit 1

export COMPOSE_PROJECT_NAME VARIANT PYTHON_VERSION PHP_VERSION GO_VERSION BASE_IMAGE UBUNTU_VERSION
export HOST_UID HOST_GID USER GIT_USER_NAME GIT_USER_EMAIL SANDBOX_IDENTITY_SOURCE
export SANDBOX_IDENTITY_ERROR SANDBOX_CLIENT

# shellcheck source=scripts/_mounts.sh
source scripts/_mounts.sh

export COMPOSE_PATH_SEPARATOR=":"
COMPOSE_FILE="docker-compose.yml:variants/${VARIANT}/compose.override.yml"
if sandbox_sync_mounts_compose; then
    COMPOSE_FILE="${COMPOSE_FILE}:.mounts.yml"
else
    [[ $? -eq 1 ]] || exit 1
fi
export COMPOSE_FILE
