FROM ubuntu:26.04

ENV DEBIAN_FRONTEND=noninteractive

RUN apt-get update && apt-get install -y --no-install-recommends \
        curl ca-certificates git jq zsh neovim tmux ncurses-term \
    && rm -rf /var/lib/apt/lists/*

ARG UID=1000
ARG GID=1000
ARG USERNAME=agent

# Ubuntu 26.04 ships a pre-created `ubuntu` user at 1000:1000. Remove it so the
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

RUN curl -fsSL https://claude.ai/install.sh | bash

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
