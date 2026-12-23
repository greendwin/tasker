# /setup-tasker and the self-syncing workflow — design

Date: 2026-12-19
Status: approved
Size: project (five slices, one plan each)

## Intent

Make tasker something anyone can drop into a repository with two commands, and retire the
Python mcp-tasker everywhere:

```
npx skills add greendwin/tasker
/setup-tasker            # in the agent's CLI
```

`/setup-tasker` is the single entry point. It installs tasker (or says exactly how, when it
cannot), finds old task data and upgrades it, registers the MCP server, and teaches the repo's
agent to keep the board in step with superpowers work — so no one runs a sync step by hand.

Why: today the workflow only works in this repository, on this machine. The workflow skills
live in `~/.claude/skills`, call `go run ./cmd/tasker`, and carry branches for older taskers;
installing tasker needs a Go toolchain; `.tasker/` repositories still need the Python tool; and
the board only learns about a spec or plan when someone remembers `/prepare-plan` and
`/finalize-plan`.

## Goals

- `npx skills add greendwin/tasker` installs `setup-tasker`, `prepare-plan` and
  `finalize-plan` from this repository.
- `/setup-tasker` brings any repository to a working state, and re-running it changes
  nothing and reports what is in place.
- tasker installs without sudo and without Go, on Linux, macOS and Windows.
- `tasker upgrade` brings every old format onto the board: git-bug refs (built), `.tasker/`
  trees, and superpowers spec and plan files that no task cites yet.
- The agent keeps the board current while it works: prepare-plan after a plan is saved, each
  plan task's tickets to review as its commit lands, finalize-plan before the branch is
  handed over — triggered by CLAUDE.md, not by the user.
- prepare-plan and finalize-plan are shorter and cheaper than today (see Slice 4).

## Non-goals

- Storing spec or plan text in tasker. Specs and plans stay ordinary superpowers files,
  committed to git; tickets cite them by name (`Spec: <file>.md §…`, `Plan: <file>.md`), as
  today. A `tasker doc put/get` store was considered and rejected (see Approaches).
- Changing superpowers itself. Everything goes through CLAUDE.md, which superpowers already
  ranks above its own skills.
- Package managers (Homebrew, Scoop, winget, apt). GitHub Releases plus `go install` only.
- Agents other than Claude Code. `/setup-tasker`, the MCP step and the CLAUDE.md block target
  Claude Code (slash commands, superpowers skills, `claude mcp add`); other agents that
  `npx skills` installs into (Copilot, Codex, …) are a later follow-up.
- Replacing the generic `setup-task-tracker` skill for other trackers; `/setup-tasker` only
  covers tasker.

## Anti-goals

- `/setup-tasker` running `sudo`, editing shell profiles or the Windows registry, or
  uninstalling anything without showing the command and getting a yes.
- Any import that deletes `.tasker/` or superpowers files, or that changes data when run a
  second time.
- A CLAUDE.md block so long it costs every session real context — the procedures live in the
  skills, CLAUDE.md only says when to run them.

## Approaches

**How the board keeps up with the work** (picked: 2).

1. Rules in CLAUDE.md only, no skills. Nothing extra to install, but the end-of-work
   procedure (where each follow-up goes, whether a spec is fully built) either goes vague or
   bloats a file every session loads.
2. **Two simplified skills the agent runs on its own** — prepare-plan and finalize-plan ship
   in this repo, trimmed; CLAUDE.md holds three trigger lines. Board current during the work,
   CLAUDE.md stays short, long procedures load only when needed, everything ships with
   `npx skills add`. **Picked.**
3. Claude Code hooks on plan-file commits. Most automatic, but a hook cannot decide which
   story or ticket, so it would call the agent anyway, and it ties the workflow to Claude Code.

**Where specs and plans live** (picked: files in git, as today).

- Spec text in story descriptions, plan tasks split across ticket descriptions — fights
  superpowers, which writes and revises a plan as one file and whose execution scripts
  (`task-brief PLAN_FILE N`, `sdd-workspace PLAN_FILE`) parse that file.
- `tasker doc put/get` documents on tasks with a git-ignored local cache — rejected by the
  user as reinventing files.
- **Keep the files in git and cite them from tickets.** Picked: nothing new to build, nothing
  to drift.

**Installing without Go** (picked: GitHub Releases). Prebuilt binaries per OS/arch published
by CI on each tag; `/setup-tasker` downloads into a user-owned directory, or uses
`go install` when Go is present.

## Design

Five slices, built in this order; each gets its own plan.

### Slice 1 — Release CI

- A GitHub Actions workflow runs on a pushed `v*` tag: `go vet ./...`, `go test ./...`, then
  GoReleaser publishes a GitHub Release with archives for linux, darwin and windows × amd64
  and arm64 (`CGO_ENABLED=0`), plus a checksums file.
- A second workflow runs `go vet` and `go test` on every push and pull request.
- Archive names are stable and predictable from version, OS and arch, so the skill can build
  the URL without parsing release pages: `tasker_<version>_<os>_<arch>.tar.gz` (`.zip` on
  Windows).
