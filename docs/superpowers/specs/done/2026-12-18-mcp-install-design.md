# tasker mcp install — design

Short design, agreed through lplan on 2026-12-18.

## Intent

Registering `tasker mcp` with Claude Code means knowing the `claude mcp add` syntax and
which `tasker` the client will start. `tasker mcp install` prints what to run; it never
runs it. User scope must work from any project, including sessions started outside a git
repository.

## Goals

### Printer

> Superseded in part (h4/737ce56): the scope flags are gone. `install` prints all three
> registrations on one screen (user scope first, as recommended), with commands
> indented and in colour per `--color`; the PATH warning's fix is its own indented line.

- `tasker mcp install` prints the registration command to stdout and installs nothing: it
  never runs `claude` and never writes a file.
- Scope flags, mutually exclusive, follow Claude Code's scopes:
  - none → `claude mcp add tasker -- tasker mcp` (Claude's default local scope: this
    project, only you);
  - `--user` → `claude mcp add --scope user tasker -- tasker mcp` (every project);
  - `--project` → `claude mcp add --scope project tasker -- tasker mcp`, then the
    `.mcp.json` block to commit instead (`{"mcpServers": {"tasker": {"command":
    "tasker", "args": ["mcp"]}}}`, indented as in the README).
- The command always names bare `tasker` (installed with `go install`).
- PATH check: `install` looks `tasker` up on PATH and compares it with the running
  binary (both resolved through symlinks). Different file → a warning on stderr naming
  both paths and saying the client will start the one on PATH. Not on PATH → a warning
  giving `go install github.com/greendwin/tasker/cmd/tasker@latest`. Exit status stays 0;
  the user decides.
- Takes no arguments; does not open the board (works outside a repository).
- `tasker mcp install --help` explains the scopes and the PATH check.

### Server outside a repository

- `tasker mcp` started where no git repository is found (dir and its parents) still
  serves: it lists every tool and refuses each call with tasker's message
  `tasker: not a git repository: <dir>, or any of its parents`. Any other open failure
  still exits 1 as today.
- Why: with user scope, Claude Code starts the server in every session's folder; a
  session outside a repository would otherwise show the server as failed.

### Docs

- README MCP section leads with `tasker mcp install` (the three scopes), says user scope
  works in any repository and what happens outside one, and keeps the manual
  `.mcp.json` below. CHANGELOG Unreleased: one bullet.

## Non-goals

- Running `claude` or writing `.mcp.json` / Claude settings.
- Other clients (Codex, Cursor): no `--client` flag.
- An absolute path in the printed command.

## Constraints

- Windows: PATH lookup with `exec.LookPath` (handles `.exe`), path comparison after
  `filepath.EvalSymlinks` and `filepath.Clean`; no shell assumptions in output besides
  the plain command.
- Warnings use tasker's usual warning style on stderr.

## Approaches

- **Print only (chosen)** — nothing to undo, no knowledge of client config locations.
- Run `claude mcp add` ourselves — rejected: touches another program's config.
- Write `.mcp.json` — rejected: merging someone's file is risky for little gain.
- A `--install` flag on `tasker mcp` — rejected for a subcommand: `mcp` is the server.

## Left to the builder

- How the server holds "no repository": e.g. `mcpserver.New` given a nil app and the
  open error, `do` returning it.
- Exact warning wording, within the content above.
- Testing the PATH check through a seam (look-up and executable functions) rather than
  the real PATH.
