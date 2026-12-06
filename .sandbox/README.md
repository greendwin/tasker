# Agent Sandbox

Claude Code and Antigravity (`agy`), running inside a strictly isolated Docker
container so they can be launched with `--dangerously-skip-permissions` safely.

Inside the container the agent has free rein. Outside, its blast radius is
bounded to:

- `/work` — this repository (bind-mounted from the directory holding `.sandbox/`).
- `~/.claude` / `~/.claude.json` — Claude's own auth and config, bind-mounted so
  authentication survives rebuilds.
- `~/.gemini/antigravity-cli` — Antigravity's auth and config, bind-mounted so
  authentication survives rebuilds.
- Named volumes for language caches and project-local build output (`.venv`,
  `vendor`, `node_modules`, …) — scoped to this sandbox, invisible to the host.
- Optional `/extra/<name>` directories — host directories you explicitly expose
  on your machine via `mounts.sh` (read-only by default; see
  [Extra mounts](#extra-mounts)).

Nothing else on the host is mounted, reachable or modifiable. Unless you add an
extra mount yourself, the agent runs as an unprivileged user and cannot see
other host directories, your SSH keys, your dotfiles or sibling repositories.
Your git name and email do cross in, as two plain values — see
[Commits, signing and pushing](#commits-signing-and-pushing).

This directory is an **Installation**: a vendored copy of an upstream sandbox
repository, with the provenance to refresh itself. See [Updating](#updating).

## Prerequisites

- **Docker** — Docker Desktop with WSL integration enabled for your distro, or
  Docker Engine installed natively inside WSL. Confirm with `docker version`
  and `docker compose version`. BuildKit is required: it is the default in
  Docker Desktop and in Docker Engine with buildx (`docker buildx version`).
- **bash** — on Windows, run everything from **Git Bash**. `cmd.exe` and
  PowerShell are not supported.
- **git** on the host — `update.sh` fetches over SSH. This applies to Perforce
  workspaces too; git is used only to fetch the sandbox itself.

### ⚠ Keep the repository off `/mnt/c`

Keep this repository on the WSL Linux filesystem (e.g. `~/projects/myrepo`),
**not** under `/mnt/c/...`. Docker bind-mounts against `/mnt/c` paths are
dramatically slower — often 10–100× on metadata-heavy work like `uv sync` or
`composer install` — because every file operation crosses the 9P boundary to
Windows.

## First-time setup

On **Linux, WSL and macOS** there is nothing to configure:

```bash
./.sandbox/run.sh
```

Host UID, GID and username are derived from `id`. The first run builds the base
image and the active variant (a few minutes); later runs drop straight into
Claude Code.

On **Windows (Git Bash)** you must create `.sandbox/.env` first. Run `run.sh`
once and it writes `.sandbox/.env.template` for you:

```bash
cd .sandbox
cp .env.example .env     # then uncomment and fill HOST_UID, HOST_GID, USER
./run.sh
```

Everything in `.env.example` is commented out: uncomment only the settings you
really need, so you never override a working default by accident.

### Why `.env` is required on Windows but not elsewhere

This asymmetry is deliberate — please do not "simplify" it away.

Under Git Bash / MSYS the values cannot be derived, and deriving them is
*actively wrong* rather than merely missing: `id -u` returns a synthetic MSYS
UID (typically above 4096) that has nothing to do with file ownership under
Docker Desktop, and `id -un` can return a name containing dots or spaces, which
breaks `useradd` and the `/home/<user>` mount paths. WSL reports `Linux` from
`uname -s`, so it correctly lands on the zero-setup path.

## Configuration

Settings are split by **lifetime**, into two files:

| File           | Holds                                                      | Committed? |
|----------------|------------------------------------------------------------|------------|
| `sandbox.conf` | Facts about the **project** — `VARIANT`, `COMPOSE_PROJECT_NAME`, language versions | **yes** |
| `.env`         | Facts about **one machine** — `HOST_UID`, `HOST_GID`, `USER`, `GIT_USER_NAME`, `GIT_USER_EMAIL`, `SANDBOX_CLIENT` | no (gitignored) |

Load order is: defaults declared in `scripts/_lib.sh`, then `sandbox.conf`, then
`.env`. Last wins, so you can still override a project-level choice locally for
an experiment.

`COMPOSE_PROJECT_NAME` defaults to the repository directory name plus a
`-sandbox` suffix (`myrepo` -> `myrepo-sandbox`), so the containers, images and
volumes it names are recognizable as the sandbox's and cannot collide with the
project's own. `install.sh` writes the same value into `sandbox.conf`.

Every setting's default lives in `scripts/_lib.sh`, so `sandbox.conf` should
hold only deliberate overrides — and when upstream adds a new setting, you pick
up its default on the next `update.sh` with nothing to merge by hand. That is
also why `sandbox.conf` is never overwritten by an update.

## Commits, signing and pushing

The agent commits inside the Sandbox **as you**: author and committer are both
your git identity, and the agent's involvement is recorded only by the
`Co-Authored-By` trailer in the commit message.

- **Where the identity comes from.** `run.sh` asks host git for `user.name` and
  `user.email` *of this repository* (`git -C <repo> config …`), so repo-local
  settings and `includeIf "gitdir:…"` rules apply — a work repo gets your work
  email. Set `GIT_USER_NAME` / `GIT_USER_EMAIL` in `.env` to override either one
  (quote a name with spaces: `GIT_USER_NAME="Ann B. Other"`).
- **No identity, no launch.** In a git repository, if host git has no name or
  no email for it and `.env` does not supply them, `run.sh` refuses to start
  rather than let the agent invent one.
- **Placeholder.** With no git on the host, or when the repository is not a git
  repository (Perforce, or no VCS), there is no identity to find: the Sandbox
  launches anyway, with a notice, and commits as `Claude Agent
  <agent@claude.ai>`. This holds even when the repository sits inside some other
  git repository, such as a dotfiles repo in `$HOME`: only a repository whose
  root is this one counts. A complete `.env` override still wins.
- **Git refuses the repository.** If host git cannot inspect it at all — most
  often *"detected dubious ownership"* on a drive owned by another user —
  `run.sh` refuses and shows git's message instead of guessing.
- **Changing it** takes effect on the next `run.sh`, which recreates the
  container — ending any other session running in it.
- **Commits are unsigned, always.** `commit.gpgsign` and `tag.gpgSign` are
  forced off in the container, because your signing key never enters it. A
  repository that sets `commit.gpgsign=true` still gets working commits from
  the agent; an explicit `git commit -S` is unsupported. If your team requires
  signed history, re-sign on the host before pushing, naming the branch you
  will merge into (`@{u}` works instead once the branch has been pushed):

  ```bash
  git rebase --rebase-merges --exec 'git commit --amend --no-edit -S' origin/main
  ```

  `--rebase-merges` keeps merge commits and signs them too; without it they
  are flattened away.

- **Pushing is host-side.** No credentials, SSH keys or agent sockets enter the
  Sandbox, so anything that publishes — `git push`, `git bug push`, opening a
  pull request (`/ship`, `/steward`) — has to be run on the host. Perforce
  submits likewise.

The reasoning is recorded upstream in ADR-0003: the agent writes; a human
vouches and publishes.

## Daily usage

```bash
./.sandbox/run.sh                      # ensure built + running, then run claude (default)
./.sandbox/run.sh --client antigravity # same, but launch Antigravity (agy)
./.sandbox/scripts/attach.sh           # attach to the tmux session in the container
./.sandbox/scripts/shell.sh            # plain zsh shell in the container
./.sandbox/scripts/claude.sh           # another claude instance in the running container
./.sandbox/scripts/agy.sh              # an agy instance in the running container
./.sandbox/mounts.sh                   # list or configure local /extra/<name> mounts
```

To make Antigravity the default on your machine without passing `--client` every
time, set `SANDBOX_CLIENT=antigravity` (or `agy`) in `.sandbox/.env`.

The repository root is mounted at `/work` and reflects host changes in real
time. `Ctrl+B, D` detaches from tmux without stopping the container.

## Extra mounts

To give the agent context from sibling repositories, shared libraries or
reference directories on your machine without committing host paths to the
repository, register extra mounts with `mounts.sh`:

```bash
./.sandbox/mounts.sh add ../sibling-repo            # read-only at /extra/sibling-repo
./.sandbox/mounts.sh add --rw ../shared-lib shared  # read-write at /extra/shared
./.sandbox/mounts.sh list                           # show configured mounts (default)
./.sandbox/mounts.sh rm sibling-repo                # remove one mount
./.sandbox/mounts.sh clear                          # remove all extra mounts
```

- **Read-only by default.** Extra mounts default to `--ro` (`read_only: true`)
  so an agent running with `--dangerously-skip-permissions` can read reference
  code without modifying other projects. Passing `--rw` widens the agent's write
  blast radius beyond `/work` to that host directory — opt in only when you
  intend cross-repo edits.
- **Applies on the next `run.sh`.** Changing mounts rewrites `.sandbox/.mounts`
  (and generated `.sandbox/.mounts.yml`); the next `./.sandbox/run.sh`
  recreates the container so the new `/extra/<name>` mounts appear, ending any
  sessions currently running inside it.
- **Directories only, machine-local.** Only existing directories can be mounted.
  `.mounts` and `.mounts.yml` are ignored by git and Perforce and untouched by
  `update.sh` and `cleanup.sh`. If a mounted host directory is later moved or
  deleted, `run.sh` refuses before `docker compose up` rather than letting
  Docker create an empty `root`-owned directory on the host.
- **WSL performance.** Just like `/work`, keep mounted directories on the WSL
  Linux filesystem rather than under `/mnt/c/...` to avoid 9P bind-mount
  slowdowns.
- **Git Bash and WSL share `.mounts`.** A drive path saved from one shell
  (`C:/...` from Git Bash, `/mnt/c/...` from WSL) is translated for the other,
  so `run.sh` works from either.

## Variants

A variant is a language-stack overlay on the shared base image, selected by
`VARIANT` in `sandbox.conf`. The base is built per Ubuntu release
(`agent-sandbox-base:<release>`): Ubuntu 26.04 unless the variant pins another
in `variants/<name>/ubuntu-version`.

| Variant      | Stack                                   | Pre-installed                                                  | Named volumes                                                |
|--------------|-----------------------------------------|----------------------------------------------------------------|--------------------------------------------------------------|
| `python`     | Python via `uv` (`PYTHON_VERSION`)      | poetry, tox, pytest, mypy, black, isort, flake8, pyright        | `venv`, `tox`, `uv-cache`, `uv-data`, `poetry-cache`          |
| `typescript` | Node / TypeScript                       | typescript, tsx, eslint, prettier, vitest, ts-language-server   | `node-modules`                                                |
| `php`        | PHP (`PHP_VERSION`, default 8.4) on Ubuntu 24.04 | php-cli + common extensions, composer                           | `vendor`, `composer-cache`                                     |
| `go`         | Go via go.dev tarball (`GO_VERSION`, default 1.27) | gopls, goimports, dlv, golangci-lint, gcc (cgo, `-race`) | `go-mod`, `go-build`                                       |
| `minimal`    | none                                    | base image only (claude, agy, git, tmux, zsh, node, uv, mcp-tasker) | —                                                              |

Dependencies are **not** baked into the images. Run `uv sync` / `poetry install`
/ `npm install` / `composer install` / `go mod download` inside the container:
packages land in the cache volume, and `.venv` / `node_modules` / `vendor` live
in dedicated named volumes so they never leak onto the host bind mount. Go
writes nothing into the project, so the `go` variant needs no such volume.

`GO_VERSION` takes a minor (`1.27`, resolved to its newest patch at build time)
or a full patch (`1.27.3`, used as is). A `go.mod` asking for a newer
`toolchain` still works: Go fetches it on demand into the `go-mod` volume.

### Switching variants

Edit `VARIANT` in `.sandbox/sandbox.conf`, then:

```bash
cd .sandbox
docker compose down
./run.sh
```

Images are tagged `<COMPOSE_PROJECT_NAME>-<variant>:latest`, so switching back
later is a no-op rebuild.

### Adding your own variant

A variant this repository adds itself **survives updates**, because the Updater
only touches paths listed in `upstream.manifest` and yours will not be in it.
No upstream cooperation and no reserved directory is needed:

1. `mkdir .sandbox/variants/<name>`
2. Write `Dockerfile` (`ARG BASE_IMAGE` / `FROM ${BASE_IMAGE}`) and
   `compose.override.yml` declaring any named volumes the stack needs.
   Optionally add `ubuntu-version` (e.g. `24.04`) to build on that Ubuntu
   release instead of the default 26.04.
3. Set `VARIANT=<name>` in `sandbox.conf`.

## Updating

This Installation records where it came from in `upstream.conf`: the origin, the
**Tracked Ref** it follows (usually `main`), and the **Pinned Commit** it is
currently at.

```bash
./.sandbox/update.sh
```

`run.sh` checks the Tracked Ref on every launch and prints a one-line notice
when the Installation is behind. The check never blocks a launch and stays
silent when the network or VPN is down; `SANDBOX_NO_UPDATE_CHECK=1` disables it.

If an update breaks something, pin back to a known-good commit:

```bash
./.sandbox/update.sh --ref <sha-or-branch>
```

The ref is persisted to `upstream.conf`, so later updates stay on it until you
point it back at `main`.

### What an update does and does not touch

- **Overwrites, without merging,** every file listed in `upstream.manifest`.
  There is no drift detection and no conflict resolution — **your own VCS is the
  undo mechanism.** Commit before updating, and read the diff after.
- **Deletes** files that the previous manifest listed and the new one does not,
  so upstream deletions and renames do not leave orphans behind.
- **Never touches** `sandbox.conf`, `.env`, `.mounts`, or any file that appears
  in no manifest — including variants you added yourself.

A Dockerfile may have changed, and `run.sh` only builds when an image is
*missing*. After an update that changes an image, rebuild explicitly or the
container keeps running the old one and the update appears to have done nothing:

```bash
cd .sandbox && ./scripts/build.sh && docker compose up -d --force-recreate
```

Older Installations built a single `agent-sandbox-base:latest`. Base images are
now `agent-sandbox-base:<ubuntu-release>`, so nothing uses the old one any
more; reclaim its space with `docker image rm agent-sandbox-base:latest`.

The `php` variant's default `PHP_VERSION` is now 8.4 (it was effectively 8.3).
To stay on 8.3, set `PHP_VERSION=8.3` in `sandbox.conf` before rebuilding.

### Perforce workspaces

Two things to know, both consequences of the Updater deliberately writing files
and nothing else — it has no VCS awareness at all.

1. **Run `p4 reconcile -f .sandbox/...` after every update.** The updated files
   are modified on disk but open in no changelist, so the next `p4 sync`
   silently reverts the entire update.
2. **Set `P4IGNORE=.p4ignore`.** The ignore rules that keep `.env` and
   `.staging/` out of the depot ship nested inside `.sandbox/`, and Perforce
   only honours a nested `.p4ignore` when that variable is set.

## Rebuilding

After changing a `Dockerfile`:

```bash
cd .sandbox
./scripts/build.sh
docker compose up -d --force-recreate
```

`build.sh` builds the shared base image only when it is missing. To refresh the
base itself, pass `--force`: a no-cache rebuild of the base for the active
variant's Ubuntu release, shared by every sandbox on this machine on that
release. Adding or changing a `base/*.crt` takes effect only after such a
rebuild — once per Ubuntu release you use.

## Stopping and teardown

```bash
cd .sandbox
docker compose stop   # pause, keep state
docker compose down   # remove containers, keep volumes (caches, venvs)
./cleanup.sh          # remove containers, ALL variants' volumes, and this
                      # sandbox's images
./cleanup.sh --base   # the above, plus the shared base image(s) its variants use
```

Prefer `cleanup.sh` over `docker compose down -v`, which is incomplete in two
ways that are easy to miss:

- **Images survive it.** Nothing reclaims `<project>-<variant>:latest`.
- **Other variants' volumes survive it.** `_lib.sh` points `COMPOSE_FILE` at
  only the *active* variant's override, so `down -v` cannot see the others.
  Switch `VARIANT` from `php` to `python`, run `down -v`, and php's `vendor` and
  `composer-cache` volumes are orphaned permanently.

`cleanup.sh` loops every variant, so nothing is left behind. It never touches
`~/.claude`, `~/.claude.json`, `~/.gemini/antigravity-cli`, or `/extra` host
directories configured in `.mounts` — those are host bind mounts, not volumes. The shared base images are only removed behind the
explicit `--base` flag, because deleting one forces a multi-minute no-cache
rebuild for every other sandbox on the machine on the same Ubuntu release.
It removes the base image of every variant in this Installation — usually both
`agent-sandbox-base:24.04` (php) and `:26.04` — and Docker refuses to remove
one that a container still uses.

## Layout

```
.sandbox/
  sandbox.conf          Repo Config — committed (VARIANT, project name, versions)
  .env                  Host Config — gitignored (HOST_UID, HOST_GID, USER, GIT_USER_*)
  .mounts               local extra mounts — gitignored (managed by mounts.sh; generates .mounts.yml)
  upstream.conf         provenance: origin, Tracked Ref, Pinned Commit
  upstream.manifest     the paths upstream owns; everything else is yours
  run.sh                one-shot: build if needed -> up -> agent client (claude by default)
  mounts.sh             manage local /extra/<name> host directory mounts
  update.sh             refresh this Installation from upstream
  cleanup.sh            remove this sandbox's Docker footprint
  docker-compose.yml    variant-agnostic base compose file
  base/                 shared base image (ubuntu + claude, agy, git, tmux, zsh, node, uv);
                        every base/*.crt is trusted as an extra root CA
  variants/<name>/      Dockerfile + compose.override.yml per language stack
  scripts/
    build.sh            build the base image, then the active variant
    attach.sh           tmux attach -t main
    shell.sh            plain zsh shell
    claude.sh           claude --dangerously-skip-permissions
    agy.sh              agy --dangerously-skip-permissions
    _lib.sh             config loading; every setting's default lives here
    _mounts.sh          shared .mounts state and .mounts.yml Compose helpers
    _upstream.sh        fetching and manifest handling, used by update.sh
```

## Troubleshooting

- **`docker: command not found` in WSL.** Docker Desktop WSL integration is not
  enabled for this distro (Settings → Resources → WSL Integration), or you are
  running Docker Engine natively and the daemon is not up.
- **Permission denied on files under `/work`.** The container's UID/GID do not
  match the host's. On Linux/WSL these are derived from `id`, so this means
  something in `.env` is overriding them — check it, then rebuild with
  `./scripts/build.sh`.
- **`sandbox/.env not found` on Windows.** Expected: `.env` is required under
  Git Bash. Fill in the generated `.env.template` and rename it to `.env`.
- **`Error: no complete git identity` from `run.sh`.** Host git has no
  `user.name` or `user.email` for this repository. Set them with
  `git config --global …` (or repo-locally), or set `GIT_USER_NAME` /
  `GIT_USER_EMAIL` in `.env`. See
  [Commits, signing and pushing](#commits-signing-and-pushing).
- **`Error: extra mount '<name>' points to '…', which does not exist` from `run.sh`.**
  A host directory registered with `mounts.sh` was moved or deleted. Restore the
  directory or remove the mount with `./.sandbox/mounts.sh rm <name>` (and
  `mounts.sh add` its new location if it moved).
- **An update seems to have done nothing.** A changed Dockerfile needs an
  explicit rebuild — see [Rebuilding](#rebuilding).
- **An update was silently reverted (Perforce).** `p4 sync` reverted files that
  were modified but open in no changelist. Run `p4 reconcile -f .sandbox/...`
  immediately after updating.
- **Slow `uv sync` / `composer install` / file watching.** The repository is
  probably under `/mnt/c/...`. Move it onto the WSL filesystem.
- **Base build fails at the `claude` or `agy` install step.**
  `https://claude.ai/install.sh` or `https://antigravity.google/cli/install.sh`
  was unreachable, or a TLS-inspecting proxy presented a certificate the image
  does not trust (`curl: (60) ... self-signed certificate in certificate
  chain`). For a proxy, save its root CA as `base/<name>.crt`; then rebuild with
  `./scripts/build.sh --force`.
- **Two repositories fighting over the same containers or volumes.**
  `COMPOSE_PROJECT_NAME` must be unique per machine; two Installations sharing
  it share container names, image tags and every named volume — and one repo's
  `cleanup.sh` will delete the other's caches. Change it in `sandbox.conf`.