- `tasker --version` prints the release version in a released binary. Today it reads
  `debug.ReadBuildInfo` (`internal/cli/version.go`), which gives `(devel)` for a GoReleaser
  build; the version must be stamped with `-ldflags`, falling back to build info for
  `go install`.
- `prepare-release` still never pushes; its report gains the push command
  (`git push origin <tag>`) that triggers the release.

### Slice 2 — tasker changes the workflow needs

- `tasker start` also starts every pending ancestor up to the root, so a story is never left
  pending above work in progress. (Today prepare-plan has to start each ancestor itself.)
  Ancestors in review or done are left as they are — `start`'s existing "pulls a closed
  parent back" rule already covers them. The rule lives in the app layer, so the CLI, the MCP
  `start_task` tool and the TUI all get it.
- A way for `/setup-tasker` to tell this tasker from mcp-tasker, which also prints
  `tasker <version>` (mcp-tasker 1.8.1 prints `tasker 1.8.1`). Builder's call how — e.g. a
  marker in `--version` output, or probing a command only this tasker has.

### Slice 3 — `tasker upgrade` imports `.tasker/` and superpowers files

**`.tasker/` import** — as already specified by r7/e6f8123
(`2026-11-27-tasker-go-rework-design.md §Migration`): one task per old task with title,
description, status, parent and order; archived stories as closed tasks; an old-id → new-alias
table; `.tasker/` never deleted; a second run changes nothing. The reader is written in Go
from the format in mcp-tasker's `DESIGN.md` (inline, basic and extended forms, YAML front
matter, `## Subtasks` checkbox lists); no Python is run. `~/mcp-tasker/.tasker` is a real
board to test against. The git-ignored `.todo` pins import onto tasker's todo list when the
file is present.

**Superpowers import** — for repositories with `docs/superpowers/specs` or `plans`:

- An unfinished spec (directly in `specs/`, not `done/`) that no task cites gets a new story:
  title from the file's first heading, description `Spec: <file>.md`, label `spec`, no
  category.
- An unfinished plan no task cites gets a `plan: <slug>` task with description
  `Plan: <file>.md` and label `plan`, under the story citing the spec its `**Spec:**` line
  names; with no such story, under a story created as above.
- Labels follow prepare-plan's rule, on open tasks only: a story whose description has a
  `Spec:` line gets `spec`; a task with a `Plan:` line (bare or `§Task N`) gets `plan`.
  Subtasks with only a `Spec:` line get nothing. Closed tasks are left alone.
- New stories get no category (the importer cannot guess a milestone); the report lists them
  so the user can file them.
- Files in `done/` are not imported. No file is moved, edited or deleted.
- New tasks start pending. A second run creates nothing; it reports what it found.

Both imports run as steps of the one `tasker upgrade`, after the existing git-bug step, and
the report lists each step's result.

### Slice 4 — Skills shipped from this repository

Location: `skills/<name>/SKILL.md` at the repository root (the layout `npx skills add`
reads). This repository's own `.claude/skills/prepare-release` stays where it is. The copies
in `~/.claude/skills` are retired once the shipped ones are installed.

Shared by both skills:

- One reference file holds the model (spec ↔ story, plan ↔ plan task, plan heading
  `### Task N: … (alias/id, …)` ↔ the tickets it implements), instead of a copy in each skill.
- finalize-plan follows the repo's CLAUDE.md for where follow-ups go (this repo: area
  stories); without such a rule, under the source story as today.
- They run `tasker`, unless the repository's CLAUDE.md names another command (this repo:
  `go run ./cmd/tasker`).
- No branches for older taskers: bare aliases, a missing `label` command, full paths in old
  descriptions. `/setup-tasker` guarantees a current tasker.

**prepare-plan**, simplified:

- Spec coverage is by **section**, not by bullet: every section of the spec that describes
  work is cited by some task's `Spec:` line, or named as belonging to another story. The
  bullet-by-bullet walk goes.
- Ancestors are no longer started by hand (Slice 2).
- Otherwise as today: find or create the story, decide the plan task, link plan headings to
  tickets, labels, start, commit heading edits, report.

**finalize-plan**, simplified:

- Tickets already in review (moved during execution) are accepted as they are; it reviews
  only what execution missed.
- The story goes to review when every section of its spec is covered by tasks in review or
  done — the same section-level check.
- The done/ sweep goes: it moves only this plan, and this plan's spec when its story went to
  review.
- Otherwise as today: follow-ups filed after the review call, never `tasker done`, the done
  command in the report, then finishing-a-development-branch.

**setup-tasker** — steps, each reporting found / changed / needs-you:

1. **tasker binary.** Find `tasker` on PATH. If it is mcp-tasker, show the uninstall command
   (`uv tool uninstall mcp-tasker` / `pipx …` / `pip …`) and run it only on a yes. Declined →
   stop and report: every later step needs the new tasker, and the old one would shadow it. If missing
   or older than the latest release: with Go present, `go install
   github.com/greendwin/tasker/cmd/tasker@latest`; otherwise download the release archive for
   this OS/arch, verify its checksum, and put the binary in `~/.local/bin` (Unix) or
   `%LOCALAPPDATA%\Programs\tasker` (Windows). Never sudo. If the directory is not on PATH,
   print the exact line to add for the user's shell and stop short of editing profiles.
