# check=skip=InvalidDefaultArgInFrom
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

# Node.js (and uv + mcp-tasker) come from the base image. Install the TypeScript
# toolchain globally so it's usable before a project installs its own
# devDependencies, and so editor/LSP tooling works in a fresh checkout.
USER root
RUN npm install -g \
        typescript \
        tsx \
        eslint \
        prettier \
        vitest \
        typescript-language-server \
    && npm cache clean --force
USER ${USERNAME}

# Pre-create the node_modules mount point so named-volume init inherits user
# ownership instead of being created as root by the Docker daemon.
RUN mkdir -p /work/node_modules

# Prefer project-local binaries when present.
ENV PATH="/work/node_modules/.bin:${PATH}"
