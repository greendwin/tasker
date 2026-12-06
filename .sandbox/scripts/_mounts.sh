# shellcheck shell=bash
# Shared helpers for local extra host mounts (.sandbox/.mounts + .mounts.yml).
# Sourced by sandbox/mounts.sh (standalone, without _lib.sh) and sandbox/scripts/_lib.sh.
# Functions other than sandbox_mounts_platform, sandbox_mounts_host_path,
# sandbox_resolve_dir, sandbox_validate_mount_name, and sandbox_yaml_escape
# assume PWD is .sandbox/.

sandbox_mounts_platform() { # -> windows | wsl | posix
    case "$(uname -s 2>/dev/null || echo unknown)" in
        MINGW* | MSYS* | CYGWIN*) echo "windows" ;;
        *)
            if [[ -n "${WSL_DISTRO_NAME:-}" ]] || grep -qi microsoft /proc/version 2>/dev/null; then
                echo "wsl"
            else
                echo "posix"
            fi
            ;;
    esac
}

# Translate a stored host path into the form the current shell (and its Docker)
# understands. .mounts may be written from Git Bash (C:/...) and read from WSL
# (/mnt/c/...) or vice versa; other paths pass through unchanged.
sandbox_mounts_host_path() { # <stored-path>
    local p="${1:-}" drive rest
    case "$(sandbox_mounts_platform)" in
        windows)
            if [[ "$p" =~ ^/mnt/([A-Za-z])(/.*)?$ ]]; then
                drive=$(printf '%s' "${BASH_REMATCH[1]}" | tr '[:lower:]' '[:upper:]')
                rest="${BASH_REMATCH[2]:-/}"
                p="${drive}:${rest}"
            fi
            ;;
        wsl)
            if [[ "$p" =~ ^([A-Za-z]):([/\\].*)?$ ]]; then
                drive=$(printf '%s' "${BASH_REMATCH[1]}" | tr '[:upper:]' '[:lower:]')
                rest="${BASH_REMATCH[2]:-/}"
                p="/mnt/${drive}${rest//\\//}"
            fi
            ;;
    esac
    printf '%s\n' "$p"
}

sandbox_resolve_dir() { # <path> [<base-dir>]
    local raw_path="${1:-}"
    local base_dir="${2:-$PWD}"

    if [[ -z "$raw_path" ]]; then
        echo "Error: mount path must not be empty." >&2
        return 1
    fi
    if [[ "$raw_path" == *$'\t'* || "$raw_path" == *$'\n'* || "$raw_path" == *$'\r'* ]]; then
        echo "Error: mount path cannot contain tabs or newlines." >&2
        return 1
    fi

    local target="$raw_path"
    [[ "$target" == -* ]] && target="./$target"

    (
        if ! CDPATH='' cd -- "$base_dir" 2>/dev/null; then
            echo "Error: base directory '$base_dir' is not accessible." >&2
            exit 1
        fi
        if [[ ! -e "$target" ]]; then
            echo "Error: path '$raw_path' does not exist." >&2
            exit 1
        fi
        if [[ ! -d "$target" ]]; then
            echo "Error: path '$raw_path' is not a directory (only directories can be mounted)." >&2
            exit 1
        fi
        if ! CDPATH='' cd -- "$target" 2>/dev/null; then
            echo "Error: directory '$raw_path' is not accessible." >&2
            exit 1
        fi

        local resolved
        if [[ "$(sandbox_mounts_platform)" == "windows" ]]; then
            resolved=$(pwd -W 2>/dev/null || cygpath -m "$(pwd -P)" 2>/dev/null || pwd -P)
        else
            resolved=$(pwd -P)
        fi

        if [[ "$resolved" == *$'\t'* || "$resolved" == *$'\n'* || "$resolved" == *$'\r'* ]]; then
            echo "Error: resolved path cannot contain tabs or newlines." >&2
            exit 1
        fi
        printf '%s\n' "$resolved"
    )
}

