# check=skip=InvalidDefaultArgInFrom
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

# A minor (1.27) tracks its newest stable patch; a full patch (1.27.3) pins.
# GOTOOLCHAIN is left at Go's default (auto), so a go.mod asking for a newer
# toolchain still works: it is fetched on demand into the go-mod volume.
ARG GO_VERSION=1.27
# Pinned: lint results drift between releases, and v2 changed the config format.
ARG GOLANGCI_LINT_VERSION=2.15.0

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

USER root

# A C toolchain for cgo: `go test -race` needs it, and so do cgo dependencies
# such as mattn/go-sqlite3. Without a compiler Go silently disables cgo.
RUN apt-get update && apt-get install -y --no-install-recommends gcc libc6-dev \
    && rm -rf /var/lib/apt/lists/*

# The official go.dev tarball for the host architecture (dpkg's amd64/arm64
# naming matches Go's).
COPY resolve-go-version.sh /usr/local/bin/resolve-go-version
RUN set -eu; \
    index=$(curl -fsSL 'https://go.dev/dl/?mode=json&include=all') \
        || { echo "Error: cannot fetch the Go release index from go.dev." >&2; exit 1; }; \
    version=$(resolve-go-version "${GO_VERSION}" <<<"${index}"); \
    tarball="go${version}.linux-$(dpkg --print-architecture).tar.gz"; \
    curl -fsSL -o "/tmp/${tarball}" "https://go.dev/dl/${tarball}" \
        || { echo "Error: GO_VERSION='${GO_VERSION}': cannot download ${tarball} from go.dev." >&2; exit 1; }; \
    tar -C /usr/local -xzf "/tmp/${tarball}"; \
    rm "/tmp/${tarball}"
ENV PATH="/usr/local/go/bin:${PATH}"

USER ${USERNAME}

# Tools go to ~/.local/bin (already on PATH, under no volume), never ~/go/bin,
# so a rebuild refreshes them instead of the first go-mod volume init freezing
# them.
ENV GOBIN="/home/${USERNAME}/.local/bin"

# A newer toolchain builds tools that work against older Go targets, so @latest
# is safe here. The caches the installs leave behind are dropped so the image
# does not carry them; the mount points are re-created afterwards, as the user,
# so named-volume init inherits user ownership instead of root.
RUN go install golang.org/x/tools/gopls@latest \
    && go install golang.org/x/tools/cmd/goimports@latest \
    && go install github.com/go-delve/delve/cmd/dlv@latest \
    && go clean -modcache -cache \
    && mkdir -p "/home/${USERNAME}/go/pkg/mod" "/home/${USERNAME}/.cache/go-build"

# golangci-lint from its release binary: upstream advises against `go install`.
RUN set -eu; \
    name="golangci-lint-${GOLANGCI_LINT_VERSION}-linux-$(dpkg --print-architecture)"; \
    curl -fsSL "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_LINT_VERSION}/${name}.tar.gz" \
        | tar -xzO "${name}/golangci-lint" > "${GOBIN}/golangci-lint"; \
    chmod +x "${GOBIN}/golangci-lint"
