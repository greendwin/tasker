#!/usr/bin/env bash
# Manage local extra host mounts exposed at /extra/<name> inside the container.
#
# Machine-local only: writes .sandbox/.mounts and .sandbox/.mounts.yml (both
# VCS-ignored and untouched by update.sh and cleanup.sh). Does NOT source
# scripts/_lib.sh so it works on Windows before .env has been created.
set -euo pipefail

CALLER_PWD="$PWD"
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

# shellcheck source=scripts/_mounts.sh
source scripts/_mounts.sh

usage() {
    cat <<'USAGE'
Usage:
  ./.sandbox/mounts.sh                        List configured extra mounts
  ./.sandbox/mounts.sh list                   List configured extra mounts
  ./.sandbox/mounts.sh add [--ro|--rw] [--] <path> [name]
                                              Mount host directory at /extra/<name>
                                              (default: --ro; <name> defaults to basename)
  ./.sandbox/mounts.sh rm [--] <name>         Remove an extra mount (alias: remove)
  ./.sandbox/mounts.sh clear                  Remove all extra mounts
  ./.sandbox/mounts.sh -h | --help            Show this help

Changes take effect on the next ./.sandbox/run.sh (which recreates the container).
USAGE
}

cmd_list() {
    if [[ $# -gt 0 ]]; then
        echo "Error: 'list' takes no arguments." >&2
        exit 1
    fi
    if [[ ! -f .mounts ]]; then
        echo "No extra mounts configured."
        return 0
    fi

    local count=0 line rest name mode host_path status_suffix
    while IFS= read -r line || [[ -n "$line" ]]; do
        line=${line%$'\r'}
        [[ -z "$line" ]] && continue
        [[ "$line" == *$'\t'*$'\t'* ]] || continue
        name=${line%%$'\t'*}
        rest=${line#*$'\t'}
        mode=${rest%%$'\t'*}
        host_path=${rest#*$'\t'}
        status_suffix=""
        [[ -d "$(sandbox_mounts_host_path "$host_path")" ]] || status_suffix="  [missing]"
        printf '/extra/%s  %s  %s%s\n' "$name" "$mode" "$host_path" "$status_suffix"
        count=$((count + 1))
    done < .mounts

    if [[ $count -eq 0 ]]; then
        echo "No extra mounts configured."
    fi
}

cmd_add() {
    local mode="ro" seen_ro=0 seen_rw=0
    local -a pos=()

    while [[ $# -gt 0 ]]; do
        case "$1" in
            --ro)
                if [[ $seen_rw -eq 1 ]]; then
                    echo "Error: cannot specify both --ro and --rw." >&2
                    exit 1
                fi
                seen_ro=1
                mode="ro"
                shift
                ;;
            --rw)
                if [[ $seen_ro -eq 1 ]]; then
                    echo "Error: cannot specify both --ro and --rw." >&2
                    exit 1
                fi
                seen_rw=1
                mode="rw"
                shift
                ;;
            -h | --help)
                usage
                exit 0
                ;;
            --)
                shift
                pos+=("$@")
                break
                ;;
            -*)
                echo "Error: unknown option '$1' (use '--' before a path or name starting with '-')." >&2
                exit 1
                ;;
            *)
                pos+=("$1")
                shift
                ;;
        esac
    done

    if [[ ${#pos[@]} -lt 1 || ${#pos[@]} -gt 2 ]]; then
        echo "Error: usage: ./.sandbox/mounts.sh add [--ro|--rw] [--] <path> [name]" >&2
        exit 1
    fi

    local raw_path="${pos[0]}"
    local resolved
    resolved=$(sandbox_resolve_dir "$raw_path" "$CALLER_PWD") || exit 1

    local name
    if [[ ${#pos[@]} -eq 2 ]]; then
        name="${pos[1]}"
        sandbox_validate_mount_name "$name" || exit 1
    else
        local norm="${resolved//\\//}"
        norm="${norm%/}"
        name=$(basename -- "$norm")
        if ! sandbox_validate_mount_name "$name" >/dev/null 2>&1; then
            echo "Error: directory basename '$name' is not a valid mount name (allowed: A-Z, a-z, 0-9, '.', '_', '-')." >&2
            echo "       Pass an explicit name:  ./.sandbox/mounts.sh add \"$raw_path\" <name>" >&2
            exit 1
        fi
    fi

    if [[ -f .mounts ]]; then
        local line rest existing_name existing_path rm_hint
        while IFS= read -r line || [[ -n "$line" ]]; do
            line=${line%$'\r'}
            [[ -z "$line" ]] && continue
            [[ "$line" == *$'\t'*$'\t'* ]] || continue
            existing_name=${line%%$'\t'*}
            rest=${line#*$'\t'}
            existing_path=${rest#*$'\t'}
            if [[ "$existing_name" == "$name" ]]; then
                if [[ "$name" == -* ]]; then
                    rm_hint="./.sandbox/mounts.sh rm -- $name"
                else
                    rm_hint="./.sandbox/mounts.sh rm $name"
                fi
                echo "Error: extra mount '$name' is already configured (-> $existing_path)." >&2
                echo "       Remove it first with '$rm_hint', or choose another name: './.sandbox/mounts.sh add <path> <other-name>'." >&2
                exit 1
            fi
        done < .mounts
    fi

    chmod u+w . .mounts .mounts.yml 2>/dev/null || true
    local tmp
    tmp=$(mktemp ./.mounts.XXXXXX)
    if [[ -f .mounts ]]; then
        cat .mounts > "$tmp"
    fi
    printf '%s\t%s\t%s\n' "$name" "$mode" "$resolved" >> "$tmp"
    mv -f "$tmp" .mounts

    sandbox_sync_mounts_compose >/dev/null
    printf 'Added extra mount: /extra/%s -> %s (%s)\n' "$name" "$resolved" "$mode"
    echo "Changes take effect on the next ./.sandbox/run.sh (recreates the container)."
}

cmd_rm() {
    local -a pos=()
    while [[ $# -gt 0 ]]; do
        case "$1" in
            -h | --help)
                usage
                exit 0
                ;;
            --)
                shift
                pos+=("$@")
                break
                ;;
            -*)
                echo "Error: unknown option '$1' (use '--' before a mount name starting with '-')." >&2
                exit 1
                ;;
            *)
                pos+=("$1")
                shift
                ;;
        esac
    done

    if [[ ${#pos[@]} -ne 1 || -z "${pos[0]}" ]]; then
        echo "Error: usage: ./.sandbox/mounts.sh rm [--] <name>" >&2
        exit 1
    fi
    local target_name="${pos[0]}"

    if [[ ! -f .mounts ]]; then
        echo "Error: no extra mount named '$target_name' is configured." >&2
        exit 1
    fi

    chmod u+w . .mounts .mounts.yml 2>/dev/null || true
    local tmp found=0 kept=0 line existing_name
    tmp=$(mktemp ./.mounts.XXXXXX)
    while IFS= read -r line || [[ -n "$line" ]]; do
        line=${line%$'\r'}
        [[ -z "$line" ]] && continue
        existing_name=${line%%$'\t'*}
        if [[ "$existing_name" == "$target_name" ]]; then
            found=1
        else
            printf '%s\n' "$line" >> "$tmp"
            kept=$((kept + 1))
        fi
    done < .mounts

    if [[ $found -eq 0 ]]; then
        rm -f "$tmp"
        echo "Error: no extra mount named '$target_name' is configured." >&2
        exit 1
    fi

    if [[ $kept -eq 0 ]]; then
        rm -f "$tmp" .mounts
        sandbox_sync_mounts_compose || true
    else
        mv -f "$tmp" .mounts
        sandbox_sync_mounts_compose >/dev/null
    fi

    echo "Removed extra mount '/extra/$target_name'."
    echo "Changes take effect on the next ./.sandbox/run.sh (recreates the container)."
}

cmd_clear() {
    if [[ $# -gt 0 ]]; then
        echo "Error: 'clear' takes no arguments." >&2
        exit 1
    fi
    chmod u+w . .mounts .mounts.yml 2>/dev/null || true
    rm -f .mounts .mounts.yml
    echo "Cleared all extra mounts."
}

subcmd="${1:-list}"
[[ $# -gt 0 ]] && shift

case "$subcmd" in
    list)           cmd_list "$@" ;;
    add)            cmd_add "$@" ;;
    rm | remove)    cmd_rm "$@" ;;
    clear)          cmd_clear "$@" ;;
    -h | --help | help) usage ;;
    *)
        echo "Error: unknown command '$subcmd'. Run './.sandbox/mounts.sh --help' for usage." >&2
        exit 1
        ;;
esac