2. **Old data.** `.tasker/`, git-bug refs (`refs/bugs/*`), or uncited superpowers files →
   explain what `tasker upgrade` will do, ask copy or move for git-bug, run it.
3. **MCP server.** If it is not registered, show `tasker mcp install`'s commands and run the
   one the user picks. Replace a registration that still runs mcp-tasker.
4. **CLAUDE.md block.** Write or refresh a block between `<!-- tasker:begin -->` and
   `<!-- tasker:end -->` (re-running replaces the block, never duplicates it). It holds:
   naming tasks as `alias/id`; the meaning of the `spec` / `plan` labels; specs are stories,
   plans are subtasks, descriptions end with `Spec:` / `Plan:` by file name; follow-ups are
   filed as subtasks of the story they came from unless the repo's own conventions say
   otherwise; and the three triggers —
   - after superpowers:writing-plans saves a plan, run `/prepare-plan`;
   - when a plan task's commit lands, `tasker review` the tickets in its heading;
   - before superpowers:finishing-a-development-branch, run `/finalize-plan`.

   With no CLAUDE.md but an AGENTS.md, the block goes there; with neither, CLAUDE.md is
   created.
5. **Log views** (added 2026-12-22, b9/4fc84cf). `git log --all` walks the board too. Find the
   git aliases that run a log with `--all`, and on a yes put `--exclude=refs/tasker/*` before
   each `--all`, in the file the alias came from. With no log alias at all, offer a global
   `lga`. The details are in the skill's own step.
6. **Report**: what was found, what changed, what the user still has to do.

### Slice 5 — This repository adopts it

- This repo's CLAUDE.md gets the tasker block. Repo-specific rules stay above it: the
  `go run ./cmd/tasker` line, milestone categories, area stories and where follow-ups go.
  Rules the block now states are removed from above it. The rule "plans never change a
  ticket's status in a commit step; executed tickets go to review through finalize-plan"
  (g1/7cdc779) is overturned by the per-commit review trigger and removed.
- The hand-made `~/.claude/skills/prepare-plan` and `finalize-plan` are replaced by the shipped
  ones on this machine by hand; `/setup-tasker` never touches skills it did not install.
- README: an "Install" section for release binaries, the `npx skills add` +
  `/setup-tasker` path, and "Coming from mcp-tasker" rewritten around `tasker upgrade`
  instead of `tasker-legacy` wrappers.

## Constraints

- Release archives are the only download source; the skill verifies checksums before
  installing.
- Everything the skill changes outside the repo (installing, uninstalling, MCP registration)
  is shown first and needs a yes.
- Imports follow the existing `tasker upgrade` rules: one board commit per run, safe to run
  again, nothing deleted from old storage except git-bug's explicit `--move`.
- The CLAUDE.md conventions in this repo (alias/id naming, labels, area stories,
  follow-ups) are what the shipped block teaches; where the two differ, this repo's
  CLAUDE.md is updated to match the block.

## Left to the builder

- GoReleaser config details, and whether CI also builds on pull requests from forks.
- How the skill learns the latest release version (GitHub API or the `latest` redirect).
- Exact CLAUDE.md block wording, within the content listed above.

### Decided for Slices 2 and 3 (2026-12-20)

- **Telling tasker from mcp-tasker:** `--version` stays `tasker <version>`. `/setup-tasker`
  runs `tasker tui --help`: every Go tasker since 0.2 exits 0, mcp-tasker exits 1 ("No such
  command"). A CLI test keeps it working outside a repository. A version marker would not
  help with the Go taskers already installed.
- **Start's rule:** only `start` raises pending ancestors (walking `PullChain`, so never past
  a stub), as one step of `planStatuses`. `review`, `done`, placement and Heal are unchanged.
  It builds on i1/cd69e41: a headline after a failed read-back names what the write did.
- **Citation match:** a spec or plan is cited when any task, open or closed, has a `Spec:` or
  `Plan:` line naming a path with the same base name. Directories and `§…` are ignored, so
  older full-path descriptions count.
- **Titles:** a story is titled from the spec heading minus a trailing ` — design`, and a plan
  task is `plan: <file slug without the date>`.
- **Plans without a usable spec:** a spec in `done/` still gives the plan a story made from
  it. With no spec file, the story is titled from the plan heading minus ` Implementation
  Plan`, with no `Spec:` line and no label.
- **Labels:** an open task with a `Spec:` line gets `spec` when it is a root task or has
  subtasks. An open task with a `Plan:` line gets `plan`. This runs only when
  `docs/superpowers/` exists.
- **The upgrade step:** it runs after the git-bug step, asks nothing, runs even with no git-bug
  tickets, and is one board commit. Its report is a `Superpowers:` section listing what it
  created and labelled, plus the new stories that still need a category.
- **Code:** a reader package, `internal/superpowers`, with no board access. The writes are in
  `app.ImportSuperpowers`.
- **The .tasker/ import** (r7/e6f8123) is a later wave.
