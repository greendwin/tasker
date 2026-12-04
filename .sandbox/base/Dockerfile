# A variant picks its release with variants/<name>/ubuntu-version; build.sh
# passes it here. One image per release: agent-sandbox-base:<release>.
ARG UBUNTU_VERSION=26.04
FROM ubuntu:${UBUNTU_VERSION}

ENV DEBIAN_FRONTEND=noninteractive

# Extra root CAs: every *.crt next to this Dockerfile is trusted, so a
# TLS-inspecting proxy does not break the HTTPS downloads below. Installed in
# this first layer (apt's Ubuntu mirrors are plain HTTP) before any HTTPS fetch.
RUN --mount=type=bind,target=/tmp/build-context \
    apt-get update && apt-get install -y --no-install-recommends \
        curl ca-certificates git jq zsh neovim tmux ncurses-term \
    && rm -rf /var/lib/apt/lists/* \
    && find /tmp/build-context -maxdepth 1 -name '*.crt' \
        -exec cp {} /usr/local/share/ca-certificates/ \; \
    && update-ca-certificates

# Node (and Bun-built claude) and uv ship their own CA bundles; point them at
# the system store so the extra CAs above apply to them too.
ENV NODE_EXTRA_CA_CERTS=/etc/ssl/certs/ca-certificates.crt
ENV UV_NATIVE_TLS=1

ARG UID=1000
ARG GID=1000
ARG USERNAME=agent

# Ubuntu 24.04+ ships a pre-created `ubuntu` user at 1000:1000. Remove it so the
# host's UID/GID can be reused without collision.
RUN (userdel -r ubuntu && groupdel ubuntu) 2>/dev/null || true \
    && groupadd -g ${GID} ${USERNAME} \
    && useradd -m -u ${UID} -g ${GID} -s /bin/zsh ${USERNAME}

RUN curl -fsSL https://deb.nodesource.com/setup_lts.x | bash - \
    && apt-get install -y --no-install-recommends nodejs \
    && rm -rf /var/lib/apt/lists/*

USER ${USERNAME}
ENV USERNAME=${USERNAME}
ENV PATH="/home/${USERNAME}/.local/bin:${PATH}"

# pipefail: without it a failed download pipes nothing into bash, which exits 0
# and leaves an image with no client binary. Verify each binary landed.
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN curl -fsSL https://claude.ai/install.sh | bash \
    && command -v claude
RUN curl -fsSL https://antigravity.google/cli/install.sh | bash \
    && command -v agy

# uv is shared across all variants — it manages Python interpreters and is also
# the installer for Python-based tooling (e.g. mcp-tasker), so it belongs in the
# base image rather than any single variant.
RUN curl -LsSf https://astral.sh/uv/install.sh | sh

# mcp-tasker is the task-tracker MCP server; make it available everywhere.
RUN uv tool install mcp-tasker

# git-bug keeps issues inside the git repository itself, so bug/task state
# travels with the clone. Released as a single static binary.
ARG GIT_BUG_VERSION=0.12.0
RUN mkdir -p /home/${USERNAME}/.local/bin \
    && curl -fsSL -o /home/${USERNAME}/.local/bin/git-bug \
        "https://github.com/git-bug/git-bug/releases/download/v${GIT_BUG_VERSION}/git-bug_linux_$(dpkg --print-architecture)" \
    && chmod +x /home/${USERNAME}/.local/bin/git-bug

# Placeholder Identity: only used when run.sh finds no Developer Identity to
# pass in (no git on the host, or the repository is not a git repository).
# Otherwise GIT_AUTHOR_* / GIT_COMMITTER_* from compose take precedence.
RUN git config --global user.name "Claude Agent" \
    && git config --global user.email "agent@claude.ai"

WORKDIR /work

CMD ["tmux", "new-session", "-A", "-s", "main"]
