#!/usr/bin/env bash
# Resolve GO_VERSION to an exact Go release.
#
#   resolve-go-version.sh <GO_VERSION> < index.json
#
# A full patch (1.27.3) is printed verbatim. A minor (1.27) is resolved to its
# newest stable patch from go.dev's release index
# (https://go.dev/dl/?mode=json&include=all), read on stdin. Release
# candidates, betas and unstable entries are never selected.
set -euo pipefail

requested="${1:-}"

fail() {
    echo "Error: GO_VERSION='${requested}': $1" >&2
    echo "Set GO_VERSION in sandbox/sandbox.conf to a minor (1.27) or a full patch (1.27.3)." >&2
    exit 1
}

if [[ "$requested" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "$requested"
    exit 0
fi
[[ "$requested" =~ ^[0-9]+\.[0-9]+$ ]] || fail "not a Go version"

patch=$(jq -r --arg prefix "go${requested}." '
    [ .[]
      | select(.stable == true)
      | .version
      | select(startswith($prefix))
      | ltrimstr($prefix)
      | select(test("^[0-9]+$"))
      | tonumber ]
    | max // empty
') || fail "could not read the Go release index"

[[ -n "$patch" ]] || fail "no stable Go ${requested}.x release exists"
echo "${requested}.${patch}"