sandbox_validate_mount_name() { # <name>
    local name="${1:-}"
    if [[ -z "$name" || "$name" == "." || "$name" == ".." ]]; then
        echo "Error: invalid mount name '$name' (must match [A-Za-z0-9._-]+ and not be '.' or '..')." >&2
        return 1
    fi
    if ! LC_ALL=C eval '[[ "$name" =~ ^[A-Za-z0-9._-]+$ ]]'; then
        echo "Error: invalid mount name '$name' (allowed characters: A-Z, a-z, 0-9, '.', '_', '-')." >&2
        return 1
    fi
    return 0
}

sandbox_yaml_escape() { # <str>
    local s="${1:-}" out="" i ch
    for ((i = 0; i < ${#s}; i++)); do
        ch="${s:i:1}"
        case "$ch" in
            \\)  out+='\\' ;;
            '"') out+='\"' ;;
            '$') out+='$$' ;;
            *)   out+="$ch" ;;
        esac
    done
    printf '%s\n' "$out"
}

# Reads .mounts in PWD (.sandbox/).
# If absent or empty: deletes .mounts.yml (if present) and returns 1.
# If non-empty: atomically writes .mounts.yml and returns 0.
sandbox_sync_mounts_compose() {
    if [[ ! -f .mounts ]]; then
        if [[ -e .mounts.yml ]]; then
            chmod u+w . .mounts.yml 2>/dev/null || true
            rm -f .mounts.yml
        fi
        return 1
    fi

    local count=0 line rest name mode host_path ro_bool esc_src esc_tgt
    local body=""
    while IFS= read -r line || [[ -n "$line" ]]; do
        line=${line%$'\r'}
        [[ -z "$line" ]] && continue
        if [[ "$line" != *$'\t'*$'\t'* ]]; then
            echo "Error: malformed entry in .mounts: $line" >&2
            return 2
        fi
        name=${line%%$'\t'*}
        rest=${line#*$'\t'}
        mode=${rest%%$'\t'*}
        host_path=${rest#*$'\t'}

        case "$mode" in
            ro) ro_bool="true" ;;
            rw) ro_bool="false" ;;
            *)
                echo "Error: invalid mode '$mode' for mount '$name' in .mounts." >&2
                return 2
                ;;
        esac

        host_path=$(sandbox_mounts_host_path "$host_path")
        esc_src=$(sandbox_yaml_escape "$host_path")
        esc_tgt=$(sandbox_yaml_escape "/extra/$name")
        body+="      - type: bind"$'\n'
        body+="        source: \"${esc_src}\""$'\n'
        body+="        target: \"${esc_tgt}\""$'\n'
        body+="        read_only: ${ro_bool}"$'\n'
        count=$((count + 1))
    done < .mounts

    if [[ $count -eq 0 ]]; then
        chmod u+w . .mounts.yml 2>/dev/null || true
        rm -f .mounts.yml
        return 1
    fi

    chmod u+w . .mounts.yml 2>/dev/null || true
    local tmp
    tmp=$(mktemp ./.mounts.yml.XXXXXX) || return 2
    {
        printf '# Generated from .mounts — do not edit by hand. Use ./mounts.sh.\n'
        printf 'services:\n'
        printf '  agent:\n'
        printf '    volumes:\n'
        printf '%s' "$body"
    } > "$tmp" || { rm -f "$tmp"; return 2; }
    mv -f "$tmp" .mounts.yml || { rm -f "$tmp"; return 2; }
    return 0
}

sandbox_check_mounts() {
    [[ -f .mounts ]] || return 0

    local line rest name host_path rm_hint
    while IFS= read -r line || [[ -n "$line" ]]; do
        line=${line%$'\r'}
        [[ -z "$line" ]] && continue
        [[ "$line" == *$'\t'*$'\t'* ]] || continue
        name=${line%%$'\t'*}
        rest=${line#*$'\t'}
        host_path=$(sandbox_mounts_host_path "${rest#*$'\t'}")
        if [[ ! -d "$host_path" ]]; then
            if [[ "$name" == -* ]]; then
                rm_hint="./.sandbox/mounts.sh rm -- $name"
            else
                rm_hint="./.sandbox/mounts.sh rm $name"
            fi
            echo "Error: extra mount '$name' points to '$host_path', which does not exist or is not a directory." >&2
            echo "       Restore the directory or remove the mount with:  $rm_hint" >&2
            return 1
        fi
    done < .mounts
    return 0
}
