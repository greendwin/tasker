# shellcheck shell=bash
# Deep module: fetching an Upstream tree, and reading/writing the metadata that
# makes a directory an Installation.
#
# Sourced by install.sh (at the Upstream root) and by update.sh (inside an
# Installation). Both paths share one fetch routine, so the Pinned Commit an
# Installer records and the one an Updater compares against cannot drift.
#
# Deliberately does NOT source _lib.sh: updating must work on a Windows machine
# that has no .env yet, and _lib.sh hard-fails there by design.

SANDBOX_DEFAULT_ORIGIN="ssh://git@git.saber3d.net:7999/aia/agent-sandbox.git"
SANDBOX_DEFAULT_REF="main"

# Files inside an Installation that Upstream never owns, whatever a fetched tree
# happens to contain. Paths under .staging/ are excluded separately.
SANDBOX_UNMANAGED=(.env .env.template .mounts .mounts.yml sandbox.conf upstream.conf upstream.manifest)

sandbox_die() {
    echo "Error: $*" >&2
    exit 1
}

# ---------------------------------------------------------------- fetching --

# fetch_upstream <origin> <ref> <dest>
# Clones <origin> at <ref> into <dest> (must not exist) and prints the resolved
# commit SHA. <ref> may be a branch, a tag or a full SHA.
fetch_upstream() {
    local origin="$1" ref="$2" dest="$3"

    command -v git >/dev/null 2>&1 ||
        sandbox_die "git is required on the host to fetch the Sandbox, even in a Perforce workspace."

    # Fast path: a branch or tag.
    if git clone --quiet --depth 1 --branch "$ref" "$origin" "$dest" 2>/dev/null; then
        git -C "$dest" rev-parse HEAD
        return 0
    fi

    # --branch rejects a raw SHA; try fetching the object directly.
    rm -rf "$dest"
    if git init --quiet "$dest" 2>/dev/null &&
        git -C "$dest" remote add origin "$origin" 2>/dev/null &&
        git -C "$dest" fetch --quiet --depth 1 origin "$ref" 2>/dev/null &&
        git -C "$dest" checkout --quiet FETCH_HEAD 2>/dev/null; then
        git -C "$dest" rev-parse HEAD
        return 0
    fi

    # Last resort: some servers refuse fetch-by-SHA. Pay for a full clone.
    rm -rf "$dest"
    if git clone --quiet "$origin" "$dest" 2>/dev/null &&
        git -C "$dest" checkout --quiet "$ref" 2>/dev/null; then
        git -C "$dest" rev-parse HEAD
        return 0
    fi

    rm -rf "$dest"
    sandbox_die "could not fetch ref '${ref}' from ${origin}.
       Check the ref name, your SSH access, and whether you are on the VPN."
}

# remote_head <origin> <ref>
# Prints the SHA <ref> resolves to on the remote, or nothing. Never fails, never
# blocks for long — it backs the passive update check on every launch.
remote_head() {
    local origin="$1" ref="$2" out
    out=$(GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="ssh -oBatchMode=yes -oConnectTimeout=3" \
        git ls-remote "$origin" "$ref" 2>/dev/null) || return 0
    printf '%s' "$out" | awk 'NR==1{print $1}'
}

# ---------------------------------------------------------------- manifest --

sandbox_is_unmanaged() {
    local p="$1" u
    if [[ "$p" == .staging/* ]]; then return 0; fi
    for u in "${SANDBOX_UNMANAGED[@]}"; do
        if [[ "$p" == "$u" ]]; then return 0; fi
    done
    return 1
}

# manifest_from_tree <dir> — sorted relative paths of every Upstream-owned file.
manifest_from_tree() {
    local root="$1" p
    while IFS= read -r p; do
        p="${p#./}"
        sandbox_is_unmanaged "$p" || printf '%s\n' "$p"
    done < <(cd "$root" && find . -type f -not -path './.git/*' -print) |
        LC_ALL=C sort
}

# read_manifest <file> — lines of an existing Manifest, or nothing.
read_manifest() {
    [[ -f "$1" ]] || return 0
    grep -v '^[[:space:]]*$' "$1" || true
}

# --------------------------------------------------------------- applying ---

# install_tree <staged> <dest> <old-manifest-file>
# Moves every file in <staged> into <dest>, deletes paths the old Manifest
# listed that the new tree does not, and writes the new Manifest. Paths in
# neither Manifest belong to the Consuming Repo and are never touched.
# Prints a summary; the Manifest's paths themselves are not echoed.
install_tree() {
    local staged="$1" dest="$2" oldman="$3"
    local -a new=() old=() collisions=() deleted=()
    local p

    mapfile -t new < <(manifest_from_tree "$staged")
    mapfile -t old < <(read_manifest "$oldman")

    [[ ${#new[@]} -gt 0 ]] ||
        sandbox_die "fetched tree contains no files — refusing to touch the Installation."

    local -A in_new=() in_old=()
    for p in "${new[@]}"; do in_new["$p"]=1; done
    for p in "${old[@]}"; do in_old["$p"]=1; done

    # A new Upstream file landing on a file the Consuming Repo created itself.
    for p in "${new[@]}"; do
        if [[ -e "$dest/$p" && -z "${in_old[$p]:-}" ]]; then
            collisions+=("$p")
        fi
    done

    # Perforce leaves unopened files read-only on disk, and a read-only parent
    # directory blocks the rename. Force past both; the Updater writes files and
    # is otherwise VCS-unaware.
    for p in "${new[@]}"; do
        local dir="$dest/$(dirname "$p")"
        mkdir -p "$dir"
        chmod u+w "$dir" 2>/dev/null || true
        if [[ -e "$dest/$p" ]]; then chmod u+w "$dest/$p" 2>/dev/null || true; fi
    done

    for p in "${new[@]}"; do
        if [[ -d "$dest/$p" ]]; then rm -rf "$dest/$p"; fi
        mv -f "$staged/$p" "$dest/$p"
    done

    for p in "${old[@]}"; do
        if [[ -n "${in_new[$p]:-}" ]]; then continue; fi
        local target="$dest/$p"
        [[ -e "$target" ]] || continue
        chmod u+w "$(dirname "$target")" 2>/dev/null || true
        rm -rf "$target"
        deleted+=("$p")
    done

    chmod u+w "$dest/upstream.manifest" 2>/dev/null || true
    printf '%s\n' "${new[@]}" > "$dest/upstream.manifest"

    echo ">>> ${#new[@]} file(s) installed."
    if [[ ${#deleted[@]} -gt 0 ]]; then
        echo ">>> ${#deleted[@]} file(s) removed upstream:"
        printf '      %s\n' "${deleted[@]}"
    fi
    if [[ ${#collisions[@]} -gt 0 ]]; then
        echo ">>> Upstream now ships file(s) that existed here already."
        echo "    They are Upstream-owned from now on and were overwritten:"
        printf '      %s\n' "${collisions[@]}"
    fi
}

# write_upstream_conf <dest> <origin> <ref> <sha>
write_upstream_conf() {
    chmod u+w "$1" "$1/upstream.conf" 2>/dev/null || true
    cat > "$1/upstream.conf" <<CONF
# Provenance of this Sandbox Installation. Commit this file.
# Managed by install.sh and update.sh — edit SANDBOX_REF to track a different
# branch, tag or commit, then run ./update.sh.
SANDBOX_ORIGIN="$2"
SANDBOX_REF="$3"
# Pinned Commit — machine-managed. Rewritten by every successful update.
SANDBOX_COMMIT="$4"
CONF
}
